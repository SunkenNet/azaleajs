package jsonc

import (
	"math"
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
)

const commented = `// my opencode setup
{
  "$schema": "https://opencode.ai/config.json", // keep
  /* servers
     I use */
  "mcp": {
    "other": { "type": "local", "command": ["x", "// not a comment"] } // mine
  },
  "theme": "dark"
}
`

func entry() jsonv.Value {
	return jsonv.Obj("type", "local", "command", []jsonv.Value{"/bin/azaleajs", "mcp"}, "enabled", true)
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func TestAnEntryGoesInBesideTheCommentsAndComesOutLeavingTheFileAsItWas(t *testing.T) {
	setOnce := must(Set(commented, "mcp", "azaleajs", entry()))
	if !strings.HasPrefix(setOnce, "// my opencode setup\n{\n") {
		t.Fatal(setOnce)
	}
	if !strings.Contains(setOnce, "\"command\": [\"x\", \"// not a comment\"] }, // mine\n    \"azaleajs\": {\n      \"type\": \"local\",\n      \"command\": [\n        \"/bin/azaleajs\",\n        \"mcp\"\n      ],\n      \"enabled\": true\n    }\n  },\n") {
		t.Fatal(setOnce)
	}
	parsed := must(Parse(setOnce))
	if !Equal(jsonv.Path(parsed, "mcp", "azaleajs"), entry()) {
		t.Fatal(jsonv.Marshal(parsed))
	}
	if keys := strings.Join(parsed.(*jsonv.Object).Keys(), ","); keys != "$schema,mcp,theme" {
		t.Fatal(keys)
	}
	if again := must(Set(setOnce, "mcp", "azaleajs", entry())); again != setOnce {
		t.Fatal(again)
	}
	changed := must(Set(setOnce, "mcp", "azaleajs", jsonv.Obj("enabled", false)))
	if !strings.Contains(changed, "    \"azaleajs\": {\n      \"enabled\": false\n    }\n  },") {
		t.Fatal(changed)
	}
	removed, found, err := Remove(setOnce, "mcp", "azaleajs")
	if err != nil || !found || removed != commented {
		t.Fatal(removed, found, err)
	}
	removed, found, err = Remove(commented, "mcp", "azaleajs")
	if err != nil || found || removed != "" {
		t.Fatal(removed, found, err)
	}
}

func TestAMissingSectionIsAddedLastAndTrailingCommasAreKept(t *testing.T) {
	text := "{\n\t\"a\": 1, // one\n\t\"b\": [1, 2,],\n}\n"
	edited := must(Set(text, "mcpServers", "azaleajs", jsonv.Obj("command", "x")))
	want := "{\n\t\"a\": 1, // one\n\t\"b\": [1, 2,],\n\t\"mcpServers\": {\n\t\t\"azaleajs\": {\n\t\t\t\"command\": \"x\"\n\t\t}\n\t},\n}\n"
	if edited != want {
		t.Fatalf("%q", edited)
	}
	removed, found, err := Remove(edited, "mcpServers", "azaleajs")
	if err != nil || !found {
		t.Fatal(found, err)
	}
	expected := jsonv.Obj("a", jsonv.Int(1), "b", []jsonv.Value{jsonv.Int(1), jsonv.Int(2)}, "mcpServers", jsonv.NewObject())
	if parsed := must(Parse(removed)); !Equal(parsed, expected) {
		t.Fatal(jsonv.Marshal(parsed))
	}
}

func TestObjectsOnOneLineAndEmptyFiles(t *testing.T) {
	cases := []struct {
		got  string
		want string
	}{
		{must(Set("{}", "mcpServers", "azaleajs", jsonv.Int(1))), "{\n  \"mcpServers\": {\n    \"azaleajs\": 1\n  }\n}"},
		{
			must(Set("{ \"mcpServers\": { \"a\": 1 } }\n", "mcpServers", "azaleajs", jsonv.Obj("b", []jsonv.Value{jsonv.Int(2)}))),
			"{ \"mcpServers\": { \"a\": 1, \"azaleajs\": {\"b\":[2]} } }\n",
		},
		{must(Set("", "mcp", "azaleajs", jsonv.Int(1))), "{\n  \"mcp\": {\n    \"azaleajs\": 1\n  }\n}\n"},
		{
			must(Set("{\r\n  \"mcp\": {\r\n  }\r\n}\r\n", "mcp", "azaleajs", []jsonv.Value{jsonv.Int(1)})),
			"{\r\n  \"mcp\": {\r\n    \"azaleajs\": [\r\n      1\r\n    ]\r\n  }\r\n}\r\n",
		},
	}
	for _, check := range cases {
		if check.got != check.want {
			t.Errorf("got %q, want %q", check.got, check.want)
		}
	}
	removals := map[string]string{
		"{ \"mcpServers\": { \"a\": 1, \"azaleajs\": 2 } }\n": "{ \"mcpServers\": { \"a\": 1 } }\n",
		"{ \"mcpServers\": { \"azaleajs\": 2, \"a\": 1 } }\n": "{ \"mcpServers\": {  \"a\": 1 } }\n",
	}
	for text, want := range removals {
		removed, found, err := Remove(text, "mcpServers", "azaleajs")
		if err != nil || !found || removed != want {
			t.Errorf("%q: got %q %v %v", text, removed, found, err)
		}
	}
}

func TestWhatCannotBeEditedSafelyIsRefused(t *testing.T) {
	if _, err := Set("{ \"mcp\": ", "mcp", "azaleajs", jsonv.Int(1)); err == nil {
		t.Error("unfinished object")
	}
	if _, err := Set("[1]", "mcp", "azaleajs", jsonv.Int(1)); err == nil || err.Error() != "its top level is not an object" {
		t.Error(err)
	}
	if _, err := Set("{ \"mcp\": 3 }", "mcp", "azaleajs", jsonv.Int(1)); err == nil || err.Error() != `its "mcp" is not an object` {
		t.Error(err)
	}
	if _, _, err := Remove("not json", "mcp", "azaleajs"); err == nil {
		t.Error("not json")
	}
}

func TestParseErrorsReadAsSerdeJSONs(t *testing.T) {
	cases := map[string]string{
		`{ "mcpServers": `:       "EOF while parsing a value at line 1 column 16",
		"":                       "EOF while parsing a value at line 1 column 0",
		"not json":               "expected ident at line 1 column 2",
		"x":                      "expected value at line 1 column 1",
		"[1, 2":                  "EOF while parsing a list at line 1 column 5",
		"[1 2]":                  "expected `,` or `]` at line 1 column 4",
		"[1,]":                   "trailing comma at line 1 column 4",
		"{\"a\" 1}":              "expected `:` at line 1 column 6",
		"{\"a\": 1 \"b\"}":       "expected `,` or `}` at line 1 column 9",
		"{\"a\": 1,}":            "trailing comma at line 1 column 9",
		"{1: 2}":                 "key must be a string at line 1 column 2",
		"{\"a\": 1":              "EOF while parsing an object at line 1 column 7",
		"\"abc":                  "EOF while parsing a string at line 1 column 4",
		"\"a\\x\"":               "invalid escape at line 1 column 4",
		"\"a\nb\"":               "control character (\\u0000-\\u001F) found while parsing a string at line 2 column 0",
		"1 2":                    "trailing characters at line 1 column 3",
		"01":                     "invalid number at line 1 column 2",
		"1.":                     "EOF while parsing a value at line 1 column 2",
		"1.x":                    "invalid number at line 1 column 3",
		"1e":                     "EOF while parsing a value at line 1 column 2",
		"-":                      "EOF while parsing a value at line 1 column 1",
		"1e400":                  "number out of range at line 1 column 5",
		"{\n  \"a\": tru\n}":     "expected ident at line 3 column 0",
		"\"\\ud800\"":            "unexpected end of hex escape at line 1 column 8",
		"\"\\udc00\"":            "lone leading surrogate in hex escape at line 1 column 7",
		"\"\\ud800\\u0041\"":     "lone leading surrogate in hex escape at line 1 column 13",
		"\"\\u12\"":              "EOF while parsing a string at line 1 column 6",
		"\"\\u12zz\"":            "invalid escape at line 1 column 7",
		"1e99999999999":          "number out of range at line 1 column 12",
		"tx":                     "expected ident at line 1 column 2",
		"nul":                    "EOF while parsing a value at line 1 column 3",
		strings.Repeat("[", 200): "recursion limit exceeded at line 1 column 128",
	}
	for text, want := range cases {
		_, err := Strict(text)
		if err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", text, err, want)
		}
	}
}

