//go:build phase3

package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	apiKeysPath       = "/v1/project/api-keys"
	apiKeyFixtureID   = "82e87942-e709-4efb-9a27-ba21125def9c"
	apiKeyResetPath   = "/v1/project/api-key/reset"
	apiKeyCreateValue = "fixture-one-time-created-key"
	apiKeyResetValue  = "fixture-one-time-replacement-key"
	apiKeyMetadata    = `"id":"` + apiKeyFixtureID + `","created_at":"2026-01-02T03:04:05Z","last_used_at":null`
	apiKeyGrants      = `["event:read","mailbox:write"]`
	activeKeyMetadata = apiKeyMetadata + `,"scopes":` + apiKeyGrants + `,"enabled":true,"disabled_at":null,"disabled_reason":null,"disabled_by":null`
	createdKey        = `{"api_key":{` + activeKeyMetadata + `,"name":"Automation","secret":"` + apiKeyCreateValue + `"}}`
	resetKey          = `{"api_key":{"id":"` + apiKeyFixtureID + `","name":"replacement","secret":"` + apiKeyResetValue + `"}}`
)

// TestOperation_listApiKeys checks explicit grants for enabled and disabled keys and authentication errors.
func TestOperation_listApiKeys(t *testing.T) {
	t.Run("metadata only", func(t *testing.T) {
		const disabled = `{"id":"73a24392-664a-4f5b-8203-d549507b92d8","name":"Retired","scopes":["route:read"],"created_at":"2026-01-01T03:04:05Z","last_used_at":null,"enabled":false,"disabled_at":"2026-01-02T03:04:05Z","disabled_reason":null,"disabled_by":null}`
		const response = `{"api_keys":[{` + activeKeyMetadata + `,"name":"Automation"},` + disabled + `]}`
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, response)
		})
		requireJSONResponse(t, recorder.run(t, fixtureAPIKey, "api-keys", "list", "-o", "json"), response)
		requireGET(t, recorder.requests(), apiKeysPath, url.Values{})
	})
	t.Run("invalid credential", func(t *testing.T) {
		const message = "Invalid or disabled API key"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnauthorized,
				`{"error":{"code":"auth.invalid_api_key","details":{"provided":"`+fixtureAPIKey+`"},"message":"`+message+`"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "api-keys", "list", "--debug", "-o", "json")
		assertFailure(t, got, message)
		requireGET(t, recorder.requests(), apiKeysPath, url.Values{})
	})
	t.Run("insufficient scope", func(t *testing.T) {
		const message = "API key lacks a required scope"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusForbidden,
				`{"error":{"code":"auth.insufficient_scope","details":{},"message":"`+message+`"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "api-keys", "list", "-o", "json")
		assertFailure(t, got, message)
		var diagnostic struct {
			StatusCode int `json:"status_code"`
			Error      struct{ Code string }
		}
		if err := json.Unmarshal([]byte(got.stderr), &diagnostic); err != nil {
			t.Fatalf("decode scope denial: %v", err)
		}
		if diagnostic.StatusCode != http.StatusForbidden || diagnostic.Error.Code != "auth.insufficient_scope" {
			t.Errorf("expected the HTTP 403 scope denial, got %q", got.stderr)
		}
		requireGET(t, recorder.requests(), apiKeysPath, url.Values{})
	})
}

