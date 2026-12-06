package custom

import (
	"os"
	"strings"
	"testing"

	"github.com/mailwebhookhq/mailwebhook-cli/internal/config"
	"github.com/spf13/cobra"
)

// TestValidateAPIURL verifies accepted origins and redaction of rejected values.
func TestValidateAPIURL(t *testing.T) {
	for _, value := range []string{"https://app.mailwebhook.com", "https://[::1]:8443/api"} {
		if err := validateAPIURL(value); err != nil {
			t.Errorf("%s: %v", value, err)
		}
	}
	for _, value := range []string{"http://example.test", "example.test", "https:///path", "https://example.test:0", "https://example.test:65536",
		"https://person:do-not-log@example.test", "https://example.test/?token=do-not-log", "https://example.test/#do-not-log", "https://example.test/%zz"} {
		err := validateAPIURL(value)
		if err == nil || !strings.Contains(err.Error(), "HTTPS") || strings.Contains(err.Error(), "do-not-log") {
			t.Errorf("expected a safe HTTPS diagnostic for %q, got %v", value, err)
		}
	}
}

// TestConfigureRequest binds environment values and registers the key for redaction.
func TestConfigureRequest(t *testing.T) {
	t.Setenv("MW_API_URL", "https://example.test")
	t.Setenv("MW_API_KEY", "example-project-secret")
	t.Setenv("SPEAKEASY_TEST_NAME", "example")
	t.Cleanup(config.Reset)
	cmd := &cobra.Command{}
	cmd.Flags().String("server-url", "", "")
	cmd.Flags().String("api-key-auth", "", "")
	cmd.Flags().StringArray("header", nil, "")

	if err := configureRequest(cmd); err != nil {
		t.Fatal(err)
	}
	server, _ := cmd.Flags().GetString("server-url")
	key, _ := cmd.Flags().GetString("api-key-auth")
	if server != "https://example.test" || key != "example-project-secret" {
		t.Fatal("expected endpoint and API key from environment")
	}
	if config.ScrubSecrets("echo: "+key) != "echo: [REDACTED]" {
		t.Fatal("configuration did not register the API key for redaction")
	}
	if _, ok := os.LookupEnv("SPEAKEASY_TEST_NAME"); ok {
		t.Fatal("configuration did not disable the generated mock transport")
	}
	if err := cmd.Flags().Set("header", "x-api-key: another-key"); err != nil {
		t.Fatal(err)
	}
	if err := configureRequest(cmd); err == nil || strings.Contains(err.Error(), "another-key") {
		t.Fatalf("expected a redacted diagnostic for a header override, got %v", err)
	}
}
