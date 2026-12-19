// Package jsonc sets one entry in, or takes it out of, a JSON or JSONC file as text:
// `{ "<section>": { "<name>": <value> } }`. The rest of the file is left byte for byte as it was: its key order, its
// indentation, its comments and trailing commas. Every edit is checked by parsing the result and comparing it with
// what the change should give; an edit that fails the check is not returned (a plain JSON file is then written out
// again whole, key order kept; a JSONC file is refused, since writing it out would lose its comments).
package jsonc

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"azaleajs/internal/cli/rustcompat"
	"azaleajs/internal/js/jsonv"
)

type lexState int

const (
	inCode lexState = iota
	inText
	inLine
	inBlock
)

func withoutComments(text string) string {
	out := make([]byte, 0, len(text))
	state := inCode
	for at := 0; at < len(text); at++ {
		current := text[at]
		var next byte
		hasNext := at+1 < len(text)
		if hasNext {
			next = text[at+1]
		}
		switch {
		case state == inCode && current == '"':
			state = inText
			out = append(out, current)
		case state == inCode && current == '/' && hasNext && next == '/':
			state = inLine
			out = append(out, ' ', ' ')
			at++
		case state == inCode && current == '/' && hasNext && next == '*':
			state = inBlock
			out = append(out, ' ', ' ')
			at++
		case state == inCode:
			out = append(out, current)
		case state == inText && current == '\\' && hasNext:
			out = append(out, current, next)
			at++
		case state == inText:
			if current == '"' {
				state = inCode
			}
			out = append(out, current)
		case state == inLine && current == '\n':
			state = inCode
			out = append(out, current)
		case state == inBlock && current == '*' && hasNext && next == '/':
			state = inCode
			out = append(out, ' ', ' ')
			at++
		case current == '\n' || current == '\r':
			out = append(out, current)
		default:
			out = append(out, ' ')
		}
	}
	return string(out)
}

func withoutTrailingCommas(clean string) string {
	bytes := []byte(clean)
	at := 0
	for at < len(bytes) {
		switch bytes[at] {
		case '"':
			end, ok := stringEnd(bytes, at)
			if !ok {
				end = len(bytes)
			}
			at = end
		case ',':
			if after := skip(bytes, at+1); after < len(bytes) && (bytes[after] == '}' || bytes[after] == ']') {
				bytes[at] = ' '
			}
			at++
		default:
			at++
		}
	}
	return string(bytes)
}

func Parse(text string) (jsonv.Value, error) {
	if strings.TrimSpace(text) == "" {
		return jsonv.NewObject(), nil
	}
	return Strict(withoutTrailingCommas(withoutComments(text)))
}

func isASCIIWhitespace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\f' || char == '\r'
}

func skip(bytes []byte, at int) int {
	for at < len(bytes) && isASCIIWhitespace(bytes[at]) {
		at++
	}
	return at
}

func stringEnd(bytes []byte, at int) (int, bool) {
	at++
	for at < len(bytes) {
		switch bytes[at] {
		case '"':
			return at + 1, true
		case '\\':
			at += 2
		default:
			at++
		}
	}
	return 0, false
}

func valueEnd(bytes []byte, at int) (int, bool) {
	if at >= len(bytes) {
		return 0, false
	}
	switch bytes[at] {
	case '"':
		return stringEnd(bytes, at)
	case '{', '[':
		depth := 0
		for at < len(bytes) {
			switch bytes[at] {
			case '"':
				end, ok := stringEnd(bytes, at)
				if !ok {
					return 0, false
				}
				at = end
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return at + 1, true
				}
			}
			at++
		}
		return 0, false
	}
	end := at
	for end < len(bytes) && !isASCIIWhitespace(bytes[end]) && bytes[end] != ',' && bytes[end] != '}' && bytes[end] != ']' {
		end++
	}
	return end, end > at
}

type member struct {
	key        string
	start      int
	valueStart int
	valueEnd   int
	comma      int
	hasComma   bool
}

type object struct {
	open    int
	close   int
	members []member
}

