package chat

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"azaleajs/internal/nbt"
)

var (
	errNotString = errors.New("not a string")
	errNotNumber = errors.New("not a number")
	errNotBool   = errors.New("not a boolean")
	errNotList   = errors.New("not a list")
	errNotMap    = errors.New("not a map")
	errNotColor  = errors.New("not a color")
)

type missingKeyError struct{ key string }

func (e *missingKeyError) Error() string { return fmt.Sprintf("missing key %q", e.key) }

type unknownKeyError struct{ key string }

func (e *unknownKeyError) Error() string { return fmt.Sprintf("unknown key %q", e.key) }

type keyError struct {
	key string
	err error
}

func (e *keyError) Error() string { return fmt.Sprintf("while reading key %q: %v", e.key, e.err) }

func (e *keyError) Unwrap() error { return e.err }

// NoVariantError is a value that matched none of the shapes it could have.
type NoVariantError struct {
	What   string
	Errors []error
}

func (e *NoVariantError) Error() string {
	return fmt.Sprintf("%s: no variant matched %v", e.What, e.Errors)
}

// decoder remembers what each list and map decoded to. azalea tries the
// component kinds one after another and each try reads "extra" again, which
// costs exponential time on nested input; remembering changes no result.
type decoder struct {
	texts map[any]decoded
}

type decoded struct {
	text FormattedText
	err  error
}

func newDecoder() *decoder { return &decoder{texts: map[any]decoded{}} }

// formattedText is azalea's FormattedTextCodec: a list, then each component
// kind in turn, the first that reads winning.
func (d *decoder) formattedText(s source) (FormattedText, error) {
	id := s.identity()
	if id != nil {
		if r, ok := d.texts[id]; ok {
			return r.text, r.err
		}
	}
	t, err := d.formattedTextUncached(s)
	if id != nil {
		d.texts[id] = decoded{t, err}
	}
	return t, err
}

func (d *decoder) formattedTextUncached(s source) (FormattedText, error) {
	var errs []error
	if items, ok := s.asList(); ok {
		t, err := d.list(items)
		if err == nil {
			return t, nil
		}
		errs = append(errs, err)
	} else {
		errs = append(errs, errNotList)
	}
	kinds := [...]func(source) (FormattedText, error){
		d.text, d.translatable, d.keybind, d.score, d.selector, d.nbtComponent, d.object,
	}
	for _, kind := range kinds {
		t, err := kind(s)
		if err == nil {
			return t, nil
		}
		errs = append(errs, err)
	}
	return nil, &NoVariantError{What: "FormattedText", Errors: errs}
}

// list is a list of components: none is empty text, one is itself, more are
// siblings of an empty text styled like the first.
func (d *decoder) list(items []source) (FormattedText, error) {
	texts, err := d.formattedTexts(items)
	if err != nil {
		return nil, err
	}
	switch len(texts) {
	case 0:
		return TextComponent{}, nil
	case 1:
		return texts[0], nil
	}
	return TextComponent{Base: Base{Siblings: texts, Style: BaseOf(texts[0]).Style}}, nil
}

func (d *decoder) textList(s source) ([]FormattedText, error) {
	items, ok := s.asList()
	if !ok {
		return nil, errNotList
	}
	return d.formattedTexts(items)
}

func (d *decoder) formattedTexts(items []source) ([]FormattedText, error) {
	out := make([]FormattedText, len(items))
	for i, item := range items {
		t, err := d.formattedText(item)
		if err != nil {
			return nil, err
		}
		out[i] = t
	}
	return out, nil
}

type fieldMode uint8

const (
	required fieldMode = iota
	optional
	lenient
)

// field is one key of a struct azalea-codec derives. read stores the value
// only when it succeeds.
type field struct {
	key  string
	mode fieldMode
	read func(source) error
}

