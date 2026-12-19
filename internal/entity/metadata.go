package entity

import (
	"fmt"
	"strings"

	"azaleajs/internal/chat"
	"azaleajs/internal/registry"
)

// Metadata is the typed synched data of one entity: a pointer to the
// generated struct of its class (ZombieMetadata for a zombie), which embeds
// its parent class's struct down to EntityMetadata. Assert an AsX method to
// reach a class's fields, as in m.(interface{ AsLivingEntity() *LivingEntityMetadata }).
type Metadata interface {
	AsEntity() *EntityMetadata
	applyItem(index uint8, v DataValue) error
}

// NewMetadata is the metadata an entity of kind has before the server sends
// any: the game's initial values where the extractor could read them, and
// zero values otherwise, as azalea's metadata bundles have.
func NewMetadata(kind registry.EntityKind) Metadata {
	if !kind.Valid() {
		m := &EntityMetadata{}
		m.initDefaults()
		return m
	}
	return metadataConstructors[kind]()
}

// ApplyMetadata applies items in order and stops at the first one whose
// value has the wrong type for its index, as azalea's apply_metadata does;
// the items before it stay applied. Indices the entity's class does not have
// are ignored.
func ApplyMetadata(m Metadata, items MetadataItems) error {
	for _, it := range items {
		if err := m.applyItem(it.Index, it.Value); err != nil {
			return err
		}
	}
	return nil
}

// WrongTypeError is azalea's UpdateMetadataError::WrongType: an item whose
// value is not of the type its index has for the entity. Field is the name
// of the field it would have set, or "<bitfield>" for a byte of flags.
type WrongTypeError struct {
	Value DataValue
	Index uint8
	Field string
}

func (e *WrongTypeError) Error() string {
	return fmt.Sprintf("Wrong type (WrongTypeError { v: %s(%v), id: %d, struct_name: %q })",
		serializerTitle(e.Value.Serializer()), e.Value, e.Index, e.Field)
}

func wrongType(v DataValue, index uint8, field string) error {
	return &WrongTypeError{Value: v, Index: index, Field: field}
}

func serializerTitle(s registry.DataSerializer) string {
	var b strings.Builder
	for part := range strings.SplitSeq(s.String(), "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return b.String()
}

func optionalText(s string) *chat.FormattedText {
	var t chat.FormattedText = chat.Text(s)
	return &t
}

// LivingOf is the LivingEntity part of m, when the entity is living.
func LivingOf(m Metadata) (*LivingEntityMetadata, bool) {
	if l, ok := m.(interface{ AsLivingEntity() *LivingEntityMetadata }); ok {
		return l.AsLivingEntity(), true
	}
	return nil, false
}

// AvatarOf is the Avatar part of m (players and mannequins).
func AvatarOf(m Metadata) (*AvatarMetadata, bool) {
	if a, ok := m.(interface{ AsAvatar() *AvatarMetadata }); ok {
		return a.AsAvatar(), true
	}
	return nil, false
}

// SharedFlags packs the entity's flag bits back into the byte the game
// sends at index 0.
func (m *EntityMetadata) SharedFlags() uint8 {
	return packBits(m.OnFire, m.AbstractEntityShiftKeyDown, false, m.Sprinting, m.Swimming,
		m.Invisible, m.CurrentlyGlowing, m.FallFlying)
}

// SkinParts is the player model customisation byte: which outer layers of
// the skin show. The client sends the same bits in client_information.
type SkinParts struct {
	Cape        bool
	Jacket      bool
	LeftSleeve  bool
	RightSleeve bool
	LeftPants   bool
	RightPants  bool
	Hat         bool
}

func SkinPartsFromByte(b uint8) SkinParts {
	return SkinParts{
		Cape:        b&0x01 != 0,
		Jacket:      b&0x02 != 0,
		LeftSleeve:  b&0x04 != 0,
		RightSleeve: b&0x08 != 0,
		LeftPants:   b&0x10 != 0,
		RightPants:  b&0x20 != 0,
		Hat:         b&0x40 != 0,
	}
}

func (s SkinParts) Byte() uint8 {
	return packBits(s.Cape, s.Jacket, s.LeftSleeve, s.RightSleeve, s.LeftPants, s.RightPants, s.Hat)
}

// SkinParts is the avatar's shown skin layers.
func (m *AvatarMetadata) SkinParts() SkinParts { return SkinPartsFromByte(m.PlayerModeCustomisation) }

// MainHand is the avatar's main arm.
func (m *AvatarMetadata) MainHand() HumanoidArm { return m.PlayerMainHand }
