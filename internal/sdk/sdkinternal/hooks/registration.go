package hooks

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"syscall"
)

// initHooks installs MailWebhook hooks for the lifetime of the SDK instance.
func initHooks(h *Hooks) {
	h.registerAfterErrorHook(replayOutcomeHook{})
}

// replayOutcomeHook distinguishes a lost replay response from an API rejection.
type replayOutcomeHook struct{}

// AfterError preserves API responses and annotates connection loss before a
// response, since the server could already have queued the replay.
func (replayOutcomeHook) AfterError(ctx AfterErrorContext, response *http.Response, err error) (*http.Response, error) {
	if ctx.OperationID == "replayEvent" && response == nil &&
		(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)) {
		return nil, fmt.Errorf("replay outcome is unknown (%w). Check delivery with mailwebhook events attempts EVENT_ID before retrying", err)
	}
	return response, err
}
