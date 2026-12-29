package builtins

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

func abuiltin(t *testing.T, module, name string) *abi.Builtin {
	t.Helper()
	b, ok := abi.Default().Builtin(module, name)
	require.True(t, ok, module+"."+name)
	return b
}

func TestUnpack(t *testing.T) {
	t.Parallel()
	step := abuiltin(t, abi.ModTest, "step")
	measure := abuiltin(t, abi.ModTest, "measure")
	fn := starlark.NewBuiltin("expected", nil)
	m := NewObject(abi.TSource, "", nil, nil, nil, abi.Position{})
	w := NewObject(abi.TWidget, "", nil, nil, nil, abi.Position{})
	cases := []struct {
		name    string
		b       *abi.Builtin
		args    starlark.Tuple
		kwargs  []starlark.Tuple
		want    map[string]string
		wantErr string
	}{
		{"positional", step, starlark.Tuple{starlark.String("load"), NewDuration(time.Minute)}, nil, map[string]string{"key": `"load"`, "expected": "1m0s"}, ""},
		{"keyword", step, nil, []starlark.Tuple{{starlark.String("key"), starlark.String("warmup")}}, map[string]string{"key": `"warmup"`}, ""},
		{"a quoted default is the value", abuiltin(t, abi.ModTest, "file"), starlark.Tuple{starlark.String("report")}, nil, map[string]string{"kind": `"json"`}, ""},
		{"missing required", step, nil, nil, nil, `step: missing argument for "key"`},
		{"too many", step, starlark.Tuple{starlark.String("a"), NewDuration(time.Second), starlark.None, starlark.None}, nil, nil, "step: got 4 arguments, want at most 3"},
		{"required union is still required", abuiltin(t, abi.ModTest, "input.choice"), starlark.Tuple{starlark.String("v")}, nil, nil, `missing argument for "options"`},
		{"unknown param", step, nil, []starlark.Tuple{{starlark.String("nope"), starlark.None}}, nil, `unexpected keyword argument "nope"`},
		{"duplicate", step, starlark.Tuple{starlark.String("a")}, []starlark.Tuple{{starlark.String("key"), starlark.String("b")}}, nil, `multiple values for parameter "key"`},
		{"duration not a string", step, starlark.Tuple{starlark.String("a"), starlark.String("5m")}, nil, nil, "expected: got string, want duration | fn(i) -> duration | None"},
		{"function as expected", step, starlark.Tuple{starlark.String("a"), fn}, nil, map[string]string{"expected": "expected"}, ""},
		{"enum bad", measure, starlark.Tuple{starlark.String("tps"), starlark.String("reqps"), starlark.String("sideways")}, nil, nil, `"sideways" is not one of "higher" | "lower"`},
		{"enum and ref ok", measure, starlark.Tuple{starlark.String("tps"), starlark.String("reqps"), starlark.String("higher"), m, starlark.None, starlark.NewList([]starlark.Value{starlark.String("tx")})}, nil, map[string]string{"better": `"higher"`, "series": "<source {"}, ""},
		{"ref wrong type", measure, starlark.Tuple{starlark.String("tps"), starlark.String("reqps"), starlark.String("higher"), NewObject(abi.TStep, "x", nil, nil, nil, abi.Position{})}, nil, nil, "series: got step, want source"},
		{"variadic", abuiltin(t, abi.ModUI, "section"), starlark.Tuple{starlark.String("results"), w, w}, nil, map[string]string{"children": "<widget {"}, ""},
		{"kwargs", abuiltin(t, abi.ModUI, "fmt"), starlark.Tuple{starlark.String("subject")}, []starlark.Tuple{{starlark.String("version"), starlark.String("17")}}, map[string]string{"params": "17"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Unpack(tc.b, tc.args, tc.kwargs)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			for name, want := range tc.want {
				require.Contains(t, got[name].String(), want, name)
			}
		})
	}
}

