// Package check is the publication checks of §7.3 (and the editor's live
// diagnostics): keys, references, translations, expressions, parameters and
// fields of a test, over its evaluated declaration and the AST of its files.
package check

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/VictoriaMetrics/metricsql"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// Severities.
const (
	SevError = "error"

	// CodeMountDisk: a service or a job mounts a disk its role lacks.
	CodeMountDisk = "mount_disk_unknown"

	// CodeMountOverlap: two mounts of one role where one lies under the other.
	CodeMountOverlap = "mount_overlap"
	SevWarning       = "warning"
)

// Check codes: the stable machine keys of a diagnostic (the server's
// PackCheckCode enum equals this list).
const (
	CodeKeyInvalid      = "key_invalid"
	CodeKeyDuplicate    = "key_duplicate"
	CodeKeyReserved     = "key_reserved"
	CodeNotInTest       = "not_in_test"
	CodePassedTwice     = "passed_twice"
	CodeNameKeyMismatch = "name_key_mismatch"
	CodeTextMissing     = "text_missing"
	CodeQueryInvalid    = "query_invalid"
	CodeParamsMismatch  = "params_mismatch"
	CodeFieldUnknown    = "field_unknown"
	CodeEvalFailed      = "evaluation_failed"
	CodeTestFailed      = "test_failed"
	CodeNoTest          = "no_test"
	CodeLocaleInvalid   = "locale_invalid"
	// CodeLocaleKeyUnused is a text of a locale file that no object declares
	// (the editor reports it; a publish does not refuse on it).
	CodeLocaleKeyUnused = "locale_key_unused"
	// CodeTLSGroup: a TLS group of a stand has clients and no node.
	CodeTLSGroup = "tls_group_without_node"
	// CodeClosureTooLarge: a package's closure is larger than a run can
	// receive (it travels as one result of an activity).
	CodeClosureTooLarge = "closure_too_large"
)

// Widget kinds the checks name.
const (
	kindColumn  = "column"
	kindVar     = "var"
	kindSection = "section"
	kindText    = "text"
	kindFmt     = "fmt"
	kindRule    = "rule"
)

// Codes is every check code.
func Codes() []string {
	return []string{
		CodeKeyInvalid, CodeKeyDuplicate, CodeKeyReserved, CodeNotInTest, CodePassedTwice, CodeNameKeyMismatch,
		CodeTextMissing, CodeQueryInvalid, CodeParamsMismatch, CodeFieldUnknown,
		CodeEvalFailed, CodeTestFailed, CodeNoTest, CodeLocaleInvalid, CodeLocaleKeyUnused, CodeTLSGroup,
		CodeClosureTooLarge,
	}
}

// Sort orders diagnostics by file and position (stable).
func Sort(diags []Diagnostic) []Diagnostic {
	sort.SliceStable(diags, func(i, other int) bool {
		if diags[i].File != diags[other].File {
			return diags[i].File < diags[other].File
		}

		if diags[i].Line != diags[other].Line {
			return diags[i].Line < diags[other].Line
		}

		return diags[i].Col < diags[other].Col
	})

	return diags
}

// HasErrors reports whether any diagnostic is an error.
func HasErrors(diags []Diagnostic) bool {
	for _, diag := range diags {
		if diag.Severity == SevError {
			return true
		}
	}

	return false
}

// Diagnostic is one finding.
type Diagnostic struct {
	Severity string            `json:"severity"`
	Code     string            `json:"code"`
	File     string            `json:"file"`
	Line     int               `json:"line"`
	Col      int               `json:"col"`
	Message  string            `json:"message"`
	Params   map[string]string `json:"params,omitempty"`
}

func (diag Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s", diag.File, diag.Line, diag.Col, diag.Code, diag.Message)
}

// Input is what the checks read: the evaluated test, the sources of the
// package's files (path -> Starlark), the locales (lang -> key -> text),
// the stand on default inputs (for st.* fields), and whether the version
// being published is a pre-release.
type Input struct {
	Test *abi.Test
	// PackageTests supplies the other exports for package-wide reachability.
	PackageTests []*abi.Test
	// PackageStands are the stands of the package's other tests on their
	// default inputs: their bodies are in the same sources.
	PackageStands []*abi.Stand
	Sources       map[string]string
	Locales       map[string]map[string]string
	Stand         *abi.Stand
	PreRelease    bool
	// LogsQL validates LogsQL expressions (nil: none is configured, every
	// logs query is reported as unchecked).
	LogsQL LogsQL
	// OwnerWords are the words of the package at a place (owner/name@version)
	// by language. An input's words are its owner's; nil, and every word is
	// read from the merged Locales.
	OwnerWords func(place string) map[string]map[string]string
}

// LogsQL is the validator of LogsQL expressions: VictoriaLogs itself (the
// language has no other parser). A syntax error is LogsQLInvalidError; an
// unreachable instance is LogsQLUnreachableError; no instance is
// ErrLogsQLUnset — the two latter never pass a query silently.
type LogsQL interface {
	ValidateLogsQL(ctx context.Context, query string) error
}

// LogsQLInvalidError is VictoriaLogs' own message for a query it cannot parse.
type LogsQLInvalidError struct{ Message string }

func (e LogsQLInvalidError) Error() string { return "invalid LogsQL: " + e.Message }

// LogsQLUnreachableError is a VictoriaLogs that did not answer.
type LogsQLUnreachableError struct{ Cause error }

func (e LogsQLUnreachableError) Error() string {
	return "VictoriaLogs is unreachable: " + e.Cause.Error()
}

// Unwrap keeps the cause for errors.Is and errors.As.
func (e LogsQLUnreachableError) Unwrap() error { return e.Cause }

// ErrLogsQLUnset is no VictoriaLogs configured at all.
var ErrLogsQLUnset = errors.New("no VictoriaLogs is configured")

// NoLogsQL is the validator of a caller without VictoriaLogs: every query
// is left unchecked (ErrLogsQLUnset), never silently.
type NoLogsQL struct{}

// ValidateLogsQL answers that no instance was configured.
func (NoLogsQL) ValidateLogsQL(context.Context, string) error { return ErrLogsQLUnset }

