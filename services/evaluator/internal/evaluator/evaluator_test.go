package evaluator

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/owainjhughes/alerter/internal/events"
)

func result(monitorID, status string, threshold int) events.CheckResult {
	return events.CheckResult{
		Monitor: events.MonitorSnapshot{MonitorID: monitorID, Name: monitorID, ConsecutiveFailures: threshold},
		Status:  status,
	}
}

func TestEngineFiresOnceAtThresholdAndResolvesOnRecovery(t *testing.T) {
	e := NewEngine()

	steps := []struct {
		status      string
		wantFire    bool
		wantResolve bool
	}{
		{"down", false, false},
		{"down", true, false},
		{"down", false, false},
		{"up", false, true},
		{"up", false, false},
	}

	for i, s := range steps {
		d := e.Apply(result("m1", s.status, 2))
		if d.Fire != s.wantFire || d.Resolve != s.wantResolve {
			t.Errorf("step %d (%s): decision = %+v", i, s.status, d)
		}
	}
}

func TestEngineRecoveryResetsTheCount(t *testing.T) {
	e := NewEngine()
	e.Apply(result("m1", "down", 2))
	e.Apply(result("m1", "up", 2))
	if d := e.Apply(result("m1", "down", 2)); d.Fire {
		t.Error("fired after one failure following a recovery")
	}
}

func TestEngineTracksMonitorsSeparately(t *testing.T) {
	e := NewEngine()
	e.Apply(result("m1", "down", 2))
	if d := e.Apply(result("m2", "down", 2)); d.Fire {
		t.Error("m2 fired on a failure counted against m1")
	}
}

func TestHandlerEmitsAlertEvents(t *testing.T) {
	types := make(chan string, 2)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evt, err := events.FromRequest(r)
		if err != nil {
			t.Errorf("sink got a non-cloudevent: %v", err)
			return
		}
		types <- evt.Type()
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(sink.Close)

	evaluator := httptest.NewServer(NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), "test", sink.URL))
	t.Cleanup(evaluator.Close)

	for _, status := range []string{"down", "up"} {
		evt, err := events.New(events.TypeCheckCompleted, "test", result("m1", status, 1))
		if err != nil {
			t.Fatal(err)
		}
		if err := events.Send(context.Background(), evaluator.URL, evt); err != nil {
			t.Fatalf("send %s: %v", status, err)
		}
	}

	if got := <-types; got != events.TypeAlertRaised {
		t.Errorf("first event = %q, want %q", got, events.TypeAlertRaised)
	}
	if got := <-types; got != events.TypeAlertResolved {
		t.Errorf("second event = %q, want %q", got, events.TypeAlertResolved)
	}
}