func TestUnpackNested(t *testing.T) {
	t.Parallel()
	role := NewObject(abi.TRole, "db", nil, nil, nil, abi.Position{})
	measure := NewObject(abi.TSource, "m", nil, nil, nil, abi.Position{})
	test := abuiltin(t, abi.ModTest, "test")
	_, err := Unpack(test, starlark.Tuple{starlark.String("a/t"), starlark.String("0.1.0"), starlark.NewList([]starlark.Value{}), starlark.NewBuiltin("stand", nil), starlark.NewBuiltin("run", nil), starlark.NewList([]starlark.Value{role})}, nil)
	require.ErrorContains(t, err, "steps")
	_, err = Unpack(abuiltin(t, abi.ModTest, "rank"), starlark.Tuple{starlark.String("r"), role}, nil)
	require.ErrorContains(t, err, "measure: got role, want measure")
	kv := abuiltin(t, abi.ModUI, "kv")
	_, err = Unpack(kv, starlark.Tuple{starlark.String("x")}, nil)
	require.ErrorContains(t, err, "fields: got string, want dict")
	d := starlark.NewDict(1)
	d.SetKey(starlark.String("a"), starlark.String("5"))
	_, err = Unpack(kv, starlark.Tuple{d}, nil)
	require.ErrorContains(t, err, `fields["a"]`)
	_, err = Unpack(abuiltin(t, abi.ModStand, "service"), starlark.Tuple{starlark.String("s"), role, starlark.String("img")}, []starlark.Tuple{{starlark.String("ports"), starlark.NewList([]starlark.Value{starlark.String("5432")})}})
	require.ErrorContains(t, err, "ports[0]")
	_, err = Unpack(abuiltin(t, abi.ModUI, "tabs"), starlark.Tuple{starlark.Tuple{starlark.String("k")}}, nil)
	require.ErrorContains(t, err, "tabs: tabs: got tuple with 1 elements, want (str, widget)")
	_, err = Unpack(abuiltin(t, abi.ModUI, "chart"), starlark.Tuple{measure, measure}, nil)
	require.NoError(t, err)
}

func TestDuration(t *testing.T) {
	t.Parallel()
	a, b := NewDuration(5*time.Minute), NewDuration(90*time.Second)
	sum, err := a.Binary(syntax.PLUS, b, starlark.Left)
	require.NoError(t, err)
	require.Equal(t, NewDuration(390*time.Second), sum)
	diff, err := a.Binary(syntax.MINUS, b, starlark.Left)
	require.NoError(t, err)
	require.Equal(t, NewDuration(210*time.Second), diff)
	_, err = a.Binary(syntax.PLUS, starlark.String("5m"), starlark.Left)
	require.ErrorContains(t, err, "not a string")
	none, err := a.Binary(syntax.SLASH, b, starlark.Left)
	require.NoError(t, err)
	require.Nil(t, none)
	none, err = a.Binary(syntax.PLUS, b, starlark.Right)
	require.NoError(t, err)
	require.Nil(t, none)
	cmp, err := a.CompareSameType(syntax.GT, b, 0)
	require.NoError(t, err)
	require.True(t, cmp)
	cmp, err = a.CompareSameType(syntax.EQL, NewDuration(5*time.Minute), 0)
	require.NoError(t, err)
	require.True(t, cmp)
	require.Equal(t, "5m0s", a.String())
	require.Equal(t, abi.TDuration, a.Type())
	s, _ := a.Attr("seconds")
	require.Equal(t, "300.0", s.String())
	require.Equal(t, []string{"minutes", "seconds"}, a.AttrNames())
	require.True(t, bool(a.Truth()))
	require.False(t, bool(NewDuration(0).Truth()))
	h, err := a.Hash()
	require.NoError(t, err)
	require.NotZero(t, h)
}

