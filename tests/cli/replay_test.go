//go:build phase2

package cli_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestOperation_replayEvent distinguishes queue acceptance, API rejection and an unknown outcome.
func TestOperation_replayEvent(t *testing.T) {
	const path = "/v1/events/" + fixtureEventID + "/replay"
	t.Run("queued", func(t *testing.T) {
		const response = `{"queued":true,"event_id":"` + fixtureEventID + `"}`
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, response)
		})
		got := recorder.run(t, fixtureAPIKey, "events", "replay", fixtureEventID, "-o", "json")
		requireJSONResponse(t, got, response)
		requireMutationRequest(t, recorder.requests(), http.MethodPost, path, "")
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
		requireMutationRequest(t, recorder.requests(), http.MethodPost, path, "")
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
		requireMutationRequest(t, recorder.requests(), http.MethodPost, path, "")
		assertFailure(t, got, "replay outcome is unknown")
		if !json.Valid([]byte(got.stderr)) || !strings.Contains(got.stderr, "events attempts") {
			t.Errorf("expected a structured diagnostic pointing to delivery attempts, got %q", got.stderr)
		}
	})
}