// Params of a logs diagnostic the callers branch on: UncheckedParam names
// why a query was not validated (a publish refuses on it; the editor and
// the CLI show it).
const (
	UncheckedParam = "unchecked"
	// UncheckedUnset: no instance configured.
	UncheckedUnset = "no_victorialogs"
	// UncheckedUnreachable: the instance did not answer.
	UncheckedUnreachable = "victorialogs_unreachable"
)

// Kind is the class of a keyed object type: the test(...) parameter it is
// passed through and the prefix of its locale texts.
type Kind struct {
	Param string // test(...) parameter: steps, measures, ...
	Text  string // locale prefix
}

// KindOf is the class of a keyed object type; ok is false for a type that
// is keyed for uniqueness alone (a section, a text widget, a role).
func KindOf(typ string) (Kind, bool) {
	switch typ {
	case abi.TInput:
		return Kind{Param: "inputs", Text: "inputs"}, true
	case abi.TStep:
		return Kind{Param: "steps", Text: "steps"}, true
	case abi.TMeasure:
		return Kind{Param: "measures", Text: "measures"}, true
	case abi.TAlert:
		return Kind{Param: "alerts", Text: "alerts"}, true
	case abi.TFile:
		return Kind{Param: "files", Text: "files"}, true
	case abi.TFailure:
		return Kind{Param: "failures", Text: "failures"}, true
	case abi.TRefusal:
		return Kind{Param: "refusals", Text: "refusals"}, true
	case abi.TRank:
		return Kind{Param: "ranks", Text: "ranks"}, true
	case abi.TPick:
		return Kind{Param: "metrics", Text: "metrics"}, true
	case abi.TColumn:
		return Kind{Param: "pages", Text: "columns"}, true
	case abi.TVar:
		return Kind{Param: "pages", Text: "vars"}, true
	case abi.TTest:
		return Kind{Text: "tests"}, true
	case abi.TRule:
		return Kind{Text: "rules"}, true
	}

	return Kind{}, false
}

// sposNarrow converts positions to the parser's int32 after a range
// check (a source line and column fit easily).
func sposNarrow(line, col int) syntax.Position {
	if line < math.MinInt32 || line > math.MaxInt32 || col < math.MinInt32 || col > math.MaxInt32 {
		return syntax.Position{}
	}

	return syntax.Position{Line: int32(line), Col: int32(col)}
}

// keyRe is the shape of every key.
var keyRe = regexp.MustCompile(abi.KeyPattern)

// Run performs every check and returns the diagnostics sorted by position.
// The LogsQL expressions go to VictoriaLogs under ctx.
func Run(ctx context.Context, in Input) []Diagnostic {
	checks := &checker{in: in, seen: map[string]string{}, diags: map[string]bool{}}
	checks.keys()
	checks.texts()
	checks.queries(ctx)
	checks.mounts()
	checks.tlsGroups()
	checks.ast()
	checks.fields()

	return checks.sorted()
}

type checker struct {
	in    Input
	seen  map[string]string // kind/key -> file of first definition
	diags map[string]bool
	out   []Diagnostic
}

func (ch *checker) add(sev, code, file string, pos syntax.Position, msg string, kv ...string) {
	diag := Diagnostic{Severity: sev, Code: code, File: file, Line: int(pos.Line), Col: int(pos.Col), Message: msg}
	if len(kv) > 1 {
		diag.Params = map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			diag.Params[kv[i]] = kv[i+1]
		}
	}

	if ch.diags[diag.String()] {
		return
	}

	ch.diags[diag.String()] = true
	ch.out = append(ch.out, diag)
}

func (ch *checker) sorted() []Diagnostic {
	sort.SliceStable(ch.out, func(i, other int) bool {
		if ch.out[i].File != ch.out[other].File {
			return ch.out[i].File < ch.out[other].File
		}

		if ch.out[i].Line != ch.out[other].Line {
			return ch.out[i].Line < ch.out[other].Line
		}

		return ch.out[i].Col < ch.out[other].Col
	})

	return ch.out
}

// entry is a keyed object of the test: its type, key and position.
type entry struct {
	typ, key string
	pos      abi.Position
}

// keyedOf lists every keyed object of the test: its own declarations,
// the stand's objects, the keyed widgets of its pages and the rules.
func (ch *checker) keyedOf() []entry {
	entries := ownKeys(ch.in.Test)
	entries = append(entries, ch.contextKeys()...)

	return append(entries, ch.ruleKeys()...)
}

// ownKeys are the test itself and the objects its parameters declare.
func ownKeys(test *abi.Test) []entry {
	entries := []entry{{typ: abi.TTest, key: test.Key, pos: test.Pos}}
	add := func(typ, key string, pos abi.Position) { entries = append(entries, entry{typ, key, pos}) }

	for _, x := range test.Inputs {
		add(abi.TInput, x.Key, x.Pos)
	}

	for _, x := range test.Steps {
		add(abi.TStep, x.Key, x.Pos)
	}

	for _, x := range test.Measures {
		add(abi.TMeasure, x.Key, x.Pos)
	}

	for _, x := range test.Alerts {
		add(abi.TAlert, x.Key, x.Pos)
	}

	for _, x := range test.Files {
		add(abi.TFile, x.Key, x.Pos)
	}

	for _, x := range test.Failures {
		add(abi.TFailure, x.Key, x.Pos)
	}

	for _, x := range test.Refusals {
		add(abi.TRefusal, x.Key, x.Pos)
	}

	for _, x := range test.Ranks {
		add(abi.TRank, x.Key, x.Pos)
	}

	for _, x := range test.Metrics {
		add(abi.TPick, x.Key, x.Pos)
	}

	return entries
}

// contextKeys are the stand's objects and the keyed widgets of the pages.
func (ch *checker) contextKeys() []entry {
	entries := standKeys(ch.in.Stand)

	test := ch.in.Test

	ch.eachDeclaredWidget(func(widget *abi.Widget) {
		switch widget.Kind {
		case kindColumn:
			entries = append(entries, entry{abi.TColumn, widget.Key, test.Pos})
		case kindVar:
			entries = append(entries, entry{abi.TVar, widget.Key, test.Pos})
		case kindSection:
			entries = append(entries, entry{kindSection, widget.Key, test.Pos})
		case kindFmt:
			entries = append(entries, entry{kindText, widget.Key, test.Pos})
		}
	})

	return entries
}