func TestObject(t *testing.T) {
	t.Parallel()
	o := NewObject(abi.TMeasure, "tps", starlark.StringDict{"unit": starlark.String("reqps")}, starlark.StringDict{"value": starlark.None}, &abi.Measure{Key: "tps"}, abi.Position{File: "f", Line: 3})
	require.Equal(t, `<measure "tps">`, o.String())
	require.Equal(t, `"reqps"`, o.Field("unit").String())
	v, err := o.Attr("value")
	require.NoError(t, err)
	require.Equal(t, starlark.None, v)
	require.Equal(t, []string{"unit", "value"}, o.AttrNames())
	require.Equal(t, "tps", o.Key())
	require.Equal(t, &abi.Measure{Key: "tps"}, o.Payload())
	require.Equal(t, 3, o.Pos().Line)
	require.True(t, bool(o.Truth()))
	got, ok := AsObject(o, abi.TMeasure)
	require.True(t, ok)
	require.Same(t, o, got)
	_, ok = AsObject(o, abi.TStep)
	require.False(t, ok)
	list, err := ObjectsOf(starlarTuple(o, o), abi.TMeasure)
	require.NoError(t, err)
	require.Len(t, list, 2)
	_, err = ObjectsOf(starlarTuple(o), abi.TStep)
	require.Error(t, err)
	h1, err := o.Hash()
	require.NoError(t, err)
	h2, err := o.Hash()
	require.NoError(t, err)
	require.Equal(t, h1, h2)
	it := o.Iterate()
	var item starlark.Value
	require.True(t, it.Next(&item))
	require.Equal(t, `("unit", "reqps")`, item.String())
	require.True(t, it.Next(&item))
	require.False(t, it.Next(&item))
	o.SetAttrs(starlark.StringDict{"x": starlark.None})
	require.Contains(t, o.AttrNames(), "x")
	require.Equal(t, "<struct {a}>", NewObject(abi.TStruct, "", starlark.StringDict{"a": starlark.None}, nil, nil, abi.Position{}).String())
}

func starlarTuple(vs ...starlark.Value) starlark.Tuple { return starlark.Tuple(vs) }

func TestConversions(t *testing.T) {
	t.Parallel()
	d := starlark.NewDict(1)
	d.SetKey(starlark.String("a"), starlark.MakeInt(3))
	g, err := Go(d)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"a": int64(3)}, g)
	g, err = Go(starlarTuple(starlarTuple(starlarTuple())))
	require.NoError(t, err)
	require.Equal(t, []any{[]any{[]any{}}}, g)
	_, err = Go(NewDuration(time.Second))
	require.Error(t, err)
	_, err = Go(starlarTuple(NewDuration(time.Second)))
	require.Error(t, err)
	sd := starlark.NewDict(1)
	sd.SetKey(starlark.String("a"), starlark.String("3"))
	m, err := StringDictOf(sd)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"a": "3"}, m)
	_, err = StringDictOf(d)
	require.ErrorContains(t, err, "a: got int, want str")
	_, err = StringDictOf(starlarTuple())
	require.Error(t, err)
	n, ok := Number(starlarTuple(starlarTuple())[0])
	_ = n
	require.False(t, ok)
	n, ok = Number(starlark.MakeInt(7))
	require.True(t, ok)
	require.InDelta(t, 7.0, n, floatEpsilon)
	sl, err := StrList(starlarTuple(starlark.String("a"), starlark.MakeInt(1)))
	require.ErrorContains(t, err, "want str")
	require.Nil(t, sl)
	sl, err = StrList(starlarTuple(starlark.String("a")))
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, sl)
	sl, err = StrList(starlark.None)
	require.NoError(t, err)
	require.Empty(t, sl)
	_, err = StrList(starlark.MakeInt(1))
	require.ErrorContains(t, err, "got int, want list")
}

