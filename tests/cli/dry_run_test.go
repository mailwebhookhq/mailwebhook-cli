package cli_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mailwebhookhq/mailwebhook-cli/internal/cli"
)

// TestDryRunPreviews verifies success for each documented status shape without a live API.
func TestDryRunPreviews(t *testing.T) {
	root, err := cli.NewRootCommand()
	if err != nil {
		t.Fatal(err)
	}
	phase := inventoryPhase(t, root)
	const (
		origin         = "https://127.0.0.1:1"
		id             = "48a1f369-d355-48e4-8dd1-2e7ba0e6f4a8"
		createEndpoint = `{"url":"https://receiver.example.test/webhook","timeout_s":10}`
		createRoute    = `{"name":"Example route","endpoint_id":"` + id + `","rule":{},"pipeline":{"steps":[]},"enabled":true}`
	)
	for _, test := range []struct {
		name   string
		phase  int
		args   []string
		method string
		path   string
		body   string
	}{
		{"200 events list", 1, []string{"events", "list"}, http.MethodGet, "/v1/events", "null"},
		{"201 endpoints create", 2, []string{"endpoints", "create", "--body", createEndpoint}, http.MethodPost, "/v1/endpoints", createEndpoint},
		{"204 endpoints delete", 2, []string{"endpoints", "delete", id}, http.MethodDelete, "/v1/endpoints/" + id, "null"},
		{"201 routes create", 2, []string{"routes", "create", "--body", createRoute}, http.MethodPost, "/v1/routes", createRoute},
		{"204 routes delete", 2, []string{"routes", "delete", id}, http.MethodDelete, "/v1/routes/" + id, "null"},
		{"201 api-keys create", 3, []string{"api-keys", "create", "--body", `{"name":"Example key","scopes":["event:read"]}`}, http.MethodPost, "/v1/project/api-keys", `{"name":"Example key","scopes":["event:read"]}`},
		{"204 api-keys disable", 3, []string{"api-keys", "disable", id}, http.MethodDelete, "/v1/project/api-keys/" + id, "null"},
		{"204 signing-secrets discard-pending", 3, []string{"signing-secrets", "discard-pending"}, http.MethodDelete, "/v1/project/signing-secret/pending", "null"},
	} {
		if phase < test.phase {
			continue
		}
		t.Run(test.name, func(t *testing.T) {
			args := append(append([]string(nil), test.args...), "--dry-run")
			t.Run("human without credentials", func(t *testing.T) {
				got := (invocation{apiURL: origin, args: append(args, "-o", "pretty")}).run(t)
				if got.exit != 0 || got.stdout != "" || !strings.Contains(got.stderr, "[DRY-RUN] Would send: "+test.method+" "+origin+test.path) ||
					!strings.Contains(got.stderr, "[DRY-RUN] Network call skipped.") || strings.Contains(got.stderr, "unknown status code") {
					t.Fatalf("expected a successful human preview, got %+v", got)
				}
			})
			t.Run("JSON with redacted credential", func(t *testing.T) {
				got := (invocation{apiURL: origin, apiKey: fixtureAPIKey, args: append(args, "-o", "json")}).run(t)
				if got.exit != 0 || got.stderr != "" || strings.Contains(got.stdout, fixtureAPIKey) {
					t.Fatalf("expected a successful redacted JSON preview, got %+v", got)
				}
				var preview struct {
					DryRun  bool `json:"dry_run"`
					Request struct {
						Method  string          `json:"method"`
						URL     string          `json:"url"`
						Headers http.Header     `json:"headers"`
						Body    json.RawMessage `json:"body"`
					} `json:"request"`
				}
				if err := json.Unmarshal([]byte(got.stdout), &preview); err != nil {
					t.Fatalf("expected exactly one JSON preview: %v", err)
				}
				if !preview.DryRun || preview.Request.Method != test.method || preview.Request.URL != origin+test.path ||
					preview.Request.Headers.Get("X-API-Key") != "[REDACTED]" {
					t.Fatalf("unexpected preview: %s", got.stdout)
				}
				requireJSONPayload(t, "preview body", string(preview.Request.Body), test.body)
			})
		})
	}
}

// TestDryRunStillValidates verifies that invalid input fails before emitting a preview.
func TestDryRunStillValidates(t *testing.T) {
	got := (invocation{args: []string{"events", "get", "--dry-run", "-o", "json"}}).run(t)
	assertFailure(t, got, "event-id")
	if strings.Contains(got.stderr, "[DRY-RUN]") {
		t.Fatal("invalid input emitted a preview")
	}
}
