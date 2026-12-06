package cli_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mailwebhookhq/mailwebhook-cli/internal/cli"
	"github.com/spf13/cobra"
)

// credentialOperations lists the public commands reserved for phase 3.
var credentialOperations = map[string]string{
	"api-keys create":                 "createApiKey",
	"api-keys disable":                "disableApiKey",
	"api-keys list":                   "listApiKeys",
	"api-keys rename":                 "renameApiKey",
	"api-keys reset":                  "resetApiKeys",
	"signing-secrets activate":        "activateSigningSecret",
	"signing-secrets discard-pending": "discardPendingSigningSecret",
	"signing-secrets get":             "getSigningSecrets",
	"signing-secrets rotate":          "rotateSigningSecret",
}

// TestCommandInventory checks operation IDs and executable command paths for each release phase.
func TestCommandInventory(t *testing.T) {
	root, err := cli.NewRootCommand()
	if err != nil {
		t.Fatal(err)
	}
	phase := inventoryPhase(t, root)
	want := map[string]string{
		"billing plan":    "getBillingPlan",
		"events attempts": "listEventAttempts",
		"events get":      "getEvent",
		"events list":     "listEvents",
	}
	if phase >= 2 {
		for path, id := range map[string]string{
			"attachments url":             "getAttachmentUrl",
			"endpoints create":            "createEndpoint",
			"endpoints delete":            "deleteEndpoint",
			"endpoints get":               "getEndpoint",
			"endpoints list":              "listEndpoints",
			"endpoints update":            "updateEndpoint",
			"events replay":               "replayEvent",
			"onboarding chat-route-pair":  "createChatRoutePair",
			"onboarding https-route-pair": "createHttpsRoutePair",
			"routes create":               "createRoute",
			"routes delete":               "deleteRoute",
			"routes get":                  "getRoute",
			"routes list":                 "listRoutes",
			"routes update":               "updateRoute",
		} {
			want[path] = id
		}
	}
	if phase >= 3 {
		for path, id := range credentialOperations {
			want[path] = id
		}
	}

	local := map[string]bool{
		"configure": true, "help": true, "version": true, "whoami": true,
		"completion": true, "completion bash": true, "completion fish": true,
		"completion powershell": true, "completion zsh": true,
	}
	groups := make(map[string]bool)
	for path := range want {
		group, _, _ := strings.Cut(path, " ")
		groups[group] = true
	}

	seen := make(map[string]bool)
	walkInventory(root, func(cmd *cobra.Command) {
		if cmd == root {
			return
		}
		path := strings.TrimPrefix(cmd.CommandPath(), root.Name()+" ")
		if seen[path] {
			t.Errorf("duplicate command path %q", path)
		}
		seen[path] = true
		id := cmd.Annotations["speakeasy_operation"]
		switch {
		case id != "":
			if want[path] != id || !cmd.Runnable() || cmd.Hidden {
				t.Errorf("unexpected API command %q with operation ID %q", path, id)
			}
		case groups[path]:
			if cmd.Annotations["speakeasy_cli_group"] != "true" || cmd.Hidden {
				t.Errorf("expected %q to be a visible help-only command group", path)
			}
		case !local[path]:
			t.Errorf("unexpected command without an operation ID %q", path)
		}
	})
	for path := range want {
		id := want[path]
		t.Run(path, func(t *testing.T) {
			if !seen[path] {
				t.Fatalf("API command %q is missing from phase %d", path, phase)
			}
			args := append(strings.Fields(path), "--help")
			got := (invocation{args: args}).run(t)
			if got.exit != 0 || got.stderr != "" || !strings.Contains(got.stdout, "\n  mailwebhook "+path+" ") {
				t.Fatalf("help did not resolve to %q (%s): %+v", path, id, got)
			}
		})
	}
	for _, path := range []string{"help", "version", "completion bash"} {
		t.Run(path, func(t *testing.T) {
			got := (invocation{args: strings.Fields(path)}).run(t)
			if got.exit != 0 || got.stderr != "" || !strings.Contains(got.stdout, "mailwebhook") {
				t.Fatalf("local command %q failed without credentials: %+v", path, got)
			}
		})
	}
}

// TestLaterPhaseCommandsFailLocally checks that hidden phases cannot reach the API.
func TestLaterPhaseCommandsFailLocally(t *testing.T) {
	root, err := cli.NewRootCommand()
	if err != nil {
		t.Fatal(err)
	}
	phase := inventoryPhase(t, root)
	if phase == 3 {
		t.Skip("the full phase includes all public API commands")
	}

	recorder := newHTTPSRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unexpected request from a later-phase command", http.StatusBadRequest)
	})
	if phase == 1 {
		got := recorder.run(t, fixtureAPIKey, "events", "replay", "fixture-event", "-o", "json")
		assertFailure(t, got, "unknown command")
	}
	for path := range credentialOperations {
		t.Run(path, func(t *testing.T) {
			args := strings.Fields(path)
			// Use valid positional IDs for the operations that would need one.
			// A registered command must not pass by merely rejecting bad arguments.
			if path == "api-keys disable" || path == "api-keys rename" {
				args = append(args, "48a1f369-d355-48e4-8dd1-2e7ba0e6f4a8")
			}
			got := recorder.run(t, fixtureAPIKey, append(args, "-o", "json")...)
			assertFailure(t, got, "unknown command")
		})
	}
	if requests := recorder.requests(); len(requests) != 0 {
		t.Fatalf("later-phase commands sent %d requests", len(requests))
	}
}

// inventoryPhase uses the supplied phase or identifies the direct Go test build by its operation count.
func inventoryPhase(t *testing.T, root *cobra.Command) int {
	t.Helper()
	count := 0
	walkInventory(root, func(cmd *cobra.Command) {
		if cmd.Annotations["speakeasy_operation"] != "" {
			count++
		}
	})
	for phase, expected := range [4]int{0, 4, 18, 27} {
		if phase != 0 && count == expected && (*phaseFlag == 0 || *phaseFlag == phase) {
			return phase
		}
	}
	t.Fatalf("unexpected API command count %d for phase %d", count, *phaseFlag)
	return 0
}

// walkInventory visits registered commands, including commands hidden from help.
func walkInventory(root *cobra.Command, visit func(*cobra.Command)) {
	visit(root)
	for _, child := range root.Commands() {
		walkInventory(child, visit)
	}
}