func TestModule(t *testing.T) {
	t.Parallel()
	reg := abi.Default()
	impls := Impls{Key(abuiltin(t, abi.ModTest, "step")): func(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		key := string(args["key"].(starlark.String))
		return NewObject(abi.TStep, key, nil, nil, &abi.Step{Key: key}, abi.Position{}), nil
	}}
	m, err := Module(reg, impls, abi.ModTest)
	require.NoError(t, err)
	for _, n := range []string{"test", "input", "step", "measure", "minutes"} {
		require.Contains(t, m, n)
	}
	input, ok := AsObject(m["input"], "module")
	require.True(t, ok)
	require.Contains(t, input.AttrNames(), "int")
	_, err = Module(reg, impls, "@nope")
	require.Error(t, err)
	thread := &starlark.Thread{Name: "test"}
	v, err := starlark.Call(thread, m["step"], starlark.Tuple{starlark.String("load")}, nil)
	require.NoError(t, err)
	require.Equal(t, `<step "load">`, v.String())
	_, err = starlark.Call(thread, m["test"], nil, nil)
	require.ErrorContains(t, err, "missing argument")
	stand, err := Module(reg, nil, abi.ModStand)
	require.NoError(t, err)
	_, err = starlark.Call(thread, stand["role"], starlark.Tuple{starlark.String("db")}, nil)
	require.ErrorContains(t, err, "@stand.role is not available here")
	_, err = starlark.Call(thread, m["step"], nil, nil)
	require.ErrorContains(t, err, "missing argument")
	all, err := Modules(reg, nil, abi.ModUI, abi.ModCtx)
	require.NoError(t, err)
	require.Contains(t, all, "pages")
	ctx, ok := AsObject(all["ctx"], abi.TCtx)
	require.True(t, ok)
	wait, ok := AsObject(mustAttr(t, ctx, "wait"), "module")
	require.True(t, ok)
	require.Contains(t, wait.AttrNames(), "tcp")
	require.Contains(t, Doc(abuiltin(t, abi.ModTest, "step")), "-> step")
	pre := Predeclared()
	require.Contains(t, pre, "json")
	require.Contains(t, pre, "struct")
	st, err := starlark.Call(thread, pre["struct"], nil, []starlark.Tuple{{starlark.String("a"), starlark.MakeInt(1)}})
	require.NoError(t, err)
	require.Equal(t, "<struct {a}>", st.String())
	_, err = starlark.Call(thread, pre["struct"], starlark.Tuple{starlark.None}, nil)
	require.Error(t, err)
	dec, err := starlark.Call(thread, mustAttr(t, pre["json"], "decode"), starlark.Tuple{starlark.String(`{"x": 1}`)}, nil)
	require.NoError(t, err)
	require.Equal(t, `{"x": 1}`, dec.String())
}

func mustAttr(t *testing.T, v starlark.Value, name string) starlark.Value {
	t.Helper()
	a, err := v.(starlark.HasAttrs).Attr(name)
	require.NoError(t, err)
	require.NotNil(t, a)
	return a
}

func TestAsDuration(t *testing.T) {
	t.Parallel()
	d, ok := AsDuration(NewDuration(time.Second))
	require.True(t, ok)
	require.Equal(t, time.Second, d)
	_, ok = AsDuration(starlarTuple())
	require.False(t, ok)
	require.True(t, IsNone(nil))
	require.False(t, IsNone(starlarTuple()))
	i, ok := Int(starlark.MakeInt(7))
	require.True(t, ok)
	require.Equal(t, 7, i)
	_, ok = Int(starlark.String("7"))
	require.False(t, ok)
}

func BenchmarkUnpack(b *testing.B) {
	step := abi.Default().Modules[1].Builtins[1]
	args := starlark.Tuple{starlark.String("load"), NewDuration(time.Minute)}
	for b.Loop() {
		if _, err := Unpack(step, args, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkObjectAttr(b *testing.B) {
	o := NewObject(abi.TMeasure, "tps", starlark.StringDict{"unit": starlark.String("reqps")}, nil, nil, abi.Position{})
	for b.Loop() {
		if _, err := o.Attr("unit"); err != nil {
			b.Fatal(err)
		}
	}
}

// floatEpsilon is the tolerance of a float comparison.
const floatEpsilon = 1e-9
