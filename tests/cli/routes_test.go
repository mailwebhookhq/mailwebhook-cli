//go:build phase2

package cli_test

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fixtureRouteID = "366604cc-64c9-44f4-ba7f-3f738864a148"
	routePath      = "/v1/routes/" + fixtureRouteID
	routeRule      = `{"from_domains":["sender.example.test"],"fixture_rule":{"mode":"example"}}`
	routePipeline  = `{"steps":[{"name":"map.generic_json","args":{"fields":{"batch":{"ids":[9007199254740993,17]}}}},{"name":"fixture-finish","args":{"keep":false}}]}`
	routeInput     = `{"name":"Example route","endpoint_id":"` + endpointID + `","rule":` + routeRule + `,"pipeline":` + routePipeline + `,"enabled":true}`
	routeOutput    = `{"id":"` + fixtureRouteID + `","name":"Example route","endpoint_id":"` + endpointID + `","rule":` + routeRule + `,"pipeline":` + routePipeline + `,"enabled":true,"signing_secret_kid":"fixture-kid"}`
)

// TestOperation_listRoutes verifies the route array and an empty project.
func TestOperation_listRoutes(t *testing.T) {
	for _, test := range []struct{ name, response string }{
		{"populated project", "[" + routeOutput + "]"},
		{"empty project", "[]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, test.response)
			})
			result := recorder.run(t, fixtureAPIKey, "routes", "list", "-o", "json")
			requireJSONResponse(t, result, test.response)
			requireGET(t, recorder.requests(), "/v1/routes", url.Values{})
		})
	}
}

// TestOperation_getRoute verifies the requested UUID and the complete route response.
func TestOperation_getRoute(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, routeOutput)
	})
	result := recorder.run(t, fixtureAPIKey, "routes", "get", fixtureRouteID, "-o", "json")
	requireJSONResponse(t, result, routeOutput)
	requireGET(t, recorder.requests(), routePath, url.Values{})
}

// TestOperation_createRoute verifies the JSON creation request and the returned route ID.
func TestOperation_createRoute(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusCreated, routeOutput)
	})
	result := recorder.run(t, fixtureAPIKey, "routes", "create", "--body", routeInput, "-o", "json")
	requireJSONResponse(t, result, routeOutput)
	requireMutationRequest(t, recorder.requests(), http.MethodPost, "/v1/routes", routeInput)
}

// TestOperation_updateRoute checks lossless partial updates for each supported input channel.
func TestOperation_updateRoute(t *testing.T) {
	const patch = `{"name":null,"enabled":false,"rule":` + routeRule + `,"pipeline":` + routePipeline + `}`
	response := strings.Replace(routeOutput, `"enabled":true`, `"enabled":false`, 1)
	patchFile := filepath.Join(t.TempDir(), "patch.json")
	if err := os.WriteFile(patchFile, []byte(patch), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		args []string
		body io.Reader
	}{
		{"JSON file", []string{"--body", "@" + patchFile}, nil},
		{"explicit stdin", []string{"--body", "@-"}, strings.NewReader(patch)},
		{"implicit stdin", nil, strings.NewReader(patch)},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, response)
			})
			result := (invocation{
				apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
				args:  append([]string{"routes", "update", fixtureRouteID, "-o", "json"}, test.args...),
				input: test.body,
			}).run(t)
			requireJSONResponse(t, result, response)
			// Compare every field so an omitted endpoint ID or signing key cannot
			// become null. The numeric comparison also preserves 2^53 + 1 exactly.
			requireMutationRequest(t, recorder.requests(), http.MethodPatch, routePath, patch)
		})
	}

	t.Run("malformed file fails locally", func(t *testing.T) {
		badFile := filepath.Join(t.TempDir(), "invalid.json")
		if err := os.WriteFile(badFile, []byte(`{"pipeline":`), 0o600); err != nil {
			t.Fatal(err)
		}
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
		})
		result := recorder.run(t, fixtureAPIKey, "routes", "update", fixtureRouteID, "--body", "@"+badFile, "-o", "json")
		assertFailure(t, result, "JSON")
		if requests := recorder.requests(); len(requests) != 0 {
			t.Fatalf("malformed JSON reached the API: %d requests", len(requests))
		}
	})
}

// TestOperation_deleteRoute verifies a bodyless DELETE and a successful empty 204 result.
func TestOperation_deleteRoute(t *testing.T) {
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	result := recorder.run(t, fixtureAPIKey, "routes", "delete", fixtureRouteID, "-o", "json")
	if result.exit != 0 || result.stdout != "" || result.stderr != "" {
		t.Fatalf("want exit zero and no output for HTTP 204, got %+v", result)
	}
	requireMutationRequest(t, recorder.requests(), http.MethodDelete, routePath, "")
}
