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

// TestReplayOutcomeHook verifies that only replay connection loss without a
// response gets an unknown-outcome diagnostic and retains the underlying error.
func TestReplayOutcomeHook(t *testing.T) {
	rejected := &http.Response{StatusCode: http.StatusUnprocessableEntity}
	for _, test := range []struct {
		name        string
		operation   string
		response    *http.Response
		err         error
		wantUnknown bool
	}{
		{name: "EOF", operation: "replayEvent", err: fmt.Errorf("request: %w", io.EOF), wantUnknown: true},
		{name: "partial response", operation: "replayEvent", err: io.ErrUnexpectedEOF, wantUnknown: true},
		{name: "reset", operation: "replayEvent", err: syscall.ECONNRESET, wantUnknown: true},
		{name: "rejected", operation: "replayEvent", response: rejected},
		{name: "connection refused", operation: "replayEvent", err: syscall.ECONNREFUSED},
		{name: "read operation", operation: "listEvents", err: io.EOF},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := AfterErrorContext{HookContext: HookContext{OperationID: test.operation}}
			response, err := New().AfterError(ctx, test.response, test.err)
			if response != test.response || !errors.Is(err, test.err) {
				t.Fatalf("expected the original response and error cause, got %v, %v", response, err)
			}
			unknown := err != nil && strings.Contains(err.Error(), "replay outcome is unknown")
			if unknown != test.wantUnknown {
				t.Errorf("unexpected replay diagnostic: %v", err)
			}
		})
	}
}
