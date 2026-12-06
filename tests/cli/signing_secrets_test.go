//go:build phase3

package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	signingSecretPath     = "/v1/project/signing-secret"
	pendingSigningPath    = signingSecretPath + "/pending"
	rotateSigningPath     = signingSecretPath + "/rotate"
	activateSigningPath   = signingSecretPath + "/activate"
	signingSecretFixture  = "fixture-one-time-signing-secret"
	secretMetadataTimes   = `"created_at":"2026-01-02T03:04:05Z","not_before":"2026-01-02T03:04:05Z","not_after":null,"retired_at":null`
	activeSigningMetadata = `{"kid":"current","state":"active","activated_at":"2026-01-02T03:05:05Z",` + secretMetadataTimes + `}`
	pendingSigningFields  = `"state":"pending","activated_at":null,` + secretMetadataTimes
	pendingSigningMeta    = `{"kid":"next",` + pendingSigningFields + `}`
)

// TestOperation_getSigningSecrets checks metadata-only output and nullable active and pending state.
func TestOperation_getSigningSecrets(t *testing.T) {
	for _, test := range []struct{ name, response string }{
		{"active and pending", `{"active":` + activeSigningMetadata + `,"pending":` + pendingSigningMeta + `}`},
		{"no pending", `{"active":` + activeSigningMetadata + `,"pending":null}`},
		{"no active", `{"active":null,"pending":` + pendingSigningMeta + `}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, test.response)
			})
			got := recorder.run(t, fixtureAPIKey, "signing-secrets", "get", "-o", "json")
			requireJSONResponse(t, got, test.response)
			requireGET(t, recorder.requests(), signingSecretPath, url.Values{})
		})
	}
	t.Run("denied", func(t *testing.T) {
		const message = "Invalid or disabled API key"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnauthorized, `{"error":{"code":"auth.invalid_api_key","details":{},"message":"`+message+`"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "signing-secrets", "get", "-o", "json")
		requireSigningSecretError(t, got, http.StatusUnauthorized, message)
		requireGET(t, recorder.requests(), signingSecretPath, url.Values{})
	})
}

// TestOperation_rotateSigningSecret covers all request forms, secret handling and interrupted rotation.
func TestOperation_rotateSigningSecret(t *testing.T) {
	const named = `{"kid":"next"}`
	for _, test := range []struct {
		name  string
		flags []string
		input io.Reader
		body  string
		kid   string
	}{
		{name: "body omitted", kid: "fixture-generated"},
		{name: "request flag with null", flags: []string{"--request", "null"}, body: "null", kid: "fixture-generated"},
		{name: "explicit stdin with empty object", flags: []string{"--request", "@-"}, input: strings.NewReader("{}"), body: "{}", kid: "fixture-generated"},
		{name: "piped stdin with a KID", input: strings.NewReader(named), body: named, kid: "next"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := `{"signing_secret":{"kid":"` + test.kid + `",` + pendingSigningFields + `},"secret":"` + signingSecretFixture + `"}`
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, response)
			})
			args := append([]string{"signing-secrets", "rotate", "--debug", "-o", "json"}, test.flags...)
			got := runWithUnchangedCredentialConfig(t, recorder, test.input, args...)
			requireOneTimeSecretOutput(t, got, response, signingSecretFixture)
			requests := recorder.requests()
			// An extra request would include an unintended activation or retry.
			requireMutationRequest(t, requests, http.MethodPost, rotateSigningPath, test.body)
			if test.body == "" && requests[0].headers.Get("Content-Type") != "" {
				t.Error("rotation with omitted body sent a content type")
			}
		})
	}
	t.Run("pending rotation conflict", func(t *testing.T) {
		const message = "Pending signing-secret rotation already exists"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusConflict, `{"error":{"code":"project_signing_secret.pending_exists","details":{},"message":"`+message+`"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "signing-secrets", "rotate", "--request", named, "-o", "json")
		requireSigningSecretError(t, got, http.StatusConflict, message)
		requireMutationRequest(t, recorder.requests(), http.MethodPost, rotateSigningPath, named)
	})
	t.Run("one-time secret omitted from an error response", func(t *testing.T) {
		const message = "Signing secret rotation response failed"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusInternalServerError, `{"error":{"message":"`+message+`"},"secret":"`+signingSecretFixture+`"}`)
		})
		got := runWithUnchangedCredentialConfig(t, recorder, nil, "signing-secrets", "rotate", "--request", named, "-o", "json")
		requireSigningSecretError(t, got, http.StatusInternalServerError, message)
		if strings.Contains(got.stderr, signingSecretFixture) {
			t.Error("rotation error leaked the one-time signing secret")
		}
		requireMutationRequest(t, recorder.requests(), http.MethodPost, rotateSigningPath, named)
	})
	t.Run("lost response", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(http.ResponseWriter, *http.Request) {
			// Abort after recording the request and before returning HTTP headers.
			panic(http.ErrAbortHandler)
		})
		got := runWithUnchangedCredentialConfig(t, recorder, nil, "signing-secrets", "rotate", "--request", named, "-o", "json")
		requireMutationRequest(t, recorder.requests(), http.MethodPost, rotateSigningPath, named)
		assertFailure(t, got, "signing secret rotation outcome is unknown")
		if !strings.Contains(got.stderr, "Inspect pending metadata with mailwebhook signing-secrets get") ||
			!strings.Contains(got.stderr, "secret cannot be recovered") {
			t.Errorf("expected a diagnostic explaining how to inspect pending metadata, got %q", got.stderr)
		}
	})
}

// TestOperation_activateSigningSecret checks a bodyless POST and exact activation results.
func TestOperation_activateSigningSecret(t *testing.T) {
	const activated = `{"kid":"next","state":"active","activated_at":"2026-01-02T03:05:05Z",` + secretMetadataTimes + `}`
	for _, test := range []struct{ name, response string }{
		{"routes updated and previous key retired", `{"signing_secret":` + activated + `,"retired_kid":"current","updated_route_count":3}`},
		{"no retired key or updated routes", `{"signing_secret":` + activated + `,"retired_kid":null,"updated_route_count":0}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, test.response)
			})
			got := recorder.run(t, fixtureAPIKey, "signing-secrets", "activate", "-o", "json")
			requireJSONResponse(t, got, test.response)
			requireMutationRequest(t, recorder.requests(), http.MethodPost, activateSigningPath, "")
		})
	}
}

