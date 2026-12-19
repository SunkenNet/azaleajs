package data

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
)

// Kind is the protocol id of an entry in a data-driven registry: its index in
// the order the server sent the registry.
type Kind interface {
	~uint32
	RegistryName() string
}

// Read reads a data registry id as a VarInt.
func Read[T Kind](r *buf.Reader) T { return T(r.VarU32()) }

func Write[T Kind](w *buf.Writer, v T) { w.VarU32(uint32(v)) }

// Decode reads an identifier and resolves it to its protocol id in the
// RegistryHolder given as ctx.
func Decode[T Kind](tag nbt.Tag, ctx codec.Ctx) (T, error) {
	var zero T
	id, err := codec.Resolvable(zero.RegistryName())(tag, ctx)
	return T(id), err
}

// Key is the identifier the server gave v.
func Key[T Kind](h *RegistryHolder, v T) (core.Identifier, bool) {
	return h.ProtocolIDToIdentifier(registryID(v.RegistryName()), uint32(v))
}

func registryID(name string) core.Identifier { return core.NewIdentifier(name) }

type (
	Enchantment           uint32
	DimensionKind         uint32
	ChatKind              uint32
	TrimPattern           uint32
	TrimMaterial          uint32
	WolfVariant           uint32
	WolfSoundVariant      uint32
	PigVariant            uint32
	FrogVariant           uint32
	CatVariant            uint32
	CowVariant            uint32
	ChickenVariant        uint32
	ZombieNautilusVariant uint32
	PaintingVariant       uint32
	DamageKind            uint32
	JukeboxSong           uint32
	Instrument            uint32
	Dialog                uint32
	Timeline              uint32
	Biome                 uint32
	WorldClock            uint32
	PigSoundVariant       uint32
	CatSoundVariant       uint32
	CowSoundVariant       uint32
	ChickenSoundVariant   uint32
	BannerPatternKind     uint32
	DecoratedPotPattern   uint32
	BlockTransformer      uint32
)

func (Enchantment) RegistryName() string           { return "enchantment" }
func (DimensionKind) RegistryName() string         { return "dimension_type" }
func (ChatKind) RegistryName() string              { return "chat_type" }
func (TrimPattern) RegistryName() string           { return "trim_pattern" }
func (TrimMaterial) RegistryName() string          { return "trim_material" }
func (WolfVariant) RegistryName() string           { return "wolf_variant" }
func (WolfSoundVariant) RegistryName() string      { return "wolf_sound_variant" }
func (PigVariant) RegistryName() string            { return "pig_variant" }
func (FrogVariant) RegistryName() string           { return "frog_variant" }
func (CatVariant) RegistryName() string            { return "cat_variant" }
func (CowVariant) RegistryName() string            { return "cow_variant" }
func (ChickenVariant) RegistryName() string        { return "chicken_variant" }
func (ZombieNautilusVariant) RegistryName() string { return "zombie_nautilus_variant" }
func (PaintingVariant) RegistryName() string       { return "painting_variant" }
func (DamageKind) RegistryName() string            { return "damage_type" }
func (JukeboxSong) RegistryName() string           { return "jukebox_song" }
func (Instrument) RegistryName() string            { return "instrument" }
func (Dialog) RegistryName() string                { return "dialog" }
func (Timeline) RegistryName() string              { return "timeline" }
func (Biome) RegistryName() string                 { return "worldgen/biome" }
func (WorldClock) RegistryName() string            { return "world_clock" }
func (PigSoundVariant) RegistryName() string       { return "pig_sound_variant" }
func (CatSoundVariant) RegistryName() string       { return "cat_sound_variant" }
func (CowSoundVariant) RegistryName() string       { return "cow_sound_variant" }
func (ChickenSoundVariant) RegistryName() string   { return "chicken_sound_variant" }
func (BannerPatternKind) RegistryName() string     { return "banner_pattern" }
func (DecoratedPotPattern) RegistryName() string   { return "decorated_pot_pattern" }
func (BlockTransformer) RegistryName() string      { return "block_transformer" }
