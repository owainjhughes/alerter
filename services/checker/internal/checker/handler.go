package checker

import (
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/owainjhughes/alerter/internal/events"
)

const scope = "github.com/owainjhughes/alerter/services/checker"

type Handler struct {
	log      *slog.Logger
	source   string
	sink     string
	tracer   trace.Tracer
	duration metric.Int64Histogram
}

func NewHandler(log *slog.Logger, source, sink string) *Handler {
	duration, _ := otel.Meter(scope).Int64Histogram("alerter.probe.duration", metric.WithUnit("ms"))
	return &Handler{log: log, source: source, sink: sink, tracer: otel.Tracer(scope), duration: duration}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	evt, err := events.FromRequest(r)
	if err != nil {
		h.log.WarnContext(ctx, "not a cloudevent", "err", err)
		http.Error(w, "expected a cloudevent", http.StatusBadRequest)
		return
	}

	var snap events.MonitorSnapshot
	if err := evt.DataAs(&snap); err != nil {
		h.log.WarnContext(ctx, "bad event data", "err", err)
		http.Error(w, "invalid event data", http.StatusBadRequest)
		return
	}

	probeCtx, span := h.tracer.Start(ctx, "probe")
	outcome := Probe(probeCtx, snap)
	status := Classify(snap, outcome)

	attrs := []attribute.KeyValue{attribute.String("monitor", snap.Name), attribute.String("status", status)}
	span.SetAttributes(attrs...)
	span.End()
	h.duration.Record(ctx, outcome.Latency.Milliseconds(), metric.WithAttributes(attrs...))

	result := events.CheckResult{
		Monitor:    snap,
		Status:     status,
		LatencyMs:  outcome.Latency.Milliseconds(),
		StatusCode: outcome.StatusCode,
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if outcome.Err != nil {
		result.Error = outcome.Err.Error()
	}

	h.log.InfoContext(ctx, "probed",
		"monitor", snap.Name,
		"target", snap.Target,
		"status", status,
		"latencyMs", result.LatencyMs,
	)

	out, err := events.New(events.TypeCheckCompleted, h.source, result)
	if err != nil {
		h.log.ErrorContext(ctx, "build event", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if h.sink != "" {
		if err := events.Send(ctx, h.sink, out); err != nil {
			h.log.ErrorContext(ctx, "emit check.completed", "err", err)
		}
	}
	w.WriteHeader(http.StatusAccepted)
}
