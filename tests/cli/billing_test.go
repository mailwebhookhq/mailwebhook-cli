package cli_test

import (
	"net/http"
	"net/url"
	"testing"
)

// TestOperation_getBillingPlan verifies the billing response, including a zero quota.
func TestOperation_getBillingPlan(t *testing.T) {
	const response = `{
		"plan":{
			"code":"fixture-plan","name":"Example plan",
			"limits":{"monthly_events":100,"monthly_bytes_out":10000},
			"features":{"webhook_delivery":true}
		},
		"period":{"start":"2026-01-01T00:00:00Z","end":"2026-02-01T00:00:00Z"},
		"usage":{
			"events_ingested":100,"deliveries_attempted":97,"deliveries_succeeded":95,
			"bytes_in":8400,"bytes_out":2400
		},
		"remaining":{"monthly_events":0,"monthly_bytes_out":7600}
	}`
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, response)
	})
	got := recorder.run(t, fixtureAPIKey, "billing", "plan", "-o", "json")
	requireJSONResponse(t, got, response)
	requireGET(t, recorder.requests(), "/v1/billing/plan", url.Values{})
}
