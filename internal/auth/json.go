package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	rawMessageType  = reflect.TypeFor[json.RawMessage]()
	unmarshalerType = reflect.TypeFor[json.Unmarshaler]()
)

// decodeStrict decodes like serde: a struct field is required unless its json
// tag says omitempty, and null is accepted only where a pointer or raw value
// stands. encoding/json alone fills missing fields with zero values, which
// would, for one, read a pending device-code poll as a token.
func decodeStrict(data []byte, target any) error {
	if err := json.Unmarshal(data, target); err != nil {
		return err
	}
	return checkRequired(data, reflect.TypeOf(target).Elem())
}

func checkRequired(data json.RawMessage, valueType reflect.Type) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		if valueType.Kind() == reflect.Pointer || valueType.Kind() == reflect.Interface || valueType == rawMessageType {
			return nil
		}
		return fmt.Errorf("invalid type: null, expected %s", valueType)
	}
	if valueType == rawMessageType || reflect.PointerTo(valueType).Implements(unmarshalerType) {
		return nil
	}
	switch valueType.Kind() {
	case reflect.Pointer:
		return checkRequired(data, valueType.Elem())
	case reflect.Slice:
		if valueType.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var elements []json.RawMessage
		if err := json.Unmarshal(data, &elements); err != nil {
			return err
		}
		for _, element := range elements {
			if err := checkRequired(element, valueType.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(data, &entries); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := checkRequired(entry, valueType.Elem()); err != nil {
				return err
			}
		}
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		for index := range valueType.NumField() {
			field := valueType.Field(index)
			name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
			if !field.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			raw, present := fields[name]
			if !present {
				if strings.Contains(options, "omitempty") {
					continue
				}
				return fmt.Errorf("missing field `%s`", name)
			}
			if err := checkRequired(raw, field.Type); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

// marshalCompact is json.Marshal without HTML escaping, the way serde_json
// writes request bodies.
func marshalCompact(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// marshalPretty writes value byte for byte as serde_json::to_string_pretty
// does: two-space indents, "key": value, no HTML or U+2028 escaping, object
// keys in insertion order and numbers in serde_json's form.
func marshalPretty(value any) ([]byte, error) {
	compact, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(compact))
	decoder.UseNumber()
	var out bytes.Buffer
	if err := writePrettyValue(&out, decoder, 0); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writePrettyValue(out *bytes.Buffer, decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token := token.(type) {
	case json.Delim:
		closing := byte(']')
		if token == '{' {
			closing = '}'
		}
		out.WriteByte(byte(token))
		if !decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return err
			}
			out.WriteByte(closing)
			return nil
		}
		for first := true; decoder.More(); first = false {
			if !first {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
			writeIndent(out, depth+1)
			if token == '{' {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				writeSerdeString(out, key.(string))
				out.WriteString(": ")
			}
			if err := writePrettyValue(out, decoder, depth+1); err != nil {
				return err
			}
		}
		if _, err := decoder.Token(); err != nil {
			return err
		}
		out.WriteByte('\n')
		writeIndent(out, depth)
		out.WriteByte(closing)
	case string:
		writeSerdeString(out, token)
	case json.Number:
		out.WriteString(serdeNumber(token))
	case bool:
		out.WriteString(strconv.FormatBool(token))
	case nil:
		out.WriteString("null")
	}
	return nil
}

func writeIndent(out *bytes.Buffer, depth int) {
	for range depth {
		out.WriteString("  ")
	}
}

func writeSerdeString(out *bytes.Buffer, text string) {
	const hexDigits = "0123456789abcdef"
	out.WriteByte('"')
	for index := 0; index < len(text); {
		character, size := utf8.DecodeRuneInString(text[index:])
		switch {
		case character == '"':
			out.WriteString(`\"`)
		case character == '\\':
			out.WriteString(`\\`)
		case character == '\b':
			out.WriteString(`\b`)
		case character == '\f':
			out.WriteString(`\f`)
		case character == '\n':
			out.WriteString(`\n`)
		case character == '\r':
			out.WriteString(`\r`)
		case character == '\t':
			out.WriteString(`\t`)
		case character < 0x20:
			out.WriteString(`\u00`)
			out.WriteByte(hexDigits[character>>4])
			out.WriteByte(hexDigits[character&0xf])
		default:
			out.WriteString(text[index : index+size])
		}
		index += size
	}
	out.WriteByte('"')
}

// serdeNumber formats a JSON number as serde_json re-serializes it: integers
// that fit 64 bits stay as they are, anything else becomes an f64 printed the
// way the ryu crate prints it.
func serdeNumber(number json.Number) string {
	text := number.String()
	if !strings.ContainsAny(text, ".eE") {
		if _, err := strconv.ParseUint(text, 10, 64); err == nil {
			return text
		}
		if _, err := strconv.ParseInt(text, 10, 64); err == nil {
			return text
		}
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
		return "null"
	}
	return ryuFormat(value)
}

func ryuFormat(value float64) string {
	if value == 0 {
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	scientific := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(scientific, "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	exponent, _ := strconv.Atoi(exponentText)
	length := len(digits)
	point := exponent + 1
	var out string
	switch {
	case point >= length && point <= 16:
		out = digits + strings.Repeat("0", point-length) + ".0"
	case point > 0 && point <= 16:
		out = digits[:point] + "." + digits[point:]
	case point > -5 && point <= 0:
		out = "0." + strings.Repeat("0", -point) + digits
	case length == 1:
		out = digits + "e" + strconv.Itoa(point-1)
	default:
		out = digits[:1] + "." + digits[1:] + "e" + strconv.Itoa(point-1)
	}
	return sign + out
}

func readAllLimited(body io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(body, 16<<20))
}