func TestNumbersReadAsSerdeJSONs(t *testing.T) {
	cases := map[string]string{
		"0":                         "0",
		"-0":                        "-0.0",
		"18446744073709551615":      "18446744073709551615",
		"18446744073709551616":      "1.8446744073709552e19",
		"-9223372036854775808":      "-9223372036854775808",
		"-9223372036854775809":      "-9.223372036854776e18",
		"1.5":                       "1.5",
		"1e2":                       "100.0",
		"2.5E-3":                    "0.0025",
		"\"\\u00e9\\ud83d\\ude00\"": "\"é😀\"",
	}
	for text, want := range cases {
		value, err := Strict(text)
		if err != nil || jsonv.Marshal(value) != want {
			t.Errorf("%q: got %s %v, want %s", text, jsonv.Marshal(value), err, want)
		}
	}
	bits := map[string]uint64{
		"1e-7":                          4502148214488346440,
		"1e16":                          4846369599423283200,
		"1.5e300":                       9097811302482466869,
		"0.00001":                       4532020583610935537,
		"123456789012345678901.5e3":     4952310988906995820,
		"0.30000000000000004":           4599075939470750516,
		"4.9e-324":                      1,
		"1e-320":                        2024,
		"2.5e-3":                        4567911030049346683,
		"0e99999999999":                 0,
		"1.000000000000000000000000001": math.Float64bits(1),
	}
	for text, want := range bits {
		value, err := Strict(text)
		number, ok := value.(jsonv.Number)
		if err != nil || !ok || math.Float64bits(number.Float64()) != want {
			t.Errorf("%q: got %v %v, want bits %d", text, value, err, want)
		}
	}
	if Equal(jsonv.Int(1), jsonv.Float(1)) || !Equal(jsonv.Obj("a", jsonv.Int(1), "b", true), jsonv.Obj("b", true, "a", jsonv.Uint(1))) {
		t.Error("equality")
	}
}