// TestOperation_discardPendingSigningSecret checks a targeted DELETE, empty output and a missing rotation.
func TestOperation_discardPendingSigningSecret(t *testing.T) {
	t.Run("no content", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		if got := recorder.run(t, fixtureAPIKey, "signing-secrets", "discard-pending", "-o", "json"); got != (cliResult{}) {
			t.Fatalf("expected a successful 204 with empty output, got %+v", got)
		}
		requireMutationRequest(t, recorder.requests(), http.MethodDelete, pendingSigningPath, "")
	})
	t.Run("missing rotation", func(t *testing.T) {
		const message = "Pending signing-secret rotation not found"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusNotFound, `{"error":{"code":"project_signing_secret.pending_not_found","details":{},"message":"`+message+`"}}`)
		})
		got := recorder.run(t, fixtureAPIKey, "signing-secrets", "discard-pending", "-o", "json")
		requireSigningSecretError(t, got, http.StatusNotFound, message)
		requireMutationRequest(t, recorder.requests(), http.MethodDelete, pendingSigningPath, "")
	})
}

// requireSigningSecretError checks that structured diagnostics preserve the API status.
func requireSigningSecretError(t *testing.T, got cliResult, status int, message string) {
	t.Helper()
	assertFailure(t, got, message)
	var diagnostic struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal([]byte(got.stderr), &diagnostic); err != nil || diagnostic.StatusCode != status {
		t.Errorf("expected HTTP %d in structured diagnostic, got status %d, parse error %v", status, diagnostic.StatusCode, err)
	}
}
