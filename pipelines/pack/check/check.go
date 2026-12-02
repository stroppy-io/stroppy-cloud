// Package check is the publication checks of §7.3 (and the editor's live
// diagnostics): keys, references, translations, expressions, parameters and
// fields of a test, over its evaluated declaration and the AST of its files.
package check

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/VictoriaMetrics/metricsql"
	"go.starlark.net/syntax"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// Severities.
const (
	SevError   = "error"
	SevWarning = "warning"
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
	CodePauseInRelease  = "pause_in_release"
	CodeEvalFailed      = "evaluation_failed"
	CodeTestFailed      = "test_failed"
	CodeNoTest          = "no_test"
	CodeLocaleInvalid   = "locale_invalid"
	CodeCountUnknown    = "count_unknown"
)

// Codes is every check code.
var Codes = []string{
	CodeKeyInvalid, CodeKeyDuplicate, CodeKeyReserved, CodeNotInTest, CodePassedTwice, CodeNameKeyMismatch,
	CodeTextMissing, CodeQueryInvalid, CodeParamsMismatch, CodeFieldUnknown, CodePauseInRelease,
	CodeEvalFailed, CodeTestFailed, CodeNoTest, CodeLocaleInvalid, CodeCountUnknown,
}

// Sort orders diagnostics by file and position (stable).
func Sort(diags []Diagnostic) []Diagnostic {
	sort.SliceStable(diags, func(i, j int) bool {
		if diags[i].File != diags[j].File {
			return diags[i].File < diags[j].File
		}
		if diags[i].Line != diags[j].Line {
			return diags[i].Line < diags[j].Line
		}
		return diags[i].Col < diags[j].Col
	})
	return diags
}

