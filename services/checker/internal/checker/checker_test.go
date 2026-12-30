package checker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/owainjhughes/alerter/internal/events"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name    string
		snap    events.MonitorSnapshot
		outcome Outcome
		want    string
	}{
		{"probe error is down", events.MonitorSnapshot{Type: "http"}, Outcome{Err: errors.New("timeout")}, StatusDown},
		{"http matching expected status is up", events.MonitorSnapshot{Type: "http", ExpectedStatus: 204}, Outcome{StatusCode: 204}, StatusUp},
		{"http other status is down", events.MonitorSnapshot{Type: "http", ExpectedStatus: 200}, Outcome{StatusCode: 500}, StatusDown},
		{"http without expected status wants 200", events.MonitorSnapshot{Type: "http"}, Outcome{StatusCode: 200}, StatusUp},
		{"tcp without error is up", events.MonitorSnapshot{Type: "tcp"}, Outcome{}, StatusUp},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.snap, tc.outcome); got != tc.want {
				t.Errorf("Classify = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProbe(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	t.Cleanup(target.Close)

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	t.Run("http returns the status code", func(t *testing.T) {
		o := Probe(context.Background(), events.MonitorSnapshot{Type: "http", Target: target.URL, TimeoutSeconds: 2})
		if o.Err != nil || o.StatusCode != http.StatusTeapot {
			t.Errorf("outcome = %+v", o)
		}
	})

	t.Run("tcp connects to a listening port", func(t *testing.T) {
		o := Probe(context.Background(), events.MonitorSnapshot{Type: "tcp", Target: strings.TrimPrefix(target.URL, "http://"), TimeoutSeconds: 2})
		if o.Err != nil {
			t.Errorf("unexpected error: %v", o.Err)
		}
	})

	t.Run("tcp fails on a closed port", func(t *testing.T) {
		o := Probe(context.Background(), events.MonitorSnapshot{Type: "tcp", Target: closedAddr, TimeoutSeconds: 2})
		if o.Err == nil {
			t.Error("expected an error")
		}
	})

	t.Run("unknown type fails", func(t *testing.T) {
		o := Probe(context.Background(), events.MonitorSnapshot{Type: "icmp", Target: "example.com", TimeoutSeconds: 2})
		if o.Err == nil {
			t.Error("expected an error")
		}
	})
}

func TestHandlerEmitsCheckCompleted(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(target.Close)

	results := make(chan events.CheckResult, 1)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evt, err := events.FromRequest(r)
		if err != nil || evt.Type() != events.TypeCheckCompleted {
			t.Errorf("sink got unexpected request: %v", err)
			return
		}
		var res events.CheckResult
		if err := evt.DataAs(&res); err != nil {
			t.Errorf("decode result: %v", err)
		}
		results <- res
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(sink.Close)

	checker := httptest.NewServer(NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), "test", sink.URL))
	t.Cleanup(checker.Close)

	evt, err := events.New(events.TypeCheckRequested, "test", events.MonitorSnapshot{
		MonitorID: "m1", Name: "broken", Type: "http", Target: target.URL, TimeoutSeconds: 2, ExpectedStatus: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := events.Send(context.Background(), checker.URL, evt); err != nil {
		t.Fatalf("send: %v", err)
	}

	res := <-results
	if res.Status != StatusDown || res.StatusCode != http.StatusInternalServerError || res.Monitor.MonitorID != "m1" {
		t.Errorf("result = %+v", res)
	}
}

func TestHandlerRejectsNonCloudEvent(t *testing.T) {
	h := NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), "test", "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("hello")))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}
