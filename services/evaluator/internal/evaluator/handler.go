package evaluator

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/owainjhughes/alerter/internal/events"
)

type Handler struct {
	log    *slog.Logger
	source string
	sink   string
	engine *Engine
	alerts metric.Int64Counter
}

func NewHandler(log *slog.Logger, source, sink string) *Handler {
	alerts, _ := otel.Meter("github.com/owainjhughes/alerter/services/evaluator").Int64Counter("alerter.alerts")
	return &Handler{log: log, source: source, sink: sink, engine: NewEngine(), alerts: alerts}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	evt, err := events.FromRequest(r)
	if err != nil {
		h.log.WarnContext(ctx, "not a cloudevent", "err", err)
		http.Error(w, "expected a cloudevent", http.StatusBadRequest)
		return
	}

	var res events.CheckResult
	if err := evt.DataAs(&res); err != nil {
		h.log.WarnContext(ctx, "bad event data", "err", err)
		http.Error(w, "invalid event data", http.StatusBadRequest)
		return
	}

	switch dec := h.engine.Apply(res); {
	case dec.Fire:
		h.notify(ctx, events.TypeAlertRaised, "raised", res, dec.Reason)
	case dec.Resolve:
		h.notify(ctx, events.TypeAlertResolved, "resolved", res, dec.Reason)
	default:
		h.log.InfoContext(ctx, "evaluated", "monitor", res.Monitor.Name, "status", res.Status)
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) notify(ctx context.Context, eventType, transition string, res events.CheckResult, reason string) {
	h.log.WarnContext(ctx, "alert "+transition,
		"monitor", res.Monitor.Name,
		"target", res.Monitor.Target,
		"reason", reason,
	)
	h.alerts.Add(ctx, 1, metric.WithAttributes(
		attribute.String("monitor", res.Monitor.Name),
		attribute.String("transition", transition),
	))

	if h.sink == "" {
		return
	}
	alert := events.AlertRaised{
		MonitorID: res.Monitor.MonitorID,
		Name:      res.Monitor.Name,
		Status:    res.Status,
		Reason:    reason,
		At:        time.Now().UTC().Format(time.RFC3339),
	}
	out, err := events.New(eventType, h.source, alert)
	if err != nil {
		h.log.ErrorContext(ctx, "build alert event", "err", err)
		return
	}
	if err := events.Send(ctx, h.sink, out); err != nil {
		h.log.ErrorContext(ctx, "emit alert", "err", err)
	}
}
