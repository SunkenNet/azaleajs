package jsonvalue

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Marshal is v as compact JSON text, byte for byte what serde_json's
// to_string writes for the same value.
func Marshal(v any) ([]byte, error) { return Append(nil, v) }

// Append appends the compact JSON form of v to dst.
func Append(dst []byte, v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return append(dst, "null"...), nil
	case bool:
		return strconv.AppendBool(dst, x), nil
	case int64:
		return strconv.AppendInt(dst, x, 10), nil
	case uint64:
		return strconv.AppendUint(dst, x, 10), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return append(dst, "null"...), nil
		}
		return AppendFloat(dst, x), nil
	case string:
		return AppendString(dst, x), nil
	case []any:
		dst = append(dst, '[')
		for i, item := range x {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = Append(dst, item); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case *Object:
		dst = append(dst, '{')
		if x != nil {
			for i, k := range x.keys {
				if i > 0 {
					dst = append(dst, ',')
				}
				dst = AppendString(dst, k)
				dst = append(dst, ':')
				var err error
				if dst, err = Append(dst, x.values[i]); err != nil {
					return nil, err
				}
			}
		}
		return append(dst, '}'), nil
	}
	return nil, fmt.Errorf("jsonvalue: %T is not a JSON value", v)
}

const hexDigits = "0123456789abcdef"

// AppendString appends s quoted the way serde_json quotes: only the quote, the
// backslash and control characters are escaped.
func AppendString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		dst = append(dst, s[start:i]...)
		if j := strings.IndexByte("\"\\\b\f\n\r\t", c); j >= 0 {
			dst = append(dst, '\\', `"\bfnrt`[j])
		} else {
			dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		}
		start = i + 1
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}

// AppendFloat appends a finite f as serde_json prints it (through the zmij
// crate): the shortest digits that read back as f, in plain notation when the
// decimal exponent is from -5 to 15 (with ".0" on whole numbers) and as
// "1.5e+16" or "1e-7" otherwise.
func AppendFloat(dst []byte, f float64) []byte {
	if f == 0 {
		if math.Signbit(f) {
			return append(dst, "-0.0"...)
		}
		return append(dst, "0.0"...)
	}
	if f < 0 {
		dst = append(dst, '-')
		f = -f
	}
	digits, exponent := shortestDigits(f)
	if exponent >= -5 && exponent <= 15 {
		return appendFixed(dst, digits, exponent)
	}
	dst = append(dst, digits[0])
	if len(digits) > 1 {
		dst = append(dst, '.')
		dst = append(dst, digits[1:]...)
	}
	dst = append(dst, 'e')
	if exponent < 0 {
		dst = append(dst, '-')
		exponent = -exponent
	} else {
		dst = append(dst, '+')
	}
	return strconv.AppendInt(dst, int64(exponent), 10)
}

// shortestDigits is the shortest decimal digits of a positive f and the
// exponent of its first digit, so that f = 0.d1d2... * 10^(exponent+1).
func shortestDigits(f float64) (string, int) {
	text := strconv.FormatFloat(f, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(text, "e")
	exponent, _ := strconv.Atoi(exponentText)
	return strings.Replace(mantissa, ".", "", 1), exponent
}

func appendFixed(dst []byte, digits string, exponent int) []byte {
	switch {
	case len(digits)-1 <= exponent:
		dst = append(dst, digits...)
		for range exponent - (len(digits) - 1) {
			dst = append(dst, '0')
		}
		return append(dst, ".0"...)
	case exponent >= 0:
		dst = append(dst, digits[:exponent+1]...)
		dst = append(dst, '.')
		return append(dst, digits[exponent+1:]...)
	default:
		dst = append(dst, "0."...)
		for range -exponent - 1 {
			dst = append(dst, '0')
		}
		return append(dst, digits...)
	}
}
