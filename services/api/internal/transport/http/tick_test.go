package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/owainjhughes/alerter/internal/events"
	"github.com/owainjhughes/alerter/services/api/internal/adapter/memory"
	"github.com/owainjhughes/alerter/services/api/internal/monitor"
)

func TestTickEmitsOnlyDueEnabledMonitors(t *testing.T) {
	var received atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evt, err := events.FromRequest(r)
		if err != nil || evt.Type() != events.TypeCheckRequested {
			t.Errorf("sink got unexpected request: %v", err)
		}
		received.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(sink.Close)

	svc := monitor.NewService(memory.NewMonitorRepo())
	for _, s := range []monitor.Spec{
		{Name: "every minute", Type: monitor.CheckHTTP, Target: "https://example.com", Interval: time.Minute, Timeout: time.Second, Enabled: true},
		{Name: "every five", Type: monitor.CheckHTTP, Target: "https://example.com", Interval: 5 * time.Minute, Timeout: time.Second, Enabled: true},
		{Name: "disabled", Type: monitor.CheckHTTP, Target: "https://example.com", Interval: time.Minute, Timeout: time.Second, Enabled: false},
	} {
		if _, err := svc.Create(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name string
		now  time.Time
		want int32
	}{
		{"minute where both intervals are due", time.Date(2026, 1, 1, 12, 10, 2, 0, time.UTC), 2},
		{"minute where only the one minute interval is due", time.Date(2026, 1, 1, 12, 11, 2, 0, time.UTC), 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			received.Store(0)
			h := &tickHandler{
				svc:    svc,
				log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
				source: "test",
				sink:   sink.URL,
				now:    func() time.Time { return tc.now },
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/internal/tick", nil))

			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want 202", rec.Code)
			}
			if got := received.Load(); got != tc.want {
				t.Errorf("sink received %d events, want %d", got, tc.want)
			}
		})
	}
}
