package update

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Semver struct {
	Major uint64
	Minor uint64
	Patch uint64
	Pre   string
	Build string
}

type semverPosition string

const (
	positionMajor semverPosition = "major version number"
	positionMinor semverPosition = "minor version number"
	positionPatch semverPosition = "patch version number"
	positionPre   semverPosition = "pre-release identifier"
	positionBuild semverPosition = "build metadata"
)

func ParseSemver(text string) (Semver, error) {
	if text == "" {
		return Semver{}, errors.New("empty string, expected a semver version")
	}
	var numbers [3]uint64
	var position semverPosition
	var err error
	rest := text
	for index, part := range []semverPosition{positionMajor, positionMinor, positionPatch} {
		position = part
		if numbers[index], rest, err = numericIdentifier(rest, position); err != nil {
			return Semver{}, err
		}
		if position == positionPatch {
			break
		}
		if rest, err = dot(rest, position); err != nil {
			return Semver{}, err
		}
	}
	version := Semver{Major: numbers[0], Minor: numbers[1], Patch: numbers[2]}
	for _, part := range []struct {
		sign     string
		position semverPosition
		into     *string
	}{{"-", positionPre, &version.Pre}, {"+", positionBuild, &version.Build}} {
		after, ok := strings.CutPrefix(rest, part.sign)
		if !ok {
			continue
		}
		position = part.position
		if *part.into, rest, err = identifier(after, position); err != nil {
			return Semver{}, err
		}
		if *part.into == "" {
			return Semver{}, fmt.Errorf("empty identifier segment in %s", position)
		}
	}
	if rest != "" {
		unexpected, _ := utf8.DecodeRuneInString(rest)
		return Semver{}, fmt.Errorf("unexpected character %s after %s", quotedChar(unexpected), position)
	}
	return version, nil
}

func numericIdentifier(input string, position semverPosition) (uint64, string, error) {
	length := 0
	var value uint64
	for length < len(input) {
		digit := input[length]
		if digit < '0' || digit > '9' {
			break
		}
		if value == 0 && length > 0 {
			return 0, "", fmt.Errorf("invalid leading zero in %s", position)
		}
		addend := uint64(digit - '0')
		if value > (math.MaxUint64-addend)/10 {
			return 0, "", fmt.Errorf("value of %s exceeds u64::MAX", position)
		}
		value = value*10 + addend
		length++
	}
	switch {
	case length > 0:
		return value, input[length:], nil
	case input != "":
		unexpected, _ := utf8.DecodeRuneInString(input)
		return 0, "", fmt.Errorf("unexpected character %s while parsing %s", quotedChar(unexpected), position)
	default:
		return 0, "", fmt.Errorf("unexpected end of input while parsing %s", position)
	}
}

func dot(input string, position semverPosition) (string, error) {
	if rest, ok := strings.CutPrefix(input, "."); ok {
		return rest, nil
	}
	if input != "" {
		unexpected, _ := utf8.DecodeRuneInString(input)
		return "", fmt.Errorf("unexpected character %s after %s", quotedChar(unexpected), position)
	}
	return "", fmt.Errorf("unexpected end of input while parsing %s", position)
}

func identifier(input string, position semverPosition) (string, string, error) {
	accumulated := 0
	segment := 0
	segmentHasNondigit := false
	for {
		index := accumulated + segment
		var next byte
		atEnd := index >= len(input)
		if !atEnd {
			next = input[index]
		}
		switch {
		case !atEnd && (next >= 'A' && next <= 'Z' || next >= 'a' && next <= 'z' || next == '-'):
			segment++
			segmentHasNondigit = true
		case !atEnd && next >= '0' && next <= '9':
			segment++
		default:
			boundaryIsDot := !atEnd && next == '.'
			if segment == 0 {
				if accumulated == 0 && !boundaryIsDot {
					return "", input, nil
				}
				return "", "", fmt.Errorf("empty identifier segment in %s", position)
			}
			if position == positionPre && segment > 1 && !segmentHasNondigit &&
				strings.HasPrefix(input[accumulated:], "0") {
				return "", "", fmt.Errorf("invalid leading zero in %s", position)
			}
			accumulated += segment
			if !boundaryIsDot {
				return input[:accumulated], input[accumulated:], nil
			}
			accumulated++
			segment = 0
			segmentHasNondigit = false
		}
	}
}

// quotedChar writes a char as Rust's {:?} does, which is how the semver crate quotes it.
func quotedChar(r rune) string {
	return "'" + rustEscape(r, '\'') + "'"
}

// rustEscape writes a character as Rust's {:?} does between these quotes.
func rustEscape(r, quote rune) string {
	switch r {
	case 0:
		return `\0`
	case '\t':
		return `\t`
	case '\r':
		return `\r`
	case '\n':
		return `\n`
	case '\\', quote:
		return `\` + string(r)
	}
	if !strconv.IsPrint(r) || unicode.In(r, unicode.Mn, unicode.Me) {
		return fmt.Sprintf(`\u{%x}`, r)
	}
	return string(r)
}

func (v Semver) String() string {
	text := strconv.FormatUint(v.Major, 10) + "." + strconv.FormatUint(v.Minor, 10) + "." +
		strconv.FormatUint(v.Patch, 10)
	if v.Pre != "" {
		text += "-" + v.Pre
	}
	if v.Build != "" {
		text += "+" + v.Build
	}
	return text
}

// Compare orders as the semver crate does: build metadata takes part, after the pre-release.
func (v Semver) Compare(other Semver) int {
	for _, order := range []int{
		cmp.Compare(v.Major, other.Major),
		cmp.Compare(v.Minor, other.Minor),
		cmp.Compare(v.Patch, other.Patch),
		comparePrerelease(v.Pre, other.Pre),
	} {
		if order != 0 {
			return order
		}
	}
	return compareBuild(v.Build, other.Build)
}

func allDigits(text string) bool {
	for index := range len(text) {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

func comparePrerelease(left, right string) int {
	switch {
	case left == right:
		return 0
	case left == "":
		return 1
	case right == "":
		return -1
	}
	return compareSegments(left, right, func(l, r string) int {
		if order := cmp.Compare(len(l), len(r)); order != 0 {
			return order
		}
		return strings.Compare(l, r)
	})
}

func compareBuild(left, right string) int {
	if left == right {
		return 0
	}
	return compareSegments(left, right, func(l, r string) int {
		lValue := strings.TrimLeft(l, "0")
		rValue := strings.TrimLeft(r, "0")
		if order := cmp.Compare(len(lValue), len(rValue)); order != 0 {
			return order
		}
		if order := strings.Compare(lValue, rValue); order != 0 {
			return order
		}
		return cmp.Compare(len(l), len(r))
	})
}

func compareSegments(left, right string, numeric func(l, r string) int) int {
	lSegments := strings.Split(left, ".")
	rSegments := strings.Split(right, ".")
	for index, l := range lSegments {
		if index >= len(rSegments) {
			return 1
		}
		r := rSegments[index]
		var order int
		switch lDigits, rDigits := allDigits(l), allDigits(r); {
		case lDigits && rDigits:
			order = numeric(l, r)
		case lDigits:
			return -1
		case rDigits:
			return 1
		default:
			order = strings.Compare(l, r)
		}
		if order != 0 {
			return order
		}
	}
	if len(rSegments) == len(lSegments) {
		return 0
	}
	return -1
}
