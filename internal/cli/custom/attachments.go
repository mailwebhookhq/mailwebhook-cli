package custom

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mailwebhookhq/mailwebhook-cli/internal/flagutil"
	"github.com/mailwebhookhq/mailwebhook-cli/internal/usage"
	"github.com/spf13/cobra"
)

// registerAttachmentPositionals adapts the generated operation in phases that
// include it. Speakeasy only declares a positional for single-parameter paths.
func registerAttachmentPositionals(root *cobra.Command) {
	cmd, _, err := root.Find([]string{"attachments", "url"})
	if err != nil || cmd.Annotations["speakeasy_operation"] != "getAttachmentUrl" {
		return
	}
	cmd.Use = "url MESSAGE_ID ATTACHMENT_ID"
	cmd.Example = "  mailwebhook attachments url <message-id> <attachment-id>"
	cmd.Annotations["speakeasy_args_help"] = "MESSAGE_ID ATTACHMENT_ID, or use both ID flags"
	usage.MarkDynamic(cmd)
	cmd.Args = bindAttachmentPositionals
}

// bindAttachmentPositionals sets the generated path flags before Cobra checks
// required flags. Two explicit flags remain available for the flags-only form.
func bindAttachmentPositionals(cmd *cobra.Command, args []string) error {
	idFlags := [...]string{"message-id", "attachment-id"}
	messageFlag := flagutil.FlagChanged(cmd, idFlags[0])
	attachmentFlag := flagutil.FlagChanged(cmd, idFlags[1])
	if len(args) == 0 && (usage.UsageRequested(cmd) || (messageFlag && attachmentFlag)) {
		return nil
	}
	if len(args) != len(idFlags) {
		return errors.New("pass MESSAGE_ID and ATTACHMENT_ID as two arguments, or set both ID flags")
	}
	if messageFlag || attachmentFlag {
		return errors.New("choose either positional IDs or the two ID flags")
	}
	for i, arg := range args {
		if arg == "" {
			return fmt.Errorf("%s must not be empty", idFlags[i])
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("use both ID flags if an ID starts with a dash (for example, --%s=-value)", idFlags[i])
		}
	}
	for i, name := range idFlags {
		if err := cmd.Flags().Set(name, args[i]); err != nil {
			return err
		}
	}
	return nil
}
