//go:build phase4

package cli_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	fixtureMailboxID       = "9ac5ca71-30ea-4f66-887a-62e67151b5d5"
	fixtureHostedMailboxID = "9cc4d36a-8604-4230-83bb-5d5581c83304"
	fixtureInboundID       = "9d3e2e87-6df3-422e-831d-a3abf48f5d40"
	fixtureMailboxPassword = "synthetic-mailbox-password"
	mailboxPath            = "/v1/mailboxes/" + fixtureMailboxID
	backfillPath           = mailboxPath + "/backfill"
	hostedMailboxPath      = "/v1/hosted-mailboxes/" + fixtureHostedMailboxID
	hostedAddressPath      = "/v1/hosted-mailboxes/addresses/" + fixtureInboundID
	mailboxOutput          = `{
		"id":"` + fixtureMailboxID + `","type":"imap","host":"imap.example.test","port":993,
		"use_ssl":true,"username":"inbox@example.test","folder":"INBOX","enabled":true,
		"status":"active","poll_interval_s":300,"last_uid":42,"recovery_reason":null,
		"tls_mode":"implicit_tls","updated_at":"2026-01-02T03:04:05Z"
	}`
	hostedAddressOutput = `{"id":"` + fixtureInboundID + `","localpart":"alerts","domain":"example.test","full_address":"alerts@example.test","enabled":true,"note":null}`
	hostedMailboxOutput = `{
		"id":"` + fixtureHostedMailboxID + `","mailbox_id":"` + fixtureMailboxID + `","enabled":true,
		"status":"active","max_message_bytes":1000000,"spam_reject_score":10,"spam_quarantine_score":5,
		"created_at":"2026-01-02T03:04:05Z","addresses":[` + hostedAddressOutput + `]
	}`
)

// TestOperation_listMailboxes checks the mailbox list without credentials in stdout.
func TestOperation_listMailboxes(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "list"},
		method: http.MethodGet, path: "/v1/mailboxes", status: http.StatusOK,
		response: "[" + mailboxOutput + "]",
	})
}

// TestOperation_createMailbox checks all three discriminated creation payloads.
func TestOperation_createMailbox(t *testing.T) {
	const imap = `{"type":"imap","host":"imap.example.test","port":993,"username":"inbox@example.test","password":"` +
		fixtureMailboxPassword + `","folder":"INBOX","poll_interval_s":300,"tls_mode":"implicit_tls","use_ssl":true}`
	for _, test := range []struct {
		name string
		body string
	}{
		{"imap", imap},
		{"hosted", strings.Replace(imap, `"type":"imap"`, `"type":"hosted"`, 1)},
		{"gmail", `{"type":"gmail","username":"inbox@example.test","poll_interval_s":300}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := []string{"mailboxes", "create"}
			secret := ""
			if test.name != "gmail" {
				args = append(args, "--debug")
				secret = fixtureMailboxPassword
			}
			runMailboxWireCase(t, mailboxWireCase{
				args: args, method: http.MethodPost, path: "/v1/mailboxes", status: http.StatusOK,
				body: test.body, secret: secret,
				response: strings.Replace(mailboxOutput, `"type":"imap"`, `"type":"`+test.name+`"`, 1),
			})
		})
	}
	checkMailboxValidation(t, []string{"mailboxes", "create"}, http.MethodPost, "/v1/mailboxes", imap)
}

// TestOperation_updateMailbox preserves body omission, null, and partial edits.
func TestOperation_updateMailbox(t *testing.T) {
	for _, test := range []struct {
		name     string
		body     string
		response string
	}{
		{"omitted", "", mailboxOutput},
		{"null", "null", mailboxOutput},
		{"partial", `{"enabled":false,"folder":null,"source_action":"same_mailbox"}`,
			strings.Replace(mailboxOutput, `"enabled":true`, `"enabled":false`, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			runMailboxWireCase(t, mailboxWireCase{
				args: []string{"mailboxes", "update", fixtureMailboxID}, method: http.MethodPatch,
				path: mailboxPath, status: http.StatusOK, body: test.body, response: test.response,
			})
		})
	}
	checkMailboxValidation(t, []string{"mailboxes", "update", fixtureMailboxID}, http.MethodPatch,
		mailboxPath, `{"password":"`+fixtureMailboxPassword+`"}`)
}

// TestOperation_deleteMailbox verifies the mailbox ID and the JSON delete result.
func TestOperation_deleteMailbox(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "delete", fixtureMailboxID},
		method: http.MethodDelete, path: mailboxPath, status: http.StatusOK, response: `{"ok":true}`,
	})
}

// TestOperation_testMailbox checks the colon action and the connection result.
func TestOperation_testMailbox(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "test", fixtureMailboxID},
		method: http.MethodPost, path: mailboxPath + ":test", status: http.StatusOK,
		response: `{"ok":true,"error":null,"folder_exists":true}`,
	})
}

// TestOperation_getMailboxBackfill checks the backfill status read.
func TestOperation_getMailboxBackfill(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "backfill-status", fixtureMailboxID},
		method: http.MethodGet, path: backfillPath, status: http.StatusOK, response: mailboxBackfillOutput("idle"),
	})
}

// TestOperation_startMailboxBackfill preserves an explicit zero and optional body states.
func TestOperation_startMailboxBackfill(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"omitted", ""},
		{"null", "null"},
		{"today only", `{"days":0}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			runMailboxWireCase(t, mailboxWireCase{
				args:   []string{"mailboxes", "backfill-start", fixtureMailboxID},
				method: http.MethodPost, path: backfillPath, status: http.StatusOK,
				body: test.body, response: mailboxBackfillOutput("running"),
			})
		})
	}
}

