// Package chat is a port of azalea-chat: Minecraft text components, their
// styles and events, reading and writing them as JSON and as NBT (the network
// form since 1.20.3), and rendering them as plain text, ANSI or HTML with the
// en_us translations.
//
// It follows azalea's codec rather than vanilla's where the two differ, so
// that both builds decode, render and re-encode the same packets alike.
package chat

import (
	"strings"

	"azaleajs/internal/nbt"
)

// FormattedText is one of TextComponent, TranslatableComponent,
// KeybindComponent, ScoreComponent, SelectorComponent, NBTComponent or
// ObjectComponent. A nil FormattedText reads as an empty TextComponent.
type FormattedText interface {
	base() Base
	isFormattedText()
}

// Base is what every component has: its siblings ("extra") and its style.
type Base struct {
	Siblings []FormattedText
	Style    Style
	wire     *wireForm
}

// IsDefault reports whether b has no siblings and sets no style.
func (b Base) IsDefault() bool { return len(b.Siblings) == 0 && b.Style.IsDefault() }

// TextComponent is literal text.
type TextComponent struct {
	Text string
	Base Base
}

// TranslatableComponent is a translation key, filled in from the language
// file with its arguments. Fallback, when set, is used for unknown keys.
type TranslatableComponent struct {
	Key      string
	Fallback *string
	Args     []Argument
	Base     Base
}

// KeybindComponent names a key binding; it renders as nothing.
type KeybindComponent struct {
	Keybind string
	Base    Base
}

// ScoreComponent is a scoreboard value; it renders as nothing.
type ScoreComponent struct {
	Name      ScoreHolder
	Objective string
	Base      Base
}

// SelectorComponent is an entity selector; it renders as nothing. azalea
// requires its "separator" key, and writes a nil Separator as {}.
type SelectorComponent struct {
	Separator FormattedText
	Base      Base
}

// NBTComponent is an NBT path lookup; it renders as nothing.
type NBTComponent struct {
	Path      string
	Interpret bool
	Plain     bool
	Separator FormattedText
	Base      Base
}

// ObjectComponent is a sprite or a player head; it renders as nothing.
type ObjectComponent struct {
	Object   ObjectInfo
	Fallback FormattedText
	Base     Base
}

func (c TextComponent) base() Base         { return c.Base }
func (c TranslatableComponent) base() Base { return c.Base }
func (c KeybindComponent) base() Base      { return c.Base }
func (c ScoreComponent) base() Base        { return c.Base }
func (c SelectorComponent) base() Base     { return c.Base }
func (c NBTComponent) base() Base          { return c.Base }
func (c ObjectComponent) base() Base       { return c.Base }

func (TextComponent) isFormattedText()         {}
func (TranslatableComponent) isFormattedText() {}
func (KeybindComponent) isFormattedText()      {}
func (ScoreComponent) isFormattedText()        {}
func (SelectorComponent) isFormattedText()     {}
func (NBTComponent) isFormattedText()          {}
func (ObjectComponent) isFormattedText()       {}

// BaseOf is the siblings and style of t.
func BaseOf(t FormattedText) Base {
	if t == nil {
		return Base{}
	}
	return t.base()
}

// Argument is a translation argument: ShortArgument, IntArgument,
// LongArgument, FloatArgument, DoubleArgument, BoolArgument, StringArgument
// or TextArgument.
type Argument interface{ isArgument() }

type (
	ShortArgument  int16
	IntArgument    int32
	LongArgument   int64
	FloatArgument  float32
	DoubleArgument float64
	BoolArgument   bool
	StringArgument string
	TextArgument   struct{ Text FormattedText }
)

func (ShortArgument) isArgument()  {}
func (IntArgument) isArgument()    {}
func (LongArgument) isArgument()   {}
func (FloatArgument) isArgument()  {}
func (DoubleArgument) isArgument() {}
func (BoolArgument) isArgument()   {}
func (StringArgument) isArgument() {}
func (TextArgument) isArgument()   {}

// ScoreHolder is NamedScoreHolder or SelectorScoreHolder.
type ScoreHolder interface{ isScoreHolder() }

type NamedScoreHolder string

// SelectorScoreHolder is any non-string holder; azalea keeps nothing of it
// and writes it as {}.
type SelectorScoreHolder struct{}

func (NamedScoreHolder) isScoreHolder()    {}
func (SelectorScoreHolder) isScoreHolder() {}

// ObjectInfo is AtlasObject or PlayerObject.
type ObjectInfo interface{ isObjectInfo() }

// AtlasObject is a sprite. Identifiers are kept with their namespace.
type AtlasObject struct {
	Atlas  *string
	Sprite string
}

// PlayerObject is a player head; azalea keeps nothing of the profile.
type PlayerObject struct {
	Hat bool
}

func (AtlasObject) isObjectInfo()  {}
func (PlayerObject) isObjectInfo() {}

// ClickEvent is OpenURL, OpenFile, RunCommand, SuggestCommand, ShowDialog,
// ChangePage, CopyToClipboard, CustomClick or UnknownClick.
type ClickEvent interface{ isClickEvent() }

type (
	OpenURL        struct{ URL string }
	OpenFile       struct{ Path string }
	RunCommand     struct{ Command string }
	SuggestCommand struct{ Command string }
	// ShowDialog keeps nothing of the dialog.
	ShowDialog      struct{}
	ChangePage      struct{ Page int32 }
	CopyToClipboard struct{ Value string }
	CustomClick     struct {
		ID      string
		Payload nbt.Tag
	}
	// UnknownClick is any other event; it is written as {}.
	UnknownClick struct{}
)

func (OpenURL) isClickEvent()         {}
func (OpenFile) isClickEvent()        {}
func (RunCommand) isClickEvent()      {}
func (SuggestCommand) isClickEvent()  {}
func (ShowDialog) isClickEvent()      {}
func (ChangePage) isClickEvent()      {}
func (CopyToClipboard) isClickEvent() {}
func (CustomClick) isClickEvent()     {}
func (UnknownClick) isClickEvent()    {}

// HoverEvent is ShowText, ShowItem, ShowEntity or UnknownHover.
type HoverEvent interface{ isHoverEvent() }

type (
	ShowText struct{ Value FormattedText }
	// ShowItem keeps nothing of the item.
	ShowItem   struct{}
	ShowEntity struct {
		ID   int32
		Name FormattedText
	}
	// UnknownHover is any other event; it is written as {}.
	UnknownHover struct{}
)

func (ShowText) isHoverEvent()     {}
func (ShowItem) isHoverEvent()     {}
func (ShowEntity) isHoverEvent()   {}
func (UnknownHover) isHoverEvent() {}

// Text is literal text with legacy "§" codes turned into styled siblings, as
// azalea's TextComponent::new.
func Text(s string) TextComponent {
	if containsSection(s) {
		return legacyToComponent(s)
	}
	return TextComponent{Text: s}
}

// identifier is azalea's Identifier as text: "minecraft:" is added when there
// is no namespace, and a leading ':' means the default namespace.
func identifier(s string) string {
	if strings.IndexByte(s, ':') > 0 {
		return s
	}
	return "minecraft:" + strings.TrimPrefix(s, ":")
}
