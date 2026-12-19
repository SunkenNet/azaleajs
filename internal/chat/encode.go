package chat

import (
	"azaleajs/internal/nbt"
)

// encoder writes components in azalea-codec's order: a struct's own fields,
// then its flattened base ("extra", then the style), and a tagged variant's
// tag last.
type encoder struct{ s sink }

func (e encoder) formattedText(t FormattedText) any {
	switch c := t.(type) {
	case nil:
		return e.s.str("")
	case TextComponent:
		if c.Base.IsDefault() {
			return e.s.str(c.Text)
		}
		return e.withBase([]sinkEntry{{"text", e.s.str(c.Text)}}, c.Base)
	case TranslatableComponent:
		entries := []sinkEntry{{"translate", e.s.str(c.Key)}}
		if c.Fallback != nil {
			entries = append(entries, sinkEntry{"fallback", e.s.str(*c.Fallback)})
		}
		if len(c.Args) > 0 {
			args := make([]any, len(c.Args))
			for i, a := range c.Args {
				args[i] = e.argument(a)
			}
			entries = append(entries, sinkEntry{"with", e.s.list(args)})
		}
		return e.withBase(entries, c.Base)
	case KeybindComponent:
		return e.withBase([]sinkEntry{{"keybind", e.s.str(c.Keybind)}}, c.Base)
	case ScoreComponent:
		var name any
		if holder, ok := c.Name.(NamedScoreHolder); ok {
			name = e.s.str(string(holder))
		} else {
			name = e.s.object(nil)
		}
		score := e.s.object([]sinkEntry{{"name", name}, {"objective", e.s.str(c.Objective)}})
		return e.withBase([]sinkEntry{{"score", score}}, c.Base)
	case SelectorComponent:
		separator := e.s.object(nil)
		if c.Separator != nil {
			separator = e.formattedText(c.Separator)
		}
		return e.withBase([]sinkEntry{{"selector", e.s.object(nil)}, {"separator", separator}}, c.Base)
	case NBTComponent:
		entries := []sinkEntry{{"nbt", e.s.str(c.Path)}}
		if c.Interpret {
			entries = append(entries, sinkEntry{"interpret", e.s.boolean(true)})
		}
		if c.Plain {
			entries = append(entries, sinkEntry{"plain", e.s.boolean(true)})
		}
		if c.Separator != nil {
			entries = append(entries, sinkEntry{"separator", e.formattedText(c.Separator)})
		}
		return e.withBase(entries, c.Base)
	case ObjectComponent:
		entries := []sinkEntry{{"object", e.objectInfo(c.Object)}}
		if c.Fallback != nil {
			entries = append(entries, sinkEntry{"fallback", e.formattedText(c.Fallback)})
		}
		return e.withBase(entries, c.Base)
	}
	return e.s.str("")
}

func (e encoder) withBase(entries []sinkEntry, b Base) any {
	if len(b.Siblings) > 0 {
		siblings := make([]any, len(b.Siblings))
		for i, sibling := range b.Siblings {
			siblings[i] = e.formattedText(sibling)
		}
		entries = append(entries, sinkEntry{"extra", e.s.list(siblings)})
	}
	return e.s.object(e.style(entries, b.Style))
}

func (e encoder) style(entries []sinkEntry, s Style) []sinkEntry {
	if s.Color != nil {
		entries = append(entries, sinkEntry{"color", e.s.str(s.Color.Serialize())})
	}
	if s.ShadowColor != nil {
		entries = append(entries, sinkEntry{"shadow_color", e.s.num(number{kind: longNumber, integer: int64(*s.ShadowColor)})})
	}
	for i, flag := range s.decorations() {
		if flag != nil {
			entries = append(entries, sinkEntry{decorationKeys[i], e.s.boolean(*flag)})
		}
	}
	if s.ClickEvent != nil {
		entries = append(entries, sinkEntry{"click_event", e.clickEvent(s.ClickEvent)})
	}
	if s.HoverEvent != nil {
		entries = append(entries, sinkEntry{"hover_event", e.hoverEvent(s.HoverEvent)})
	}
	if s.Insertion != nil {
		entries = append(entries, sinkEntry{"insertion", e.s.str(*s.Insertion)})
	}
	if s.Font != nil {
		entries = append(entries, sinkEntry{"font", e.s.str(*s.Font)})
	}
	return entries
}

