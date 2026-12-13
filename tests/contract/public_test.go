package contract_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// publicSpec contains the OpenAPI fields checked independently of CLI generation.
type publicSpec struct {
	OpenAPI  string
	Servers  []struct{ URL string }
	Security []map[string][]string
	Paths    map[string]map[string]struct {
		OperationID    string
		Security       json.RawMessage
		Responses      map[string]json.RawMessage
		RequiredScopes []string `json:"x-required-scopes"`
	}
	Components struct {
		Schemas         map[string]json.RawMessage
		SecuritySchemes map[string]struct{ Type, In, Name string }
	}
}

// TestPublicContract verifies the published operation inventory, statuses, and authentication.
func TestPublicContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec publicSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != "3.1.0" || len(spec.Servers) != 1 || spec.Servers[0].URL != "https://app.mailwebhook.com" {
		t.Fatal("expected OpenAPI 3.1.0 with the MailWebhook production server")
	}
	if !reflect.DeepEqual(spec.Security, []map[string][]string{{"ApiKeyAuth": {}}}) {
		t.Fatalf("unexpected global security: %v", spec.Security)
	}
	scheme := spec.Components.SecuritySchemes["ApiKeyAuth"]
	if len(spec.Components.SecuritySchemes) != 1 || scheme.Type != "apiKey" || scheme.In != "header" || scheme.Name != "X-API-Key" {
		t.Fatal("expected X-API-Key as the only authentication scheme")
	}

	expected := map[string]struct{ statuses, scopes string }{
		"get /v1/billing/plan":                                          {"200 403 422", "project:read"},
		"get /v1/endpoints":                                             {"200 403 422", "endpoint:read"},
		"post /v1/endpoints":                                            {"201 403 422", "endpoint:write"},
		"delete /v1/endpoints/{endpoint_id}":                            {"204 403 422", "endpoint:write"},
		"get /v1/endpoints/{endpoint_id}":                               {"200 403 422", "endpoint:read"},
		"patch /v1/endpoints/{endpoint_id}":                             {"200 403 422", "endpoint:write"},
		"get /v1/events":                                                {"200 403 422", "event:read"},
		"get /v1/events/{event_id}":                                     {"200 403 422", "event:read"},
		"get /v1/events/{event_id}/attempts":                            {"200 403 422", "event:read"},
		"post /v1/events/{event_id}/replay":                             {"200 403 422", "event:write"},
		"get /v1/hosted-mailboxes":                                      {"200 403 422", "mailbox:read"},
		"post /v1/hosted-mailboxes":                                     {"201 403 422", "mailbox:write"},
		"delete /v1/hosted-mailboxes/addresses/{inbound_address_id}":    {"200 403 422", "mailbox:write"},
		"patch /v1/hosted-mailboxes/addresses/{inbound_address_id}":     {"200 403 422", "mailbox:write"},
		"patch /v1/hosted-mailboxes/{hosted_mailbox_id}":                {"200 403 422", "mailbox:write"},
		"post /v1/hosted-mailboxes/{hosted_mailbox_id}/addresses":       {"201 403 422", "mailbox:write"},
		"get /v1/mailboxes":                                             {"200 403 422", "mailbox:read"},
		"post /v1/mailboxes":                                            {"200 403 422", "mailbox:write"},
		"delete /v1/mailboxes/{mailbox_id}":                             {"200 403 422", "mailbox:write"},
		"patch /v1/mailboxes/{mailbox_id}":                              {"200 403 422", "mailbox:write"},
		"get /v1/mailboxes/{mailbox_id}/backfill":                       {"200 403 422", "mailbox:read"},
		"post /v1/mailboxes/{mailbox_id}/backfill":                      {"200 403 422", "mailbox:write"},
		"post /v1/mailboxes/{mailbox_id}/backfill:cancel":               {"200 403 422", "mailbox:write"},
		"post /v1/mailboxes/{mailbox_id}/backfill:pause":                {"200 403 422", "mailbox:write"},
		"post /v1/mailboxes/{mailbox_id}/backfill:resume":               {"200 403 422", "mailbox:write"},
		"post /v1/mailboxes/{mailbox_id}:test":                          {"200 403 422", "mailbox:write"},
		"get /v1/messages/{message_id}/attachments/{attachment_id}/url": {"200 403 422", "attachment:read"},
		"post /v1/onboarding/chat-route-pairs":                          {"200 201 403 422", "endpoint:write route:write"},
		"post /v1/onboarding/https-route-pairs":                         {"200 201 403 422", "endpoint:write route:write"},
		"post /v1/project/api-key/reset":                                {"200 401 403 422", "project:admin"},
		"get /v1/project/api-keys":                                      {"200 401 403 422", "project:read"},
		"post /v1/project/api-keys":                                     {"201 400 401 403 422", "project:admin"},
		"delete /v1/project/api-keys/{api_key_id}":                      {"204 401 403 404 422", "project:admin"},
		"patch /v1/project/api-keys/{api_key_id}":                       {"200 400 401 403 404 422", "project:admin"},
		"get /v1/project/signing-secret":                                {"200 401 403 404 422", "project:read"},
		"post /v1/project/signing-secret/activate":                      {"200 401 403 404 422", "project:admin"},
		"delete /v1/project/signing-secret/pending":                     {"204 401 403 404 422", "project:admin"},
		"post /v1/project/signing-secret/rotate":                        {"200 400 401 403 404 409 422", "project:admin"},
		"get /v1/routes":                                                {"200 403 422", "route:read"},
		"post /v1/routes":                                               {"201 403 422", "route:write"},
		"delete /v1/routes/{route_id}":                                  {"204 403 422", "route:write"},
		"get /v1/routes/{route_id}":                                     {"200 403 422", "route:read"},
		"patch /v1/routes/{route_id}":                                   {"200 403 422", "route:write"},
	}
	if len(spec.Paths) != 30 {
		t.Errorf("got %d paths, want 30", len(spec.Paths))
	}
	seenIDs := make(map[string]string)
	for path, methods := range spec.Paths {
		for method, operation := range methods {
			key := method + " " + path
			want, ok := expected[key]
			if !ok {
				t.Errorf("unexpected operation %s", key)
			}
			delete(expected, key)
			var statuses []string
			for status := range operation.Responses {
				statuses = append(statuses, status)
			}
			sort.Strings(statuses)
			if got := strings.Join(statuses, " "); got != want.statuses {
				t.Errorf("%s response statuses = %q, want %q", key, got, want.statuses)
			}
			sort.Strings(operation.RequiredScopes)
			if got := strings.Join(operation.RequiredScopes, " "); got != want.scopes {
				t.Errorf("%s minimum permissions = %q, want %q", key, got, want.scopes)
			}
			var denied struct {
				Content map[string]struct {
					Schema struct {
						Ref string `json:"$ref"`
					}
				}
			}
			if err := json.Unmarshal(operation.Responses["403"], &denied); err != nil ||
				denied.Content["application/json"].Schema.Ref != "#/components/schemas/ProjectScopeError" {
				t.Errorf("%s must document the JSON insufficient-scope response", key)
			}
			if len(operation.Security) != 0 {
				t.Errorf("%s overrides global API-key authentication", key)
			}
			if previous, exists := seenIDs[operation.OperationID]; exists || operation.OperationID == "" {
				t.Errorf("%s has a missing or duplicate operationId %q (previous operation %q)", key, operation.OperationID, previous)
			}
			seenIDs[operation.OperationID] = key
		}
	}
	for missing := range expected {
		t.Errorf("missing operation %s", missing)
	}
	checkKeyScopeSchemas(t, spec.Components.Schemas)
	checkReferences(t, raw, spec.Components.Schemas)
}

