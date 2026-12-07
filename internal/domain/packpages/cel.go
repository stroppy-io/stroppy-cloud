package packpages

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

const (
	maxExpression = 4096
	maxCELCost    = 10000
	maxCheckRows  = 256
	maxCheckKeys  = 64
)

var celIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

type evaluate func(context.Context, map[string]any) (ref.Val, error)

func program(env *cel.Env, expr string) (evaluate, error) {
	if len(expr) > maxExpression {
		return nil, limit("CEL expression exceeds the size budget")
	}

	ast, issues := env.Compile(expr)
	if issues.Err() != nil {
		return nil, fmt.Errorf("compile pack CEL: %w", issues.Err())
	}

	compiled, err := env.Program(ast, cel.CostLimit(maxCELCost), cel.InterruptCheckFrequency(1))
	if err != nil {
		return nil, fmt.Errorf("build pack CEL: %w", err)
	}

	return func(ctx context.Context, args map[string]any) (ref.Val, error) {
		value, _, err := compiled.ContextEval(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("evaluate pack CEL: %w", err)
		}

		return value, nil
	}, nil
}

func (r *renderer) celFrames(ctx context.Context, expr string) ([]Frame, error) {
	env, err := r.service.cel.Extend(cel.Variable("status", cel.StringType))
	if err != nil {
		return nil, fmt.Errorf("declare run status: %w", err)
	}

	eval, err := program(env, expr)
	if err != nil {
		return nil, err
	}

	status := string(r.snap.run.Status)

	value, err := eval(ctx, map[string]any{
		"status": status, "inputs": r.inputs,
		"run": map[string]any{"status": status, "phase": string(r.snap.run.Phase), "id": r.snap.run.ID.String()},
	})
	if err != nil {
		return nil, err
	}

	switch scalar := value.(type) {
	case types.Bool:
		return scalarFrame("boolean", bool(scalar)), nil
	case types.Double:
		return scalarFrame("number", float64(scalar)), nil
	case types.Int:
		return scalarFrame("number", int64(scalar)), nil
	case types.Uint:
		return scalarFrame("number", uint64(scalar)), nil
	case types.String:
		return scalarFrame("string", string(scalar)), nil
	case types.Null:
		return nil, nil
	default:
		return nil, errs.Invalid("CEL source did not return a scalar")
	}
}

func scalarFrame(kind string, value any) []Frame {
	return []Frame{{Fields: []Field{{Name: "value", Type: kind, Values: []any{value}}}}}
}

func (r *renderer) checks(ctx context.Context, widget *abi.Widget, path string, frames []Frame) WidgetChecks {
	result := WidgetChecks{Path: path, Items: []CheckOutcome{}}

	rows := checkRows(frames)
	if len(rows) == 0 {
		return result
	}

	expr := stringParam(widget, "ok")
	if expr == "" {
		expr = "ok"
	}

	label := stringParam(widget, "label")
	eval := checkProgram(r.service.cel, expr, rows)

	for _, row := range rows {
		entry := CheckOutcome{}

		entry.Label, _ = packrun.ScalarText(row[label])
		if eval != nil {
			value, err := eval(ctx, row)
			if verdict, ok := value.(types.Bool); ok && err == nil {
				actual := bool(verdict)
				entry.OK = &actual
			}
		}

		result.Items = append(result.Items, entry)
	}

	return result
}

func stringParam(widget *abi.Widget, key string) string {
	if value, ok := widget.Params[key].(string); ok {
		return value
	}

	return ""
}

func checkRows(frames []Frame) []map[string]any {
	rows := make([]map[string]any, 0)

	for _, frame := range frames {
		for _, field := range frame.Fields {
			for _, value := range field.Values {
				if object, ok := value.(map[string]any); ok {
					rows = append(rows, object)
					if len(rows) == maxCheckRows {
						return rows
					}
				}
			}
		}
	}

	return rows
}

func checkProgram(base *cel.Env, expr string, rows []map[string]any) evaluate {
	keys := map[string]struct{}{}

	for _, row := range rows {
		for key := range row {
			if celIdentifier.MatchString(key) && key != "inputs" && key != "run" {
				keys[key] = struct{}{}
				if len(keys) > maxCheckKeys {
					return nil
				}
			}
		}
	}

	options := make([]cel.EnvOption, 0, len(keys))
	for key := range keys {
		options = append(options, cel.Variable(key, cel.DynType))
	}

	env, err := base.Extend(options...)
	if err != nil {
		return nil
	}

	eval, _ := program(env, expr)

	return eval
}