// standFields are the keys an st.* access may name: those of the test's own
// stand and of the package's other tests, whose bodies are in the same
// sources, and the names the stand keeps.
func (ch *checker) standFields() map[string]bool {
	fields := map[string]bool{}

	for _, stand := range slices.Concat([]*abi.Stand{ch.in.Stand}, ch.in.PackageStands) {
		if stand == nil {
			continue
		}

		for _, key := range stand.Keys() {
			fields[key] = true
		}
	}

	for _, reserved := range abi.Reserved() {
		fields[reserved] = true
	}

	return fields
}

// standKeys are the keyed objects an evaluated stand carries, at the
// positions of their constructors.
func standKeys(stand *abi.Stand) []entry {
	if stand == nil {
		return nil
	}

	entries := make([]entry, 0, len(stand.Roles)+len(stand.Services)+len(stand.Jobs)+len(stand.Resources))
	for _, r := range stand.Roles {
		entries = append(entries, entry{abi.TRole, r.Key, r.Pos})
	}

	for _, s := range stand.Services {
		entries = append(entries, entry{abi.TService, s.Key, s.Pos})
	}

	for _, other := range stand.Jobs {
		entries = append(entries, entry{abi.TJob, other.Key, other.Pos})
	}

	for _, resource := range stand.Resources {
		entries = append(entries, entry{resource.Type, resource.Key, resource.Pos})
	}

	return entries
}

// ruleKeys are the form-wide rules.
func (ch *checker) ruleKeys() []entry {
	test := ch.in.Test

	entries := make([]entry, 0, len(test.Rules))
	for _, r := range test.Rules {
		entries = append(entries, entry{abi.TRule, r.Key, test.Pos})
	}

	for _, in := range test.Inputs {
		for _, key := range in.RuleKeys() {
			entries = append(entries, entry{abi.TRule, key, in.Pos})
		}
	}

	return entries
}

// eachDeclaredWidget visits every widget of every surface the package
// declared (a default surface is not the package's own).
func (ch *checker) eachDeclaredWidget(visit func(widget *abi.Widget)) {
	pages, err := decl.Effective(ch.in.Test)
	if err != nil {
		return
	}

	for surface, widget := range pages {
		if decl.IsDefault(ch.in.Test, surface) {
			continue
		}

		walkWidgets(widget, visit)
	}
}

// keys checks the shape and uniqueness of every keyed object's key.
func (ch *checker) keys() {
	test := ch.in.Test
	if test.Input(test.Key) != nil {
		ch.add(SevError, CodeKeyInvalid, test.Pos.File, spos(test.Pos),
			fmt.Sprintf("test key %q is also an input key", test.Key), "key", test.Key)
	}

	for _, item := range ch.keyedOf() {
		ch.checkKey(item)
	}
}

// checkKey checks one key's shape, reservation and uniqueness.
func (ch *checker) checkKey(item entry) {
	identity := item.typ + "/" + item.key

	if !keyRe.MatchString(item.key) {
		ch.add(SevError, CodeKeyInvalid, item.pos.File, spos(item.pos),
			fmt.Sprintf("%s key %q must match %s", item.typ, item.key, abi.KeyPattern), "kind", item.typ, "key", item.key)
	}

	if isReserved(item.typ, item.key) {
		ch.add(SevError, CodeKeyReserved, item.pos.File, spos(item.pos),
			fmt.Sprintf("%s key %q is reserved for the stand (env, machines, links)", item.typ, item.key),
			"kind", item.typ, "key", item.key)
	}

	if first, dup := ch.seen[identity]; dup {
		ch.add(SevError, CodeKeyDuplicate, item.pos.File, spos(item.pos),
			fmt.Sprintf("%s key %q is already declared at %s", item.typ, item.key, first),
			"kind", item.typ, "key", item.key, "first", first)

		return
	}

	ch.seen[identity] = fmt.Sprintf("%s:%d", item.pos.File, item.pos.Line)
}

// isReserved reports whether a key is one the stand keeps.
func isReserved(typ, key string) bool {
	switch typ {
	case abi.TRole, abi.TService, abi.TJob:
		return slices.Contains(abi.Reserved(), key)
	}

	return abi.IsResourceType(typ) && slices.Contains(abi.Reserved(), key)
}

func spos(p abi.Position) syntax.Position {
	return sposNarrow(p.Line, p.Col)
}

// texts requires a text for every keyed object and every titled widget.
func (ch *checker) texts() {
	for _, item := range ch.keyedOf() {
		if k, ok := KindOf(item.typ); ok && item.typ != abi.TInput {
			ch.requireText(k.Text+"."+item.key, item.pos)
		}
	}

	for _, input := range ch.in.Test.Inputs {
		if owner := ch.in.wordsOfOwner(input); owner != nil {
			// The package that declared the input names each of its paths.
			for _, lang := range slices.Sorted(maps.Keys(owner)) {
				for _, path := range input.Paths() {
					if _, ok := owner[lang]["inputs."+path]; !ok {
						ch.add(SevError, CodeTextMissing, input.Pos.File, spos(input.Pos),
							fmt.Sprintf("no %s text for %q in %s, which declares the input", lang, "inputs."+path, input.Owner),
							"lang", lang, "key", "inputs."+path, "owner", input.Owner)
					}
				}
			}
		} else {
			for _, path := range input.Paths() {
				ch.requireText("inputs."+path, input.Pos)
			}
		}

		for _, group := range input.Groups() {
			ch.requireText("groups."+group, input.Pos)
		}
	}

	ch.textsOfWidgets()
}

// wordsOfOwner are the words of the package that declared the input; nil
// when the input names no owner the checks know.
func (in Input) wordsOfOwner(input *abi.Input) map[string]map[string]string {
	if in.OwnerWords == nil || input.Owner == "" {
		return nil
	}

	words := in.OwnerWords(input.Owner)
	if len(words) == 0 {
		return nil
	}

	return words
}

// textsOfWidgets requires the texts of the sections and text widgets.
func (ch *checker) textsOfWidgets() {
	pos := ch.in.Test.Pos

	ch.eachDeclaredWidget(func(widget *abi.Widget) {
		switch widget.Kind {
		case kindSection:
			ch.requireText("sections."+widget.Key, pos)
		case kindFmt, kindText:
			ch.requireText("texts."+widget.Key, pos)
		}
	})
}

