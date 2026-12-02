package check

import (
	"fmt"
	"strings"

	"github.com/google/cel-go/common"
	"github.com/google/cel-go/parser"
)

// celParser parses one expression with the default options: a parser
// per call (the parser is not safe for concurrent use). Parsing only,
// since the runtime declares its own variables.
func celParser() *parser.Parser {
	p, err := parser.NewParser()
	if err != nil {
		panic("cel parser: " + err.Error())
	}
	return p
}

// validCEL parses a CEL expression: syntax only, since the runtime
// declares its own variables (inputs, status, run.*).
func validCEL(expr string) error {
	if _, errs := celParser().Parse(common.NewStringSource(expr, "")); errs != nil && len(errs.GetErrors()) > 0 {
		return fmt.Errorf("%s", errs.GetErrors()[0].Message)
	}
	return nil
}

// logsqlStages are the pipe functions of LogsQL the structural check
// accepts after a `|`. LogsQL has no importable permissive parser: the
// check verifies quoting, bracket balance and that every stage starts
// with a known function.
var logsqlStages = map[string]bool{
	"block_stats": true, "collapse_nums": true, "copy": true, "decolorize": true, "drop": true, "extract": true, "fields": true,
	"filter": true, "format": true, "highlight": true, "keep": true, "limit": true, "math": true, "offset": true, "pipe": true,
	"rename": true, "replace": true, "sort": true, "split": true, "stats": true, "top": true, "union": true, "uniq": true,
}

// validLogsQL checks a LogsQL query structurally.
func validLogsQL(q string) error {
	stages, err := splitStages(q)
	if err != nil {
		return err
	}
	for _, st := range stages[1:] {
		name, _, _ := strings.Cut(strings.TrimSpace(st), " ")
		name, _, _ = strings.Cut(name, "(")
		name, _, _ = strings.Cut(name, " ")
		if !logsqlStages[name] {
			return fmt.Errorf("unknown pipe function %q", name)
		}
		if err := balanced(st); err != nil {
			return err
		}
	}
	return nil
}

// splitStages splits on `|` outside quotes and brackets.
func splitStages(q string) ([]string, error) {
	var stages []string
	var cur strings.Builder
	depth := 0
	var quote rune
	for _, r := range q {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '`' || r == '\'':
			quote = r
		case r == '(' || r == '[' || r == '{':
			depth++
		case r == ')' || r == ']' || r == '}':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("unbalanced brackets")
			}
		case r == '|' && depth == 0:
			stages = append(stages, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated string")
	}
	if depth != 0 {
		return nil, fmt.Errorf("unbalanced brackets")
	}
	stages = append(stages, cur.String())
	if strings.TrimSpace(stages[0]) == "" && len(stages) == 1 {
		return nil, fmt.Errorf("empty query")
	}
	return stages, nil
}

func balanced(s string) error {
	depth := 0
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '`':
			quote = r
		case r == '(' || r == '[' || r == '{':
			depth++
		case r == ')' || r == ']' || r == '}':
			depth--
		}
	}
	if depth != 0 || quote != 0 {
		return fmt.Errorf("unbalanced stage")
	}
	return nil
}