// readStruct reads a map into fields the way azalea-codec's derived structs
// do: a key read again replaces the earlier result, a lenient field ignores a
// value it cannot read, and a key that no field takes goes to rest or, when
// there is no rest, fails unless unknown keys are allowed.
func readStruct(s source, fields []field, allowUnknown bool, rest func(key string, value source)) error {
	entries, ok := s.asMap()
	if !ok {
		return errNotMap
	}
	// A missing required key fails whatever else the map holds, so the values
	// need not be read.
	for _, f := range fields {
		if f.mode == required && !slices.ContainsFunc(entries, func(e mapEntry) bool { return e.key == f.key }) {
			return &missingKeyError{f.key}
		}
	}
	errs := make([]error, len(fields))
	var unknown error
entries:
	for _, e := range entries {
		for i, f := range fields {
			if f.key != e.key {
				continue
			}
			err := f.read(e.value)
			if f.mode != lenient {
				errs[i] = err
				if err != nil {
					errs[i] = &keyError{f.key, err}
				}
			}
			continue entries
		}
		switch {
		case rest != nil:
			rest(e.key, e.value)
		case !allowUnknown:
			unknown = &unknownKeyError{e.key}
		}
	}
	if unknown != nil {
		return unknown
	}
	return errors.Join(errs...)
}

func stringField(key string, mode fieldMode, into *string) field {
	return field{key, mode, func(s source) error {
		v, ok := s.asString()
		if !ok {
			return errNotString
		}
		*into = v
		return nil
	}}
}

func optionalStringField(key string, mode fieldMode, into **string) field {
	return field{key, mode, func(s source) error { return setString(s, into) }}
}

func boolField(key string, mode fieldMode, into *bool) field {
	return field{key, mode, func(s source) error {
		v, ok := s.asBool()
		if !ok {
			return errNotBool
		}
		*into = v
		return nil
	}}
}

func optionalBoolField(key string, into **bool) field {
	return field{key, optional, func(s source) error { return setBool(s, into) }}
}

func int32Field(key string, into *int32) field {
	return field{key, required, func(s source) error {
		v, err := readInt(s, math.MinInt32, math.MaxInt32)
		if err != nil {
			return err
		}
		*into = int32(v)
		return nil
	}}
}

func (d *decoder) textField(key string, mode fieldMode, into *FormattedText) field {
	return field{key, mode, func(s source) error {
		t, err := d.formattedText(s)
		if err != nil {
			return err
		}
		*into = t
		return nil
	}}
}

// tagField is the tag literal of a variant of a tagged enum.
func tagField(key, literal string) field {
	f := optionalTagField(key, literal)
	f.mode = required
	return f
}

func optionalTagField(key, literal string) field {
	return field{key, optional, func(s source) error {
		v, ok := s.asString()
		if !ok {
			return errNotString
		}
		if v != literal {
			return fmt.Errorf("'%s' != '%s'", v, literal)
		}
		return nil
	}}
}

func readInt(s source, lowest, highest int64) (int64, error) {
	n, ok := s.asNumber()
	if !ok {
		return 0, errNotNumber
	}
	v, ok := n.toInt(lowest, highest)
	if !ok {
		return 0, fmt.Errorf("number %v does not fit", n.toFloat64())
	}
	return v, nil
}

// baseReader is BaseComponent flattened into a component: "extra", then the
// style keys; anything else is ignored.
type baseReader struct {
	d           *decoder
	siblings    []FormattedText
	siblingsErr error
	style       styleReader
}

func (b *baseReader) accept(key string, value source) {
	if key == "extra" {
		b.siblings, b.siblingsErr = b.d.textList(value)
		if b.siblingsErr != nil {
			b.siblingsErr = &keyError{key, b.siblingsErr}
		}
		return
	}
	b.style.accept(b.d, key, value)
}

func (b *baseReader) build() (Base, error) {
	if b.siblingsErr != nil {
		return Base{}, b.siblingsErr
	}
	style, err := b.style.build()
	if err != nil {
		return Base{}, err
	}
	return Base{Siblings: b.siblings, Style: style}, nil
}

type styleReader struct {
	style Style
	errs  [11]error
}

