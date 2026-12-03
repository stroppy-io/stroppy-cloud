// Package logsql validates LogsQL expressions through a VictoriaLogs
// instance: the only parser of the language is VictoriaLogs' own, so a
// query is checked by asking it to run the query for nothing (limit=0).
// A syntax error comes back as the instance's message; anything else
// (connection, timeout, an unexpected status) is a technical failure.
package logsql

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Target is the VictoriaLogs instance the queries go to.
type Target struct {
	// URL is the instance's base address (http://victoria-logs:9428); empty
	// disables the validation.
	URL string `json:"url,omitempty"`
	// Timeout bounds one validation; zero is DefaultTimeout.
	Timeout time.Duration `json:"timeout,omitempty"`
}

// DefaultTimeout bounds one validation when the target names none.
const DefaultTimeout = 5 * time.Second

// maxMessage caps the instance's error text kept as the diagnostic.
const maxMessage = 512

// Validator checks LogsQL expressions against one instance.
type Validator struct {
	target Target
	client *http.Client
}

// New builds the validator over the target; the client is the caller's
// (its transport carries the caller's tracing), a plain one when nil.
func New(target Target, client *http.Client) *Validator {
	if target.Timeout <= 0 {
		target.Timeout = DefaultTimeout
	}

	if client == nil {
		client = &http.Client{}
	}

	return &Validator{target: target, client: client}
}

// ValidateLogsQL runs the query for nothing: a syntax error is the
// instance's message, an unreachable instance is a technical failure,
// no target is the unset error.
func (v *Validator) ValidateLogsQL(ctx context.Context, query string) error {
	if v.target.URL == "" {
		return check.ErrLogsQLUnset
	}

	ctx, cancel := context.WithTimeout(ctx, v.target.Timeout)
	defer cancel()

	form := url.Values{"query": {query}, "limit": {"0"}}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(v.target.URL, "/")+"/select/logsql/query",
		strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("logsql: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := v.client.Do(req)
	if err != nil {
		return check.LogsQLUnreachableError{Cause: err}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxMessage))
	text := strings.TrimSpace(string(body))

	switch {
	case resp.StatusCode < http.StatusMultipleChoices:
		return nil
	case resp.StatusCode == http.StatusBadRequest:
		return check.LogsQLInvalidError{Message: text}
	default:
		return check.LogsQLUnreachableError{
			Cause: fmt.Errorf("%w: victoria-logs answered %d: %s", ErrUnexpectedStatus, resp.StatusCode, text),
		}
	}
}

// ErrUnexpectedStatus is an answer that is neither a result nor a refusal.
var ErrUnexpectedStatus = errors.New("unexpected status")

// IsUnset reports whether the error says no instance was configured.
func IsUnset(err error) bool { return errors.Is(err, check.ErrLogsQLUnset) }