// checkKeyScopeSchemas verifies explicit grants on creation and in key metadata.
func checkKeyScopeSchemas(t *testing.T, schemas map[string]json.RawMessage) {
	t.Helper()
	var scope struct{ Enum []string }
	if err := json.Unmarshal(schemas["Scope"], &scope); err != nil {
		t.Fatal(err)
	}
	sort.Strings(scope.Enum)
	want := []string{
		"attachment:read", "endpoint:read", "endpoint:write", "event:read", "event:write",
		"mailbox:read", "mailbox:write", "project:admin", "project:read", "route:read", "route:write",
	}
	if !reflect.DeepEqual(scope.Enum, want) {
		t.Errorf("scope names = %v, want %v", scope.Enum, want)
	}
	for _, name := range []string{"ProjectApiKeyCreateRequest", "ProjectApiKeyCreatedOut", "ProjectApiKeySummaryOut"} {
		var schema struct {
			Required   []string
			Properties map[string]struct {
				Type     string
				MinItems int
				Items    struct {
					Ref string `json:"$ref"`
				}
			}
		}
		if err := json.Unmarshal(schemas[name], &schema); err != nil {
			t.Fatal(err)
		}
		scopes := schema.Properties["scopes"]
		if !slices.Contains(schema.Required, "scopes") || scopes.Type != "array" || scopes.MinItems != 1 ||
			scopes.Items.Ref != "#/components/schemas/Scope" {
			t.Errorf("%s must require a nonempty array of named scopes", name)
		}
	}
}

// checkReferences verifies that every schema reference resolves inside the public
// document and every published schema is reachable from outside the schema list.
func checkReferences(t *testing.T, raw []byte, schemas map[string]json.RawMessage) {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	components, ok := document["components"].(map[string]any)
	if !ok || len(schemas) == 0 {
		t.Fatal("missing component schemas")
	}
	delete(components, "schemas")
	seen := make(map[string]bool)
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				visit(child)
			}
		case map[string]any:
			if ref, exists := node["$ref"]; exists {
				path, _ := ref.(string)
				name, local := strings.CutPrefix(path, "#/components/schemas/")
				schema, found := schemas[name]
				if !local || !found {
					t.Errorf("unresolved or non-local schema reference %q", path)
				} else if !seen[name] {
					seen[name] = true
					var child any
					if err := json.Unmarshal(schema, &child); err != nil {
						t.Fatalf("decode schema %s: %v", name, err)
					}
					visit(child)
				}
			}
			for _, child := range node {
				visit(child)
			}
		}
	}
	visit(document)
	for name := range schemas {
		if !seen[name] {
			t.Errorf("unused component schema %s", name)
		}
	}
}
