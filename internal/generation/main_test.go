package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectPhase checks that the public generation inputs select only the
// cumulative operations and dependency schemas promised for each release.
func TestSelectPhase(t *testing.T) {
	spec, commands := inputs(t)
	for _, test := range []struct {
		phase, count            int
		wantPresent, wantAbsent string
	}{
		{1, 4, "/v1/events", "/v1/routes"},
		{2, 18, "/v1/routes", "/v1/project/api-keys"},
		{3, 27, "/v1/project/api-keys", "/v1/mailboxes"},
		{4, 43, "/v1/mailboxes", ""},
	} {
		selected, err := selectPhase(test.phase, spec, commands)
		if err != nil {
			t.Fatal(err)
		}
		again, err := selectPhase(test.phase, spec, commands)
		if err != nil || !bytes.Equal(selected, again) {
			t.Fatalf("phase %d selection is not reproducible: %v", test.phase, err)
		}
		var result struct {
			Paths      map[string]map[string]object
			Components struct {
				Schemas         object
				SecuritySchemes object
			}
		}
		if err := json.Unmarshal(selected, &result); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, operations := range result.Paths {
			count += len(operations)
		}
		if count != test.count || result.Paths[test.wantPresent] == nil || result.Paths[test.wantAbsent] != nil {
			t.Errorf("unexpected phase %d paths or count %d", test.phase, count)
		}
		events := result.Paths["/v1/events"]["get"]
		if string(events["x-speakeasy-group"]) != `"events"` || string(events["x-speakeasy-name-override"]) != `"list"` {
			t.Errorf("phase %d event list command metadata = %v", test.phase, events)
		}
		if !bytes.Contains(events["description"], []byte("Required API key permissions are event:read.")) {
			t.Errorf("phase %d event list is missing permission help", test.phase)
		}
		if result.Components.Schemas["EventListItem"] == nil || len(result.Components.SecuritySchemes) != 1 {
			t.Errorf("phase %d missing a transitive event schema or API-key authentication", test.phase)
		}
		if test.phase == 1 && result.Components.Schemas["RouteUpdate"] != nil {
			t.Error("phase 1 retains an unused route update schema")
		}
		if test.phase == 3 && result.Components.Schemas["ProjectApiKeyResetRequest"] == nil {
			t.Error("phase 3 lost the reset schema")
		}
	}
}

// TestInvalidMappings fails malformed or incomplete mappings before producing a spec.
func TestInvalidMappings(t *testing.T) {
	spec, commands := inputs(t)
	for _, test := range []struct {
		label, want string
		change      func([]commandMapping) []commandMapping
	}{
		{"duplicate operation", "duplicate operation", func(list []commandMapping) []commandMapping { return append(list, list[0]) }},
		{"missing mapping", "missing command mapping", func(list []commandMapping) []commandMapping { return list[1:] }},
		{"unknown operation", "unknown operation", func(list []commandMapping) []commandMapping { list[0].Path = "/v1/unknown"; return list }},
		{"duplicate command", "duplicate command", func(list []commandMapping) []commandMapping {
			list[0].Group, list[0].Command = list[1].Group, list[1].Command
			return list
		}},
		{"invalid phase", "invalid release phase", func(list []commandMapping) []commandMapping { list[0].Phase = 5; return list }},
		{"wrong count", "operations, want", func(list []commandMapping) []commandMapping { list[0].Phase = 3; return list }},
		{"wrong argument order", "args must match path parameters in order", func(list []commandMapping) []commandMapping {
			for i := range list {
				if len(list[i].Args) == 2 {
					list[i].Args[0], list[i].Args[1] = list[i].Args[1], list[i].Args[0]
				}
			}
			return list
		}},
	} {
		t.Run(test.label, func(t *testing.T) {
			var mappings []commandMapping
			if err := json.Unmarshal(commands, &mappings); err != nil {
				t.Fatal(err)
			}
			bad, err := json.Marshal(test.change(mappings))
			if err != nil {
				t.Fatal(err)
			}
			_, err = selectPhase(1, spec, bad)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
	for _, phase := range []int{0, 5} {
		if _, err := selectPhase(phase, spec, commands); err == nil {
			t.Errorf("accepted invalid phase %d", phase)
		}
	}
}

// TestWriteRetryPolicy rejects generation inputs that could replay a mutation.
func TestWriteRetryPolicy(t *testing.T) {
	spec, commands := inputs(t)
	var document struct {
		Paths map[string]map[string]object `json:"paths"`
	}
	if err := json.Unmarshal(spec, &document); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"post", "patch", "delete"} {
		for path, methods := range document.Paths {
			operation := methods[method]
			if operation == nil {
				continue
			}
			t.Run(method+" "+path, func(t *testing.T) {
				operation["x-speakeasy-retries"] = json.RawMessage(`{"strategy":"backoff"}`)
				defer delete(operation, "x-speakeasy-retries")
				badSpec, err := json.Marshal(document)
				if err != nil {
					t.Fatal(err)
				}
				for _, phase := range []int{1, 2, 3, 4} {
					_, err = selectPhase(phase, badSpec, commands)
					if err == nil || !strings.Contains(err.Error(), "must not enable an explicit retry policy") {
						t.Errorf("phase %d accepted retryable write or failed for another reason: %v", phase, err)
					}
				}
			})
		}
	}
}

// TestRunUsesYAMLInput exercises the selector entry point with the format
// emitted by the standalone Speakeasy overlay command.
func TestRunUsesYAMLInput(t *testing.T) {
	spec, commands := inputs(t)
	// YAML permits an explicit document start followed by JSON's flow style.
	spec = append([]byte("---\n"), spec...)
	dir := t.TempDir()
	src := filepath.Join(dir, "overlay.yaml")
	mapPath := filepath.Join(dir, "commands.yaml")
	out := filepath.Join(dir, "phase.json")
	if err := os.WriteFile(src, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mapPath, commands, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"1", src, mapPath, out}); err != nil {
		t.Fatal(err)
	}
	built, err := os.ReadFile(out)
	if err != nil || !json.Valid(built) {
		t.Fatalf("output must be valid JSON: %v", err)
	}
}

// TestCollectSchemas checks transitive references, cycles and invalid targets.
func TestCollectSchemas(t *testing.T) {
	schemas := object{
		"Parent": json.RawMessage(`{"properties":{"child":{"$ref":"#/components/schemas/Child"}}}`),
		"Child":  json.RawMessage(`{"properties":{"parent":{"$ref":"#/components/schemas/Parent"}}}`),
		"Unused": json.RawMessage(`{"type":"object"}`),
	}
	used := make(object)
	if err := collectSchemas(json.RawMessage(`[{"$ref":"#/components/schemas/Parent"}]`), schemas, used); err != nil {
		t.Fatal(err)
	}
	if len(used) != 2 || used["Parent"] == nil || used["Child"] == nil {
		t.Fatalf("want exactly the two referenced schemas, got %v", used)
	}
	for _, ref := range []string{"#/components/schemas/Missing", "other.json#/components/schemas/Parent"} {
		if err := collectSchemas(json.RawMessage(`{"$ref":"`+ref+`"}`), schemas, used); err == nil {
			t.Errorf("accepted reference %q", ref)
		}
	}
}

// inputs loads the checked-in generation inputs without a private checkout.
func inputs(t *testing.T) ([]byte, []byte) {
	t.Helper()
	spec, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	commands, err := os.ReadFile(filepath.Join("..", "..", "generation", "commands.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return spec, commands
}