// TestOperation_createApiKey verifies one-time output, diagnostics and local state.
func TestOperation_createApiKey(t *testing.T) {
	const body = `{"name":"Automation","scopes":` + apiKeyGrants + `}`
	const repeatedGrantBody = `{"name":"Automation","scopes":["mailbox:write","event:read","event:read"]}`
	for _, test := range []struct {
		name string
		args []string
		body string
	}{
		{"repeatable scope flag", []string{"--name", "Automation", "--scopes", "event:read", "--scopes", "mailbox:write"}, body},
		{"JSON body with repeated grants", []string{"--body", repeatedGrantBody}, repeatedGrantBody},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusCreated, createdKey)
			})
			args := append([]string{"api-keys", "create", "--debug", "-o", "json"}, test.args...)
			got := runWithUnchangedCredentialConfig(t, recorder, nil, args...)
			requireOneTimeSecretOutput(t, got, createdKey, apiKeyCreateValue)
			requireMutationRequest(t, recorder.requests(), http.MethodPost, apiKeysPath, test.body)
		})
	}
	for _, test := range []struct {
		name string
		args []string
	}{
		{name: "missing scope flag"},
		{name: "invalid scope flag", args: []string{"--scopes", "EVENT:READ"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				t.Error("API key creation reached the API with invalid grants")
				w.WriteHeader(http.StatusBadRequest)
			})
			args := append([]string{"api-keys", "create", "--name", "Automation", "-o", "json"}, test.args...)
			got := recorder.run(t, fixtureAPIKey, args...)
			assertFailure(t, got, "scopes")
			if requests := recorder.requests(); len(requests) != 0 {
				t.Errorf("expected no request with invalid scopes, got %d", len(requests))
			}
		})
	}
	t.Run("empty scope array rejected", func(t *testing.T) {
		const body = `{"name":"Automation","scopes":[]}`
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnprocessableEntity,
				`{"detail":[{"loc":["body","scopes"],"msg":"Expected at least one scope","type":"too_short"}]}`)
		})
		got := recorder.run(t, fixtureAPIKey, "api-keys", "create", "--body", body, "-o", "json")
		assertFailure(t, got, "scopes", "scope")
		if requests := recorder.requests(); len(requests) != 0 {
			requireMutationRequest(t, requests, http.MethodPost, apiKeysPath, body)
		}
	})
	t.Run("secret omitted from an error response", func(t *testing.T) {
		const message = "Key creation response failed"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			// A failed response carrying part of the success payload must still be safe to print.
			writeJSON(w, http.StatusInternalServerError, `{"error":{"message":"`+message+`"},`+createdKey[1:])
		})
		got := runWithUnchangedCredentialConfig(t, recorder, nil, "api-keys", "create", "--body", body, "-o", "json")
		assertFailure(t, got, message)
		if strings.Contains(got.stderr, apiKeyCreateValue) {
			t.Error("creation error leaked the one-time key")
		}
		requireMutationRequest(t, recorder.requests(), http.MethodPost, apiKeysPath, body)
	})
}

// TestOperation_renameApiKey checks the addressed key and the metadata response.
func TestOperation_renameApiKey(t *testing.T) {
	const response = `{"api_key":{` + activeKeyMetadata + `,"name":"Replacement label"}}`
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, response)
	})
	got := recorder.run(t, fixtureAPIKey, "api-keys", "rename", apiKeyFixtureID, "--name", "Replacement label", "-o", "json")
	requireJSONResponse(t, got, response)
	requireMutationRequest(t, recorder.requests(), http.MethodPatch, apiKeysPath+"/"+apiKeyFixtureID, `{"name":"Replacement label"}`)
}

