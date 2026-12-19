package chat

import (
	"fmt"
	"strconv"
	"strings"
)

// TextColor is a color with, for the sixteen named ones, its name.
type TextColor struct {
	Value uint32
	Name  string
}

// ParseColor parses a color as Minecraft does: "#" and hex digits, or one of
// the sixteen names in any ASCII case.
func ParseColor(value string) (TextColor, bool) {
	if hex, ok := strings.CutPrefix(value, "#"); ok {
		// As Rust's u32::from_str_radix(hex, 16): an optional '+', then at
		// least one hex digit, without overflow.
		n, err := strconv.ParseUint(strings.TrimPrefix(hex, "+"), 16, 32)
		if err != nil {
			return TextColor{}, false
		}
		return TextColor{Value: uint32(n)}, true
	}
	name := asciiLower(value)
	for f := Black; f <= White; f++ {
		if f.Name() == name {
			color, _ := f.Color()
			return TextColor{Value: color, Name: name}, true
		}
	}
	return TextColor{}, false
}

// Serialize is the color as text components store it: the name when it has
// one, else "#RRGGBB".
func (c TextColor) Serialize() string {
	if c.Name != "" {
		return asciiLower(c.Name)
	}
	return c.Hex()
}

func (c TextColor) Hex() string { return fmt.Sprintf("#%06X", c.Value) }

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// Formatting is a legacy formatting code: a color, a decoration or reset.
type Formatting uint8

const (
	Black Formatting = iota
	DarkBlue
	DarkGreen
	DarkAqua
	DarkRed
	DarkPurple
	Gold
	Gray
	DarkGray
	Blue
	Green
	Aqua
	Red
	LightPurple
	Yellow
	White
	Obfuscated
	Strikethrough
	Bold
	Underline
	Italic
	Reset
)

var formattingNames = [...]string{
	"black", "dark_blue", "dark_green", "dark_aqua", "dark_red", "dark_purple", "gold", "gray", "dark_gray", "blue",
	"green", "aqua", "red", "light_purple", "yellow", "white", "obfuscated", "strikethrough", "bold", "underline", "italic", "reset",
}

const formattingCodes = "0123456789abcdefkmlnor"

var formattingColors = [...]uint32{
	0, 170, 43520, 43690, 11141120, 11141290, 16755200, 11184810, 5592405, 5592575,
	5635925, 5636095, 16733525, 16733695, 16777045, 16777215,
}

func (f Formatting) Name() string { return formattingNames[f] }

func (f Formatting) Code() rune { return rune(formattingCodes[f]) }

func (f Formatting) IsFormat() bool { return f >= Obfuscated }

// Color is the RGB value of a color formatting.
func (f Formatting) Color() (uint32, bool) {
	if f.IsFormat() {
		return 0, false
	}
	return formattingColors[f], true
}

// FormattingFromCode is the formatting a "§" code selects; codes are lower
// case only.
func FormattingFromCode(code rune) (Formatting, bool) {
	i := strings.IndexRune(formattingCodes, code)
	if i < 0 {
		return 0, false
	}
	return Formatting(i), true
}

// Style is how a component looks. Every field is optional; nil is unset and
// inherits from the parent.
type Style struct {
	Color         *TextColor
	ShadowColor   *uint32
	Bold          *bool
	Italic        *bool
	Underlined    *bool
	Strikethrough *bool
	Obfuscated    *bool
	ClickEvent    ClickEvent
	HoverEvent    HoverEvent
	Insertion     *string
	Font          *string
}

// DefaultStyle is what ANSI rendering starts from: white.
var DefaultStyle = Style{Color: &TextColor{Value: 16777215, Name: "white"}}

// IsEmpty reports whether no color or decoration is set; events, insertion
// and font do not count.
func (s Style) IsEmpty() bool {
	return s.Color == nil && s.decorations() == [5]*bool{}
}

// IsDefault reports whether nothing at all is set.
func (s Style) IsDefault() bool {
	return s.IsEmpty() && s.ShadowColor == nil && s.ClickEvent == nil && s.HoverEvent == nil &&
		s.Insertion == nil && s.Font == nil
}