// TestOperation_pauseMailboxBackfill checks the bodyless pause action.
func TestOperation_pauseMailboxBackfill(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "backfill-pause", fixtureMailboxID},
		method: http.MethodPost, path: backfillPath + ":pause", status: http.StatusOK,
		response: mailboxBackfillOutput("paused"),
	})
}

// TestOperation_resumeMailboxBackfill checks the bodyless resume action.
func TestOperation_resumeMailboxBackfill(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "backfill-resume", fixtureMailboxID},
		method: http.MethodPost, path: backfillPath + ":resume", status: http.StatusOK,
		response: mailboxBackfillOutput("running"),
	})
}

// TestOperation_cancelMailboxBackfill checks the bodyless cancel action.
func TestOperation_cancelMailboxBackfill(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"mailboxes", "backfill-cancel", fixtureMailboxID},
		method: http.MethodPost, path: backfillPath + ":cancel", status: http.StatusOK,
		response: mailboxBackfillOutput("canceled"),
	})
}

// TestOperation_listHostedMailboxes checks hosted mailbox and address metadata.
func TestOperation_listHostedMailboxes(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "list"},
		method: http.MethodGet, path: "/v1/hosted-mailboxes", status: http.StatusOK,
		response: "[" + hostedMailboxOutput + "]",
	})
}

// TestOperation_createHostedMailbox checks provisioning with aliases and a nested policy.
func TestOperation_createHostedMailbox(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "create"},
		method: http.MethodPost, path: "/v1/hosted-mailboxes", status: http.StatusCreated,
		body:     `{"aliases":["alerts"],"domain":"example.test","enabled":true,"policy":{"max_message_bytes":1000000}}`,
		response: hostedMailboxOutput,
	})
}

// TestOperation_updateHostedMailbox checks the hosted ID and a partial policy change.
func TestOperation_updateHostedMailbox(t *testing.T) {
	response := strings.Replace(hostedMailboxOutput, `"enabled":true`, `"enabled":false`, 1)
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "update", fixtureHostedMailboxID},
		method: http.MethodPatch, path: hostedMailboxPath, status: http.StatusOK,
		body:     `{"enabled":false,"policy":{"spam_quarantine_score":4.5}}`,
		response: strings.Replace(response, `"spam_quarantine_score":5`, `"spam_quarantine_score":4.5`, 1),
	})
}

// TestOperation_createHostedMailboxAddress checks the containing mailbox ID and address creation.
func TestOperation_createHostedMailboxAddress(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "create-address", fixtureHostedMailboxID},
		method: http.MethodPost, path: hostedMailboxPath + "/addresses", status: http.StatusCreated,
		body: `{"alias":"alerts","domain":"example.test","enabled":true}`, response: hostedAddressOutput,
	})
}

