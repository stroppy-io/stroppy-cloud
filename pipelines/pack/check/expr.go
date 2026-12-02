package check

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/cel-go/common"
	"github.com/google/cel-go/parser"
)

// Errors of the expression checks.
var (
	errUnbalanced       = errors.New("unbalanced brackets")
	errUnterminated     = errors.New("unterminated string")
	errEmptyQuery       = errors.New("empty query")
	errUnbalancedStage  = errors.New("unbalanced stage")
	errUnknownPipeStage = errors.New("unknown pipe function")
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

// isLogsqlStage reports whether a name is a pipe function of LogsQL the
// structural check accepts after a `|`. LogsQL has no importable
// permissive parser: the check verifies quoting, bracket balance and that
// every stage starts with a known function.
func isLogsqlStage(name string) bool {
	switch name {
	case "block_stats", "collapse_nums", "copy", "decolorize", "drop", "extract", "fields", "filter",
		"format", "highlight", "keep", "limit", "math", "offset", "pipe", "rename", "replace",
		"sort", "split", "stats", "top", "union", "uniq":
		return true
	}

	return false
}

// validLogsQL checks a LogsQL query structurally.
func validLogsQL(query string) error {
	stages, err := splitStages(query)
	if err != nil {
		return err
	}

	for _, stage := range stages[1:] {
		name, _, _ := strings.Cut(strings.TrimSpace(stage), " ")
		name, _, _ = strings.Cut(name, "(")

		name, _, _ = strings.Cut(name, " ")
		if !isLogsqlStage(name) {
			return fmt.Errorf("%w %q", errUnknownPipeStage, name)
		}

		if err := balanced(stage); err != nil {
			return err
		}
	}

	return nil
}

// splitStages splits on `|` outside quotes and brackets.
func splitStages(query string) ([]string, error) {
	var (
		stages []string
		cur    strings.Builder
	)

	depth := 0

	var quote rune

	for _, char := range query {
		if quote != 0 {
			if char == quote {
				quote = 0
			}

			cur.WriteRune(char)

			continue
		}

		switch char {
		case '"', '`', '\'':
			quote = char
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return nil, errUnbalanced
			}
		case '|':
			if depth == 0 {
				stages = append(stages, cur.String())
				cur.Reset()

				continue
			}
		}

		cur.WriteRune(char)
	}

	if quote != 0 {
		return nil, errUnterminated
	}

	if depth != 0 {
		return nil, errUnbalanced
	}

	stages = append(stages, cur.String())
	if len(stages) == 1 && strings.TrimSpace(stages[0]) == "" {
		return nil, errEmptyQuery
	}

	return stages, nil
}

func balanced(s string) error {
	depth := 0

	var quote rune

	for _, char := range s {
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == '`':
			quote = char
		case char == '(' || char == '[' || char == '{':
			depth++
		case char == ')' || char == ']' || char == '}':
			depth--
		}
	}

	if depth != 0 || quote != 0 {
		return errUnbalancedStage
	}

	return nil
}