func (r *styleReader) accept(d *decoder, key string, value source) {
	s := &r.style
	var slot int
	var err error
	switch key {
	case "color":
		slot, err = 0, setColor(value, &s.Color)
	case "shadow_color":
		slot, err = 1, setShadowColor(value, &s.ShadowColor)
	case "bold":
		slot, err = 2, setBool(value, &s.Bold)
	case "italic":
		slot, err = 3, setBool(value, &s.Italic)
	case "underlined":
		slot, err = 4, setBool(value, &s.Underlined)
	case "strikethrough":
		slot, err = 5, setBool(value, &s.Strikethrough)
	case "obfuscated":
		slot, err = 6, setBool(value, &s.Obfuscated)
	case "click_event":
		var event ClickEvent
		if event, err = d.clickEvent(value); err == nil {
			s.ClickEvent = event
		}
		slot = 7
	case "hover_event":
		var event HoverEvent
		if event, err = d.hoverEvent(value); err == nil {
			s.HoverEvent = event
		}
		slot = 8
	case "insertion":
		slot, err = 9, setString(value, &s.Insertion)
	case "font":
		slot, err = 10, setString(value, &s.Font)
	default:
		return
	}
	if err != nil {
		err = &keyError{key, err}
	}
	r.errs[slot] = err
}

func setColor(value source, into **TextColor) error {
	text, ok := value.asString()
	if !ok {
		return errNotString
	}
	color, ok := ParseColor(text)
	if !ok {
		return errNotColor
	}
	*into = &color
	return nil
}

// setShadowColor reads a u32 as azalea does, so a negative ARGB int fails.
func setShadowColor(value source, into **uint32) error {
	// Vanilla writes the ARGB color as an Int tag, negative from alpha 0x80
	// on, which azalea rejects.
	if tag, ok := value.(nbtSource); ok {
		if argb, ok := tag.t.(nbt.Int); ok {
			shadow := uint32(argb)
			*into = &shadow
			return nil
		}
	}
	v, err := readInt(value, 0, math.MaxUint32)
	if err != nil {
		return err
	}
	shadow := uint32(v)
	*into = &shadow
	return nil
}

func setBool(value source, into **bool) error {
	v, ok := value.asBool()
	if !ok {
		return errNotBool
	}
	*into = &v
	return nil
}

func setString(value source, into **string) error {
	v, ok := value.asString()
	if !ok {
		return errNotString
	}
	*into = &v
	return nil
}

func (r *styleReader) build() (Style, error) {
	if err := errors.Join(r.errs[:]...); err != nil {
		return Style{}, err
	}
	return r.style, nil
}

// text is azalea's TextComponent codec: a bare string or a map with "text",
// with legacy "§" codes expanded. When the text had codes and the map also
// styles or extends it, the expanded text becomes the first sibling.
func (d *decoder) text(s source) (FormattedText, error) {
	var text string
	var base Base
	if v, ok := s.asString(); ok {
		text = v
	} else {
		b := baseReader{d: d}
		err := readStruct(s, []field{stringField("text", required, &text)}, false, b.accept)
		if err != nil {
			return nil, err
		}
		if base, err = b.build(); err != nil {
			return nil, err
		}
	}
	legacy := Text(text)
	if legacy.Base.IsDefault() {
		legacy.Base = base
		return legacy, nil
	}
	siblings := append([]FormattedText{legacy}, base.Siblings...)
	return TextComponent{Base: Base{Siblings: siblings, Style: base.Style}}, nil
}

// component reads a map with fields plus the flattened base.
func (d *decoder) component(s source, base *Base, fields ...field) error {
	b := baseReader{d: d}
	if err := readStruct(s, fields, false, b.accept); err != nil {
		return err
	}
	var err error
	*base, err = b.build()
	return err
}