// HasErrors reports whether any diagnostic is an error.
func HasErrors(diags []Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == SevError {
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

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s", d.File, d.Line, d.Col, d.Code, d.Message)
}

// Input is what the checks read: the evaluated test, the sources of the
// package's files (path -> Starlark), the locales (lang -> key -> text),
// the stand on default inputs (for st.* fields), and whether the version
// being published is a pre-release.
type Input struct {
	Test       *abi.Test
	Sources    map[string]string
	Locales    map[string]map[string]string
	Stand      *abi.Stand
	PreRelease bool
}

// kind is a class of keyed objects and the test parameter they are passed in.
type kind struct {
	param string // test(...) parameter: steps, measures, ...
	text  string // locale prefix
}

// kinds by object type name.
var kinds = map[string]kind{
	abi.TInput:   {param: "inputs", text: "inputs"},
	abi.TStep:    {param: "steps", text: "steps"},
	abi.TMeasure: {param: "measures", text: "measures"},
	abi.TAlert:   {param: "alerts", text: "alerts"},
	abi.TFile:    {param: "files", text: "files"},
	abi.TFailure: {param: "failures", text: "failures"},
	abi.TRefusal: {param: "refusals", text: "refusals"},
	abi.TRank:    {param: "ranks", text: "ranks"},
	abi.TColumn:  {param: "pages", text: "columns"},
	abi.TVar:     {param: "pages", text: "vars"},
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
func Run(in Input) []Diagnostic {
	c := &checker{in: in, seen: map[string]string{}, diags: map[string]bool{}}
	c.keys()
	c.texts()
	c.queries()
	c.pause()
	c.ast()
	c.fields()
	return c.sorted()
}

type checker struct {
	in    Input
	seen  map[string]string // kind/key -> file of first definition
	diags map[string]bool
	out   []Diagnostic
}

func (c *checker) add(sev, code, file string, pos syntax.Position, msg string, kv ...string) {
	d := Diagnostic{Severity: sev, Code: code, File: file, Line: int(pos.Line), Col: int(pos.Col), Message: msg}
	if len(kv) > 1 {
		d.Params = map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			d.Params[kv[i]] = kv[i+1]
		}
	}
	if c.diags[d.String()] {
		return
	}
	c.diags[d.String()] = true
	c.out = append(c.out, d)
}

func (c *checker) sorted() []Diagnostic {
	sort.SliceStable(c.out, func(i, j int) bool {
		if c.out[i].File != c.out[j].File {
			return c.out[i].File < c.out[j].File
		}
		if c.out[i].Line != c.out[j].Line {
			return c.out[i].Line < c.out[j].Line
		}
		return c.out[i].Col < c.out[j].Col
	})
	return c.out
}

// keys checks the shape and uniqueness of every keyed object's key.
func (c *checker) keys() {
	t := c.in.Test
	type entry struct {
		typ, key string
		pos      abi.Position
	}
	var entries []entry
	add := func(typ, key string, pos abi.Position) { entries = append(entries, entry{typ, key, pos}) }
	for _, x := range t.Inputs {
		add(abi.TInput, x.Key, x.Pos)
	}
	for _, x := range t.Steps {
		add(abi.TStep, x.Key, x.Pos)
	}
	for _, x := range t.Measures {
		add(abi.TMeasure, x.Key, x.Pos)
	}
	for _, x := range t.Alerts {
		add(abi.TAlert, x.Key, x.Pos)
	}
	for _, x := range t.Files {
		add(abi.TFile, x.Key, x.Pos)
	}
	for _, x := range t.Failures {
		add(abi.TFailure, x.Key, x.Pos)
	}
	for _, x := range t.Refusals {
		add(abi.TRefusal, x.Key, x.Pos)
	}
	for _, x := range t.Ranks {
		add(abi.TRank, x.Key, x.Pos)
	}
	if in := t.Input(t.Key); in != nil {
		c.add(SevError, CodeKeyInvalid, t.Pos.File, spos(t.Pos), fmt.Sprintf("test key %q is also an input key", t.Key))
	}
	add(abi.TTest, t.Key, t.Pos)
	if c.in.Stand != nil {
		for _, r := range c.in.Stand.Roles {
			add(abi.TRole, r.Key, r.Pos)
		}
		for _, s := range c.in.Stand.Services {
			add(abi.TService, s.Key, s.Pos)
		}
		for _, j := range c.in.Stand.Jobs {
			add(abi.TJob, j.Key, j.Pos)
		}
	}
	pages, err := decl.Effective(t)
	if err == nil {
		for surface, w := range pages {
			if decl.IsDefault(t, surface) {
				continue
			}
			walkWidgets(w, func(w *abi.Widget) {
				if w.Key != "" {
					switch w.Kind {
					case "column":
						add(abi.TColumn, w.Key, t.Pos)
					case "var":
						add(abi.TVar, w.Key, t.Pos)
					case "section":
						add("section", w.Key, t.Pos)
					case "fmt":
						add("text", w.Key, t.Pos)
					}
				}
			})
		}
	}
	for _, r := range t.Rules {
		add("rule", r.Key, t.Pos)
	}
	for _, e := range entries {
		id := e.typ + "/" + e.key
		if !keyRe.MatchString(e.key) {
			c.add(SevError, CodeKeyInvalid, e.pos.File, spos(e.pos), fmt.Sprintf("%s key %q must match %s", e.typ, e.key, abi.KeyPattern), "kind", e.typ, "key", e.key)
		}
		if isReserved(e.typ, e.key) {
			c.add(SevError, CodeKeyReserved, e.pos.File, spos(e.pos), fmt.Sprintf("%s key %q is reserved for the stand (env, machines, links)", e.typ, e.key), "kind", e.typ, "key", e.key)
		}
		if first, dup := c.seen[id]; dup {
			c.add(SevError, CodeKeyDuplicate, e.pos.File, spos(e.pos), fmt.Sprintf("%s key %q is already declared at %s", e.typ, e.key, first), "kind", e.typ, "key", e.key, "first", first)
			continue
		}
		c.seen[id] = fmt.Sprintf("%s:%d", e.pos.File, e.pos.Line)
	}
}

func isReserved(typ, key string) bool {
	switch typ {
	case abi.TRole, abi.TService, abi.TJob:
		for _, r := range abi.Reserved {
			if r == key {
				return true
			}
		}
	}
	return false
}

func spos(p abi.Position) syntax.Position {
	return sposNarrow(p.Line, p.Col)
}

// textKinds are the keyed kinds whose texts must exist; the test itself
// and rules too.
func (c *checker) texts() {
	t := c.in.Test
	require := func(key, file string, pos abi.Position) {
		for _, lang := range c.langs() {
			if _, ok := c.in.Locales[lang][key]; !ok {
				c.add(SevError, CodeTextMissing, file, spos(pos), fmt.Sprintf("no %s text for %q", lang, key), "lang", lang, "key", key)
			}
		}
	}
	require("tests."+t.Key, t.Pos.File, t.Pos)
	for _, x := range t.Inputs {
		require("inputs."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Steps {
		require("steps."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Measures {
		require("measures."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Alerts {
		require("alerts."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Files {
		require("files."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Failures {
		require("failures."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Refusals {
		require("refusals."+x.Key, x.Pos.File, x.Pos)
	}
	for _, x := range t.Ranks {
		require("ranks."+x.Key, x.Pos.File, x.Pos)
	}
	for _, r := range t.Rules {
		require("rules."+r.Key, t.Pos.File, t.Pos)
	}
	for _, id := range c.sortedIDs() {
		typ, key, _ := strings.Cut(id, "/")
		k, ok := kinds[typ]
		if !ok || typ == abi.TInput {
			continue
		}
		require(k.text+"."+key, t.Pos.File, t.Pos)
	}
	pages, err := decl.Effective(t)
	if err != nil {
		return
	}
	for surface, w := range pages {
		if decl.IsDefault(t, surface) {
			continue
		}
		walkWidgets(w, func(w *abi.Widget) {
			switch w.Kind {
			case "section":
				require("sections."+w.Key, t.Pos.File, t.Pos)
			case "fmt", "text":
				require("texts."+w.Key, t.Pos.File, t.Pos)
			}
		})
	}
}

// sortedIDs lists the seen keys of widget kinds (columns, vars).
func (c *checker) sortedIDs() []string {
	var out []string
	for id := range c.seen {
		if strings.HasPrefix(id, abi.TColumn+"/") || strings.HasPrefix(id, abi.TVar+"/") {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (c *checker) langs() []string {
	var out []string
	for lang := range c.in.Locales {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

func walkWidgets(w *abi.Widget, fn func(*abi.Widget)) {
	if w == nil {
		return
	}
	fn(w)
	for _, ch := range w.Children {
		walkWidgets(ch, fn)
	}
	for _, tb := range w.Tabs {
		walkWidgets(tb.Widget, fn)
	}
}

// queries parses every MetricsQL, CEL and LogsQL expression.
func (c *checker) queries() {
	t := c.in.Test
	for _, m := range t.Measures {
		if src := sourceOf(m.Series); src != nil {
			c.query(src, m.Pos)
		}
	}
	for _, s := range t.Steps {
		if s.Progress != nil {
			for _, v := range []starlark.Value{s.Progress.Ratio, s.Progress.Activities} {
				if src := sourceOf(v); src != nil {
					c.query(src, s.Pos)
				}
			}
		}
	}
	for _, r := range t.Rules {
		if err := validCEL(r.Expr); err != nil {
			c.add(SevError, CodeQueryInvalid, t.Pos.File, spos(t.Pos), fmt.Sprintf("rule %q: %v", r.Key, err), "expr", r.Expr)
		}
	}
	for _, in := range t.Inputs {
		if in.When != "" {
			if err := validCEL(in.When); err != nil {
				c.add(SevError, CodeQueryInvalid, in.Pos.File, spos(in.Pos), fmt.Sprintf("input %q when: %v", in.Key, err), "expr", in.When)
			}
		}
	}
	pages, err := decl.Effective(t)
	if err != nil {
		return
	}
	for _, w := range pages {
		walkWidgets(w, func(w *abi.Widget) {
			for _, src := range w.Sources {
				c.query(src, t.Pos)
			}
			if ok, okk := w.Params["ok"]; okk {
				if expr, is := ok.(string); is {
					if err := validCEL(expr); err != nil {
						c.add(SevError, CodeQueryInvalid, t.Pos.File, spos(t.Pos), fmt.Sprintf("%s ok: %v", w.Kind, err), "expr", expr)
					}
				}
			}
			if q, ok := w.Params["query"]; ok {
				if expr, is := q.(string); is {
					if err := validLogsQL(expr); err != nil {
						c.add(SevError, CodeQueryInvalid, t.Pos.File, spos(t.Pos), fmt.Sprintf("logs query: %v", err), "expr", expr)
					}
				}
			}
		})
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

func (c *checker) query(src *abi.Source, pos abi.Position) {
	switch src.Kind {
	case abi.SrcMetric:
		if _, err := metricsql.Parse(src.Expr); err != nil {
			c.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("MetricsQL: %v", err), "expr", src.Expr)
		}
	case abi.SrcCEL:
		if err := validCEL(src.Expr); err != nil {
			c.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("CEL: %v", err), "expr", src.Expr)
		}
	case abi.SrcLogCounts:
		if err := validLogsQL(src.Expr); err != nil {
			c.add(SevError, CodeQueryInvalid, pos.File, spos(pos), fmt.Sprintf("LogsQL: %v", err), "expr", src.Expr)
		}
	}
}

// pause forbids ctx.pause in a release.
func (c *checker) pause() {
	if c.in.PreRelease {
		return
	}
	c.eachCall(func(call *syntax.CallExpr, file string, fn syntax.Expr, args []syntax.Expr) {
		if attr, ok := fn.(*syntax.DotExpr); ok && nameIs(attr.X, "ctx") && attr.Name.Name == "pause" {
			c.add(SevError, CodePauseInRelease, file, start(call), "ctx.pause is allowed in a pre-release only (X.Y.Z-rc.N)")
		}
	})
}

// ast runs the structural checks over the package's files.
func (c *checker) ast() {
	objs := map[string]*object{} // global name -> object
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue // the host reports syntax errors
		}
		// Definitions: NAME = kind("key", ...).
		syntax.Walk(tree, func(n syntax.Node) bool {
			as, ok := n.(*syntax.AssignStmt)
			if !ok || as.Op != syntax.EQ {
				return true
			}
			name, ok := as.LHS.(*syntax.Ident)
			if !ok {
				return true
			}
			call, ok := as.RHS.(*syntax.CallExpr)
			if !ok {
				return true
			}
			if typ, key, hasKey := constructorOf(call); hasKey {
				objs[name.Name] = &object{typ: typ, key: key, name: name.Name, file: file, pos: start(as), call: call}
			}
			return true
		})
	}
	// Name/key mismatch is a lint warning.
	for _, o := range objs {
		if o.name != o.key && !prefixed(o.name, o.key) {
			c.add(SevWarning, CodeNameKeyMismatch, o.file, o.pos, fmt.Sprintf("variable %s is the %s with key %q: name it as the key", o.name, o.typ, o.key), "name", o.name, "key", o.key)
		}
	}
	// Reachable objects: passed to test(...), or referenced by a reachable
	// object's arguments, by stand's return list, or by a link/host call.
	reachable := map[string]bool{}
	var queue []*object
	enqueue := func(name string) bool {
		if o, ok := objs[name]; ok && !reachable[name] {
			reachable[name] = true
			queue = append(queue, o)
		}
		return true
	}
	passed := map[string]int{}
	c.eachCall(func(call *syntax.CallExpr, file string, fn syntax.Expr, args []syntax.Expr) {
		if !nameIs(fn, "test") {
			return
		}
		for _, arg := range args {
			param := ""
			if kv, ok := arg.(*syntax.BinaryExpr); ok && kv.Op == syntax.EQ {
				if id, ok := kv.X.(*syntax.Ident); ok {
					param = id.Name
				}
				arg = kv.Y
			}
			c.eachArg(arg, func(e syntax.Expr) bool {
				id, ok := e.(*syntax.Ident)
				if !ok {
					return true
				}
				enqueue(id.Name)
				if o, isObj := objs[id.Name]; isObj && kinds[o.typ].param == param {
					passed[id.Name]++
				}
				return true
			})
		}
	})
	for len(queue) > 0 {
		o := queue[0]
		queue = queue[1:]
		c.eachArg(o.call, func(e syntax.Expr) bool {
			if n, ok := e.(*syntax.Ident); ok {
				enqueue(n.Name)
			}
			return false
		})
	}
	// Objects that are elements of stand's return list are reachable:
	// the stand's declarations live as locals of stand. A reference from
	// inside another call (a link, a role's disks) does not count: what
	// stand does not return is not deployed.
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree, func(n syntax.Node) bool {
			if st, ok := n.(*syntax.ReturnStmt); ok {
				if lst, ok := st.Result.(*syntax.ListExpr); ok {
					for _, e := range lst.List {
						if id, ok := e.(*syntax.Ident); ok {
							enqueue(id.Name)
						}
					}
				}
			}
			return true
		})
	}
	for len(queue) > 0 {
		o := queue[0]
		queue = queue[1:]
		c.namesIn(o.call, enqueue)
	}
	// References: every other use of an object's name anywhere.
	referenced := map[string][]syntax.Position{}
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree, func(n syntax.Node) bool {
			if as, ok := n.(*syntax.AssignStmt); ok && as.Op == syntax.EQ {
				if nm, ok := as.LHS.(*syntax.Ident); ok {
					if o, isObj := objs[nm.Name]; isObj && o.file == file && o.pos == start(as) {
						return false // the definition itself
					}
				}
			}
			if call, ok := n.(*syntax.CallExpr); ok {
				if n, ok := call.Fn.(*syntax.Ident); ok && n.Name == "test" {
					return true
				}
			}
			if nm, ok := n.(*syntax.Ident); ok {
				if _, isObj := objs[nm.Name]; isObj {
					referenced[nm.Name] = append(referenced[nm.Name], start(nm))
				}
			}
			return true
		})
	}
	for name, poses := range referenced {
		o := objs[name]
		if reachable[name] {
			continue
		}
		if k, ok := kinds[o.typ]; ok && k.param != "" {
			param := k.param
			c.add(SevError, CodeNotInTest, o.file, poses[0], fmt.Sprintf("%s %s is referenced but not passed to test.%s", o.typ, o.name, param), "kind", o.typ, "name", o.name, "param", param)
		} else if o.typ == abi.TRole || o.typ == abi.TService || o.typ == abi.TJob || o.typ == abi.TLink {
			c.add(SevError, CodeNotInTest, o.file, poses[0], fmt.Sprintf("%s %s is referenced but not returned by stand", o.typ, o.name), "kind", o.typ, "name", o.name)
		}
	}
	for name, n := range passed {
		if n > 1 {
			o := objs[name]
			c.add(SevError, CodePassedTwice, o.file, o.pos, fmt.Sprintf("%s %s is passed to test(...) twice", o.typ, o.name), "kind", o.typ, "name", o.name)
		}
	}
	c.params(objs)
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
func constructorOf(call *syntax.CallExpr) (typ, key string, ok bool) {
	var name string
	switch fn := call.Fn.(type) {
	case *syntax.Ident:
		name = fn.Name
	case *syntax.DotExpr:
		if base, ok := fn.X.(*syntax.Ident); ok {
			name = base.Name + "." + fn.Name.Name
		}
	}
	byName := map[string]string{
		"step": abi.TStep, "measure": abi.TMeasure, "alert": abi.TAlert, "file": abi.TFile, "failure": abi.TFailure,
		"refusal": abi.TRefusal, "rank": abi.TRank, "column": abi.TColumn, "var": abi.TVar,
		"input.int": abi.TInput, "input.float": abi.TInput, "input.bool": abi.TInput, "input.string": abi.TInput, "input.text": abi.TInput,
		"input.choice": abi.TInput, "input.duration": abi.TInput, "input.size": abi.TInput,
		"role": abi.TRole, "service": abi.TService, "job": abi.TJob,
	}
	typ, ok = byName[name]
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

// params checks the keyword arguments of ctx.fail, refuse and fmt against
// the declarations and the locale placeholders.
func (c *checker) params(objs map[string]*object) {
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree, func(n syntax.Node) bool {
			call, ok := n.(*syntax.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			pos := start(call)
			switch fn := call.Fn.(type) {
			case *syntax.DotExpr:
				if nameIs(fn.X, "ctx") && fn.Name.Name == "fail" {
					if nm, ok := call.Args[0].(*syntax.Ident); ok {
						if o, isObj := objs[nm.Name]; isObj && o.typ == abi.TFailure {
							declared := c.declaredParams(abi.TFailure, o.key)
							c.compareParams(file, pos, "ctx.fail("+o.name+")", declared, call)
						}
					}
				}
			case *syntax.Ident:
				switch fn.Name {
				case "refuse":
					if nm, ok := call.Args[0].(*syntax.Ident); ok {
						if o, isObj := objs[nm.Name]; isObj && o.typ == abi.TRefusal {
							declared := c.declaredParams(abi.TRefusal, o.key)
							c.compareParams(file, pos, "refuse("+o.name+")", declared, call)
						}
					}
				case "fmt":
					if lit, ok := call.Args[0].(*syntax.Literal); ok && lit.Token == syntax.STRING {
						key, isStr := lit.Value.(string)
						if !isStr {
							return true
						}
						want := c.placeholders("texts." + key)
						c.compareParams(file, pos, "fmt(\""+key+"\")", want, call)
					}
				}
			}
			return true
		})
	}
}

func (c *checker) declaredParams(typ, key string) []string {
	t := c.in.Test
	if typ == abi.TFailure {
		for _, f := range t.Failures {
			if f.Key == key {
				return f.Params
			}
		}
	}
	for _, r := range t.Refusals {
		if r.Key == key {
			return r.Params
		}
	}
	return nil
}

// placeholders lists the {name} placeholders of a text in every language.
func (c *checker) placeholders(key string) []string {
	set := map[string]bool{}
	for _, texts := range c.in.Locales {
		for _, m := range placeholderRe.FindAllStringSubmatch(texts[key], -1) {
			set[m[1]] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var placeholderRe = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// compareParams reports a keyword set that differs from the declared one.
func (c *checker) compareParams(file string, pos syntax.Position, where string, declared []string, call *syntax.CallExpr) {
	given := map[string]bool{}
	for _, kw := range kwargsOf(call) {
		if kv, ok := kw.(*syntax.BinaryExpr); ok {
			if n, ok := kv.X.(*syntax.Ident); ok {
				given[n.Name] = true
			}
		}
	}
	var missing, extra []string
	for _, d := range declared {
		if !given[d] {
			missing = append(missing, d)
		}
	}
	for g := range given {
		found := false
		for _, d := range declared {
			if d == g {
				found = true
			}
		}
		if !found {
			extra = append(extra, g)
		}
	}
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		c.add(SevError, CodeParamsMismatch, file, pos, fmt.Sprintf("%s parameters: declared %v, given %v", where, declared, keysOf(given)), "missing", strings.Join(missing, ","), "extra", strings.Join(extra, ","))
	}
}

func kwargsOf(call *syntax.CallExpr) []syntax.Expr {
	var out []syntax.Expr
	for _, a := range call.Args {
		if kv, ok := a.(*syntax.BinaryExpr); ok && kv.Op == syntax.EQ {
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
func (c *checker) fields() {
	t := c.in.Test
	standKeys := map[string]bool{}
	if c.in.Stand != nil {
		for _, k := range c.in.Stand.Keys() {
			standKeys[k] = true
		}
	}
	for _, r := range abi.Reserved {
		standKeys[r] = true
	}
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree, func(n syntax.Node) bool {
			attr, ok := n.(*syntax.DotExpr)
			if !ok {
				return true
			}
			switch {
			case nameIs(attr.X, "i"):
				if t.Input(attr.Name.Name) == nil {
					c.add(SevError, CodeFieldUnknown, file, start(attr), fmt.Sprintf("input %q is not declared (i.%s)", attr.Name.Name, attr.Name.Name), "field", attr.Name.Name)
				}
			case nameIs(attr.X, "st"):
				if !standKeys[attr.Name.Name] {
					c.add(SevError, CodeFieldUnknown, file, start(attr), fmt.Sprintf("st.%s is not declared by stand (roles, services, jobs, env, machines, links)", attr.Name.Name), "field", attr.Name.Name)
				}
			case nameIs(attr.X, "env"):
				if !envFields[attr.Name.Name] {
					c.add(SevError, CodeFieldUnknown, file, start(attr), fmt.Sprintf("env.%s is not a profile field (provider, profile, region, disk_classes)", attr.Name.Name), "field", attr.Name.Name)
				}
			}
			return true
		})
	}
}

var envFields = map[string]bool{"provider": true, "profile": true, "region": true, "disk_classes": true}

// eachCall visits every call of every file.
func (c *checker) eachCall(fn func(call *syntax.CallExpr, file string, callee syntax.Expr, args []syntax.Expr)) {
	for file, src := range c.in.Sources {
		tree, err := parse(file, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree, func(n syntax.Node) bool {
			if call, ok := n.(*syntax.CallExpr); ok {
				fn(call, file, call.Fn, call.Args)
			}
			return true
		})
	}
}

// eachArg walks an argument expression, visiting every name it contains
// (lists, dicts, calls, lambdas).
func (c *checker) eachArg(expr syntax.Expr, fn func(syntax.Expr) bool) {
	syntax.Walk(expr, func(n syntax.Node) bool {
		if id, ok := n.(*syntax.Ident); ok {
			return fn(id)
		}
		return true
	})
}

// namesIn calls fn with every identifier inside an expression.
func (c *checker) namesIn(expr syntax.Expr, fn func(name string) bool) {
	syntax.Walk(expr, func(n syntax.Node) bool {
		if id, ok := n.(*syntax.Ident); ok {
			return fn(id.Name)
		}
		return true
	})
}

// parse parses a package file with the platform's dialect; a syntax
// error yields no tree (the host reports it).
func parse(file, src string) (*syntax.File, error) {
	return dialect.Parse(file, src, 0)
}

// dialect is the Starlark every package file is written in (the host's).
var dialect = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}

// start is a node's start position.
func start(n syntax.Node) syntax.Position {
	s, _ := n.Span()
	return s
}

func nameIs(e syntax.Expr, name string) bool {
	n, ok := e.(*syntax.Ident)
	return ok && n.Name == name
}