// TestOperation_updateHostedMailboxAddress checks addressing by inbound ID and explicit false input.
func TestOperation_updateHostedMailboxAddress(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "update-address", fixtureInboundID},
		method: http.MethodPatch, path: hostedAddressPath, status: http.StatusOK,
		body: `{"enabled":false}`, response: strings.Replace(hostedAddressOutput, `"enabled":true`, `"enabled":false`, 1),
	})
}

// TestOperation_deleteHostedMailboxAddress checks the specific address and JSON delete result.
func TestOperation_deleteHostedMailboxAddress(t *testing.T) {
	runMailboxWireCase(t, mailboxWireCase{
		args:   []string{"hosted-mailboxes", "delete-address", fixtureInboundID},
		method: http.MethodDelete, path: hostedAddressPath, status: http.StatusOK, response: `{"ok":true}`,
	})
}

// mailboxBackfillOutput builds the public backfill status envelope for an action's result.
func mailboxBackfillOutput(status string) string {
	return `{
		"mailbox_id":"` + fixtureMailboxID + `","project_id":"8dca368a-cc21-425c-8a57-9505ee02b489",
		"status":"` + status + `","start_at_utc":null,"end_at_utc":null,"cursor_at_utc":null,
		"processed_days":0,"total_days":0,"pause_reason":null,"last_error":null
	}`
}

// mailboxWireCase declares the independent HTTP expectations for a CLI invocation.
type mailboxWireCase struct {
	args     []string
	method   string
	path     string
	status   int
	body     string
	response string
	secret   string
}

// runMailboxWireCase verifies a mailbox command against a local HTTPS recorder.
func runMailboxWireCase(t *testing.T, test mailboxWireCase) {
	t.Helper()
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, test.status, test.response)
	})
	result := (invocation{
		apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
		input: strings.NewReader(test.body), args: append(test.args, "-o", "json"),
	}).run(t)
	if test.secret != "" {
		if strings.Contains(result.stdout, test.secret) || strings.Contains(result.stderr, test.secret) ||
			strings.Contains(result.stderr, fixtureAPIKey) || !strings.Contains(result.stderr, "[REDACTED]") {
			t.Fatal("debug output must mask the synthetic project key and mailbox password")
		}
		result.stderr = ""
	}
	requireJSONResponse(t, result, test.response)
	if test.method == http.MethodGet {
		requireGET(t, recorder.requests(), test.path, url.Values{})
	} else {
		requireMutationRequest(t, recorder.requests(), test.method, test.path, test.body)
	}
}

// checkMailboxValidation masks rejected credentials echoed as a scalar or an object.
func checkMailboxValidation(t *testing.T, args []string, method, path, body string) {
	t.Helper()
	const message = "Mailbox credential rejected"
	for _, mode := range []struct {
		name string
		args []string
	}{
		{"validation error", nil},
		{"validation error with debug", []string{"--debug"}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusUnprocessableEntity, `{"detail":[`+
					`{"loc":["body","password"],"msg":"`+message+`","type":"value_error","input":"`+fixtureMailboxPassword+`"},`+
					`{"loc":["body"],"msg":"Mailbox configuration rejected","type":"value_error","input":`+body+
					`,"ctx":{"credential":"`+fixtureMailboxPassword+`"}}]}`)
			})
			result := (invocation{
				apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
				input: strings.NewReader(body), args: append(append(args, "-o", "json"), mode.args...),
			}).run(t)
			if strings.Contains(result.stdout, fixtureMailboxPassword) || strings.Contains(result.stderr, fixtureMailboxPassword) ||
				strings.Contains(result.stderr, fixtureAPIKey) {
				t.Fatal("validation output leaked a fixture credential")
			}
			assertFailure(t, result, message)
			if len(mode.args) > 0 && !strings.Contains(result.stderr, "[DEBUG] Request Body:") {
				t.Error("debug diagnostics should include the redacted request body")
			}
			requireMutationRequest(t, recorder.requests(), method, path, body)
		})
	}
}