// requireText requires a text in every language.
func (ch *checker) requireText(key string, pos abi.Position) {
	for _, lang := range ch.langs() {
		if _, ok := ch.in.Locales[lang][key]; !ok {
			ch.add(SevError, CodeTextMissing, pos.File, spos(pos), fmt.Sprintf("no %s text for %q", lang, key),
				"lang", lang, "key", key)
		}
	}
}

func (ch *checker) langs() []string {
	out := make([]string, 0, len(ch.in.Locales))
	for lang := range ch.in.Locales {
		out = append(out, lang)
	}

	sort.Strings(out)

	return out
}

func walkWidgets(widget *abi.Widget, visit func(*abi.Widget)) {
	if widget == nil {
		return
	}

	visit(widget)

	for _, ch := range widget.Children {
		walkWidgets(ch, visit)
	}

	for _, tb := range widget.Tabs {
		walkWidgets(tb.Widget, visit)
	}
}

// queries parses every MetricsQL, CEL and LogsQL expression.
func (ch *checker) queries(ctx context.Context) {
	ch.querySeries(ctx)
	ch.queryExpressions()
	ch.queryWidgets(ctx)
}

// querySeries parses the sources of the measures and of the steps' progress.
func (ch *checker) querySeries(ctx context.Context) {
	test := ch.in.Test
	for _, m := range test.Measures {
		ch.querySource(ctx, m.Series, m.Pos)
	}

	for _, s := range test.Steps {
		if s.Progress != nil {
			ch.querySource(ctx, s.Progress.Ratio, s.Pos)
			ch.querySource(ctx, s.Progress.Activities, s.Pos)
		}
	}
}

// queryExpressions parses the rules and the inputs' conditions.
func (ch *checker) queryExpressions() {
	test := ch.in.Test
	for _, r := range test.Rules {
		ch.cel(r.Expr, "rule "+fmt.Sprintf("%q", r.Key), test.Pos)
	}

	for _, in := range test.Inputs {
		if in.When != "" {
			ch.cel(in.When, fmt.Sprintf("input %q when", in.Key), in.Pos)
		}
	}
}

// queryWidgets parses the sources, the ok condition and the logs query
// of every declared widget, and the expressions of the metrics the explorer
// of a run opens with.
func (ch *checker) queryWidgets(ctx context.Context) {
	pos := ch.in.Test.Pos

	for _, pick := range ch.in.Test.Metrics {
		if pick.Expr != "" {
			ch.query(ctx, &abi.Source{Kind: abi.SrcMetric, Expr: pick.Expr}, pick.Pos)
		}
	}

	ch.eachDeclaredWidget(func(widget *abi.Widget) {
		for _, src := range widget.Sources {
			ch.query(ctx, src, pos)
		}

		if expr, is := widget.Params["ok"].(string); is {
			ch.cel(expr, widget.Kind+" ok", pos)
		}

		if expr, is := widget.Params["query"].(string); is {
			ch.logs(ctx, expr, pos)
		}
	})
}

// querySource parses the source a Starlark value carries (nil when none).
func (ch *checker) querySource(ctx context.Context, v starlark.Value, pos abi.Position) {
	if src := sourceOf(v); src != nil {
		ch.query(ctx, src, pos)
	}
}

// sourceOf reads a source out of a Starlark value (nil when none).
func sourceOf(v starlark.Value) *abi.Source {
	if builtins.IsNone(v) {
		return nil
	}

	if src, ok := builtins.AsPayload[*abi.Source](v); ok {
		return src
	}

	return nil
}

func (ch *checker) query(ctx context.Context, src *abi.Source, pos abi.Position) {
	switch src.Kind {
	case abi.SrcMetric:
		if _, err := metricsql.Parse(src.Expr); err != nil {
			ch.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("MetricsQL: %v", err), "expr", src.Expr)
		}
	case abi.SrcCEL:
		if err := validSourceCEL(src.Expr); err != nil {
			ch.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("CEL: %v", err), "expr", src.Expr)
		}
	case abi.SrcLogCounts:
		ch.logs(ctx, src.Expr, pos)
	}
}

// cel reports an invalid CEL expression; where names its place.
func (ch *checker) cel(expr, where string, pos abi.Position) {
	if err := validCEL(expr); err != nil {
		ch.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("%s: %v", where, err), "expr", expr)
	}
}

// logs asks VictoriaLogs about a LogsQL query. Its refusal is the
// diagnostic (error, the instance's own message); an instance that cannot
// answer, or none at all, leaves the query unchecked — a warning that
// names the cause, never a silent pass: a publish refuses on it, the
// editor and the CLI show it.
func (ch *checker) logs(ctx context.Context, expr string, pos abi.Position) {
	if expr == "" {
		ch.add(SevError, CodeQueryInvalid, pos.File, spos(pos), "logs query: empty query", "expr", expr)

		return
	}

	validator := ch.in.LogsQL
	if validator == nil {
		validator = NoLogsQL{}
	}

	err := validator.ValidateLogsQL(ctx, expr)

	var (
		invalid     LogsQLInvalidError
		unreachable LogsQLUnreachableError
	)

	switch {
	case err == nil:
	case errors.As(err, &invalid):
		ch.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("logs query: %v", err), "expr", expr)
	case errors.As(err, &unreachable):
		ch.add(SevWarning, CodeQueryInvalid, pos.File, spos(pos),
			fmt.Sprintf("logs query was not validated: %v", err), "expr", expr, UncheckedParam, UncheckedUnreachable)
	case errors.Is(err, ErrLogsQLUnset):
		ch.add(SevWarning, CodeQueryInvalid, pos.File, spos(pos),
			"logs query was not validated: no VictoriaLogs is configured", "expr", expr, UncheckedParam, UncheckedUnset)
	default:
		ch.add(SevWarning, CodeQueryInvalid, pos.File, spos(pos),
			fmt.Sprintf("logs query was not validated: %v", err), "expr", expr, UncheckedParam, UncheckedUnreachable)
	}
}

