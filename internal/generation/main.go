// Command generation prepares the public OpenAPI input for one CLI release phase.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	phaseOperationCounts = [...]int{0, 4, 18, 27, 43}
	commandName          = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	pathParameter        = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
)

// object retains unmodified JSON values while allowing edits to selected properties.
type object map[string]json.RawMessage

// commandMapping assigns one public operation a stable command and release phase.
type commandMapping struct {
	Method  string   `json:"method"`
	Path    string   `json:"path"`
	Group   string   `json:"group"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Phase   int      `json:"phase"`
}

// main reports generation failures to the caller without writing a partial spec.
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run reads the overlaid contract and command map and writes the selected input.
func run(args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("usage: generation <phase> <overlaid-spec> <commands.yaml> <output.json>")
	}
	phase, err := strconv.Atoi(args[0])
	if err != nil || phase < 1 || phase >= len(phaseOperationCounts) {
		return fmt.Errorf("phase must be 1, 2, 3, or 4")
	}
	spec, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	commands, err := os.ReadFile(args[2])
	if err != nil {
		return err
	}
	selected, err := selectPhase(phase, spec, commands)
	if err != nil {
		return err
	}
	return os.WriteFile(args[3], append(selected, '\n'), 0o644)
}

// selectPhase validates the full command map, then decorates and prunes the
// overlaid contract for the cumulative release phase.
func selectPhase(phase int, spec, commands []byte) ([]byte, error) {
	if phase < 1 || phase >= len(phaseOperationCounts) {
		return nil, fmt.Errorf("phase must be 1, 2, 3, or 4")
	}
	spec, err := asJSON(spec)
	if err != nil {
		return nil, fmt.Errorf("read public contract: %w", err)
	}
	var document object
	if err := json.Unmarshal(spec, &document); err != nil {
		return nil, fmt.Errorf("decode public contract: %w", err)
	}
	var paths map[string]map[string]object
	if err := json.Unmarshal(document["paths"], &paths); err != nil {
		return nil, fmt.Errorf("decode public operation paths: %w", err)
	}
	commands, err = asJSON(commands)
	if err != nil {
		return nil, fmt.Errorf("read command map: %w", err)
	}
	var mappings []commandMapping
	decoder := json.NewDecoder(bytes.NewReader(commands))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&mappings); err != nil {
		return nil, fmt.Errorf("decode command map: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("command map must contain one JSON array")
	}
	if err := validateMappings(paths, mappings); err != nil {
		return nil, err
	}

	selected := make(map[string]map[string]object)
	for _, mapping := range mappings {
		if mapping.Phase > phase {
			continue
		}
		if selected[mapping.Path] == nil {
			selected[mapping.Path] = make(map[string]object)
		}
		operation := paths[mapping.Path][mapping.Method]
		operation["x-speakeasy-group"] = json.RawMessage(strconv.Quote(mapping.Group))
		operation["x-speakeasy-name-override"] = json.RawMessage(strconv.Quote(mapping.Command))
		if err := describeRequiredScopes(operation); err != nil {
			return nil, fmt.Errorf("%s %s: %w", mapping.Method, mapping.Path, err)
		}
		selected[mapping.Path][mapping.Method] = operation
	}
	document["paths"], err = json.Marshal(selected)
	if err != nil {
		return nil, err
	}
	if err := pruneComponents(document, selected); err != nil {
		return nil, err
	}
	if count, exists := document["x-mailwebhook-public-api"]; exists {
		var metadata object
		if err := json.Unmarshal(count, &metadata); err != nil || metadata == nil {
			return nil, fmt.Errorf("invalid public API metadata")
		}
		metadata["operation_count"] = json.RawMessage(strconv.Itoa(phaseOperationCounts[phase]))
		document["x-mailwebhook-public-api"], err = json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
	}
	return json.MarshalIndent(document, "", "  ")
}

// describeRequiredScopes makes the public permission requirements visible in command help.
func describeRequiredScopes(operation object) error {
	var scopes []string
	if err := json.Unmarshal(operation["x-required-scopes"], &scopes); err != nil || len(scopes) == 0 {
		return fmt.Errorf("expected nonempty x-required-scopes")
	}
	var description string
	if raw := operation["description"]; raw != nil {
		if err := json.Unmarshal(raw, &description); err != nil {
			return fmt.Errorf("decode operation description: %w", err)
		}
	}
	if description == "" {
		_ = json.Unmarshal(operation["summary"], &description)
	}
	operation["description"], _ = json.Marshal(description + "\n\nRequired API key permissions are " + strings.Join(scopes, ", ") + ".")
	return nil
}

// asJSON keeps a JSON input intact and converts the generator's YAML output
// to JSON. An OpenAPI document uses string keys for response status codes too.
func asJSON(data []byte) ([]byte, error) {
	if json.Valid(data) {
		return data, nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("expected one YAML document")
	}
	return json.Marshal(value)
}

// validateMappings requires a one-to-one mapping for all operations in the contract.
func validateMappings(paths map[string]map[string]object, mappings []commandMapping) error {
	operations := make(map[string]bool)
	commands := make(map[string]bool)
	counts := [len(phaseOperationCounts)]int{}
	for _, mapping := range mappings {
		key := mapping.Method + " " + mapping.Path
		operation := paths[mapping.Path][mapping.Method]
		if operation == nil {
			return fmt.Errorf("unknown operation %s", key)
		}
		// Explicit retry policies override Speakeasy's safe-methods setting.
		// A write may already have taken effect when its response is lost.
		if _, hasRetries := operation["x-speakeasy-retries"]; hasRetries && mapping.Method != "get" {
			return fmt.Errorf("%s must not enable an explicit retry policy", key)
		}
		if operations[key] {
			return fmt.Errorf("duplicate operation mapping for %s", key)
		}
		if !commandName.MatchString(mapping.Group) || !commandName.MatchString(mapping.Command) {
			return fmt.Errorf("%s must use kebab-case group and command names", key)
		}
		command := mapping.Group + " " + mapping.Command
		if commands[command] {
			return fmt.Errorf("duplicate command name %q", command)
		}
		if mapping.Phase < 1 || mapping.Phase >= len(phaseOperationCounts) {
			return fmt.Errorf("invalid release phase %d for %s", mapping.Phase, key)
		}
		var args []string
		for _, match := range pathParameter.FindAllStringSubmatch(mapping.Path, -1) {
			args = append(args, match[1])
		}
		if !slices.Equal(mapping.Args, args) {
			return fmt.Errorf("%s args must match path parameters in order: %v", key, args)
		}
		operations[key] = true
		commands[command] = true
		counts[mapping.Phase]++
	}
	for path, methods := range paths {
		for method := range methods {
			key := method + " " + path
			if !operations[key] {
				return fmt.Errorf("missing command mapping for %s", key)
			}
		}
	}
	for phase := 1; phase < len(phaseOperationCounts); phase++ {
		counts[phase] += counts[phase-1]
		if counts[phase] != phaseOperationCounts[phase] {
			return fmt.Errorf("phase %d includes %d operations, want %d", phase, counts[phase], phaseOperationCounts[phase])
		}
	}
	return nil
}

// pruneComponents preserves authentication and only keeps schemas transitively
// referenced by the retained operations and tags that those operations declare.
func pruneComponents(document object, paths map[string]map[string]object) error {
	var components, schemas object
	if err := json.Unmarshal(document["components"], &components); err != nil {
		return fmt.Errorf("decode components: %w", err)
	}
	if err := json.Unmarshal(components["schemas"], &schemas); err != nil {
		return fmt.Errorf("decode component schemas: %w", err)
	}
	tags := make(map[string]bool)
	used := make(object)
	for _, methods := range paths {
		for _, operation := range methods {
			if raw, exists := operation["tags"]; exists {
				var names []string
				if err := json.Unmarshal(raw, &names); err != nil {
					return fmt.Errorf("decode operation tags: %w", err)
				}
				for _, name := range names {
					tags[name] = true
				}
			}
			for _, value := range operation {
				if err := collectSchemas(value, schemas, used); err != nil {
					return err
				}
			}
		}
	}
	var err error
	components["schemas"], err = json.Marshal(used)
	if err != nil {
		return err
	}
	document["components"], err = json.Marshal(components)
	if err != nil {
		return err
	}
	var allTags []object
	if err := json.Unmarshal(document["tags"], &allTags); err != nil {
		return fmt.Errorf("decode public tags: %w", err)
	}
	selected := make([]object, 0, len(tags))
	for _, tag := range allTags {
		var name string
		if err := json.Unmarshal(tag["name"], &name); err != nil {
			return fmt.Errorf("decode public tag name: %w", err)
		}
		if tags[name] {
			selected = append(selected, tag)
		}
	}
	document["tags"], err = json.Marshal(selected)
	return err
}

// collectSchemas marks references before following them to handle recursive schemas.
func collectSchemas(value json.RawMessage, schemas, used object) error {
	if len(value) == 0 {
		return fmt.Errorf("empty JSON value while resolving component schemas")
	}
	switch value[0] {
	case '[':
		var list []json.RawMessage
		if err := json.Unmarshal(value, &list); err != nil {
			return err
		}
		for _, child := range list {
			if err := collectSchemas(child, schemas, used); err != nil {
				return err
			}
		}
	case '{':
		var node object
		if err := json.Unmarshal(value, &node); err != nil {
			return err
		}
		if raw, exists := node["$ref"]; exists {
			var ref string
			if err := json.Unmarshal(raw, &ref); err != nil {
				return fmt.Errorf("decode schema reference: %w", err)
			}
			name, local := strings.CutPrefix(ref, "#/components/schemas/")
			schema := schemas[name]
			if !local || schema == nil {
				return fmt.Errorf("unresolved or non-local schema reference %q", ref)
			}
			if used[name] == nil {
				used[name] = schema
				if err := collectSchemas(schema, schemas, used); err != nil {
					return err
				}
			}
		}
		for _, child := range node {
			if err := collectSchemas(child, schemas, used); err != nil {
				return err
			}
		}
	}
	return nil
}
