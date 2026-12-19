// Package rustcompat is the Rust std behaviour the command line's texts and paths were written against.
package rustcompat

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

// Join is Path::join for a relative part: no cleaning, and an empty base stays empty instead of making the path
// absolute.
func Join(base string, parts ...string) string {
	for _, part := range parts {
		switch {
		case base == "":
			base = part
		case os.IsPathSeparator(base[len(base)-1]):
			base += part
		default:
			base += string(os.PathSeparator) + part
		}
	}
	return base
}

// Lines is str::lines: split on "\n", a "\r" before it dropped, no empty last line.
func Lines(text string) []string {
	var out []string
	for text != "" {
		line, rest, found := strings.Cut(text, "\n")
		if found {
			line = strings.TrimSuffix(line, "\r")
		}
		out = append(out, line)
		text = rest
	}
	return out
}

// Lossy is String::from_utf8_lossy: each maximal ill-formed subsequence becomes one U+FFFD.
func Lossy(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var out strings.Builder
	for len(data) > 0 {
		char, size := utf8.DecodeRune(data)
		if char != utf8.RuneError || size > 1 {
			out.Write(data[:size])
			data = data[size:]
			continue
		}
		out.WriteRune(utf8.RuneError)
		taken, _ := maximalSubpart(data)
		data = data[taken:]
	}
	return out.String()
}

// UTF8Error is String::from_utf8's error, with Rust's text and its error_len.
func UTF8Error(data []byte) error {
	for index := 0; index < len(data); {
		char, size := utf8.DecodeRune(data[index:])
		if char != utf8.RuneError || size > 1 {
			index += size
			continue
		}
		if taken, cut := maximalSubpart(data[index:]); !cut {
			return fmt.Errorf("invalid utf-8 sequence of %d bytes from index %d", taken, index)
		}
		return fmt.Errorf("incomplete utf-8 byte sequence from index %d", index)
	}
	return nil
}

// maximalSubpart is how many bytes of an ill-formed sequence one U+FFFD stands for: the longest start of a well-formed
// sequence, at least one byte. cut is whether the data ended inside it.
func maximalSubpart(data []byte) (taken int, cut bool) {
	lead := data[0]
	var width int
	low, high := byte(0x80), byte(0xBF)
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		width = 2
	case lead == 0xE0:
		width, low = 3, 0xA0
	case lead >= 0xE1 && lead <= 0xEC, lead == 0xEE, lead == 0xEF:
		width = 3
	case lead == 0xED:
		width, high = 3, 0x9F
	case lead == 0xF0:
		width, low = 4, 0x90
	case lead >= 0xF1 && lead <= 0xF3:
		width = 4
	case lead == 0xF4:
		width, high = 4, 0x8F
	default:
		return 1, false
	}
	taken = 1
	for taken < width && taken < len(data) && data[taken] >= low && data[taken] <= high {
		low, high = 0x80, 0xBF
		taken++
	}
	return taken, taken < width && taken == len(data)
}