// ast runs the structural checks over the package's files.
func (ch *checker) ast() {
	objs := ch.definitions()
	ch.nameKeyMismatch(objs)

	reach := newReach(ch, objs)
	passed := reach.throughTest()
	reach.throughStandReturns()

	entries := ch.keyedOf()
	for _, test := range ch.in.PackageTests {
		if test != ch.in.Test {
			entries = append(entries, ownKeys(test)...)
		}
	}

	// The package's other tests return their own objects from stands whose
	// composition the syntax walk cannot follow; their keys are no
	// declarations of this test and are not checked as such.
	for _, stand := range ch.in.PackageStands {
		entries = append(entries, standKeys(stand)...)
	}

	reach.throughEvaluatedKeys(entries)

	ch.references(objs, reach)
	ch.passedTwice(objs, passed)

	ch.params(objs)
}

// definitions collects `NAME = kind("key", ...)` of every file: a global
// name and the keyed object it holds.
func (ch *checker) definitions() map[string]*object {
	objs := map[string]*object{}

	for file, src := range ch.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue // the host reports syntax errors
		}

		syntax.Walk(tree, func(n syntax.Node) bool {
			if name, obj, ok := definition(n, file); ok {
				objs[name] = obj
			}

			return true
		})
	}

	return objs
}

// definition reads an assignment NAME = kind("key", ...).
func definition(n syntax.Node, file string) (string, *object, bool) {
	assign, isAssign := n.(*syntax.AssignStmt)
	if !isAssign || assign.Op != syntax.EQ {
		return "", nil, false
	}

	name, isIdent := assign.LHS.(*syntax.Ident)
	if !isIdent {
		return "", nil, false
	}

	call, isCall := assign.RHS.(*syntax.CallExpr)
	if !isCall {
		return "", nil, false
	}

	typ, key, hasKey := constructorOf(call)
	if !hasKey {
		return "", nil, false
	}

	return name.Name, &object{typ: typ, key: key, name: name.Name, file: file, pos: start(assign), call: call}, true
}

// nameKeyMismatch warns that a variable is not named assign its key.
func (ch *checker) nameKeyMismatch(objs map[string]*object) {
	for _, o := range objs {
		if o.name != o.key && !prefixed(o.name, o.key) {
			ch.add(SevWarning, CodeNameKeyMismatch, o.file, o.pos,
				fmt.Sprintf("variable %s is the %s with key %q: name it after the key "+
					"(a kind prefix is fine, s_load for load)", o.name, o.typ, o.key),
				"kind", o.typ, "name", o.name, "key", o.key)
		}
	}
}

// reach is the set of objects reachable from test(...) and stand's return
// list, with the queue of those not yet expanded. A reference from inside
// another call (a link, a role's disks) does not count: what stand does
// not return is not deployed.
type reach struct {
	checker   *checker
	objs      map[string]*object
	reachable map[string]bool
	queue     []*object
}

func newReach(ch *checker, objs map[string]*object) *reach {
	return &reach{checker: ch, objs: objs, reachable: map[string]bool{}}
}

// enqueue marks an object reachable and queues it once.
func (r *reach) enqueue(name string) bool {
	if obj, ok := r.objs[name]; ok && !r.reachable[name] {
		r.reachable[name] = true
		r.queue = append(r.queue, obj)
	}

	return true
}

// drain expands every queued object: the names inside its call are
// reachable too.
func (r *reach) drain() {
	for len(r.queue) > 0 {
		obj := r.queue[0]
		r.queue = r.queue[1:]

		r.checker.namesIn(obj.call, r.enqueue)
	}
}

// passedKey is a keyed object under its own parameter of one test(...) call:
// the same object may serve several tests of a package.
type passedKey struct {
	file string
	pos  syntax.Position
	name string
}

// throughTest enqueues every name in test(...)'s arguments and counts, per
// test(...) call, the keyed objects passed under their own parameter.
func (r *reach) throughTest() map[passedKey]int {
	passed := map[passedKey]int{}

	r.checker.eachCall(func(call *syntax.CallExpr, file string, callee syntax.Expr, args []syntax.Expr) {
		if !nameIs(callee, "test") {
			return
		}

		for _, arg := range args {
			param := ""

			if kv, isKw := arg.(*syntax.BinaryExpr); isKw && kv.Op == syntax.EQ {
				if identity, isIdent := kv.X.(*syntax.Ident); isIdent {
					param = identity.Name
				}

				arg = kv.Y
			}

			r.passedUnder(arg, param, file, start(call), passed)
		}
	})

	r.drain()

	return passed
}

// passedUnder enqueues every name of an argument and counts the keyed
// objects of the argument's parameter.
func (r *reach) passedUnder(arg syntax.Expr, param, file string, callAt syntax.Position, passed map[passedKey]int) {
	r.checker.eachArg(arg, func(item syntax.Expr) bool {
		identity, isIdent := item.(*syntax.Ident)
		if !isIdent {
			return true
		}

		r.enqueue(identity.Name)

		if obj, isObj := r.objs[identity.Name]; isObj {
			if k, ok := KindOf(obj.typ); ok && k.Param == param {
				passed[passedKey{file, callAt, identity.Name}]++
			}
		}

		return true
	})
}

// throughStandReturns enqueues the elements of every stand's return list:
// the stand's declarations live assign locals of stand.
func (r *reach) throughStandReturns() {
	for file, src := range r.checker.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}

		syntax.Walk(tree, func(n syntax.Node) bool {
			if ret, isReturn := n.(*syntax.ReturnStmt); isReturn {
				r.returnedList(ret.Result)
			}

			return true
		})
	}

	r.drain()
}

// returnedList follows list composition, not arguments of calls inside the
// list: link(db, svc) alone does not return either endpoint.
func (r *reach) returnedList(expr syntax.Expr) {
	switch expr := expr.(type) {
	case *syntax.ParenExpr:
		r.returnedList(expr.X)
	case *syntax.BinaryExpr:
		if expr.Op == syntax.PLUS {
			r.returnedList(expr.X)
			r.returnedList(expr.Y)
		}
	case *syntax.ListExpr:
		for _, item := range expr.List {
			if name, ok := item.(*syntax.Ident); ok {
				r.enqueue(name.Name)
			}
		}
	}
}

// Computed lists can include declarations the syntax walk cannot follow.
// Require the constructor's position too: a matching key in another
// declaration is not proof this object belongs to the test.
func (r *reach) throughEvaluatedKeys(entries []entry) {
	for name, obj := range r.objs {
		call := start(obj.call)
		for _, item := range entries {
			if item.typ == obj.typ && item.key == obj.key &&
				item.pos.File == path.Base(obj.file) && item.pos.Line == int(call.Line) {
				r.enqueue(name)

				break
			}
		}
	}

	r.drain()
}