func scanObject(clean string, open int) (object, bool) {
	bytes := []byte(clean)
	if open >= len(bytes) || bytes[open] != '{' {
		return object{}, false
	}
	var members []member
	at := skip(bytes, open+1)
	for {
		if at >= len(bytes) {
			return object{}, false
		}
		if bytes[at] == '}' {
			return object{open: open, close: at, members: members}, true
		}
		keyEnd, ok := stringEnd(bytes, at)
		if !ok || bytes[at] != '"' {
			return object{}, false
		}
		parsedKey, err := Strict(clean[at:keyEnd])
		key, isString := parsedKey.(string)
		if err != nil || !isString {
			return object{}, false
		}
		colon := skip(bytes, keyEnd)
		if colon >= len(bytes) || bytes[colon] != ':' {
			return object{}, false
		}
		valueStart := skip(bytes, colon+1)
		valueStop, ok := valueEnd(bytes, valueStart)
		if !ok {
			return object{}, false
		}
		after := skip(bytes, valueStop)
		if after >= len(bytes) {
			return object{}, false
		}
		hasComma := bytes[after] == ','
		members = append(members, member{key: key, start: at, valueStart: valueStart, valueEnd: valueStop, comma: after, hasComma: hasComma})
		switch {
		case hasComma:
			at = skip(bytes, after+1)
		case bytes[after] == '}':
			at = after
		default:
			return object{}, false
		}
	}
}

func lineStart(text string, at int) int {
	return strings.LastIndexByte(text[:at], '\n') + 1
}

func trimStart(text string) string {
	return strings.TrimLeftFunc(text, unicode.IsSpace)
}

func lineIndent(text string, at int) string {
	line := text[lineStart(text, at):at]
	return line[:len(line)-len(trimStart(line))]
}

func isBlank(text string) bool {
	return strings.TrimSpace(text) == ""
}

func indentUnit(text string) string {
	for _, line := range rustcompat.Lines(text) {
		blanks := line[:len(line)-len(trimStart(line))]
		if blanks != "" && len(blanks) < len(line) {
			if strings.HasPrefix(blanks, "\t") {
				return "\t"
			}
			return strings.Repeat(" ", min(len(blanks), 8))
		}
	}
	return "  "
}

type shape struct {
	unit    string
	newline string
}

func shapeOf(text string) shape {
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	return shape{unit: indentUnit(text), newline: newline}
}

func pretty(out *strings.Builder, value jsonv.Value, unit string, depth int) {
	indent := func(depth int) {
		out.WriteByte('\n')
		for range depth {
			out.WriteString(unit)
		}
	}
	switch typed := value.(type) {
	case []jsonv.Value:
		if len(typed) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				out.WriteByte(',')
			}
			indent(depth + 1)
			pretty(out, item, unit, depth+1)
		}
		indent(depth)
		out.WriteByte(']')
	case *jsonv.Object:
		if typed == nil || typed.Len() == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteByte('{')
		for index, key := range typed.Keys() {
			if index > 0 {
				out.WriteByte(',')
			}
			indent(depth + 1)
			out.WriteString(jsonv.Marshal(key))
			out.WriteString(": ")
			item, _ := typed.Get(key)
			pretty(out, item, unit, depth+1)
		}
		indent(depth)
		out.WriteByte('}')
	default:
		out.WriteString(jsonv.Marshal(value))
	}
}

func (s shape) render(value jsonv.Value, indent string) string {
	var out strings.Builder
	pretty(&out, value, s.unit, 0)
	return strings.ReplaceAll(out.String(), "\n", s.newline+indent)
}

func (s shape) whole(value jsonv.Value) string {
	return s.render(value, "") + s.newline
}

func (s shape) insert(text string, target object, key string, value jsonv.Value) string {
	quotedKey := jsonv.Marshal(key)
	var last *member
	if len(target.members) > 0 {
		last = &target.members[len(target.members)-1]
	}
	trailing := last != nil && last.hasComma
	closeLine := lineStart(text, target.close)
	if target.open < closeLine && isBlank(text[closeLine:target.close]) {
		outer := text[closeLine:target.close]
		indent := outer + s.unit
		if len(target.members) > 0 {
			first := target.members[0]
			if isBlank(text[lineStart(text, first.start):first.start]) {
				indent = lineIndent(text, first.start)
			}
		}
		comma := ""
		if trailing {
			comma = ","
		}
		line := indent + quotedKey + ": " + s.render(value, indent) + comma + s.newline
		out := text[:closeLine] + line + text[closeLine:]
		if last != nil && !trailing {
			out = out[:last.valueEnd] + "," + out[last.valueEnd:]
		}
		return out
	}
	if last != nil {
		if last.hasComma {
			return text[:last.comma+1] + " " + quotedKey + ": " + jsonv.Marshal(value) + "," + text[last.comma+1:]
		}
		return text[:last.valueEnd] + ", " + quotedKey + ": " + jsonv.Marshal(value) + text[last.valueEnd:]
	}
	outer := lineIndent(text, target.open)
	indent := outer + s.unit
	inside := s.newline + indent + quotedKey + ": " + s.render(value, indent) + s.newline + outer
	return text[:target.open+1] + inside + text[target.close:]
}

