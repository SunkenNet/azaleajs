package chat

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
)

func mustParse(t *testing.T, text string) FormattedText {
	t.Helper()
	c, err := ParseJSON([]byte(text))
	if err != nil {
		t.Fatalf("ParseJSON(%s): %v", text, err)
	}
	return c
}

func colorStyle(name string) Style {
	c, ok := ParseColor(name)
	if !ok {
		panic("bad color " + name)
	}
	return Style{Color: &c}
}

func ptr[T any](v T) *T { return &v }

func TestDeserializeTranslation(t *testing.T) {
	tests := []struct {
		name string
		json string
		want FormattedText
	}{
		{"args", `{"translate": "translation.test.args", "with": ["a", "b"]}`, TranslatableComponent{
			Key:  "translation.test.args",
			Args: []Argument{StringArgument("a"), StringArgument("b")},
		}},
		{"fallback", `{"translate": "translation.test.undefined", "fallback": "fallback: %s", "with": ["a"]}`, TranslatableComponent{
			Key:      "translation.test.undefined",
			Fallback: ptr("fallback: %s"),
			Args:     []Argument{StringArgument("a")},
		}},
		{"primitive args", `{"translate":"commands.list.players", "with": [1, 65536, "<players>", {"text": "unused", "color": "red"}]}`, TranslatableComponent{
			Key: "commands.list.players",
			Args: []Argument{
				ShortArgument(1),
				IntArgument(65536),
				StringArgument("<players>"),
				TextArgument{TextComponent{Text: "unused", Base: Base{Style: colorStyle("red")}}},
			},
		}},
		{"wider args", `{"translate":"k","with":[4294967296, 2.5, true, "12"]}`, TranslatableComponent{
			Key:  "k",
			Args: []Argument{LongArgument(4294967296), FloatArgument(2.5), BoolArgument(true), ShortArgument(12)},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := mustParse(t, test.json); !reflect.DeepEqual(got, test.want) {
				t.Errorf("got  %#v\nwant %#v", got, test.want)
			}
		})
	}
}