// references reports every keyed object referenced by name but not reachable.
func (ch *checker) references(objs map[string]*object, reach *reach) {
	referenced := map[string][]syntax.Position{}

	for file, src := range ch.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}

		var visit func(syntax.Node) bool

		visit = func(n syntax.Node) bool {
			switch node := n.(type) {
			case *syntax.AssignStmt:
				if isDefinition(node, objs, file) {
					return false // the definition itself
				}
			case *syntax.DotExpr:
				// An attribute's name (st.db) is no reference to a global.
				syntax.Walk(node.X, visit)

				return false
			case *syntax.Ident:
				if _, isObj := objs[node.Name]; isObj {
					referenced[node.Name] = append(referenced[node.Name], start(node))
				}
			}

			return true
		}
		syntax.Walk(tree, visit)
	}

	for name, poses := range referenced {
		if reach.reachable[name] {
			continue
		}

		ch.notReachable(objs[name], poses[0])
	}
}

// isDefinition reports the assignment that defines an object.
func isDefinition(n syntax.Node, objs map[string]*object, file string) bool {
	assign, isAssign := n.(*syntax.AssignStmt)
	if !isAssign || assign.Op != syntax.EQ {
		return false
	}

	nm, isIdent := assign.LHS.(*syntax.Ident)
	if !isIdent {
		return false
	}

	obj, isObj := objs[nm.Name]

	return isObj && obj.file == file && obj.pos == start(assign)
}

// notReachable reports a referenced object that is neither passed to
// test(...) nor returned by stand.
func (ch *checker) notReachable(obj *object, pos syntax.Position) {
	if k, ok := KindOf(obj.typ); ok && k.Param != "" {
		ch.add(SevError, CodeNotInTest, obj.file, pos,
			fmt.Sprintf("%s %s is referenced but not passed to test.%s", obj.typ, obj.name, k.Param),
			"kind", obj.typ, "name", obj.name, "param", k.Param)

		return
	}

	switch obj.typ {
	case abi.TRole, abi.TService, abi.TJob, abi.TLink:
		ch.add(SevError, CodeNotInTest, obj.file, pos,
			fmt.Sprintf("%s %s is referenced but not returned by stand", obj.typ, obj.name), "kind", obj.typ, "name", obj.name)
	}
}

// passedTwice reports the objects passed to one test(...) more than once.
func (ch *checker) passedTwice(objs map[string]*object, passed map[passedKey]int) {
	for key, count := range passed {
		if count > 1 {
			obj := objs[key.name]
			ch.add(SevError, CodePassedTwice, obj.file, obj.pos,
				fmt.Sprintf("%s %s is passed to test(...) twice", obj.typ, obj.name), "kind", obj.typ, "name", obj.name)
		}
	}
}

// prefixed reports whether a variable name is the key behind a short kind
// prefix (s_load for the step load, in_size for the input size).
func prefixed(name, key string) bool {
	if i := strings.IndexByte(name, '_'); i > 0 && i <= 4 && strings.HasSuffix(name, key) {
		return name[i+1:] == key
	}

	return false
}

// object is a keyed global created by a constructor.
type object struct {
	typ, key, name, file string
	pos                  syntax.Position
	call                 *syntax.CallExpr
}

// constructorOf names the kind and key of `kind("key", ...)` calls.
func constructorOf(call *syntax.CallExpr) (string, string, bool) {
	var name string

	switch visit := call.Fn.(type) {
	case *syntax.Ident:
		name = visit.Name
	case *syntax.DotExpr:
		if base, isIdent := visit.X.(*syntax.Ident); isIdent {
			name = base.Name + "." + visit.Name.Name
		}
	}

	typ, ok := constructorKinds()[name]
	if !ok || len(call.Args) == 0 {
		return "", "", false
	}

	lit, isLit := call.Args[0].(*syntax.Literal)
	if !isLit || lit.Token != syntax.STRING {
		return "", "", false
	}

	s, isStr := lit.Value.(string)

	return typ, s, isStr
}

// constructorKinds is every constructor that creates a keyed object, by
// its call name.
func constructorKinds() map[string]string {
	return map[string]string{
		"step": abi.TStep, "measure": abi.TMeasure, "alert": abi.TAlert, "file": abi.TFile, "failure": abi.TFailure,
		"refusal": abi.TRefusal, "rank": abi.TRank, "column": abi.TColumn, "var": abi.TVar,
		"input.int": abi.TInput, "input.float": abi.TInput, "input.bool": abi.TInput, "input.string": abi.TInput,
		"input.text": abi.TInput, "input.choice": abi.TInput, "input.duration": abi.TInput, "input.size": abi.TInput,
		"role": abi.TRole, "service": abi.TService, "job": abi.TJob,
	}
}

// params checks the keyword arguments of ctx.fail, refuse and fmt against
// the declarations and the locale placeholders.
func (ch *checker) params(objs map[string]*object) {
	for file, src := range ch.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}

		syntax.Walk(tree, func(n syntax.Node) bool {
			if call, isCall := n.(*syntax.CallExpr); isCall && len(call.Args) > 0 {
				ch.checkCall(objs, file, call)
			}

			return true
		})
	}
}

// checkCall checks the keyword arguments of a ctx.fail, refuse or fmt call.
func (ch *checker) checkCall(objs map[string]*object, file string, call *syntax.CallExpr) {
	switch visit := call.Fn.(type) {
	case *syntax.DotExpr:
		if nameIs(visit.X, "ctx") && visit.Name.Name == "fail" {
			ch.checkFail(objs, file, call)
		}
	case *syntax.Ident:
		switch visit.Name {
		case "refuse":
			ch.checkRefuse(objs, file, call)
		case kindFmt:
			ch.checkFmt(file, call)
		}
	}
}

// checkFail compares ctx.fail(failure, ...) with the failure's declared
// parameters.
func (ch *checker) checkFail(objs map[string]*object, file string, call *syntax.CallExpr) {
	nm, isIdent := call.Args[0].(*syntax.Ident)
	if !isIdent {
		return
	}

	obj, isObj := objs[nm.Name]
	if !isObj || obj.typ != abi.TFailure {
		return
	}

	ch.compareParams(file, start(call), "ctx.fail("+obj.name+")", ch.declaredParams(abi.TFailure, obj.key), call)
}

