package chat

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

const sectionSign = '§'

func containsSection(s string) bool { return strings.ContainsRune(s, sectionSign) }

// legacyToComponent is azalea's legacy_color_code_to_text_component: text
// with "§" codes split into styled siblings, "§r" starting a new section.
func legacyToComponent(legacy string) TextComponent {
	if legacy == "" {
		return TextComponent{}
	}
	chars := []rune(legacy)
	var sections, components []TextComponent
	var text strings.Builder
	style := Style{}
	split := func() {
		if text.Len() > 0 {
			components = append(components, TextComponent{Text: text.String(), Base: Base{Style: style}})
			text.Reset()
		}
	}
	for i := 0; i < len(chars); i++ {
		if chars[i] != sectionSign {
			text.WriteRune(chars[i])
			continue
		}
		if i+1 >= len(chars) {
			continue
		}
		code := chars[i+1]
		if code == '#' {
			color := string(chars[i+1 : min(i+8, len(chars))])
			split()
			if parsed, ok := ParseColor(color); ok {
				style.Color = &parsed
			} else {
				style.Color = nil
			}
			i += 6
		} else if f, ok := FormattingFromCode(code); ok {
			split()
			if f == Reset {
				sections = append(sections, emptyWithTextSiblings(components))
				components = nil
			}
			style = style.WithFormatting(f)
		}
		i++
	}
	components = append(components, TextComponent{Text: text.String(), Base: Base{Style: style}})
	sections = append(sections, emptyWithTextSiblings(components))
	if len(sections) == 1 {
		return sections[0]
	}
	return emptyWithTextSiblings(sections)
}

func emptyWithTextSiblings(components []TextComponent) TextComponent {
	siblings := make([]FormattedText, len(components))
	for i, c := range components {
		siblings[i] = c
	}
	return TextComponent{Base: Base{Siblings: siblings}}
}

// Formatters drive Render: Style turns the running style and a component's
// style into the text around it, Text transforms the text itself and Cleanup
// is what follows everything, given the last running style.
type Formatters struct {
	Style   func(running, next Style) (prefix, suffix string)
	Text    func(text string) string
	Cleanup func(running Style) string
}

// Render is azalea's to_custom_format: every component with text is written
// with the style it inherits merged with its own, starting from defaultStyle.
func Render(t FormattedText, f Formatters, defaultStyle Style) string {
	var out strings.Builder
	running := Style{}
	renderInto(&out, t, f, defaultStyle, &running)
	out.WriteString(f.Cleanup(running))
	return out.String()
}

func renderInto(out *strings.Builder, t FormattedText, f Formatters, parent Style, running *Style) {
	c := asTextComponent(t)
	expected := parent.MergedWith(c.Base.Style)
	if c.Text != "" {
		prefix, suffix := f.Style(*running, expected)
		out.WriteString(prefix)
		out.WriteString(f.Text(c.Text))
		out.WriteString(suffix)
		*running = expected
	}
	for _, sibling := range c.Base.Siblings {
		renderInto(out, sibling, f, expected, running)
	}
}

// asTextComponent is what rendering sees of a component: translations are
// filled in (an invalid one renders as nothing, siblings included) and the
// other kinds keep only their siblings and style.
func asTextComponent(t FormattedText) TextComponent {
	switch c := t.(type) {
	case nil:
		return TextComponent{}
	case TextComponent:
		return c
	case TranslatableComponent:
		translated, err := Translate(c)
		if err != nil {
			return TextComponent{}
		}
		return translated
	}
	return TextComponent{Base: t.base()}
}

// Plain is the text without styling, as azalea's Display.
func Plain(t FormattedText) string {
	return Render(t, Formatters{
		Style:   func(Style, Style) (string, string) { return "", "" },
		Text:    func(text string) string { return text },
		Cleanup: func(Style) string { return "" },
	}, Style{})
}

// ANSI is the text with ANSI escapes, starting from white.
func ANSI(t FormattedText) string { return ANSIWithStyle(t, DefaultStyle) }

func ANSIWithStyle(t FormattedText, defaultStyle Style) string {
	return Render(t, Formatters{
		Style: func(running, next Style) (string, string) { return running.CompareANSI(next), "" },
		Text:  func(text string) string { return text },
		Cleanup: func(running Style) string {
			if !running.IsEmpty() {
				return ansiReset
			}
			return ""
		},
	}, defaultStyle)
}

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", "<br>")

// HTML is the text as spans with inline CSS.
func HTML(t FormattedText) string {
	return Render(t, Formatters{
		Style: func(running, next Style) (string, string) {
			return `<span style="` + running.MergedWith(next).HTMLStyle() + `">`, "</span>"
		},
		Text:    htmlEscaper.Replace,
		Cleanup: func(Style) string { return "" },
	}, DefaultStyle)
}

// ErrBadTranslation is a "%<digit>" in a translation not followed by "$s".
var ErrBadTranslation = errors.New("invalid translation format")

// Translate is azalea's into_text_component: the en_us template for the key
// (else the fallback, else the key itself) with "%s", "%<n>$s" and "%%"
// filled in, as an empty component whose siblings are the pieces followed by
// the component's own siblings.
func Translate(c TranslatableComponent) (TextComponent, error) {
	template, ok := Translation(c.Key)
	if !ok {
		if c.Fallback != nil {
			template = *c.Fallback
		} else {
			template = c.Key
		}
	}
	chars := []rune(template)
	matched := 0
	var built strings.Builder
	var components []TextComponent
	for i := 0; i < len(chars); i++ {
		if chars[i] != '%' {
			built.WriteRune(chars[i])
			continue
		}
		if i+1 >= len(chars) {
			built.WriteRune('%')
			break
		}
		switch next := chars[i+1]; {
		case next == '%':
			i++
			built.WriteRune('%')
		case next == 's':
			i++
			components = append(components, Text(built.String()))
			built.Reset()
			components = append(components, Text(argumentString(argumentAt(c.Args, matched))))
			matched++
		case next >= '0' && next <= '9':
			if i+3 >= len(chars) || chars[i+2] != '$' || chars[i+3] != 's' {
				return TextComponent{}, ErrBadTranslation
			}
			i += 3
			built.WriteString(argumentString(argumentAt(c.Args, int(next-'0')-1)))
		default:
			built.WriteRune('%')
		}
	}
	components = append(components, Text(built.String()))
	result := emptyWithTextSiblings(components)
	result.Base.Style = c.Base.Style
	result.Base.Siblings = append(result.Base.Siblings, c.Base.Siblings...)
	return result, nil
}

func argumentAt(args []Argument, i int) Argument {
	if i < 0 || i >= len(args) {
		return StringArgument("")
	}
	return args[i]
}

// argumentString is the argument as azalea's Display prints it; a component
// argument loses its styling.
func argumentString(a Argument) string {
	switch v := a.(type) {
	case ShortArgument:
		return strconv.FormatInt(int64(v), 10)
	case IntArgument:
		return strconv.FormatInt(int64(v), 10)
	case LongArgument:
		return strconv.FormatInt(int64(v), 10)
	case FloatArgument:
		return rustFloat(float64(v), 32)
	case DoubleArgument:
		return rustFloat(float64(v), 64)
	case BoolArgument:
		return strconv.FormatBool(bool(v))
	case StringArgument:
		return string(v)
	case TextArgument:
		return Plain(v.Text)
	}
	return ""
}

// rustFloat is Rust's Display for floats: the shortest digits that read
// back, never in exponent form.
func rustFloat(f float64, bits int) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	return strconv.FormatFloat(f, 'f', -1, bits)
}
