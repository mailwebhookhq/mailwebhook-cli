//go:build phase2

package cli_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

const (
	chatToken         = "fixture-chat-bot-credential"
	onboardingHeader  = "fixture-destination-header-value"
	onboardingAuth    = "fixture-destination-auth-value"
	onboardingHeaders = `{"Authorization":"Bearer ` + onboardingAuth + `","X-Custom":"` + onboardingHeader + `"}`
	slackPair         = `{"provider":"slack","route_name":"Slack alerts","bot_api_key":"` + chatToken + `","channel_id":"C0123456789","enabled":true}`
	telegramPair      = `{"provider":"telegram","route_name":"Telegram alerts","bot_api_key":"` + chatToken + `","chat_id":"-1001234567890","enabled":true}`
	httpsPair         = `{"route_name":"Webhook alerts","endpoint_url":"` + endpointURL + `","endpoint_headers":` + onboardingHeaders + `,"rule":` + routeRule + `,"pipeline":` + routePipeline + `,"enabled":false,"timeout_s":15}`
)

// TestOperation_createChatRoutePair verifies both provider payloads and reuse outcomes.
func TestOperation_createChatRoutePair(t *testing.T) {
	const command = "chat-route-pair"
	for _, provider := range []struct{ name, body string }{
		{"slack", slackPair},
		{"telegram", telegramPair},
	} {
		t.Run(provider.name, func(t *testing.T) {
			checkOnboardingSuccess(t, command, provider.body, `"provider":"`+provider.name+`",`)
		})
	}
	// Errors can echo the rejected scalar directly and the full request object.
	checkOnboardingValidation(t, command, slackPair,
		`{"detail":[{"loc":["body","bot_api_key"],"msg":"Bot credential rejected","type":"value_error","input":"`+chatToken+`"},`+
			`{"loc":["body"],"msg":"Chat configuration rejected","type":"value_error","input":`+slackPair+`,"ctx":{"credential":"`+chatToken+`"}}]}`,
		"Bot credential rejected", chatToken)
}

// TestOperation_createHttpsRoutePair verifies that headers, rule and pipeline survive the POST.
func TestOperation_createHttpsRoutePair(t *testing.T) {
	const command = "https-route-pair"
	checkOnboardingSuccess(t, command, httpsPair, "")
	checkOnboardingValidation(t, command, httpsPair,
		`{"detail":[{"loc":["body","endpoint_headers"],"msg":"Endpoint headers rejected","type":"value_error","input":`+onboardingHeaders+`},`+
			`{"loc":["body","endpoint_headers","X-Custom"],"msg":"Header value rejected","type":"value_error","input":"`+onboardingHeader+`"}]}`,
		"Endpoint headers rejected", onboardingHeader, onboardingAuth)
}

// checkOnboardingSuccess verifies one pair operation and independent reuse flags for every outcome.
func checkOnboardingSuccess(t *testing.T, command, body, providerField string) {
	t.Helper()
	for _, outcome := range []struct {
		name           string
		status         int
		endpointReused bool
		routeReused    bool
	}{
		{"both reused", http.StatusOK, true, true},
		{"both created", http.StatusCreated, false, false},
		{"endpoint reused", http.StatusCreated, true, false},
		{"route reused", http.StatusCreated, false, true},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			response := `{` + providerField + `"endpoint_id":"` + endpointID + `","route_id":"` + fixtureRouteID +
				`","endpoint_reused":` + strconv.FormatBool(outcome.endpointReused) + `,"route_reused":` + strconv.FormatBool(outcome.routeReused) + `}`
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, outcome.status, response)
			})
			got := (invocation{
				apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
				input: strings.NewReader(body), args: []string{"onboarding", command, "-o", "json"},
			}).run(t)
			requireJSONResponse(t, got, response)
			requireMutationRequest(t, recorder.requests(), http.MethodPost, "/v1/onboarding/"+command+"s", body)
		})
	}
}

// checkOnboardingValidation checks ordinary stderr and debug traces for credential echoes.
func checkOnboardingValidation(t *testing.T, command, body, response, message string, secrets ...string) {
	t.Helper()
	for _, mode := range []struct {
		name string
		args []string
	}{
		{"validation error", nil},
		{"validation error with debug", []string{"--debug"}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusUnprocessableEntity, response)
			})
			got := (invocation{
				apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: recorder.certFile,
				input: strings.NewReader(body), args: append([]string{"onboarding", command, "-o", "json"}, mode.args...),
			}).run(t)
			assertFailure(t, got, message)
			if len(mode.args) > 0 && !strings.Contains(got.stderr, "[DEBUG] Request Body:") {
				t.Error("debug diagnostics should include the redacted request body")
			}
			for i, secret := range secrets {
				if strings.Contains(got.stderr, secret) || strings.Contains(got.stdout, secret) {
					t.Errorf("CLI output leaked onboarding credential %d", i+1)
				}
			}
			requireMutationRequest(t, recorder.requests(), http.MethodPost, "/v1/onboarding/"+command+"s", body)
		})
	}
}