// checkRefuse compares refuse(refusal, ...) with the refusal's declared
// parameters.
func (ch *checker) checkRefuse(objs map[string]*object, file string, call *syntax.CallExpr) {
	nm, isIdent := call.Args[0].(*syntax.Ident)
	if !isIdent {
		return
	}

	obj, isObj := objs[nm.Name]
	if !isObj || obj.typ != abi.TRefusal {
		return
	}

	ch.compareParams(file, start(call), "refuse("+obj.name+")", ch.declaredParams(abi.TRefusal, obj.key), call)
}

// checkFmt compares fmt("key", ...) with the text's placeholders.
func (ch *checker) checkFmt(file string, call *syntax.CallExpr) {
	lit, isLit := call.Args[0].(*syntax.Literal)
	if !isLit || lit.Token != syntax.STRING {
		return
	}

	key, isStr := lit.Value.(string)
	if !isStr {
		return
	}

	ch.compareParams(file, start(call), "fmt(\""+key+"\")", ch.placeholders("texts."+key), call)
}

// declaredParams are the parameters a failure or a refusal declares. The
// sources carry the bodies of the package's other tests too, so the
// declaration is read from whichever test declares it.
func (ch *checker) declaredParams(typ, key string) []string {
	for _, test := range slices.Concat([]*abi.Test{ch.in.Test}, ch.in.PackageTests) {
		if typ == abi.TFailure {
			for _, f := range test.Failures {
				if f.Key == key {
					return f.Params
				}
			}
		}

		for _, r := range test.Refusals {
			if r.Key == key {
				return r.Params
			}
		}
	}

	return nil
}

// placeholders lists the {name} placeholders of a text in every language.
func (ch *checker) placeholders(key string) []string {
	set := map[string]bool{}

	for _, texts := range ch.in.Locales {
		for _, m := range placeholderRe.FindAllStringSubmatch(texts[key], -1) {
			set[m[1]] = true
		}
	}

	return keysOf(set)
}

var placeholderRe = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// callName is a call's callee as written: `step`, `ctx.fail`, `input.int`.
func callName(call *syntax.CallExpr) string {
	switch fn := call.Fn.(type) {
	case *syntax.Ident:
		return fn.Name
	case *syntax.DotExpr:
		if base, isIdent := fn.X.(*syntax.Ident); isIdent {
			return base.Name + "." + fn.Name.Name
		}
	}

	return ""
}

// abiParams are the keyword parameters of a builtin the declarations do
// not describe: ctx.fail's `cause` is the ABI's own, not a placeholder of
// the failure's text.
func abiParams(name string) map[string]bool {
	out := map[string]bool{}

	for _, module := range abi.Default().Modules {
		for _, builtin := range module.Builtins {
			if builtin.Name == name {
				for _, param := range builtin.Params {
					out[param.Name] = true
				}
			}
		}
	}

	return out
}

// compareParams reports a keyword set that differs from the declared one.
func (ch *checker) compareParams(
	file string, pos syntax.Position, where string, declared []string, call *syntax.CallExpr,
) {
	given := map[string]bool{}
	builtinParams := abiParams(callName(call))

	for _, kw := range kwargsOf(call) {
		if kv, isKw := kw.(*syntax.BinaryExpr); isKw {
			if n, isIdent := kv.X.(*syntax.Ident); isIdent && !builtinParams[n.Name] {
				given[n.Name] = true
			}
		}
	}

	var missing []string

	for _, diag := range declared {
		if !given[diag] {
			missing = append(missing, diag)
		}
	}

	extra := keysOf(without(given, declared))

	sort.Strings(missing)

	if len(missing) > 0 || len(extra) > 0 {
		ch.add(SevError, CodeParamsMismatch, file, pos,
			fmt.Sprintf("%s parameters: declared %v, given %v", where, declared, keysOf(given)),
			"missing", strings.Join(missing, ","), "extra", strings.Join(extra, ","))
	}
}

// without is the set without the declared names.
func without(set map[string]bool, declared []string) map[string]bool {
	out := map[string]bool{}

	for name := range set {
		if !slices.Contains(declared, name) {
			out[name] = true
		}
	}

	return out
}

func kwargsOf(call *syntax.CallExpr) []syntax.Expr {
	var out []syntax.Expr

	for _, a := range call.Args {
		if kv, isKw := a.(*syntax.BinaryExpr); isKw && kv.Op == syntax.EQ {
			if _, isName := kv.X.(*syntax.Ident); isName {
				out = append(out, a)
			}
		}
	}

	return out
}

func keysOf(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}

// fields checks every i.x, st.x and env.x access against the declaration.
func (ch *checker) fields() {
	inputs := ch.packageInputs()
	standFields := ch.standFields()

	for file, src := range ch.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}

		syntax.Walk(tree, func(n syntax.Node) bool {
			attr, isDot := n.(*syntax.DotExpr)
			if !isDot {
				return true
			}

			switch {
			case nameIs(attr.X, "i"):
				if !inputs[attr.Name.Name] {
					ch.add(SevError, CodeFieldUnknown, file, start(attr),
						fmt.Sprintf("input %q is not declared (i.%s)", attr.Name.Name, attr.Name.Name),
						"scope", "inputs", "field", attr.Name.Name)
				}
			case nameIs(attr.X, "st"):
				// Without an evaluated stand (a required input keeps the stand
				// for the launch) the declared st.* fields are not known.
				if ch.in.Stand != nil && !standFields[attr.Name.Name] {
					ch.add(SevError, CodeFieldUnknown, file, start(attr),
						fmt.Sprintf("st.%s is not declared by stand (roles, services, jobs, env, machines, links)", attr.Name.Name),
						"scope", "stand", "field", attr.Name.Name)
				}
			case nameIs(attr.X, "env"):
				if !isEnvField(attr.Name.Name) {
					ch.add(SevError, CodeFieldUnknown, file, start(attr),
						fmt.Sprintf("env.%s is not a profile field (provider, profile, region, disk_classes, run_id)", attr.Name.Name),
						"scope", "env", "field", attr.Name.Name)
				}
			}

			return true
		})
	}
}

