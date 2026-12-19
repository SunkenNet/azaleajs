package nbt

import (
	"math"
	"strconv"
	"strings"
)

// SNBT is t in Minecraft's stringified form, for debugging: {name:"x",a:1b},
// [I;1,2], 1.5f. Compound entries keep their order rather than being sorted.
func SNBT(t Tag) string {
	var b strings.Builder
	appendSNBT(&b, t)
	return b.String()
}

func appendSNBT(b *strings.Builder, t Tag) {
	switch v := t.(type) {
	case nil:
		b.WriteString("<nil>")
	case Byte:
		b.WriteString(strconv.Itoa(int(v)))
		b.WriteByte('b')
	case Short:
		b.WriteString(strconv.Itoa(int(v)))
		b.WriteByte('s')
	case Int:
		b.WriteString(strconv.Itoa(int(v)))
	case Long:
		b.WriteString(strconv.FormatInt(int64(v), 10))
		b.WriteByte('L')
	case Float:
		b.WriteString(javaFloat(float64(v), 32))
		b.WriteByte('f')
	case Double:
		b.WriteString(javaFloat(float64(v), 64))
		b.WriteByte('d')
	case ByteArray:
		appendSNBTList(b, "[B;", v, func(x byte) { b.WriteString(strconv.Itoa(int(int8(x))) + "B") })
	case IntArray:
		appendSNBTList(b, "[I;", v, func(x int32) { b.WriteString(strconv.Itoa(int(x))) })
	case LongArray:
		appendSNBTList(b, "[L;", v, func(x int64) { b.WriteString(strconv.FormatInt(x, 10) + "L") })
	case String:
		quoteSNBT(b, string(v))
	case List:
		appendSNBTList(b, "[", v.Elements, func(e Tag) { appendSNBT(b, e) })
	case Compound:
		b.WriteByte('{')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if bareKey(e.Name) {
				b.WriteString(e.Name)
			} else {
				quoteSNBT(b, e.Name)
			}
			b.WriteByte(':')
			appendSNBT(b, e.Value)
		}
		b.WriteByte('}')
	}
}

func appendSNBTList[T any](b *strings.Builder, open string, xs []T, item func(T)) {
	b.WriteString(open)
	for i, x := range xs {
		if i > 0 {
			b.WriteByte(',')
		}
		item(x)
	}
	b.WriteByte(']')
}

func bareKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == '+') {
			return false
		}
	}
	return true
}

// quoteSNBT follows StringTag.quoteAndEscape: double quotes unless the text
// holds a double quote before any single quote.
func quoteSNBT(b *strings.Builder, s string) {
	quote := byte('"')
	if i := strings.IndexAny(s, `"'`); i >= 0 && s[i] == '"' {
		quote = '\''
	}
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20:
			b.WriteString(`\x`)
			b.WriteString(strings.ToUpper(strconv.FormatInt(int64(r)|0x100, 16)[1:]))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
}

// javaFloat formats like Java's Float.toString and Double.toString: shortest
// digits, plain from 0.001 up to 10^7 and "1.0E10" style otherwise.
func javaFloat(f float64, bits int) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	abs := math.Abs(f)
	if abs >= 1e-3 && abs < 1e7 {
		s := strconv.FormatFloat(f, 'f', -1, bits)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(f, 'E', -1, bits)
	mantissa, exponent, _ := strings.Cut(s, "E")
	if !strings.Contains(mantissa, ".") {
		mantissa += ".0"
	}
	exponentValue, _ := strconv.Atoi(exponent)
	return mantissa + "E" + strconv.Itoa(exponentValue)
}
