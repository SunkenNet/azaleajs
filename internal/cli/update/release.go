package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

type release struct {
	tagName string
	htmlURL string
	assets  []asset
}

type asset struct {
	name string
	url  string
}

func (r release) version() (Semver, error) {
	return parseVersion(r.tagName)
}

func (r release) asset(name string) (asset, error) {
	for _, candidate := range r.assets {
		if candidate.name == name {
			return candidate, nil
		}
	}
	return asset{}, fmt.Errorf("release %s has no %s (no build for this platform)", r.tagName, name)
}

func parseVersion(tag string) (Semver, error) {
	version, err := ParseSemver(strings.TrimLeft(tag, "v"))
	if err != nil {
		return Semver{}, fmt.Errorf("release tag %s is not a version: %w", tag, err)
	}
	return version, nil
}

type cache struct {
	checkedAt uint64
	latest    *string
}

func (c cache) encode() string {
	latest := "null"
	if c.latest != nil {
		quoted, _ := json.Marshal(*c.latest)
		latest = string(quoted)
	}
	return fmt.Sprintf(`{"checked_at":%d,"latest":%s}`, c.checkedAt, latest)
}

// jsonReader walks a document token by token so that its errors carry the texts and positions serde_json's derived
// deserializers give ("missing field `tag_name` at line 1 column 2").
type jsonReader struct {
	text    string
	decoder *json.Decoder
}

func newJSONReader(text string) *jsonReader {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	return &jsonReader{text: text, decoder: decoder}
}

func (r *jsonReader) errorAt(message string, consumed int64) error {
	consumed = min(max(consumed, 0), int64(len(r.text)))
	before := r.text[:consumed]
	lineStart := strings.LastIndexByte(before, '\n') + 1
	line := strings.Count(before[:lineStart], "\n") + 1
	return fmt.Errorf("%s at line %d column %d", message, line, len(before)-lineStart)
}

func (r *jsonReader) token() (json.Token, error) {
	token, err := r.decoder.Token()
	if err == nil {
		return token, nil
	}
	var syntax *json.SyntaxError
	switch {
	case errors.As(err, &syntax):
		return nil, r.errorAt(syntax.Error(), syntax.Offset)
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return nil, r.errorAt("EOF while parsing a value", int64(len(r.text)))
	default:
		return nil, err
	}
}

func (r *jsonReader) invalidType(token json.Token, expected string) error {
	consumed := r.decoder.InputOffset()
	if _, ok := token.(json.Delim); ok {
		consumed--
	}
	return r.errorAt(fmt.Sprintf("invalid type: %s, expected %s", unexpected(token), expected), consumed)
}

func unexpected(token json.Token) string {
	switch value := token.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprintf("boolean `%t`", value)
	case json.Number:
		return unexpectedNumber(string(value))
	case string:
		return "string " + rustDebugString(value)
	case json.Delim:
		if value == '[' {
			return "sequence"
		}
		return "map"
	default:
		return fmt.Sprint(value)
	}
}

func unexpectedNumber(text string) string {
	if !strings.ContainsAny(text, ".eE") {
		if _, err := strconv.ParseUint(text, 10, 64); err == nil {
			return "integer `" + text + "`"
		}
		if _, err := strconv.ParseInt(text, 10, 64); err == nil {
			return "integer `" + text + "`"
		}
	}
	value, _ := strconv.ParseFloat(text, 64)
	formatted := strconv.FormatFloat(value, 'f', -1, 64)
	if !math.IsInf(value, 0) && !math.IsNaN(value) && !strings.Contains(formatted, ".") {
		formatted += ".0"
	}
	return "floating point `" + formatted + "`"
}

func rustDebugString(text string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range text {
		out.WriteString(rustEscape(r, '"'))
	}
	out.WriteByte('"')
	return out.String()
}

