package spec

import (
	"strings"
)

// ValidationError preserves findings across compiler and service boundaries.
// Issues contain paths and diagnostics, never rejected config/credential values.
type ValidationError struct {
	Issues []ResourceIssue
}

func (e *ValidationError) Error() string {
	var messages []string
	for _, i := range e.Issues {
		if i.Severity == "ERROR" {
			messages = append(messages, i.Path+": "+i.Message)
		}
	}
	return "invalid pipeline input: " + strings.Join(messages, "; ")
}
