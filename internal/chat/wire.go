package chat

import (
	"bytes"
	"errors"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
)

// Read reads a component as azalea's AzBuf does: one unnamed NBT tag, read
// with simdnbt's borrowed reader (so nesting stops at 511 containers), then
// decoded. A bare End tag is empty text. A tag that is no component fails r.
//
// When the codec would write the component back differently, the tag read
// is kept with it for Write; see wireForm.
func Read(r *buf.Reader) FormattedText {
	start := r.Offset()
	tag := nbt.ReadOptionalTagBorrowed(r)
	if r.Err() != nil {
		return TextComponent{}
	}
	if tag == nil {
		return TextComponent{}
	}
	t, err := FromNBT(tag)
	if err != nil {
		r.Failf("reading FormattedText: %v", err)
		return TextComponent{}
	}
	raw := r.Since(start)
	canonical, err := nbt.Encode(ToNBT(t))
	if err != nil || bytes.Equal(canonical, raw) {
		return t
	}
	return withWire(t, &wireForm{raw: bytes.Clone(raw), canonical: canonical})
}

// Write writes t as azalea's AzBuf does: the component's NBT form as one
// unnamed tag, or the tag t was read from while t is unchanged.
func Write(w *buf.Writer, t FormattedText) {
	tag := ToNBT(t)
	if wire := BaseOf(t).wire; wire != nil {
		if canonical, err := nbt.Encode(tag); err == nil && bytes.Equal(canonical, wire.canonical) {
			w.Raw(wire.raw)
			return
		}
	}
	nbt.WriteTag(w, tag)
}

// wireForm is the tag a component was read from, kept because the codec
// cannot write it again: vanilla builds compounds as Java HashMaps, so their
// keys come in hash order, and it writes fields azalea's model drops (event
// payloads, selector patterns, profiles). canonical is the codec's form of
// the value as read; a value whose codec form has changed since is written
// by the codec.
type wireForm struct {
	raw       []byte
	canonical []byte
}

func withWire(t FormattedText, wire *wireForm) FormattedText {
	switch c := t.(type) {
	case TextComponent:
		c.Base.wire = wire
		return c
	case TranslatableComponent:
		c.Base.wire = wire
		return c
	case KeybindComponent:
		c.Base.wire = wire
		return c
	case ScoreComponent:
		c.Base.wire = wire
		return c
	case SelectorComponent:
		c.Base.wire = wire
		return c
	case NBTComponent:
		c.Base.wire = wire
		return c
	case ObjectComponent:
		c.Base.wire = wire
		return c
	}
	return t
}

// FromNBT decodes a component from its NBT form.
func FromNBT(tag nbt.Tag) (FormattedText, error) {
	if tag == nil {
		return nil, errors.New("no NBT tag")
	}
	return newDecoder().formattedText(nbtSource{tag})
}

// ToNBT encodes t in its NBT form: a String tag for unstyled text, otherwise
// a compound.
func ToNBT(t FormattedText) nbt.Tag {
	return encoder{nbtSink{}}.formattedText(t).(nbt.Tag)
}

// FromJSON decodes a component from a value of package jsonvalue (as
// jsonvalue.Unmarshal returns).
func FromJSON(v any) (FormattedText, error) {
	return newDecoder().formattedText(jsonSource{v})
}

// ToJSON encodes t as the value serde_json::to_value gives for it in the
// engine: a string for unstyled text, otherwise a *jsonvalue.Object.
func ToJSON(t FormattedText) any {
	return encoder{jsonSink{}}.formattedText(t)
}

// ParseJSON parses JSON text and decodes the component in it.
func ParseJSON(data []byte) (FormattedText, error) {
	v, err := jsonvalue.Unmarshal(data)
	if err != nil {
		return nil, err
	}
	return FromJSON(v)
}

// MarshalJSON is t as compact JSON text, as serde_json::to_string writes it.
func MarshalJSON(t FormattedText) ([]byte, error) {
	return jsonvalue.Marshal(ToJSON(t))
}