func (d *decoder) translatable(s source) (FormattedText, error) {
	var c TranslatableComponent
	args := field{"with", optional, func(s source) error {
		items, ok := s.asList()
		if !ok {
			return errNotList
		}
		out := make([]Argument, len(items))
		for i, item := range items {
			a, err := d.argument(item)
			if err != nil {
				return err
			}
			out[i] = a
		}
		c.Args = out
		return nil
	}}
	err := d.component(s, &c.Base,
		stringField("translate", required, &c.Key),
		optionalStringField("fallback", optional, &c.Fallback),
		args,
	)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// argument is azalea's PrimitiveOrComponent, tried as i16, i32, i64, f32
// (which takes every float), bool, string, then a component.
func (d *decoder) argument(s source) (Argument, error) {
	if n, ok := s.asNumber(); ok {
		if v, ok := n.toInt(math.MinInt16, math.MaxInt16); ok {
			return ShortArgument(v), nil
		}
		if v, ok := n.toInt(math.MinInt32, math.MaxInt32); ok {
			return IntArgument(v), nil
		}
		if v, ok := n.toInt(math.MinInt64, math.MaxInt64); ok {
			return LongArgument(v), nil
		}
		return FloatArgument(float32(n.toFloat64())), nil
	}
	if v, ok := s.asBool(); ok {
		return BoolArgument(v), nil
	}
	if v, ok := s.asString(); ok {
		return StringArgument(v), nil
	}
	t, err := d.formattedText(s)
	if err != nil {
		return nil, err
	}
	return TextArgument{Text: t}, nil
}

func (d *decoder) keybind(s source) (FormattedText, error) {
	var c KeybindComponent
	if err := d.component(s, &c.Base, stringField("keybind", required, &c.Keybind)); err != nil {
		return nil, err
	}
	return c, nil
}

func (d *decoder) score(s source) (FormattedText, error) {
	var c ScoreComponent
	inner := field{"score", required, func(s source) error {
		var name ScoreHolder
		var objective string
		holder := field{"name", required, func(s source) error {
			if v, ok := s.asString(); ok {
				name = NamedScoreHolder(v)
			} else {
				name = SelectorScoreHolder{}
			}
			return nil
		}}
		if err := readStruct(s, []field{holder, stringField("objective", required, &objective)}, false, nil); err != nil {
			return err
		}
		c.Name, c.Objective = name, objective
		return nil
	}}
	if err := d.component(s, &c.Base, inner); err != nil {
		return nil, err
	}
	return c, nil
}

func (d *decoder) selector(s source) (FormattedText, error) {
	var c SelectorComponent
	anything := field{"selector", required, func(source) error { return nil }}
	if err := d.component(s, &c.Base, anything, d.textField("separator", required, &c.Separator)); err != nil {
		return nil, err
	}
	return c, nil
}

func (d *decoder) nbtComponent(s source) (FormattedText, error) {
	var c NBTComponent
	err := d.component(s, &c.Base,
		stringField("nbt", required, &c.Path),
		boolField("interpret", lenient, &c.Interpret),
		boolField("plain", lenient, &c.Plain),
		d.textField("separator", lenient, &c.Separator),
	)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (d *decoder) object(s source) (FormattedText, error) {
	var c ObjectComponent
	info := field{"object", required, func(s source) error {
		o, err := objectInfo(s, false)
		if err != nil {
			return err
		}
		c.Object = o
		return nil
	}}
	err := d.component(s, &c.Base, info, d.textField("fallback", optional, &c.Fallback))
	if err != nil {
		if _, wire := s.(nbtSource); wire {
			if flat, flatErr := d.flatObject(s); flatErr == nil {
				return flat, nil
			}
		}
		return nil, err
	}
	return c, nil
}

// flatObject is the form vanilla 26.3 writes on the wire, which azalea
// rejects: the object info's keys in the component itself, its "object" type
// key left out.
func (d *decoder) flatObject(s source) (FormattedText, error) {
	var c ObjectComponent
	o, err := objectInfo(s, true)
	if err != nil {
		return nil, err
	}
	c.Object = o
	if err := d.component(s, &c.Base, d.textField("fallback", optional, &c.Fallback)); err != nil {
		return nil, err
	}
	return c, nil
}

func identifierField(key string, mode fieldMode, into **string) field {
	return field{key, mode, func(s source) error {
		v, ok := s.asString()
		if !ok {
			return errNotString
		}
		id := identifier(v)
		*into = &id
		return nil
	}}
}

// objectInfo is a map tagged by "object": an atlas sprite or a player. The
// flat form is vanilla's AtlasSprite or PlayerSprite, which may leave the tag
// out, may hold other keys, and whose "hat" defaults to true.
func objectInfo(s source, flat bool) (ObjectInfo, error) {
	tag := tagField
	if flat {
		tag = optionalTagField
	}
	var atlas, sprite *string
	hat := &flat
	return firstVariant(s, "ObjectInfo", flat, []variant[ObjectInfo]{
		{[]field{
			identifierField("atlas", optional, &atlas),
			identifierField("sprite", required, &sprite),
			tag("object", "atlas"),
		}, func() ObjectInfo { return AtlasObject{Atlas: atlas, Sprite: *sprite} }},
		{[]field{
			{"player", required, func(source) error { return nil }},
			optionalBoolField("hat", &hat),
			tag("object", "player"),
		}, func() ObjectInfo { return PlayerObject{Hat: *hat} }},
	})
}

// clickEvent is a map tagged by "action" in which unknown keys are ignored; a
// map that fits no action is UnknownClick.
func (d *decoder) clickEvent(s source) (ClickEvent, error) {
	const tag = "action"
	var text string
	var page int32
	var payload nbt.Tag
	return firstVariant(s, "ClickEvent", true, []variant[ClickEvent]{
		{[]field{stringField("url", required, &text), tagField(tag, "open_url")}, func() ClickEvent { return OpenURL{URL: text} }},
		{[]field{stringField("path", required, &text), tagField(tag, "open_file")}, func() ClickEvent { return OpenFile{Path: text} }},
		{[]field{stringField("command", required, &text), tagField(tag, "run_command")}, func() ClickEvent { return RunCommand{Command: text} }},
		{[]field{stringField("command", required, &text), tagField(tag, "suggest_command")}, func() ClickEvent { return SuggestCommand{Command: text} }},
		{[]field{tagField(tag, "show_dialog")}, func() ClickEvent { return ShowDialog{} }},
		{[]field{int32Field("page", &page), tagField(tag, "change_page")}, func() ClickEvent { return ChangePage{Page: page} }},
		{[]field{stringField("value", required, &text), tagField(tag, "copy_to_clipboard")}, func() ClickEvent { return CopyToClipboard{Value: text} }},
		{[]field{
			stringField("id", required, &text),
			{"payload", required, func(s source) error {
				t, err := readNBTTag(s)
				if err != nil {
					return err
				}
				payload = t
				return nil
			}},
			tagField(tag, "custom"),
		}, func() ClickEvent { return CustomClick{ID: text, Payload: payload} }},
		{nil, func() ClickEvent { return UnknownClick{} }},
	})
}

func (d *decoder) hoverEvent(s source) (HoverEvent, error) {
	const tag = "action"
	var value, name FormattedText
	var id int32
	return firstVariant(s, "HoverEvent", true, []variant[HoverEvent]{
		{[]field{d.textField("value", required, &value), tagField(tag, "show_text")}, func() HoverEvent { return ShowText{Value: value} }},
		{[]field{tagField(tag, "show_item")}, func() HoverEvent { return ShowItem{} }},
		{[]field{int32Field("id", &id), d.textField("name", required, &name), tagField(tag, "show_entity")}, func() HoverEvent { return ShowEntity{ID: id, Name: name} }},
		{nil, func() HoverEvent { return UnknownHover{} }},
	})
}

// variant is one shape of a tagged enum: the struct fields it reads and the
// value it builds from them.
type variant[T any] struct {
	fields []field
	build  func() T
}

// firstVariant builds the first variant whose fields read from s.
func firstVariant[T any](s source, what string, allowUnknown bool, variants []variant[T]) (T, error) {
	var errs []error
	for _, v := range variants {
		err := readStruct(s, v.fields, allowUnknown, nil)
		if err == nil {
			return v.build(), nil
		}
		errs = append(errs, err)
	}
	var zero T
	return zero, &NoVariantError{What: what, Errors: errs}
}

// readNBTTag is azalea-codec's Codec for NbtTag (DataFixerUpper's convertTo):
// a string, a number of its own width, a boolean as a byte, a map as a
// compound, a list homogenized.
func readNBTTag(s source) (nbt.Tag, error) {
	if v, ok := s.asString(); ok {
		return nbt.String(v), nil
	}
	if n, ok := s.asNumber(); ok {
		return nbtSink{}.num(n).(nbt.Tag), nil
	}
	if v, ok := s.asBool(); ok {
		return nbtSink{}.boolean(v).(nbt.Tag), nil
	}
	if entries, ok := s.asMap(); ok {
		c := make(nbt.Compound, len(entries))
		for i, e := range entries {
			v, err := readNBTTag(e.value)
			if err != nil {
				return nil, err
			}
			c[i] = nbt.Entry{Name: e.key, Value: v}
		}
		return c, nil
	}
	if items, ok := s.asList(); ok {
		tags := make([]nbt.Tag, len(items))
		for i, item := range items {
			v, err := readNBTTag(item)
			if err != nil {
				return nil, err
			}
			tags[i] = v
		}
		return nbt.Homogenize(tags), nil
	}
	return nil, errors.New("unknown type")
}
