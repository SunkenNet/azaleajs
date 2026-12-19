package jsonvalue

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMarshalFloat(t *testing.T) {
	tests := []struct {
		value float64
		want  string
	}{
		{0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{1, "1.0"},
		{-2.5, "-2.5"},
		{0.1, "0.1"},
		{float64(float32(0.1)), "0.10000000149011612"},
		{123456789, "123456789.0"},
		{1e15, "1000000000000000.0"},
		{1.5e15, "1500000000000000.0"},
		{1e16, "1e+16"},
		{1.25e17, "1.25e+17"},
		{1e-5, "0.00001"},
		{1.5e-5, "0.000015"},
		{1e-6, "1e-6"},
		{1.5e-7, "1.5e-7"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
		{5e-324, "5e-324"},
		{math.NaN(), "null"},
		{math.Inf(1), "null"},
	}
	for _, test := range tests {
		got, err := Marshal(test.value)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != test.want {
			t.Errorf("Marshal(%v) = %s, want %s", test.value, got, test.want)
		}
	}
}

func TestMarshalValues(t *testing.T) {
	o := NewObject()
	o.Set("b", int64(1))
	o.Set("a", []any{nil, true, false, uint64(math.MaxUint64), int64(-3)})
	o.Set("b", "replaced")
	o.Set("s", "q\"\\/\b\f\n\r\t\x01\x7fé😀")
	o.Set("e", NewObject())
	got, err := Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"b":"replaced","a":[null,true,false,18446744073709551615,-3],"s":"q\"\\/\b\f\n\r\t\u0001` + "\x7fé😀" + `","e":{}}`
	if string(got) != want {
		t.Errorf("Marshal =\n %s\nwant\n %s", got, want)
	}
	if _, err := Marshal(struct{}{}); err == nil {
		t.Error("Marshal of a struct did not fail")
	}
}

func TestObjectIndex(t *testing.T) {
	o := NewObject()
	for i := range 20 {
		o.Set(string(rune('a'+i)), int64(i))
	}
	o.Set("c", "again")
	if v, _ := o.Get("c"); v != "again" {
		t.Errorf("Get(c) = %v", v)
	}
	if v, _ := o.Get("t"); v != int64(19) {
		t.Errorf("Get(t) = %v", v)
	}
	if o.Has("z") || o.Len() != 20 || o.Keys()[2] != "c" {
		t.Errorf("unexpected object state: %v", o.Keys())
	}
}

func TestUnmarshal(t *testing.T) {
	tests := []struct {
		in   string
		want any
	}{
		{`null`, nil},
		{` true `, true},
		{`0`, int64(0)},
		{`-0`, int64(0)},
		{`-9223372036854775808`, int64(math.MinInt64)},
		{`9223372036854775808`, uint64(1 << 63)},
		{`18446744073709551616`, float64(18446744073709551616)},
		{`1.0`, 1.0},
		{`-0.0`, math.Copysign(0, -1)},
		{`1e2`, 100.0},
		{`1E-2`, 0.01},
		{`"\u00e9\ud83d\ude00\n\/"`, "é😀\n/"},
		{`[1,[2,{}]]`, []any{int64(1), []any{int64(2), NewObject()}}},
		{`[]`, []any{}},
	}
	for _, test := range tests {
		got, err := Unmarshal([]byte(test.in))
		if err != nil {
			t.Errorf("Unmarshal(%s): %v", test.in, err)
			continue
		}
		if !Equal(got, test.want) {
			t.Errorf("Unmarshal(%s) = %#v, want %#v", test.in, got, test.want)
		}
	}

	o, err := Unmarshal([]byte(`{"a":1,"b":2,"a":3}`))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := Marshal(o)
	if string(text) != `{"a":3,"b":2}` {
		t.Errorf("duplicate keys = %s", text)
	}
}

func TestUnmarshalRejects(t *testing.T) {
	inputs := []string{
		``, ` `, `nul`, `tru`, `01`, `1.`, `.5`, `-`, `1e`, `+1`, `1e400`,
		`"abc`, `"\x"`, `"\u12"`, `"\ud800"`, `"\udc00x"`, "\"a\x01\"", "\"\xff\"",
		`[1,]`, `[1 2]`, `{"a"}`, `{"a":1,}`, `{a:1}`, `{"a":1}x`, `[`, `{`, `NaN`, `Infinity`,
	}
	for _, in := range inputs {
		if v, err := Unmarshal([]byte(in)); err == nil {
			t.Errorf("Unmarshal(%q) = %#v, want an error", in, v)
		}
	}
}

func TestUnmarshalDepth(t *testing.T) {
	ok := strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth)
	if _, err := Unmarshal([]byte(ok)); err != nil {
		t.Errorf("depth %d: %v", MaxDepth, err)
	}
	deep := strings.Repeat("[", MaxDepth+1) + strings.Repeat("]", MaxDepth+1)
	if _, err := Unmarshal([]byte(deep)); !errors.Is(err, ErrDepth) {
		t.Errorf("depth %d: %v", MaxDepth+1, err)
	}
	bomb := strings.Repeat(`{"a":`, 1_000_000)
	if _, err := Unmarshal([]byte(bomb)); !errors.Is(err, ErrDepth) {
		t.Errorf("bomb: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	inputs := []string{
		`{"text":"","extra":["Hello ",{"text":"world","color":"#55FF55"}]}`,
		`[1,-2,3.5,1e+16,1e-7,true,null,"x"]`,
		`{"z":{},"a":[]}`,
	}
	for _, in := range inputs {
		v, err := Unmarshal([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		out, err := Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != in {
			t.Errorf("round trip of %s = %s", in, out)
		}
	}
}