func TestDeserializeRejects(t *testing.T) {
	inputs := []string{
		`{"translate": "translation.test.args", "with": {}}`,
		`{"translate": "translation.test.undefined", "fallback": {"text": "invalid"}}`,
		`{"text":"a","color":"notacolor"}`,
		`{"text":"a","shadow_color":-1}`,
		`{"text":"a","bold":"true"}`,
		`{"text":"a","extra":"b"}`,
		`{"selector":"@a"}`,
		`{"object":"atlas","sprite":"item/apple"}`,
		`{"score":{"name":"a","objective":"b","extra":1}}`,
		`{"keybind":5}`,
		`5`,
		`true`,
		`null`,
		`[1]`,
		`{}`,
	}
	for _, in := range inputs {
		if c, err := ParseJSON([]byte(in)); err == nil {
			t.Errorf("ParseJSON(%s) = %#v, want an error", in, c)
		}
	}
	var noVariant *NoVariantError
	if _, err := ParseJSON([]byte(`{}`)); !errors.As(err, &noVariant) {
		t.Errorf("error is not a NoVariantError: %v", err)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		in   string
		out  string
	}{
		{"string", `"plain"`, `"plain"`},
		{"text map without style", `{"text":"plain"}`, `"plain"`},
		{"style after extra", `{"bold":true,"extra":["b"],"text":"a"}`, `{"text":"a","extra":["b"],"bold":true}`},
		{"every style key", `{"text":"a","font":"f","insertion":"i","obfuscated":false,"strikethrough":true,"underlined":false,"italic":true,"bold":false,"shadow_color":4294967295,"color":"#0A0B0C"}`,
			`{"text":"a","color":"#0A0B0C","shadow_color":4294967295,"bold":false,"italic":true,"underlined":false,"strikethrough":true,"obfuscated":false,"insertion":"i","font":"f"}`},
		{"named color case", `{"text":"a","color":"RED"}`, `{"text":"a","color":"red"}`},
		{"unknown keys ignored", `{"text":"a","weird":1}`, `"a"`},
		{"list", `["a",{"text":"b","color":"red"}]`, `{"text":"","extra":["a",{"text":"b","color":"red"}]}`},
		{"list takes first style", `[{"text":"a","italic":true},"b"]`, `{"text":"","extra":[{"text":"a","italic":true},"b"],"italic":true}`},
		{"single list", `[{"text":"x","bold":true}]`, `{"text":"x","bold":true}`},
		{"empty list", `[]`, `""`},
		{"legacy text is wrapped", `"Hello §aworld"`, `{"text":"","extra":[{"text":"","extra":["Hello ",{"text":"world","color":"#55FF55"}]}]}`},
		{"legacy text with style", `{"text":"§ax","bold":true}`, `{"text":"","extra":[{"text":"","extra":[{"text":"x","color":"#55FF55"}]}],"bold":true}`},
		{"translatable", `{"with":[1,2.5,"s",{"text":"t","color":"red"}],"fallback":"f","translate":"k"}`, `{"translate":"k","fallback":"f","with":[1,2.5,"s",{"text":"t","color":"red"}]}`},
		{"translatable no args", `{"translate":"k","with":[]}`, `{"translate":"k"}`},
		{"keybind", `{"keybind":"key.jump","color":"gold"}`, `{"keybind":"key.jump","color":"gold"}`},
		{"score", `{"score":{"name":"@p","objective":"o"}}`, `{"score":{"name":"@p","objective":"o"}}`},
		{"score selector holder", `{"score":{"name":{"x":1},"objective":"o"}}`, `{"score":{"name":{},"objective":"o"}}`},
		{"selector", `{"selector":"@a","separator":", "}`, `{"selector":{},"separator":", "}`},
		{"nbt", `{"nbt":"a.b","interpret":true,"plain":false,"block":"1 2 3"}`, `{"nbt":"a.b","interpret":true}`},
		{"nbt lenient", `{"nbt":"a.b","interpret":"yes","separator":7}`, `{"nbt":"a.b"}`},
		{"atlas object", `{"object":{"atlas":"blocks","sprite":"item/apple","object":"atlas"}}`, `{"object":{"atlas":"minecraft:blocks","sprite":"minecraft:item/apple","object":"atlas"}}`},
		{"player object", `{"object":{"player":{"name":"x"},"hat":false,"object":"player"},"fallback":"f"}`, `{"object":{"player":{},"object":"player"},"fallback":"f"}`},
		{"open url", `{"text":"a","click_event":{"action":"open_url","url":"https://x"}}`, `{"text":"a","click_event":{"url":"https://x","action":"open_url"}}`},
		{"run command", `{"text":"a","click_event":{"action":"run_command","command":"/x"}}`, `{"text":"a","click_event":{"command":"/x","action":"run_command"}}`},
		{"suggest command", `{"text":"a","click_event":{"action":"suggest_command","command":"/x"}}`, `{"text":"a","click_event":{"command":"/x","action":"suggest_command"}}`},
		{"open file", `{"text":"a","click_event":{"action":"open_file","path":"p"}}`, `{"text":"a","click_event":{"path":"p","action":"open_file"}}`},
		{"copy", `{"text":"a","click_event":{"action":"copy_to_clipboard","value":"v"}}`, `{"text":"a","click_event":{"value":"v","action":"copy_to_clipboard"}}`},
		{"show dialog", `{"text":"a","click_event":{"action":"show_dialog","dialog":"d"}}`, `{"text":"a","click_event":{"action":"show_dialog"}}`},
		{"change page from string", `{"text":"a","click_event":{"action":"change_page","page":"5"}}`, `{"text":"a","click_event":{"page":5,"action":"change_page"}}`},
		{"custom", `{"text":"a","click_event":{"action":"custom","id":"a:b","payload":{"k":[1,2],"f":1.5}}}`, `{"text":"a","click_event":{"id":"a:b","payload":{"k":[1,2],"f":1.5},"action":"custom"}}`},
		{"custom ignores unknown keys", `{"text":"a","click_event":{"action":"custom","id":"a:b","payload":1,"x":1}}`, `{"text":"a","click_event":{"id":"a:b","payload":1,"action":"custom"}}`},
		{"unknown click", `{"text":"a","click_event":{"action":"nope"}}`, `{"text":"a","click_event":{}}`},
		{"show text", `{"text":"a","hover_event":{"action":"show_text","value":["x","y"]}}`, `{"text":"a","hover_event":{"value":{"text":"","extra":["x","y"]},"action":"show_text"}}`},
		{"show item", `{"text":"a","hover_event":{"action":"show_item","id":"minecraft:stone"}}`, `{"text":"a","hover_event":{"action":"show_item"}}`},
		{"show entity", `{"text":"a","hover_event":{"action":"show_entity","id":5,"name":"n"}}`, `{"text":"a","hover_event":{"id":5,"name":"n","action":"show_entity"}}`},
		{"vanilla show entity", `{"text":"a","hover_event":{"action":"show_entity","id":"minecraft:pig","uuid":[1,2,3,4]}}`, `{"text":"a","hover_event":{}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := mustParse(t, test.in)
			out, err := MarshalJSON(c)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != test.out {
				t.Errorf("MarshalJSON =\n %s\nwant\n %s", out, test.out)
			}
			again := mustParse(t, string(out))
			if !reflect.DeepEqual(again, mustParse(t, test.out)) {
				t.Errorf("re-reading the output differs")
			}

			fromNBT, err := FromNBT(ToNBT(c))
			if err != nil {
				t.Fatalf("FromNBT(ToNBT): %v", err)
			}
			out2, _ := MarshalJSON(fromNBT)
			if string(out2) != test.out {
				t.Errorf("through NBT =\n %s\nwant\n %s", out2, test.out)
			}
		})
	}
}

func TestToNBT(t *testing.T) {
	yes := true
	tests := []struct {
		name string
		in   FormattedText
		want nbt.Tag
	}{
		{"plain", TextComponent{Text: "hi"}, nbt.String("hi")},
		{"nil", nil, nbt.String("")},
		{"styled", TextComponent{Text: "a", Base: Base{Style: Style{Bold: &yes, ShadowColor: ptr(uint32(7))}}},
			compound("text", nbt.String("a"), "shadow_color", nbt.Long(7), "bold", nbt.Byte(1))},
		{"mixed extra", TextComponent{Base: Base{Siblings: []FormattedText{TextComponent{Text: "a"}, TextComponent{Text: "b", Base: Base{Style: colorStyle("red")}}}}},
			compound("text", nbt.String(""), "extra", nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
				compound("", nbt.String("a")),
				compound("text", nbt.String("b"), "color", nbt.String("red")),
			}})},
		{"translatable args", TranslatableComponent{Key: "k", Args: []Argument{ShortArgument(1), FloatArgument(0.5), BoolArgument(false)}},
			compound("translate", nbt.String("k"), "with", nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
				compound("", nbt.Short(1)), compound("", nbt.Float(0.5)), compound("", nbt.Byte(0)),
			}})},
		{"custom payload", TextComponent{Text: "a", Base: Base{Style: Style{ClickEvent: CustomClick{ID: "x:y", Payload: nbt.IntArray{1, 2}}}}},
			compound("text", nbt.String("a"), "click_event", compound(
				"id", nbt.String("x:y"),
				"payload", nbt.List{ElementID: nbt.IntID, Elements: []nbt.Tag{nbt.Int(1), nbt.Int(2)}},
				"action", nbt.String("custom"),
			))},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ToNBT(test.in); !reflect.DeepEqual(got, test.want) {
				t.Errorf("ToNBT =\n %s\nwant\n %s", nbt.SNBT(got), nbt.SNBT(test.want))
			}
		})
	}
}

func TestFromNBTQuirks(t *testing.T) {
	tests := []struct {
		name string
		tag  nbt.Tag
		want FormattedText
	}{
		{"numeric bool", compound("text", nbt.String("a"), "bold", nbt.Int(2)),
			TextComponent{Text: "a", Base: Base{Style: Style{Bold: ptr(true)}}}},
		{"byte array as list", compound("translate", nbt.String("k"), "with", nbt.ByteArray{1, 255}),
			TranslatableComponent{Key: "k", Args: []Argument{ShortArgument(1), ShortArgument(-1)}}},
		{"bool argument comes back a short", ToNBT(TranslatableComponent{Key: "k", Args: []Argument{BoolArgument(true)}}),
			TranslatableComponent{Key: "k", Args: []Argument{ShortArgument(1)}}},
		{"unwrapped list", nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
			compound("", nbt.String("a")),
			compound("", nbt.String("b")),
		}}, TextComponent{Base: Base{Siblings: []FormattedText{TextComponent{Text: "a"}, TextComponent{Text: "b"}}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := FromNBT(test.tag)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got  %#v\nwant %#v", got, test.want)
			}
		})
	}
}

func TestWire(t *testing.T) {
	c := mustParse(t, `{"text":"a","color":"red","extra":["b",{"translate":"k","with":["x"]}],"hover_event":{"action":"show_text","value":"h"}}`)
	var w buf.Writer
	Write(&w, c)
	Write(&w, TextComponent{Text: "hi"})
	if w.Err() != nil {
		t.Fatal(w.Err())
	}
	if tail := []byte{8, 0, 2, 'h', 'i'}; !bytes.HasSuffix(w.B, tail) {
		t.Errorf("plain text written as % x", w.B)
	}
	r := buf.NewReader(append(w.B, nbt.EndID))
	if got := Read(r); !reflect.DeepEqual(got, c) {
		t.Errorf("Read = %#v", got)
	}
	if got := Read(r); !reflect.DeepEqual(got, TextComponent{Text: "hi"}) {
		t.Errorf("Read = %#v", got)
	}
	if got := Read(r); !reflect.DeepEqual(got, TextComponent{}) {
		t.Errorf("Read of End = %#v", got)
	}
	if err := r.Done(); err != nil {
		t.Error(err)
	}

	bad := []struct {
		name string
		data []byte
	}{
		{"int tag", []byte{nbt.IntID, 0, 0, 0, 1}},
		{"truncated", []byte{nbt.StringID, 0, 5, 'a'}},
		{"unknown id", []byte{99}},
		{"empty", nil},
		{"compound without text", []byte{nbt.CompoundID, nbt.ByteID, 0, 1, 'x', 1, 0}},
	}
	for _, test := range bad {
		r := buf.NewReader(test.data)
		Read(r)
		if r.Err() == nil {
			t.Errorf("%s: Read did not fail", test.name)
		}
	}
}

// nestedExtra is a text component whose "extra" nests levels deep: each level
// is a compound holding a list of compounds, so the innermost compound sits at
// container depth 2*levels+1.
func nestedExtra(levels int) []byte {
	b := []byte{nbt.CompoundID}
	for range levels {
		b = append(b, nbt.StringID, 0, 4, 't', 'e', 'x', 't', 0, 0)
		b = append(b, nbt.ListID, 0, 5, 'e', 'x', 't', 'r', 'a', nbt.CompoundID, 0, 0, 0, 1)
	}
	b = append(b, nbt.StringID, 0, 4, 't', 'e', 'x', 't', 0, 1, 'x', nbt.EndID)
	for range levels {
		b = append(b, nbt.EndID)
	}
	return b
}

func TestWireDepth(t *testing.T) {
	r := buf.NewReader(nestedExtra(255))
	got := Read(r)
	if err := r.Done(); err != nil {
		t.Fatalf("255 levels: %v", err)
	}
	if Plain(got) != "x" {
		t.Errorf("Plain = %q", Plain(got))
	}
	r = buf.NewReader(nestedExtra(256))
	Read(r)
	if !errors.Is(r.Err(), nbt.ErrMaxDepth) {
		t.Errorf("256 levels: %v", r.Err())
	}
}

func TestDeepFailingInputIsFast(t *testing.T) {
	var b strings.Builder
	const depth = 250
	for range depth {
		b.WriteString(`{"translate":"k","color":"red","extra":[`)
	}
	b.WriteString(`{"text":5}`)
	for range depth {
		b.WriteString(`]}`)
	}
	if _, err := ParseJSON([]byte(b.String())); err == nil {
		t.Error("no error")
	}
	b.Reset()
	for range depth {
		b.WriteString(`[`)
	}
	b.WriteString(`5`)
	for range depth {
		b.WriteString(`]`)
	}
	if _, err := ParseJSON([]byte(b.String())); err == nil {
		t.Error("no error")
	}
}

func TestTranslate(t *testing.T) {
	abcd := []Argument{StringArgument("a"), StringArgument("b"), StringArgument("c"), StringArgument("d")}
	tests := []struct {
		name string
		c    TranslatableComponent
		want string
	}{
		{"none", TranslatableComponent{Key: "translation.test.none"}, "Hello, world!"},
		{"complex", TranslatableComponent{Key: "translation.test.complex", Args: abcd}, "Prefix, ab again b and a lastly c and also a again!"},
		{"escape", TranslatableComponent{Key: "translation.test.escape", Args: abcd}, "%s %a %%s %%b"},
		{"invalid", TranslatableComponent{Key: "translation.test.invalid", Args: abcd}, "hi %"},
		{"invalid2", TranslatableComponent{Key: "translation.test.invalid2", Args: abcd}, "hi %  s"},
		{"undefined", TranslatableComponent{Key: "translation.test.undefined", Args: abcd[:1]}, "translation.test.undefined"},
		{"fallback", TranslatableComponent{Key: "translation.test.undefined", Fallback: ptr("translation fallback: %s"), Args: abcd[:1]}, "translation fallback: a"},
		{"missing args", TranslatableComponent{Key: "x", Fallback: ptr("[%s|%s|%2$s|%0$s]"), Args: abcd[:1]}, "[a|||]"},
		{"bad positional", TranslatableComponent{Key: "x", Fallback: ptr("%1s"), Args: abcd, Base: Base{Siblings: []FormattedText{TextComponent{Text: "gone"}}}}, ""},
		{"number args", TranslatableComponent{Key: "x", Fallback: ptr("%s %s %s %s"), Args: []Argument{FloatArgument(0.1), DoubleArgument(1e21), BoolArgument(true), LongArgument(-5)}}, "0.1 1000000000000000000000 true -5"},
		{"text arg loses style", TranslatableComponent{Key: "x", Fallback: ptr("<%s>"), Args: []Argument{TextArgument{TextComponent{Text: "t", Base: Base{Style: colorStyle("red")}}}}}, "<t>"},
		{"siblings follow", TranslatableComponent{Key: "translation.test.none", Base: Base{Siblings: []FormattedText{TextComponent{Text: " more"}}}}, "Hello, world! more"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Plain(test.c); got != test.want {
				t.Errorf("Plain = %q, want %q", got, test.want)
			}
		})
	}
	if _, err := Translate(TranslatableComponent{Key: "x", Fallback: ptr("%1s")}); !errors.Is(err, ErrBadTranslation) {
		t.Errorf("Translate error = %v", err)
	}
	if v, ok := Translation("block.minecraft.stone"); !ok || v != "Stone" {
		t.Errorf("Translation(block.minecraft.stone) = %q, %v", v, ok)
	}
}

func rgb(value uint32) string { return ansiRGB(value) }

func color(f Formatting) string {
	v, _ := f.Color()
	return rgb(v)
}

func TestANSI(t *testing.T) {
	tests := []struct {
		name string
		c    FormattedText
		want string
	}{
		{"basic", mustParse(t, `{"text": "hello", "color": "red", "bold": true}`), "\x1b[1m\x1b[38;2;255;85;85mhello\x1b[m"},
		{"running styles", mustParse(t, `[{"text":"a","color":"red"},"b"]`), color(Red) + "ab" + ansiReset},
		{"running styles 2", mustParse(t, `[{"text":"","extra":[{"text":"a","color":"red"}]},{"text":"b"}]`), color(Red) + "a" + color(White) + "b" + ansiReset},
		{"complex", mustParse(t, `[
			{"text": "hello", "color": "red", "bold": true, "italic": true, "underlined": true, "adsfsf": "this should be ignored",
			 "extra": [{"text": " ", "underlined": false}, {"text": "world", "bold": false, "strikethrough": true, "color": "#abcdef"}]},
			{"text": " asdf", "italic": false, "obfuscated": true, "strikethrough": false},
			{"text": "!", "bold": true}]`),
			ansiBold + ansiItalic + ansiUnderlined + color(Red) + "hello" +
				ansiReset + ansiBold + ansiItalic + color(Red) + " " +
				ansiReset + ansiItalic + ansiUnderlined + ansiStrikethrough + rgb(0xabcdef) + "world" +
				ansiReset + ansiBold + ansiUnderlined + ansiObfuscated + color(Red) + " asdf" +
				ansiReset + ansiBold + ansiItalic + ansiUnderlined + color(Red) + "!" + ansiReset},
		{"from string", mustParse(t, `"foo"`), "\x1b[38;2;255;255;255mfoo\x1b[m"},
		{"hypixel motd", Text("§aHypixel Network  §c[1.8-1.18]\n§b§lHAPPY HOLIDAYS"),
			color(Green) + "Hypixel Network  " + color(Red) + "[1.8-1.18]\n" + ansiBold + color(Aqua) + "HAPPY HOLIDAYS" + ansiReset},
		{"legacy codes", Text("§lHello §r§1w§2o§3r§4l§5d"),
			ansiBold + color(White) + "Hello " + ansiReset + color(DarkBlue) + "w" + color(DarkGreen) + "o" + color(DarkAqua) + "r" + color(DarkRed) + "l" + color(DarkPurple) + "d" + ansiReset},
		{"legacy rgb", Text("§#Ff0000This is a test message"), rgb(0xff0000) + "This is a test message" + ansiReset},
		{"empty", TextComponent{}, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ANSI(test.c); got != test.want {
				t.Errorf("ANSI =\n %q\nwant\n %q", got, test.want)
			}
		})
	}

	inherited := ANSI(mustParse(t, `{"translate": "advancements.story.smelt_iron.title", "color": "green", "with": [{"text": "Acquire Hardware"}]}`))
	if !strings.Contains(inherited, "\x1b[38;2;85;255;85m") {
		t.Errorf("translation lost its color: %q", inherited)
	}
}

func TestHTML(t *testing.T) {
	tests := []struct {
		c    FormattedText
		want string
	}{
		{Text("§aHypixel Network  §c[1.8-1.18]\n§b§lHAPPY HOLIDAYS"),
			`<span style="color:#55FF55;">Hypixel Network  </span><span style="color:#FF5555;">[1.8-1.18]<br></span><span style="color:#55FFFF;font-weight:bold;">HAPPY HOLIDAYS</span>`},
		{Text("§a<b>&\n§b</b>"),
			`<span style="color:#55FF55;">&lt;b&gt;&amp;<br></span><span style="color:#55FFFF;">&lt;/b&gt;</span>`},
	}
	for _, test := range tests {
		if got := HTML(test.c); got != test.want {
			t.Errorf("HTML =\n %s\nwant\n %s", got, test.want)
		}
	}
}

func TestPlain(t *testing.T) {
	tests := []struct {
		json string
		want string
	}{
		{`"a§lb"`, "ab"},
		{`{"text":"a","extra":[{"keybind":"key.jump","extra":["b"]},{"score":{"name":"x","objective":"o"}},"c"]}`, "abc"},
		{`{"translate":"chat.type.text","with":["Steve","hello"]}`, "<Steve> hello"},
		{`{"translate":"multiplayer.player.joined","with":[{"text":"Alex","color":"yellow"}],"color":"yellow"}`, "Alex joined the game"},
	}
	for _, test := range tests {
		if got := Plain(mustParse(t, test.json)); got != test.want {
			t.Errorf("Plain(%s) = %q, want %q", test.json, got, test.want)
		}
	}
}

func TestStyle(t *testing.T) {
	if c, _ := ParseColor("red"); c.Value != 16733525 {
		t.Errorf("red = %d", c.Value)
	}
	if c, _ := ParseColor("#a1b2c3"); c.Value != 10597059 {
		t.Errorf("#a1b2c3 = %d", c.Value)
	}
	for _, bad := range []string{"#", "#xyz", "#100000000", "reset", "bold", ""} {
		if c, ok := ParseColor(bad); ok {
			t.Errorf("ParseColor(%q) = %v", bad, c)
		}
	}
	if c, ok := ParseColor("#+1"); !ok || c.Value != 1 {
		t.Errorf("ParseColor(#+1) = %v, %v", c, ok)
	}

	yes, no := true, false
	if got := (Style{Bold: &yes, Italic: &yes}).CompareANSI(Style{Bold: &no, Italic: &yes}); got != ansiReset+ansiItalic {
		t.Errorf("should reset: %q", got)
	}
	if got := (Style{Bold: &yes}).CompareANSI(Style{Bold: &yes, Italic: &yes}); got != ansiItalic {
		t.Errorf("shouldn't reset: %q", got)
	}
	if f, ok := FormattingFromCode('a'); !ok || f != Green {
		t.Errorf("from code a = %v", f)
	}
	if _, ok := FormattingFromCode('A'); ok {
		t.Error("upper-case code accepted")
	}
	style := Style{}.WithFormatting(Bold).WithFormatting(Red)
	if style.Color == nil || *style.Color != (TextColor{Value: 16733525}) || !isTrue(style.Bold) {
		t.Errorf("apply formatting = %+v", style)
	}
}

func compound(namesAndValues ...any) nbt.Compound {
	c := nbt.Compound{}
	for i := 0; i < len(namesAndValues); i += 2 {
		c = append(c, nbt.Entry{Name: namesAndValues[i].(string), Value: namesAndValues[i+1].(nbt.Tag)})
	}
	return c
}
