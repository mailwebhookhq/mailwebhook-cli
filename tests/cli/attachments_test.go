//go:build phase2

package cli_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestOperation_getAttachmentUrl checks URL issuance, including the absence of a download request.
func TestOperation_getAttachmentUrl(t *testing.T) {
	const (
		messageID    = "msg/part"
		attachmentID = "att #2"
		path         = "/v1/messages/msg%2Fpart/attachments/att%20%232/url"
		downloadPath = "/download/fixture?signature=fixture-signed-attachment-token"
		responseTail = `,"expires_at":"2026-01-02T03:04:05Z","method":"GET","headers":{"Accept":"application/pdf"}}`
	)
	for _, test := range []struct {
		name  string
		ids   []string
		flags []string
		query url.Values
		debug bool
	}{
		{name: "default single use", query: url.Values{}, debug: true},
		{name: "multi-use and minimum TTL", flags: []string{"--multi-use", "--ttl-seconds", "60"},
			query: url.Values{"multi_use": {"true"}, "ttl_seconds": {"60"}}},
		{name: "maximum TTL and explicit single use", flags: []string{"--multi-use=false", "--ttl-seconds", "86400"},
			query: url.Values{"multi_use": {"false"}, "ttl_seconds": {"86400"}}},
		{name: "existing ID flags", ids: []string{"--message-id", messageID, "--attachment-id", attachmentID}, query: url.Values{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() != path {
					http.Error(w, "unexpected attachment request", http.StatusNotFound)
					return
				}
				// Use the same HTTPS origin so the recorder would see a download.
				writeJSON(w, http.StatusOK, `{"url":"https://`+r.Host+downloadPath+`"`+responseTail)
			})
			ids := test.ids
			if ids == nil {
				ids = []string{messageID, attachmentID}
			}
			args := append([]string{"attachments", "url", "-o", "json"}, ids...)
			args = append(args, test.flags...)
			if test.debug {
				args = append(args, "--debug")
			}
			got := recorder.run(t, fixtureAPIKey, args...)
			if test.debug {
				if !strings.Contains(got.stderr, "[DEBUG] Response Body:") || !strings.Contains(got.stderr, "expires_at") ||
					strings.Contains(got.stderr, "/download/fixture") || strings.Contains(got.stderr, "fixture-signed-attachment-token") {
					t.Fatalf("expected the response preview to mask only sensitive data, got %q", got.stderr)
				}
				got.stderr = ""
			}
			requireJSONResponse(t, got, `{"url":"`+recorder.server.URL+downloadPath+`"`+responseTail)
			requireGET(t, recorder.requests(), path, test.query)
		})
	}

	t.Run("API rejects TTLs outside the published range", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnprocessableEntity,
				`{"detail":[{"loc":["query","ttl_seconds"],"msg":"TTL must be between 60 and 86400 seconds","type":"value_error"}]}`)
		})
		for i, ttl := range []string{"59", "86401"} {
			got := recorder.run(t, fixtureAPIKey, "attachments", "url", messageID, attachmentID, "--ttl-seconds", ttl, "-o", "json")
			assertFailure(t, got, "TTL must be between 60 and 86400 seconds")
			requests := recorder.requests()
			if len(requests) != i+1 {
				t.Fatalf("expected one request per TTL, got %d so far", len(requests))
			}
			requireGET(t, requests[i:], path, url.Values{"ttl_seconds": {ttl}})
		}
	})

	t.Run("nonintegers fail before a request", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "invalid TTL reached the API", http.StatusBadRequest)
		})
		for _, ttl := range []string{"60.5", "null"} {
			got := recorder.run(t, fixtureAPIKey, "attachments", "url", messageID, attachmentID, "--ttl-seconds", ttl, "-o", "json")
			assertFailure(t, got, "ttl-seconds")
		}
		if requests := recorder.requests(); len(requests) != 0 {
			t.Fatalf("invalid TTLs sent %d requests", len(requests))
		}
	})
}

// TestAttachmentURLUsage verifies that users can discover the positional syntax offline.
func TestAttachmentURLUsage(t *testing.T) {
	for _, test := range []struct{ flag, text string }{
		{"--help", "mailwebhook attachments url MESSAGE_ID ATTACHMENT_ID"},
		{"--usage", "MESSAGE_ID ATTACHMENT_ID"},
	} {
		got := (invocation{args: []string{"attachments", "url", test.flag}}).run(t)
		if got.exit != 0 || got.stderr != "" || !strings.Contains(got.stdout, test.text) {
			t.Errorf("%s did not advertise positional IDs: %+v", test.flag, got)
		}
	}
}
