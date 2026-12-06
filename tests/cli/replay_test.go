//go:build phase2

package cli_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	replayPath           = "/v1/events/" + fixtureEventID + "/replay"
	replayQueuedResponse = `{"queued":true,"event_id":"` + fixtureEventID + `"}`
)

// TestOperation_replayEvent distinguishes queue acceptance, API rejection and an unknown outcome.
func TestOperation_replayEvent(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, replayQueuedResponse)
		})
		got := recorder.run(t, fixtureAPIKey, "events", "replay", fixtureEventID, "-o", "json")
		requireJSONResponse(t, got, replayQueuedResponse)
		requireMutationRequest(t, recorder.requests(), http.MethodPost, replayPath, "")
	})

	t.Run("API rejection", func(t *testing.T) {
		const message = "Event cannot be replayed"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnprocessableEntity,
				`{"detail":[{"loc":["path","event_id"],"msg":"`+message+`","type":"value_error"}]}`)
		})
		got := recorder.run(t, fixtureAPIKey, "events", "replay", fixtureEventID, "-o", "json")
		assertFailure(t, got, message)
		if !json.Valid([]byte(got.stderr)) || strings.Contains(strings.ToLower(got.stderr), "outcome is unknown") {
			t.Errorf("expected a structured rejection diagnostic, got %q", got.stderr)
		}
		requireMutationRequest(t, recorder.requests(), http.MethodPost, replayPath, "")
	})

	t.Run("dropped response", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			// The harness has recorded the POST. Close before sending any HTTP
			// response so the CLI cannot tell whether the replay was queued.
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Errorf("hijack replay connection: %v", err)
				return
			}
			_ = conn.Close()
		})
		got := recorder.run(t, fixtureAPIKey, "events", "replay", fixtureEventID, "-o", "json")
		requireMutationRequest(t, recorder.requests(), http.MethodPost, replayPath, "")
		assertFailure(t, got, "replay outcome is unknown")
		if !json.Valid([]byte(got.stderr)) || !strings.Contains(got.stderr, "events attempts") {
			t.Errorf("expected a structured diagnostic pointing to delivery attempts, got %q", got.stderr)
		}
	})
}

// TestReplayDeliveryWorkflow verifies that explicit inspections show delivery state before and after queuing a replay.
func TestReplayDeliveryWorkflow(t *testing.T) {
	const (
		attemptsPath     = "/v1/events/" + fixtureEventID + "/attempts"
		failedAttempt    = `{"id":"attempt-1","status":"failed","http_status":503,"latency_ms":34,"created_at":"2026-01-02T03:04:05Z"}`
		deliveredAttempt = `{"id":"attempt-2","status":"delivered","http_status":204,"latency_ms":16,"created_at":"2026-01-02T03:05:05Z"}`
		before           = `[` + failedAttempt + `]`
		after            = `[` + failedAttempt + `,` + deliveredAttempt + `]`
	)
	var queued atomic.Bool
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == replayPath:
			queued.Store(true)
			writeJSON(w, http.StatusOK, replayQueuedResponse)
		case r.Method == http.MethodGet && r.URL.Path == attemptsPath:
			if queued.Load() {
				writeJSON(w, http.StatusOK, after)
			} else {
				writeJSON(w, http.StatusOK, before)
			}
		default:
			http.Error(w, "unexpected delivery workflow request", http.StatusBadRequest)
		}
	})
	for i, step := range []struct{ command, response string }{
		{"attempts", before},
		{"replay", replayQueuedResponse},
		{"attempts", after},
	} {
		got := recorder.run(t, fixtureAPIKey, "events", step.command, fixtureEventID, "-o", "json")
		requireJSONResponse(t, got, step.response)
		requests := recorder.requests()
		if len(requests) != i+1 {
			t.Fatalf("expected one request per command after step %d, got %d total", i+1, len(requests))
		}
		if step.command == "replay" {
			requireMutationRequest(t, requests[i:], http.MethodPost, replayPath, "")
		} else {
			requireGET(t, requests[i:], attemptsPath, url.Values{})
		}
	}
}