// MergedWith is s with every field other sets taken from other.
func (s Style) MergedWith(other Style) Style {
	merged := Style{
		Color:         pick(other.Color, s.Color),
		ShadowColor:   pick(other.ShadowColor, s.ShadowColor),
		Bold:          pick(other.Bold, s.Bold),
		Italic:        pick(other.Italic, s.Italic),
		Underlined:    pick(other.Underlined, s.Underlined),
		Strikethrough: pick(other.Strikethrough, s.Strikethrough),
		Obfuscated:    pick(other.Obfuscated, s.Obfuscated),
		ClickEvent:    other.ClickEvent,
		HoverEvent:    other.HoverEvent,
		Insertion:     pick(other.Insertion, s.Insertion),
		Font:          pick(other.Font, s.Font),
	}
	if merged.ClickEvent == nil {
		merged.ClickEvent = s.ClickEvent
	}
	if merged.HoverEvent == nil {
		merged.HoverEvent = s.HoverEvent
	}
	return merged
}

func pick[T any](first, second *T) *T {
	if first != nil {
		return first
	}
	return second
}

// WithFormatting is s with a legacy code applied: a decoration turns on, a
// color replaces the color (unnamed), reset clears color and decorations.
func (s Style) WithFormatting(f Formatting) Style {
	yes := true
	switch f {
	case Bold:
		s.Bold = &yes
	case Italic:
		s.Italic = &yes
	case Underline:
		s.Underlined = &yes
	case Strikethrough:
		s.Strikethrough = &yes
	case Obfuscated:
		s.Obfuscated = &yes
	case Reset:
		s.Color, s.Bold, s.Italic, s.Underlined, s.Strikethrough, s.Obfuscated = nil, nil, nil, nil, nil, nil
	default:
		color, _ := f.Color()
		s.Color = &TextColor{Value: color}
	}
	return s
}

const (
	ansiBold          = "\x1b[1m"
	ansiItalic        = "\x1b[3m"
	ansiUnderlined    = "\x1b[4m"
	ansiStrikethrough = "\x1b[9m"
	ansiObfuscated    = "\x1b[8m"
	ansiReset         = "\x1b[m"
)

func ansiRGB(value uint32) string {
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", value>>16&0xff, value>>8&0xff, value&0xff)
}

func isTrue(b *bool) bool { return b != nil && *b }

// decorations are s's decorations in the order of decorationKeys and
// decorationCodes.
func (s Style) decorations() [5]*bool {
	return [5]*bool{s.Bold, s.Italic, s.Underlined, s.Strikethrough, s.Obfuscated}
}

var (
	decorationKeys  = [5]string{"bold", "italic", "underlined", "strikethrough", "obfuscated"}
	decorationCodes = [5]string{ansiBold, ansiItalic, ansiUnderlined, ansiStrikethrough, ansiObfuscated}
)

// CompareANSI is the ANSI escape that turns styling s into after: a reset
// when a decoration turns off, then whatever turns on and a changed color.
func (s Style) CompareANSI(after Style) string {
	var out strings.Builder
	before := s
	was, now := s.decorations(), after.decorations()
	for i := range was {
		if isTrue(was[i]) && !isTrue(now[i]) {
			out.WriteString(ansiReset)
			before, was = Style{}, [5]*bool{}
			break
		}
	}
	for i, code := range decorationCodes {
		if !isTrue(was[i]) && isTrue(now[i]) {
			out.WriteString(code)
		}
	}
	colorChanged := before.Color == nil && after.Color != nil ||
		before.Color != nil && after.Color != nil && before.Color.Value != after.Color.Value
	if colorChanged {
		out.WriteString(ansiRGB(after.Color.Value))
	}
	return out.String()
}

// HTMLStyle is the CSS for s.
func (s Style) HTMLStyle() string {
	var out strings.Builder
	if s.Color != nil {
		out.WriteString("color:" + s.Color.Hex() + ";")
	}
	if s.Bold != nil {
		out.WriteString("font-weight:" + choose(*s.Bold, "bold", "normal") + ";")
	}
	if s.Italic != nil {
		out.WriteString("font-style:" + choose(*s.Italic, "italic", "normal") + ";")
	}
	if s.Underlined != nil {
		out.WriteString("text-decoration:" + choose(*s.Underlined, "underline", "none") + ";")
	}
	if s.Strikethrough != nil {
		out.WriteString("text-decoration:" + choose(*s.Strikethrough, "line-through", "none") + ";")
	}
	if isTrue(s.Obfuscated) {
		out.WriteString("filter:blur(2px);")
	}
	return out.String()
}

func choose(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}
