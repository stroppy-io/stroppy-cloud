package check

import (
	"fmt"

	"github.com/google/cel-go/common"
	"github.com/google/cel-go/parser"
)

// celError is a CEL syntax error carrying the parser's own message.
type celError struct{ message string }

func (e celError) Error() string { return e.message }

// validCEL parses a CEL expression: syntax only, since the runtime
// declares its own variables (inputs, status, run.*). A parser per call:
// the parser is not safe for concurrent use.
func validCEL(expr string) error {
	p, err := parser.NewParser()
	if err != nil {
		return fmt.Errorf("cel parser: %w", err)
	}

	if _, errs := p.Parse(common.NewStringSource(expr, "")); errs != nil && len(errs.GetErrors()) > 0 {
		return celError{message: errs.GetErrors()[0].Message}
	}

	return nil
}
