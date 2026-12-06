// Package custom connects MailWebhook's environment variables to the generated CLI.
package custom

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/mailwebhookhq/mailwebhook-cli/internal/clierrors"
	"github.com/mailwebhookhq/mailwebhook-cli/internal/config"
	"github.com/mailwebhookhq/mailwebhook-cli/internal/flagutil"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Register installs configuration checks for generated API commands. Local
// commands and usage inspection can run without a project key.
func Register(root *cobra.Command) {
	root.Long += "\nSet MW_API_KEY for authentication. Set MW_API_URL to override the HTTPS API URL."
	registerAttachmentPositionals(root)
	preRun := root.PersistentPreRunE
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if err := preRun(cmd, args); err != nil {
			return err
		}
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
			// A keychain lookup can prompt in headless CI.
			config.DisableKeyring()
			if cmd.Name() == "configure" && cmd.Parent() == root {
				if dryRun, _ := flagutil.GetBoolFlag(cmd, "dry-run"); !dryRun {
					return flagutil.WithCLIValidation(errors.New("configure requires a terminal; set MW_API_KEY for scripted API requests"))
				}
			}
		}
		if cmd.Annotations["speakeasy_operation"] == "" {
			return nil
		}
		if schema := cmd.Flags().Lookup("schema"); schema != nil && schema.Value.String() == "true" {
			return nil
		}
		return configureRequest(cmd)
	}
}

// configureRequest validates the destination before passing credentials to the SDK.
func configureRequest(cmd *cobra.Command) error {
	// The generator's mock client bypasses the production redirect policy.
	// The executable always uses the real transport, including in fixture tests.
	if err := os.Unsetenv("SPEAKEASY_TEST_NAME"); err != nil {
		return err
	}
	server, _ := flagutil.GetStringFlag(cmd, "server-url")
	if server == "" {
		server = os.Getenv("MW_API_URL")
	}
	if server != "" {
		if err := validateAPIURL(server); err != nil {
			return flagutil.WithCLIValidation(err)
		}
		if err := cmd.Flags().Set("server-url", server); err != nil {
			return err
		}
	}

	headers, _ := flagutil.GetStringArrayFlag(cmd, "header")
	for _, header := range headers {
		name, _, _ := strings.Cut(header, ":")
		if strings.EqualFold(strings.TrimSpace(name), "X-API-Key") {
			return flagutil.WithCLIValidation(errors.New("set MW_API_KEY or --api-key-auth instead of supplying X-API-Key through --header"))
		}
	}

	key, _ := flagutil.GetStringFlag(cmd, "api-key-auth")
	if key == "" {
		key = os.Getenv("MW_API_KEY")
	}
	if key == "" {
		key, _ = config.ResolveRequestSecurityCredential(cmd, "api-key-auth")
	}
	if key == "" {
		if dryRun, _ := flagutil.GetBoolFlag(cmd, "dry-run"); dryRun {
			return nil
		}
		return clierrors.WithExitCode(errors.New("set MW_API_KEY to a MailWebhook project API key"), clierrors.ExitAuth)
	}
	for _, char := range key {
		if char < '!' || char > '~' {
			return flagutil.WithCLIValidation(errors.New("MW_API_KEY or --api-key-auth must contain a project API key without whitespace or control characters"))
		}
	}
	config.RegisterSecret(key)
	return cmd.Flags().Set("api-key-auth", key)
}

// validateAPIURL accepts an absolute HTTPS base URL without credentials or URL suffixes.
func validateAPIURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.ForceQuery || parsed.RawQuery != "" || strings.Contains(value, "#") {
		return errors.New("MW_API_URL or --server-url must be an absolute HTTPS URL without user information, query, or fragment")
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return errors.New("MW_API_URL or --server-url must use an HTTPS port between 1 and 65535")
		}
	}
	return nil
}
