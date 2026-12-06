//go:build phase2

package cli_test

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	endpointID     = "b9de80c3-823b-4ddc-b9fc-79de6f426997"
	endpointURL    = "https://receiver.example.test/webhook"
	endpointToken  = "fixture-endpoint-header-secret"
	endpointPath   = "/v1/endpoints/" + endpointID
	endpointInput  = `{"url":"` + endpointURL + `","headers":{"Authorization":"Bearer ` + endpointToken + `"},"timeout_s":15}`
	endpointOutput = `{"id":"` + endpointID + `","url":"` + endpointURL + `","headers":{"Authorization":"Bearer ` + endpointToken + `"},"timeout_s":15}`
)

// TestOperation_listEndpoints checks that endpoint lists are returned as bare arrays.
func TestOperation_listEndpoints(t *testing.T) {
	for _, test := range []struct{ name, response string }{
		{"populated project", "[" + endpointOutput + "]"},
		{"empty project", "[]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, test.response)
			})
			got := recorder.run(t, fixtureAPIKey, "endpoints", "list", "-o", "json")
			requireJSONResponse(t, got, test.response)
			requireGET(t, recorder.requests(), "/v1/endpoints", url.Values{})
		})
	}
}

// TestOperation_getEndpoint verifies the requested UUID and the complete endpoint response.
func TestOperation_getEndpoint(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, endpointOutput)
	})
	got := recorder.run(t, fixtureAPIKey, "endpoints", "get", endpointID, "-o", "json")
	requireJSONResponse(t, got, endpointOutput)
	requireGET(t, recorder.requests(), endpointPath, url.Values{})
}

// TestOperation_createEndpoint checks file input, diagnostics, and rejected payloads.
func TestOperation_createEndpoint(t *testing.T) {
	t.Run("JSON file and redacted diagnostics", func(t *testing.T) {
		body := filepath.Join(t.TempDir(), "endpoint.json")
		if err := os.WriteFile(body, []byte(endpointInput), 0o600); err != nil {
			t.Fatal(err)
		}
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusCreated, endpointOutput)
		})
		got := recorder.run(t, fixtureAPIKey, "endpoints", "create", "--body", "@"+body, "--debug", "-o", "json")
		if strings.Contains(got.stderr, endpointToken) || strings.Contains(got.stderr, fixtureAPIKey) ||
			!strings.Contains(got.stderr, "Authorization") || !strings.Contains(got.stderr, "[REDACTED]") {
			t.Fatalf("want masked endpoint and project credentials in debug diagnostics, got %q", got.stderr)
		}
		// Successful command output retains the endpoint response for the caller.
		got.stderr = ""
		requireJSONResponse(t, got, endpointOutput)
		requireEndpointRequest(t, recorder.requests(), http.MethodPost, "/v1/endpoints", endpointInput)
	})

	t.Run("malformed file fails locally", func(t *testing.T) {
		body := filepath.Join(t.TempDir(), "malformed.json")
		if err := os.WriteFile(body, []byte(`{"url":`), 0o600); err != nil {
			t.Fatal(err)
		}
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			t.Error("malformed JSON reached the API")
			w.WriteHeader(http.StatusBadRequest)
		})
		got := recorder.run(t, fixtureAPIKey, "endpoints", "create", "--body", "@"+body, "-o", "json")
		assertFailure(t, got, "JSON")
		if len(recorder.requests()) != 0 {
			t.Fatal("expected no HTTP request for malformed JSON")
		}
	})

	t.Run("validation error from API", func(t *testing.T) {
		const rejected = `{"url":"not-a-url","timeout_s":15}`
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnprocessableEntity,
				`{"detail":[{"loc":["body","url"],"msg":"Endpoint URL must be an absolute URI","type":"value_error","input":"not-a-url"}]}`)
		})
		got := (invocation{
			apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
			input: strings.NewReader(rejected), args: []string{"endpoints", "create", "-o", "json"},
		}).run(t)
		assertFailure(t, got, "Endpoint URL must be an absolute URI")
		requireEndpointRequest(t, recorder.requests(), http.MethodPost, "/v1/endpoints", rejected)
	})
}

// TestOperation_updateEndpoint verifies that stdin sends only the supplied timeout field.
func TestOperation_updateEndpoint(t *testing.T) {
	const update = `{"timeout_s":30}`
	response := strings.Replace(endpointOutput, `"timeout_s":15`, `"timeout_s":30`, 1)
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, response)
	})
	got := (invocation{
		apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
		input: strings.NewReader(update), args: []string{"endpoints", "update", endpointID, "-o", "json"},
	}).run(t)
	requireJSONResponse(t, got, response)
	requireEndpointRequest(t, recorder.requests(), http.MethodPatch, endpointPath, update)
}

// TestOperation_deleteEndpoint checks a single authenticated DELETE and an empty 204 result.
func TestOperation_deleteEndpoint(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	got := recorder.run(t, fixtureAPIKey, "endpoints", "delete", endpointID, "-o", "json")
	if got.exit != 0 || got.stdout != "" || got.stderr != "" {
		t.Fatalf("want exit zero and no output for HTTP 204, got %+v", got)
	}
	requireEndpointRequest(t, recorder.requests(), http.MethodDelete, endpointPath, "")
}

// requireEndpointRequest verifies the request target, authentication and JSON payload.
func requireEndpointRequest(t *testing.T, requests []recordedRequest, method, path, body string) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatalf("want one %s request to %s, got %d", method, path, len(requests))
	}
	req := requests[0]
	if req.method != method || req.path != path || len(req.query) != 0 {
		t.Errorf("want %s %s without a query, got %s %s with query %v", method, path, req.method, req.path, req.query)
	}
	if keys := req.headers.Values("X-API-Key"); len(keys) != 1 || keys[0] != fixtureAPIKey {
		t.Error("want exactly one fixture API key on the request")
	}
	if body == "" {
		if req.body != "" {
			t.Error("expected a bodyless request")
		}
		return
	}
	contentType, _, err := mime.ParseMediaType(req.headers.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		t.Errorf("want application/json request, got %q", req.headers.Get("Content-Type"))
	}
	var actual, expected map[string]any
	if err := json.Unmarshal([]byte(req.body), &actual); err != nil {
		t.Fatalf("decode captured request: %v", err)
	}
	if err := json.Unmarshal([]byte(body), &expected); err != nil {
		t.Fatalf("decode expected request: %v", err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("request body = %s, want %s", req.body, body)
	}
}
