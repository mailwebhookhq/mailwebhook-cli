package cli_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const fixtureAPIKey = "fixture-mailwebhook-api-key"

// TestOfflineCommands exercises help and version without credentials or network.
func TestOfflineCommands(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"events", "list", "--help"}, {"--version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			got := (invocation{apiURL: "http://127.0.0.1:1", args: args}).run(t)
			if got.exit != 0 || !strings.Contains(got.stdout, "mailwebhook") || got.stderr != "" {
				t.Fatalf("want successful offline response; got %+v", got)
			}
		})
	}
}

// TestLocalConfigurationFailures checks script-mode validation before any request.
func TestLocalConfigurationFailures(t *testing.T) {
	t.Run("missing key", func(t *testing.T) {
		got := (invocation{apiURL: "https://127.0.0.1:1", args: []string{"events", "list", "-o", "json"}}).run(t)
		assertFailure(t, got, "MW_API_KEY")
	})
	t.Run("configure from a script", func(t *testing.T) {
		got := (invocation{args: []string{"configure"}, input: strings.NewReader("")}).run(t)
		assertFailure(t, got, "MW_API_KEY")
	})
	for _, apiURL := range []string{
		"http://127.0.0.1:1",
		"https://",
		"https://user:password@127.0.0.1:1",
		"https://127.0.0.1:1?token=fixture",
		"https://127.0.0.1:1#fragment",
	} {
		t.Run(apiURL, func(t *testing.T) {
			got := (invocation{apiURL: apiURL, apiKey: fixtureAPIKey, args: []string{"events", "list", "-o", "json"}}).run(t)
			assertFailure(t, got, "HTTPS")
			if strings.Contains(got.stderr, apiURL) {
				t.Fatal("URL diagnostic echoed the invalid URL")
			}
		})
	}
}

