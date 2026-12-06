package custom

import (
	"testing"

	"github.com/spf13/cobra"
)

// TestBindAttachmentPositionals checks the two ID sources and rejects ambiguous input.
func TestBindAttachmentPositionals(t *testing.T) {
	for _, test := range []struct {
		name    string
		args    []string
		flags   []string
		want    [2]string
		wantErr bool
	}{
		{name: "positional", args: []string{"msg/part", "att #2"}, want: [2]string{"msg/part", "att #2"}},
		{name: "flags", flags: []string{"--message-id=-msg", "--attachment-id=att"}, want: [2]string{"-msg", "att"}},
		{name: "missing", args: []string{"msg"}, wantErr: true},
		{name: "extra", args: []string{"msg", "att", "extra"}, wantErr: true},
		{name: "empty", args: []string{"msg", ""}, wantErr: true},
		{name: "flag after terminator", args: []string{"msg", "--dry-run"}, wantErr: true},
		{name: "mixed", args: []string{"msg", "att"}, flags: []string{"--message-id=other"}, want: [2]string{"other", ""}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := &cobra.Command{}
			message := cmd.Flags().String("message-id", "", "")
			attachment := cmd.Flags().String("attachment-id", "", "")
			if err := cmd.ParseFlags(test.flags); err != nil {
				t.Fatal(err)
			}
			if err := bindAttachmentPositionals(cmd, test.args); (err != nil) != test.wantErr {
				t.Fatalf("bind IDs: got %v, want error %t", err, test.wantErr)
			}
			if got := [2]string{*message, *attachment}; got != test.want {
				t.Errorf("ID flags = %q, want %q", got, test.want)
			}
		})
	}
}
