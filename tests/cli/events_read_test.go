package cli_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"
)

const (
	fixtureEventID = "75822a32-1197-46b2-b2b9-7d54a663dc40"
	eventPathID    = "event-read-fixture"
	eventRouteID   = "9bbb7e96-7c55-43a6-b3b3-179be179007d"
)

// TestOperation_listEvents covers the wire filters, limit validation and cursor round trip.
func TestOperation_listEvents(t *testing.T) {
	const emptyPage = `{"items":[],"next_cursor":null}`
	t.Run("omitted filters and limit", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, emptyPage)
		})
		got := recorder.run(t, fixtureAPIKey, "events", "list", "-o", "json")
		requireEventJSON(t, got, emptyPage)
		requireEventGET(t, recorder.requests(), "/v1/events", url.Values{})
	})

	t.Run("all filters and next cursor", func(t *testing.T) {
		const startCursor = "start+/=&"
		const nextCursor = "next+/=&"
		const firstPage = `{"items":[{"id":"` + fixtureEventID + `","route_id":"` + eventRouteID + `","status":"failed","attempts":2,"created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:05:05Z"}],"next_cursor":"` + nextCursor + `"}`
		// The filter is an opaque string, even though returned route IDs are UUIDs.
		const routeFilter = "route-filter"
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") == startCursor {
				writeJSON(w, http.StatusOK, firstPage)
			} else {
				writeJSON(w, http.StatusOK, emptyPage)
			}
		})
		args := []string{"events", "list", "--status", "failed", "--route-id", routeFilter, "--limit", "1", "-o", "json"}
		first := recorder.run(t, fixtureAPIKey, append(args, "--cursor", startCursor)...)
		requireEventJSON(t, first, firstPage)
		requireEventGET(t, recorder.requests(), "/v1/events", url.Values{
			"status": {"failed"}, "route_id": {routeFilter}, "limit": {"1"}, "cursor": {startCursor},
		})

		var page struct {
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal([]byte(first.stdout), &page); err != nil {
			t.Fatal(err)
		}
		second := recorder.run(t, fixtureAPIKey, append(args, "--cursor", page.NextCursor)...)
		requireEventJSON(t, second, emptyPage)
		requests := recorder.requests()
		if len(requests) != 2 {
			t.Fatalf("want exactly two user-invoked page requests, got %d", len(requests))
		}
		requireEventGET(t, requests[1:], "/v1/events", url.Values{
			"status": {"failed"}, "route_id": {routeFilter}, "limit": {"1"}, "cursor": {nextCursor},
		})
	})

	t.Run("upper limit and invalid limits", func(t *testing.T) {
		recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, r *http.Request) {
			// The server enforces the published range.
			if limit := r.URL.Query().Get("limit"); limit == "0" || limit == "201" {
				writeJSON(w, http.StatusUnprocessableEntity,
					`{"detail":[{"loc":["query","limit"],"msg":"Limit must be between 1 and 200","type":"value_error"}]}`)
				return
			}
			writeJSON(w, http.StatusOK, emptyPage)
		})
		got := recorder.run(t, fixtureAPIKey, "events", "list", "--limit", "200", "-o", "json")
		requireEventJSON(t, got, emptyPage)
		requireEventGET(t, recorder.requests(), "/v1/events", url.Values{"limit": {"200"}})
		for i, invalid := range []string{"0", "201"} {
			got := recorder.run(t, fixtureAPIKey, "events", "list", "--limit", invalid, "-o", "json")
			assertFailure(t, got, "Limit must be between 1 and 200")
			requests := recorder.requests()
			if len(requests) != i+2 {
				t.Fatalf("want one request for invalid limit %s, got %d total requests", invalid, len(requests))
			}
			requireEventGET(t, requests[i+1:], "/v1/events", url.Values{"limit": {invalid}})
		}
	})
}

// TestOperation_getEvent checks a string path ID and the full event detail response.
func TestOperation_getEvent(t *testing.T) {
	const response = `{
		"id":"` + fixtureEventID + `","route_id":"` + eventRouteID + `",
		"status":"delivered","attempts":2,"last_error":null,
		"created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T03:05:05Z",
		"message":{"message_id":"message-fixture","subject":"Example message",
			"from":["sender@example.test"],"to":["inbox@example.test"]},
		"routing":{"matched":true}
	}`
	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, response)
	})
	got := recorder.run(t, fixtureAPIKey, "events", "get", eventPathID, "-o", "json")
	requireEventJSON(t, got, response)
	requireEventGET(t, recorder.requests(), "/v1/events/"+eventPathID, url.Values{})
}

// TestOperation_listEventAttempts checks the bare array and preserves delivery order.
func TestOperation_listEventAttempts(t *testing.T) {
	const attempts = `[
		{"id":"attempt-1","status":"failed","http_status":503,"latency_ms":34,"created_at":"2026-01-02T03:04:05Z"},
		{"id":"attempt-2","status":"delivered","http_status":204,"latency_ms":16,"created_at":"2026-01-02T03:05:05Z",
			"request_capture":{"method":"POST","url":"https://receiver.example.test/webhook"},
			"response_capture":{"status":204}}
	]`
	for _, test := range []struct{ name, response string }{
		{"ordered attempts", attempts},
		{"empty attempts", "[]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, test.response)
			})
			got := recorder.run(t, fixtureAPIKey, "events", "attempts", eventPathID, "-o", "json")
			requireEventJSON(t, got, test.response)
			requireEventGET(t, recorder.requests(), "/v1/events/"+eventPathID+"/attempts", url.Values{})
		})
	}
}

// requireEventGET checks one authenticated, bodyless GET and the exact decoded query.
func requireEventGET(t *testing.T, requests []recordedRequest, path string, query url.Values) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatalf("want one request to %s, got %d", path, len(requests))
	}
	request := requests[0]
	if request.method != http.MethodGet || request.path != path || request.body != "" || !reflect.DeepEqual(request.query, query) {
		t.Errorf("want bodyless GET %s with query %v, got %s %s with query %v and body %q",
			path, query, request.method, request.path, request.query, request.body)
	}
	if keys := request.headers.Values("X-API-Key"); len(keys) != 1 || keys[0] != fixtureAPIKey {
		t.Error("want exactly one fixture API key on the request")
	}
}

// requireEventJSON compares the full CLI payload while allowing JSON whitespace and key ordering.
func requireEventJSON(t *testing.T, result cliResult, fixture string) {
	t.Helper()
	if result.exit != 0 || result.stderr != "" {
		t.Fatalf("want successful JSON response, got %+v", result)
	}
	var actual, expected any
	if err := json.Unmarshal([]byte(result.stdout), &actual); err != nil {
		t.Fatalf("decode stdout: %v", err)
	}
	if err := json.Unmarshal([]byte(fixture), &expected); err != nil {
		t.Fatalf("decode test fixture: %v", err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("stdout = %s, want %s", result.stdout, fixture)
	}
}