func findMember(members []member, key string) int {
	return slices.IndexFunc(members, func(candidate member) bool { return candidate.key == key })
}

func setInText(text, section, name string, value jsonv.Value) (string, bool) {
	clean := withoutComments(text)
	root, ok := scanObject(clean, skip([]byte(clean), 0))
	if !ok {
		return "", false
	}
	form := shapeOf(text)
	found := findMember(root.members, section)
	if found < 0 {
		return form.insert(text, root, section, jsonv.Obj(name, value)), true
	}
	inner, ok := scanObject(clean, root.members[found].valueStart)
	if !ok {
		return "", false
	}
	existing := findMember(inner.members, name)
	if existing < 0 {
		return form.insert(text, inner, name, value), true
	}
	entry := inner.members[existing]
	rendered := form.render(value, lineIndent(text, entry.start))
	return text[:entry.valueStart] + rendered + text[entry.valueEnd:], true
}

func removeInText(text, section, name string) (string, bool) {
	clean := withoutComments(text)
	root, ok := scanObject(clean, skip([]byte(clean), 0))
	if !ok {
		return "", false
	}
	found := findMember(root.members, section)
	if found < 0 {
		return "", false
	}
	inner, ok := scanObject(clean, root.members[found].valueStart)
	if !ok {
		return "", false
	}
	index := findMember(inner.members, name)
	if index < 0 {
		return "", false
	}
	entry := inner.members[index]
	start := entry.start
	end := entry.valueEnd
	if entry.hasComma {
		end = entry.comma + 1
	}
	// The last member gone, the one before it must not be left with a comma it did not have a use for before.
	stray, hasStray := 0, false
	if !entry.hasComma && index > 0 {
		before := inner.members[index-1]
		stray, hasStray = before.comma, before.hasComma
	}
	line := lineStart(text, start)
	lineEnd := len(clean)
	if newline := strings.IndexByte(clean[end:], '\n'); newline >= 0 {
		lineEnd = end + newline + 1
	}
	// Alone on its lines (a comment after it on the line goes with it): the lines go.
	if isBlank(text[line:start]) && isBlank(clean[end:lineEnd]) {
		start = line
		end = lineEnd
	} else if hasStray && isBlank(clean[stray+1:start]) {
		start = stray
		hasStray = false
	}
	out := text[:start] + text[end:]
	if hasStray {
		out = out[:stray] + out[stray+1:]
	}
	return out, true
}

func notJSONC(err error) error {
	return fmt.Errorf("it is not JSON, nor JSON with comments: %w", err)
}

func Set(text, section, name string, value jsonv.Value) (string, error) {
	wanted, err := Parse(text)
	if err != nil {
		return "", notJSONC(err)
	}
	root, ok := wanted.(*jsonv.Object)
	if !ok {
		return "", errors.New("its top level is not an object")
	}
	entries, ok := root.Get(section)
	if !ok {
		entries = jsonv.NewObject()
		root.Set(section, entries)
	}
	entriesObject, ok := entries.(*jsonv.Object)
	if !ok {
		return "", errors.New("its \"" + section + "\" is not an object")
	}
	entriesObject.Set(name, jsonv.Clone(value))
	form := shapeOf(text)
	if isBlank(text) {
		return form.whole(wanted), nil
	}
	if edited, ok := setInText(text, section, name, value); ok && parsesTo(edited, wanted) {
		return edited, nil
	}
	if _, err := Strict(text); err == nil {
		return form.whole(wanted), nil
	}
	return "", errors.New("the entry could not be placed without disturbing the rest of the file")
}

func Remove(text, section, name string) (string, bool, error) {
	wanted, err := Parse(text)
	if err != nil {
		return "", false, notJSONC(err)
	}
	entries, ok := jsonv.Get(wanted, section).(*jsonv.Object)
	if !ok || entries == nil {
		return "", false, nil
	}
	if _, found := entries.Get(name); !found {
		return "", false, nil
	}
	entries.Delete(name)
	if edited, ok := removeInText(text, section, name); ok && parsesTo(edited, wanted) {
		return edited, true, nil
	}
	if _, err := Strict(text); err == nil {
		return shapeOf(text).whole(wanted), true, nil
	}
	return "", false, errors.New("the entry could not be taken out without disturbing the rest of the file")
}

func parsesTo(text string, wanted jsonv.Value) bool {
	parsed, err := Parse(text)
	return err == nil && Equal(parsed, wanted)
}