// TestHTTPSRequest checks credentials, request details, and machine-readable output.
func TestHTTPSRequest(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, `{"items":[],"next_cursor":"opaque-next-page"}`)
	})
	got := recorder.run(t, fixtureAPIKey, "events", "list", "--status", "failed", "-o", "json")
	if got.exit != 0 || got.stderr != "" {
		t.Fatalf("want successful JSON response; got %+v", got)
	}
	var response struct {
		Items      []json.RawMessage `json:"items"`
		NextCursor string            `json:"next_cursor"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &response); err != nil {
		t.Fatalf("decode CLI stdout: %v", err)
	}
	if response.Items == nil || len(response.Items) != 0 || response.NextCursor != "opaque-next-page" {
		t.Fatalf("unexpected success payload: %s", got.stdout)
	}
	requests := recorder.requests()
	if len(requests) != 1 {
		t.Fatalf("want one received request, got %d", len(requests))
	}
	request := requests[0]
	if request.method != http.MethodGet || request.path != "/v1/events" ||
		request.body != "" || request.query.Get("status") != "failed" {
		t.Fatalf("unexpected request: %s %s %v body %q", request.method, request.path, request.query, request.body)
	}
	if got := request.headers.Values("X-API-Key"); len(got) != 1 || got[0] != fixtureAPIKey {
		t.Fatal("expected exactly one configured API key at the HTTPS origin")
	}
}

// TestCrossOriginRedirectKeepsKeyLocal verifies no follow-up request reaches another origin.
func TestCrossOriginRedirectKeepsKeyLocal(t *testing.T) {
	target := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, `{"items":[]}`)
	})
	source := newHTTPSRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.server.URL+"/v1/events?token="+fixtureAPIKey, http.StatusTemporaryRedirect)
	})
	got := (invocation{
		apiURL: source.server.URL, apiKey: fixtureAPIKey, cert: source.certFile,
		env:  []string{"SPEAKEASY_TEST_NAME=inactive-transport-fixture"},
		args: []string{"events", "list", "--debug", "-o", "json"},
	}).run(t)
	assertFailure(t, got, "redirect")
	if seen := source.requests(); len(seen) != 1 || seen[0].headers.Get("X-API-Key") != fixtureAPIKey {
		t.Fatalf("expected one authenticated request to configured origin, received %d requests", len(seen))
	} else if seen[0].headers.Get("X-Speakeasy-Test-Name") != "" {
		t.Fatal("configured origin received a generator test header")
	}
	if seen := target.requests(); len(seen) != 0 {
		t.Fatalf("redirect target received %d requests", len(seen))
	}
}

// TestHTTPErrorRedaction verifies diagnostics for both authentication and validation failures.
func TestHTTPErrorRedaction(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		hint   string
	}{
		{http.StatusUnauthorized, `{"error":{"code":"invalid_key","message":"API key rejected"}}`, "API key rejected"},
		{http.StatusUnprocessableEntity, fmt.Sprintf(`{"detail":[{"loc":["query","status"],"msg":"Invalid status value","type":"value_error","input":%q}]}`, fixtureAPIKey), "Invalid status value"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, tc.status, tc.body)
			})
			got := recorder.run(t, fixtureAPIKey, "events", "list", "--debug", "-o", "json")
			assertFailure(t, got, tc.hint)
			if !strings.Contains(got.stderr, "[REDACTED]") {
				t.Fatalf("want visible redaction in debug output, got %q", got.stderr)
			}
		})
	}
}

// TestFailedHTTPRequest verifies bounded exit and useful diagnostics when no response arrives.
func TestFailedHTTPRequest(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(_ http.ResponseWriter, req *http.Request) {
			<-req.Context().Done()
		})
		got := recorder.run(t, fixtureAPIKey, "events", "list", "--timeout", "500ms", "-o", "json")
		assertFailure(t, got, "timeout", "deadline")
		if len(recorder.requests()) == 0 {
			t.Fatal("timeout fixture never received a request")
		}
	})
	t.Run("dropped response", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			hijacker := http.NewResponseController(w)
			conn, _, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("hijack fixture connection: %v", err)
				return
			}
			_ = conn.Close()
		})
		got := recorder.run(t, fixtureAPIKey, "events", "list", "-o", "json")
		assertFailure(t, got, "EOF", "connection")
		if len(recorder.requests()) == 0 {
			t.Fatal("drop fixture never received a request")
		}
	})
}

// TestNoContentResponse checks a documented 204 once endpoint commands are available.
func TestNoContentResponse(t *testing.T) {
	if *phaseFlag < 0 || *phaseFlag > 3 {
		t.Fatalf("invalid CLI phase %d", *phaseFlag)
	}
	help := (invocation{args: []string{"endpoints", "delete", "--help"}}).run(t)
	supportsDelete := strings.Contains(help.stdout, "mailwebhook endpoints delete ")
	if *phaseFlag != 0 && supportsDelete != (*phaseFlag >= 2) {
		t.Fatal("endpoint delete command does not match the requested phase")
	}
	if !supportsDelete {
		t.Skip("the first phase has no documented 204 response")
	}
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	const endpointID = "48a1f369-d355-48e4-8dd1-2e7ba0e6f4a8"
	got := recorder.run(t, fixtureAPIKey, "endpoints", "delete", endpointID, "-o", "json")
	if got.exit != 0 || got.stdout != "" || got.stderr != "" {
		t.Fatalf("want successful empty response; got %+v", got)
	}
	requests := recorder.requests()
	if len(requests) != 1 || requests[0].method != http.MethodDelete ||
		requests[0].path != "/v1/endpoints/"+endpointID || requests[0].body != "" {
		t.Fatalf("expected one bodyless endpoint DELETE, received %d requests", len(requests))
	}
}

// writeJSON emits an API fixture with its declared media type.
func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// assertFailure verifies the script contract without requiring exact diagnostic wording.
func assertFailure(t *testing.T, got cliResult, hints ...string) {
	t.Helper()
	if got.exit == 0 || got.stdout != "" || got.stderr == "" {
		t.Fatalf("want a nonzero exit and diagnostics on stderr only; got %+v", got)
	}
	if strings.Contains(got.stderr, fixtureAPIKey) {
		t.Fatal("stderr leaked API key")
	}
	for _, hint := range hints {
		if strings.Contains(strings.ToLower(got.stderr), strings.ToLower(hint)) {
			return
		}
	}
	t.Fatalf("stderr should contain one of %v; got %q", hints, got.stderr)
}
