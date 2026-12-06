package hooks

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
)

// TestWriteOutcomeHook verifies diagnostics for connection loss before a
// response and checks that the original error remains available.
func TestWriteOutcomeHook(t *testing.T) {
	rejected := &http.Response{StatusCode: http.StatusUnprocessableEntity}
	for _, test := range []struct {
		name      string
		operation string
		response  *http.Response
		err       error
		want      string
	}{
		{name: "EOF", operation: "replayEvent", err: fmt.Errorf("request: %w", io.EOF), want: "replay outcome is unknown"},
		{name: "partial response", operation: "replayEvent", err: io.ErrUnexpectedEOF, want: "replay outcome is unknown"},
		{name: "connection reset", operation: "replayEvent", err: syscall.ECONNRESET, want: "replay outcome is unknown"},
		{name: "rejected", operation: "replayEvent", response: rejected},
		{name: "connection refused", operation: "replayEvent", err: syscall.ECONNREFUSED},
		{name: "read operation", operation: "listEvents", err: io.EOF},
		{name: "reset response lost", operation: "resetApiKeys", err: io.EOF, want: "API key reset outcome is unknown"},
		{name: "reset rejected", operation: "resetApiKeys", response: rejected},
		{name: "rotation response lost", operation: "rotateSigningSecret", err: io.EOF, want: "signing secret rotation outcome is unknown"},
		{name: "rotation rejected", operation: "rotateSigningSecret", response: rejected},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := AfterErrorContext{HookContext: HookContext{OperationID: test.operation}}
			response, err := New().AfterError(ctx, test.response, test.err)
			if response != test.response || !errors.Is(err, test.err) {
				t.Fatalf("expected the original response and error cause, got %v, %v", response, err)
			}
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Errorf("expected %q in diagnostic, got %v", test.want, err)
				}
			} else if err != test.err {
				t.Errorf("expected an unchanged error, got %v", err)
			}
		})
	}
}
