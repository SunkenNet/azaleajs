package nbt

import "unicode/utf8"

// DecodeMUTF8 reads a string the way simdnbt's to_str does: bytes that are
// valid UTF-8 are taken as they are, anything else is decoded strictly as
// Java's modified UTF-8, and bytes that are neither give the empty string.
func DecodeMUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		first := b[i]
		i++
		switch {
		case first == 0:
			return ""
		case first < 0x80:
			out = append(out, first)
		case first == 0xc0:
			if i >= len(b) || b[i] != 0x80 {
				return ""
			}
			i++
			out = append(out, 0)
		case first >= 0xc2 && first <= 0xdf:
			if i >= len(b) || !continuation(b[i]) {
				return ""
			}
			out = append(out, first, b[i])
			i++
		case first >= 0xe0 && first <= 0xef:
			if i >= len(b) {
				return ""
			}
			second := b[i]
			i++
			switch {
			case first == 0xe0 && second >= 0xa0 && second <= 0xbf,
				first != 0xe0 && first != 0xed && continuation(second),
				first == 0xed && second >= 0x80 && second <= 0x9f:
				if i >= len(b) || !continuation(b[i]) {
					return ""
				}
				out = append(out, first, second, b[i])
				i++
			case first == 0xed && second >= 0xa0 && second <= 0xaf:
				if len(b)-i < 4 {
					return ""
				}
				third, fourth, fifth, sixth := b[i], b[i+1], b[i+2], b[i+3]
				if !continuation(third) || fourth != 0xed || fifth&0xf0 != 0xb0 || !continuation(sixth) {
					return ""
				}
				i += 4
				high := 0xd000 | rune(second&0x3f)<<6 | rune(third&0x3f)
				low := 0xd000 | rune(fifth&0x3f)<<6 | rune(sixth&0x3f)
				out = utf8.AppendRune(out, 0x10000+(high-0xd800)<<10|(low-0xdc00))
			default:
				return ""
			}
		default:
			return ""
		}
	}
	return string(out)
}

func continuation(b byte) bool { return b&0xc0 == 0x80 }

// AppendMUTF8 appends s as Java's modified UTF-8: NUL as C0 80 and characters
// beyond the Basic Multilingual Plane as two encoded surrogates. Bytes of s
// that are not UTF-8 are copied unchanged.
func AppendMUTF8(dst []byte, s string) []byte {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == 0:
			dst = append(dst, 0xc0, 0x80)
			i++
		case c < 0x80:
			dst = append(dst, c)
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			switch {
			case r == utf8.RuneError && size == 1:
				dst = append(dst, c)
			case size == 4:
				v := r - 0x10000
				dst = appendSurrogate(dst, 0xd800|v>>10)
				dst = appendSurrogate(dst, 0xdc00|v&0x3ff)
			default:
				dst = append(dst, s[i:i+size]...)
			}
			i += size
		}
	}
	return dst
}

func appendSurrogate(dst []byte, s rune) []byte {
	return append(dst, 0xe0|byte(s>>12), 0x80|byte(s>>6)&0x3f, 0x80|byte(s)&0x3f)
}
