package jsonv

import (
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// same fails the test unless Parse and the decoder agree on a text, and says whether the reader could read it.
func same(t *testing.T, text string) bool {
	t.Helper()
	got, gotErr := Parse(text)
	want, wantErr := decode(text)
	if (gotErr == nil) != (wantErr == nil) || gotErr != nil && gotErr.Error() != wantErr.Error() {
		t.Fatalf("%q: error %v, want %v", text, gotErr, wantErr)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q:\n got %s\nwant %s", text, Marshal(got), Marshal(want))
	}
	_, read := (&reader{text: text}).document()
	return read
}

func TestParseReadsWhatTheDecoderDoes(t *testing.T) {
	for _, text := range []string{
		`{}`, ` { } `, `[]`, `[ ]`, `null`, ` true`, `false `, `""`, `0`, `-1`, `"a"`,
		`{"a":1,"b":[1,2.5,"x"],"a":{"c":null}}`, "\t{\n\"a\" :\r[ 1 , 2 ] , \"b\" : \"\" }\n",
		`"\"\\\/\b\f\n\r\t"`, `"a\nb\tc"`, `"ünï ✓ 😀"`, `"✓\n✓"`,
		`1.50`, `1e3`, `1E+3`, `-2.5e-7`, `0.1`, `-0.0`, `1e400`, `123456789012345678`, `1234567890123456789`,
		`18446744073709551615`, `18446744073709551616`, `-9223372036854775808`, `-9223372036854775809`,
		strings.Repeat("[", 400) + strings.Repeat("]", 400),
		`{"a":0,"b":1,"c":2,"d":3,"e":4,"f":5,"g":6,"h":7,"i":8,"j":9,"k":10,"l":11,"m":12,"n":13,"a":14}`,
	} {
		if !same(t, text) {
			t.Errorf("%s was left to the decoder", text)
		}
	}
	for _, text := range []string{
		``, ` `, `{`, `}`, `[`, `]`, `[1`, `[1,`, `[1,]`, `[,1]`, `[1 2]`, `{"a"}`, `{"a":}`, `{"a":1,}`, `{,}`, `{a:1}`, `{1:1}`,
		`{"a" 1}`, `{"a":1 "b":2}`, `tru`, `nul`, `truex`, `NaN`, `undefined`, `01`, `-`, `-01`, `1.`, `.5`, `1e`, `1e+`, `+1`, `0x1`,
		`1 2`, `{} {}`, `"a`, `"a\"`, `"\`, `"\q"`, `"\u12"`, "\"a\nb\"", "\"\x00\"", "\"\xff\"", "\"\xe2\x9c\"", "\"\xff\\n\"", `'a'`,
		`"\u00e9"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\ud83dx"`, `"\u0000"`, `-0`, "\ufeff1", "1\x00", "\x00",
		strings.Repeat("[", 700) + strings.Repeat("]", 700), strings.Repeat("[", 700),
	} {
		same(t, text)
	}
}

func randomText(random *rand.Rand, depth int, out *strings.Builder) {
	space := func() { out.WriteString([]string{"", "", "", " ", "\n", "\t "}[random.IntN(6)]) }
	word := func() {
		out.WriteByte('"')
		for range random.IntN(4) {
			out.WriteString([]string{"a", "key", "é", "😀", `\n`, `\"`, `\u0041`, `\\`, " ", "/"}[random.IntN(10)])
		}
		out.WriteByte('"')
	}
	space()
	defer space()
	kind := random.IntN(9)
	if depth == 0 {
		kind = random.IntN(7)
	}
	switch kind {
	case 0:
		out.WriteString([]string{"null", "true", "false"}[random.IntN(3)])
	case 1, 2:
		word()
	case 3:
		out.WriteString(strconv.FormatInt(int64(random.Uint64())>>random.IntN(64), 10))
	case 4:
		out.WriteString(strconv.FormatFloat(random.NormFloat64()*1000, 'f', random.IntN(6), 64))
	case 5:
		out.WriteString(strconv.FormatFloat(random.NormFloat64(), 'e', -1, 64))
	case 6:
		out.WriteString(strconv.FormatUint(random.Uint64(), 10))
	case 7:
		out.WriteByte('[')
		for i := range random.IntN(5) {
			if i > 0 {
				out.WriteByte(',')
			}
			randomText(random, depth-1, out)
		}
		out.WriteByte(']')
	case 8:
		out.WriteByte('{')
		for i := range random.IntN(16) {
			if i > 0 {
				out.WriteByte(',')
			}
			word()
			out.WriteByte(':')
			randomText(random, depth-1, out)
		}
		out.WriteByte('}')
	}
}

func TestParseReadsRandomTextsAsTheDecoderDoes(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9))
	read, broken := 0, 0
	for range 20_000 {
		var out strings.Builder
		randomText(random, 3, &out)
		text := out.String()
		if same(t, text) {
			read++
		}
		// And with one byte of it another, gone or twice.
		at := random.IntN(len(text))
		changed := text[:at] + []string{"", `"`, ",", "0", "\\", "}", "\x80", text[at:at+1] + text[at:at+1]}[random.IntN(8)] + text[at+1:]
		if !same(t, changed) {
			broken++
		}
	}
	if read < 10_000 || broken < 5_000 {
		t.Fatalf("too few to tell by: %d read, %d left to the decoder", read, broken)
	}
}

func BenchmarkParse(b *testing.B) {
	for _, text := range []string{`{}`, `{"x":-12,"y":64,"z":301}`,
		`{"x":-12.5,"y":65.62,"z":301.25,"targets":[{"x":-3.4375,"y":65.44,"z":298.1},{"x":7.25,"y":64.44,"z":310.875}]}`} {
		b.Run(strconv.Itoa(len(text)), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Parse(text)
			}
		})
		b.Run(strconv.Itoa(len(text))+"-decoder", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				decode(text)
			}
		})
	}
}