func (e encoder) argument(a Argument) any {
	switch v := a.(type) {
	case ShortArgument:
		return e.s.num(number{kind: shortNumber, integer: int64(v)})
	case IntArgument:
		return e.s.num(number{kind: intNumber, integer: int64(v)})
	case LongArgument:
		return e.s.num(number{kind: longNumber, integer: int64(v)})
	case FloatArgument:
		return e.s.num(number{kind: floatNumber, float: float64(v)})
	case DoubleArgument:
		return e.s.num(number{kind: doubleNumber, float: float64(v)})
	case BoolArgument:
		return e.s.boolean(bool(v))
	case StringArgument:
		return e.s.str(string(v))
	case TextArgument:
		return e.formattedText(v.Text)
	}
	return e.s.str("")
}

func (e encoder) tagged(entries []sinkEntry, tag string) any {
	return e.s.object(append(entries, sinkEntry{"action", e.s.str(tag)}))
}

func (e encoder) clickEvent(c ClickEvent) any {
	switch v := c.(type) {
	case OpenURL:
		return e.tagged([]sinkEntry{{"url", e.s.str(v.URL)}}, "open_url")
	case OpenFile:
		return e.tagged([]sinkEntry{{"path", e.s.str(v.Path)}}, "open_file")
	case RunCommand:
		return e.tagged([]sinkEntry{{"command", e.s.str(v.Command)}}, "run_command")
	case SuggestCommand:
		return e.tagged([]sinkEntry{{"command", e.s.str(v.Command)}}, "suggest_command")
	case ShowDialog:
		return e.tagged(nil, "show_dialog")
	case ChangePage:
		return e.tagged([]sinkEntry{{"page", e.s.num(number{kind: intNumber, integer: int64(v.Page)})}}, "change_page")
	case CopyToClipboard:
		return e.tagged([]sinkEntry{{"value", e.s.str(v.Value)}}, "copy_to_clipboard")
	case CustomClick:
		return e.tagged([]sinkEntry{{"id", e.s.str(v.ID)}, {"payload", e.nbtTag(v.Payload)}}, "custom")
	}
	return e.s.object(nil)
}

func (e encoder) hoverEvent(h HoverEvent) any {
	switch v := h.(type) {
	case ShowText:
		return e.tagged([]sinkEntry{{"value", e.formattedText(v.Value)}}, "show_text")
	case ShowItem:
		return e.tagged(nil, "show_item")
	case ShowEntity:
		return e.tagged([]sinkEntry{
			{"id", e.s.num(number{kind: intNumber, integer: int64(v.ID)})},
			{"name", e.formattedText(v.Name)},
		}, "show_entity")
	}
	return e.s.object(nil)
}

func (e encoder) objectInfo(o ObjectInfo) any {
	switch v := o.(type) {
	case AtlasObject:
		var entries []sinkEntry
		if v.Atlas != nil {
			entries = append(entries, sinkEntry{"atlas", e.s.str(identifier(*v.Atlas))})
		}
		entries = append(entries, sinkEntry{"sprite", e.s.str(identifier(v.Sprite))}, sinkEntry{"object", e.s.str("atlas")})
		return e.s.object(entries)
	case PlayerObject:
		entries := []sinkEntry{{"player", e.s.object(nil)}}
		if v.Hat {
			entries = append(entries, sinkEntry{"hat", e.s.boolean(true)})
		}
		return e.s.object(append(entries, sinkEntry{"object", e.s.str("player")}))
	}
	return e.s.object(nil)
}

// nbtTag is azalea-codec's codec_write for NbtTag: numbers keep their width,
// byte arrays become lists of signed bytes, int and long arrays lists, and a
// list of compounds is unwrapped where a compound only holds the key "".
func (e encoder) nbtTag(t nbt.Tag) any {
	s := nbtSource{t}
	if n, ok := s.asNumber(); ok {
		return e.s.num(n)
	}
	if v, ok := s.asString(); ok {
		return e.s.str(v)
	}
	if elements, ok := s.asList(); ok {
		items := make([]any, len(elements))
		for i, element := range elements {
			items[i] = e.nbtTag(element.(nbtSource).t)
		}
		return e.s.list(items)
	}
	if c, ok := t.(nbt.Compound); ok {
		entries := make([]sinkEntry, len(c))
		for i, entry := range c {
			entries[i] = sinkEntry{entry.Name, e.nbtTag(entry.Value)}
		}
		return e.s.object(entries)
	}
	return e.s.object(nil)
}
