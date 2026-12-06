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
	h.registerAfterErrorHook(writeOutcomeHook{})
}

// writeOutcomeHook explains how to handle a lost response for specific writes.
type writeOutcomeHook struct{}

// AfterError preserves API responses and annotates connection loss, since the
// server could already have applied the write when the response was lost.
func (writeOutcomeHook) AfterError(ctx AfterErrorContext, response *http.Response, err error) (*http.Response, error) {
	if response != nil || !(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)) {
		return response, err
	}
	switch ctx.OperationID {
	case "replayEvent":
		return nil, fmt.Errorf("replay outcome is unknown (%w). Check delivery with mailwebhook events attempts EVENT_ID before retrying", err)
	case "resetApiKeys":
		return nil, fmt.Errorf("API key reset outcome is unknown (%w). The calling key may already be disabled. A lost replacement secret cannot be recovered", err)
	case "rotateSigningSecret":
		return nil, fmt.Errorf("signing secret rotation outcome is unknown (%w). Inspect pending metadata with mailwebhook signing-secrets get before trying again. A lost signing secret cannot be recovered", err)
	}
	return response, err
}