func (r *jsonReader) skipValue() error {
	token, err := r.token()
	if err != nil {
		return err
	}
	if delim, ok := token.(json.Delim); !ok || (delim != '{' && delim != '[') {
		return nil
	}
	for depth := 1; depth > 0; {
		token, err := r.token()
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
	return nil
}

func (r *jsonReader) str() (string, error) {
	token, err := r.token()
	if err != nil {
		return "", err
	}
	if text, ok := token.(string); ok {
		return text, nil
	}
	return "", r.invalidType(token, "a string")
}

// object reads an object as a derived Deserialize does: field reads each of fields, the others are skipped, and the
// required ones must be there.
func (r *jsonReader) object(expected string, fields, required []string, field func(key string) error) error {
	token, err := r.token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return r.invalidType(token, expected)
	}
	seen := map[string]bool{}
	for r.decoder.More() {
		token, err := r.token()
		if err != nil {
			return err
		}
		key, _ := token.(string)
		if !slices.Contains(fields, key) {
			if err := r.skipValue(); err != nil {
				return err
			}
			continue
		}
		if seen[key] {
			return r.errorAt(fmt.Sprintf("duplicate field `%s`", key), r.decoder.InputOffset())
		}
		seen[key] = true
		if err := field(key); err != nil {
			return err
		}
	}
	if _, err := r.token(); err != nil {
		return err
	}
	for _, name := range required {
		if !seen[name] {
			return r.errorAt(fmt.Sprintf("missing field `%s`", name), r.decoder.InputOffset())
		}
	}
	return nil
}

func (r *jsonReader) end() error {
	offset := r.decoder.InputOffset()
	rest := r.text[offset:]
	trimmed := strings.TrimLeft(rest, " \t\n\r")
	if trimmed == "" {
		return nil
	}
	return r.errorAt("trailing characters", offset+int64(len(rest)-len(trimmed))+1)
}

func decodeRelease(text string) (release, error) {
	reader := newJSONReader(text)
	var decoded release
	err := reader.object("struct Release", []string{"tag_name", "html_url", "assets"}, []string{"tag_name", "html_url"},
		func(key string) error {
			var err error
			switch key {
			case "tag_name":
				decoded.tagName, err = reader.str()
			case "html_url":
				decoded.htmlURL, err = reader.str()
			case "assets":
				decoded.assets, err = reader.assets()
			}
			return err
		})
	if err == nil {
		err = reader.end()
	}
	if err != nil {
		return release{}, err
	}
	return decoded, nil
}

func (r *jsonReader) assets() ([]asset, error) {
	token, err := r.token()
	if err != nil {
		return nil, err
	}
	if token != json.Delim('[') {
		return nil, r.invalidType(token, "a sequence")
	}
	assets := []asset{}
	for r.decoder.More() {
		decoded, err := r.asset()
		if err != nil {
			return nil, err
		}
		assets = append(assets, decoded)
	}
	if _, err := r.token(); err != nil {
		return nil, err
	}
	return assets, nil
}

func (r *jsonReader) asset() (asset, error) {
	var decoded asset
	fields := []string{"name", "url"}
	err := r.object("struct Asset", fields, fields, func(key string) error {
		var err error
		if key == "name" {
			decoded.name, err = r.str()
		} else {
			decoded.url, err = r.str()
		}
		return err
	})
	return decoded, err
}

func decodeCache(text string) (cache, bool) {
	reader := newJSONReader(text)
	var decoded cache
	err := reader.object("struct Cache", []string{"checked_at", "latest"}, []string{"checked_at"}, func(key string) error {
		token, err := reader.token()
		if err != nil {
			return err
		}
		switch key {
		case "checked_at":
			number, ok := token.(json.Number)
			if !ok {
				return reader.invalidType(token, "u64")
			}
			decoded.checkedAt, err = strconv.ParseUint(string(number), 10, 64)
			return err
		default:
			switch value := token.(type) {
			case nil:
				decoded.latest = nil
			case string:
				decoded.latest = &value
			default:
				return reader.invalidType(token, "a string")
			}
			return nil
		}
	})
	if err != nil || reader.end() != nil {
		return cache{}, false
	}
	return decoded, true
}