// TestOperation_disableApiKey checks empty success output and an unknown key ID.
func TestOperation_disableApiKey(t *testing.T) {
	t.Run("no content", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		if got := recorder.run(t, fixtureAPIKey, "api-keys", "disable", apiKeyFixtureID, "-o", "json"); got != (cliResult{}) {
			t.Fatalf("expected a successful 204 with empty output, got %+v", got)
		}
		requireMutationRequest(t, recorder.requests(), http.MethodDelete, apiKeysPath+"/"+apiKeyFixtureID, "")
	})
	t.Run("unknown ID", func(t *testing.T) {
		const missingID = "ffac3a68-ed06-48a6-a953-417fe574b76b"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusNotFound, `{"error":{"code":"project_api_key.not_found","details":{},"message":"API key not found"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "api-keys", "disable", missingID, "-o", "json")
		assertFailure(t, got, "API key not found")
		requireMutationRequest(t, recorder.requests(), http.MethodDelete, apiKeysPath+"/"+missingID, "")
	})
}

// TestOperation_resetApiKeys distinguishes all supported request bodies and checks lost responses.
func TestOperation_resetApiKeys(t *testing.T) {
	const named = `{"api_key_name":"replacement"}`
	for _, test := range []struct {
		name  string
		flags []string
		input io.Reader
		body  string
	}{
		{name: "body omitted"},
		{name: "request flag with null", flags: []string{"--request", "null"}, body: "null"},
		{name: "explicit stdin with empty object", flags: []string{"--request", "@-"}, input: strings.NewReader("{}"), body: "{}"},
		{name: "piped stdin with a name", input: strings.NewReader(named), body: named},
	} {
		t.Run(test.name, func(t *testing.T) {
			expected := resetKey
			if test.body != named {
				expected = strings.Replace(resetKey, `"name":"replacement"`, `"name":"default"`, 1)
			}
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, expected)
			})
			args := append([]string{"api-keys", "reset", "--debug", "-o", "json"}, test.flags...)
			got := runWithUnchangedCredentialConfig(t, recorder, test.input, args...)
			requireOneTimeSecretOutput(t, got, expected, apiKeyResetValue)
			requests := recorder.requests()
			requireMutationRequest(t, requests, http.MethodPost, apiKeyResetPath, test.body)
			if test.body == "" && requests[0].headers.Get("Content-Type") != "" {
				t.Error("reset with omitted body sent a content type")
			}
		})
	}
	t.Run("secret omitted from an error response", func(t *testing.T) {
		const message = "Key reset response failed"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusInternalServerError, `{"error":{"message":"`+message+`"},`+resetKey[1:])
		})
		got := runWithUnchangedCredentialConfig(t, recorder, nil, "api-keys", "reset", "--request", named, "-o", "json")
		assertFailure(t, got, message)
		if strings.Contains(got.stderr, apiKeyResetValue) {
			t.Error("reset error leaked the one-time key")
		}
		requireMutationRequest(t, recorder.requests(), http.MethodPost, apiKeyResetPath, named)
	})
	t.Run("lost response is not retried", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Errorf("hijack reset connection: %v", err)
				return
			}
			_ = conn.Close()
		})
		got := runWithUnchangedCredentialConfig(t, recorder, nil, "api-keys", "reset", "--request", named, "-o", "json")
		requireMutationRequest(t, recorder.requests(), http.MethodPost, apiKeyResetPath, named)
		assertFailure(t, got, "API key reset outcome is unknown")
		if !strings.Contains(got.stderr, "calling key may already be disabled") || !strings.Contains(got.stderr, "secret cannot be recovered") {
			t.Errorf("expected actionable lost-response diagnostic, got %q", got.stderr)
		}
	})
}

// TestAPIKeyHelp documents the different effects of create and reset without an API call.
func TestAPIKeyHelp(t *testing.T) {
	for _, test := range []struct{ command, effect string }{
		{"create", "Existing enabled keys remain usable"},
		{"reset", "disables all previously enabled keys, including the calling key"},
	} {
		t.Run(test.command, func(t *testing.T) {
			got := (invocation{args: []string{"api-keys", test.command, "--help"}}).run(t)
			if got.exit != 0 || got.stderr != "" || !strings.Contains(got.stdout, test.effect) || !strings.Contains(got.stdout, "returned only once") {
				t.Errorf("expected offline API key help with credential effects, got %+v", got)
			}
		})
	}
}

// requireOneTimeSecretOutput checks that debug output masks the secret and stdout preserves it.
func requireOneTimeSecretOutput(t *testing.T, got cliResult, response, secret string) {
	t.Helper()
	if strings.Contains(got.stderr, secret) || strings.Contains(got.stderr, fixtureAPIKey) {
		t.Error("debug diagnostics leaked a credential")
	}
	if _, preview, ok := strings.Cut(got.stderr, "[DEBUG] Response Body:"); !ok ||
		!strings.Contains(preview, "[REDACTED]") {
		t.Error("expected the debug response preview to show masking")
	}
	got.stderr = ""
	requireJSONResponse(t, got, response)
}

// runWithUnchangedCredentialConfig supplies a synthetic saved credential and checks for writes to CLI state.
func runWithUnchangedCredentialConfig(t *testing.T, recorder *httpsRecorder, input io.Reader, args ...string) cliResult {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "mailwebhook")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.yaml")
	const config = "version: 1\nsecurity:\n  api_key_auth: fixture-saved-api-key\n"
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	got := (invocation{
		apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
		env: []string{"HOME=" + home}, input: input, args: args,
	}).run(t)
	if data, err := os.ReadFile(path); err != nil || string(data) != config {
		t.Errorf("CLI changed the saved configuration (read error %v)", err)
	}
	if err := filepath.WalkDir(home, func(name string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && name != path {
			t.Errorf("CLI created an unexpected state file %q", name)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return got
}