func (ch *checker) packageInputs() map[string]bool {
	// The sources include every export. A callback may be supplied to a
	// factory, so its owning test is not always visible in the syntax tree.
	// Reject names no export declares; runtime uses the actual test record.
	inputs := map[string]bool{}

	for _, input := range ch.in.Test.Inputs {
		inputs[input.Key] = true
	}

	for _, test := range ch.in.PackageTests {
		for _, input := range test.Inputs {
			inputs[input.Key] = true
		}
	}

	return inputs
}

// isEnvField reports whether env carries the field.
func isEnvField(name string) bool {
	switch name {
	case "provider", "profile", "region", "disk_classes", "run_id", "cpu":
		return true
	}

	return false
}

// eachCall visits every call of every file.
func (ch *checker) eachCall(visit func(call *syntax.CallExpr, file string, callee syntax.Expr, args []syntax.Expr)) {
	for file, src := range ch.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}

		syntax.Walk(tree, func(n syntax.Node) bool {
			if call, isCall := n.(*syntax.CallExpr); isCall {
				visit(call, file, call.Fn, call.Args)
			}

			return true
		})
	}
}

// eachArg walks an argument expression, visiting every name it contains
// (lists, dicts, calls, lambdas).
func (ch *checker) eachArg(expr syntax.Expr, visit func(syntax.Expr) bool) {
	syntax.Walk(expr, func(n syntax.Node) bool {
		if identity, isIdent := n.(*syntax.Ident); isIdent {
			return visit(identity)
		}

		return true
	})
}

// namesIn calls visit with every identifier inside an expression.
func (ch *checker) namesIn(expr syntax.Expr, visit func(name string) bool) {
	syntax.Walk(expr, func(n syntax.Node) bool {
		if identity, isIdent := n.(*syntax.Ident); isIdent {
			return visit(identity.Name)
		}

		return true
	})
}

// parse parses a package file with the platform's dialect; a syntax
// error yields no tree (the host reports it).
func parse(file, src string) (*syntax.File, error) {
	tree, err := Dialect().Parse(file, src, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	return tree, nil
}

// dialect is the Starlark every package file is written in (the host's).
// Dialect is the Starlark every package file is written in (the host's):
// sets, while loops and top-level control flow on, global reassignment off.
func Dialect() *syntax.FileOptions {
	return &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}
}

// start is a node's start position.
func start(n syntax.Node) syntax.Position {
	s, _ := n.Span()

	return s
}

func nameIs(item syntax.Expr, name string) bool {
	n, ok := item.(*syntax.Ident)

	return ok && n.Name == name
}

// mounts requires every mount of a service or a job to name a disk of the
// role it runs on: the host side of a mount is the platform's own record of
// that disk, never a path the package wrote.
func (ch *checker) mounts() {
	if ch.in.Stand == nil {
		return
	}

	check := func(what, key string, pos abi.Position, selector *abi.Selector, mounts map[string]string) {
		if len(mounts) == 0 || selector == nil || selector.Role == nil {
			return
		}

		disks := map[string]bool{}
		for _, disk := range selector.Role.Disks {
			disks[disk.Key] = true
		}

		for _, target := range slices.Sorted(maps.Keys(mounts)) {
			diskKey, _, _ := strings.Cut(mounts[target], "/")
			if !disks[diskKey] {
				ch.add(SevError, CodeMountDisk, pos.File, spos(pos),
					fmt.Sprintf("%s %q mounts %q from disk %q: role %q has no such disk",
						what, key, target, diskKey, selector.Role.Key),
					"kind", what, "key", key, "disk", diskKey)
			}
		}
	}

	for _, svc := range ch.in.Stand.Services {
		check("service", svc.Key, svc.Pos, svc.On, svc.Mounts)
	}

	for _, job := range ch.in.Stand.Jobs {
		check("job", job.Key, job.Pos, job.On, job.Mounts)
	}

	ch.mountOverlap()
}

// tlsGroups requires a node in every TLS group of the stands: the group's
// authority is made on a node's machine, so a group of clients alone would
// fail at deploy, after the machines exist.
func (ch *checker) tlsGroups() {
	for _, stand := range append([]*abi.Stand{ch.in.Stand}, ch.in.PackageStands...) {
		if stand == nil {
			continue
		}

		nodes := map[string]bool{}

		for _, svc := range stand.Services {
			if !svc.TLS.IsZero() && svc.TLS.User == "" {
				nodes[svc.TLS.Group] = true
			}
		}

		for _, job := range stand.Jobs {
			if !job.TLS.IsZero() && job.TLS.User == "" {
				nodes[job.TLS.Group] = true
			}
		}

		name := func(what, key string, pos abi.Position, member abi.TLS) {
			if member.IsZero() || member.User == "" || nodes[member.Group] {
				return
			}

			ch.add(SevError, CodeTLSGroup, pos.File, spos(pos),
				fmt.Sprintf("%s %q is a client of TLS group %q that has no node", what, key, member.Group),
				"kind", what, "name", key, "group", member.Group)
		}

		for _, svc := range stand.Services {
			name("service", svc.Key, svc.Pos, svc.TLS)
		}

		for _, job := range stand.Jobs {
			name("job", job.Key, job.Pos, job.TLS)
		}
	}
}

// mountOverlap names mounts of one role that nest: a mount is a leaf.
func (ch *checker) mountOverlap() {
	byRole := map[string][]string{}

	note := func(role, source string) { byRole[role] = append(byRole[role], source) }

	for _, svc := range ch.in.Stand.Services {
		if svc.On != nil && svc.On.Role != nil {
			for _, source := range svc.Mounts {
				note(svc.On.Role.Key, source)
			}
		}
	}

	for _, job := range ch.in.Stand.Jobs {
		if job.On != nil && job.On.Role != nil {
			for _, source := range job.Mounts {
				note(job.On.Role.Key, source)
			}
		}
	}

	pos := abi.Position{}
	if len(ch.in.Stand.Services) > 0 {
		pos = ch.in.Stand.Services[0].Pos
	}

	for role, sources := range byRole {
		sorted := slices.Sorted(slices.Values(sources))
		for i, a := range sorted {
			for _, b := range sorted[i+1:] {
				if strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
					ch.add(SevError, CodeMountOverlap, pos.File, spos(pos),
						fmt.Sprintf("role %q mounts %q and %q: a mount is a leaf, none under another", role, a, b),
						"role", role, "mount", a, "under", b)
				}
			}
		}
	}
}
