package data

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// DimensionKindElement is a dimension type. Keys azalea does not model are
// kept, converted, in Extra.
type DimensionKindElement struct {
	HasFixedTime        bool
	HasSkylight         bool
	HasCeiling          bool
	HasEnderDragonFight bool
	CoordinateScale     float32
	MinY                int32
	Height              uint32
	LogicalHeight       uint32
	Infiniburn          registry.HolderSet[registry.BlockKind]
	AmbientLight        float32
	MonsterSettings     MonsterSettings
	Skybox              *string
	CardinalLight       *CardinalLighting
	Attributes          EnvironmentAttributeMap
	Timelines           *registry.HolderSet[Timeline]
	DefaultClock        *core.Identifier
	Extra               map[string]nbt.Tag
}

type MonsterSettings struct {
	// MonsterSpawnLightLevel is an int provider, which azalea leaves
	// undecoded.
	MonsterSpawnLightLevel      nbt.Tag
	MonsterSpawnBlockLightLimit uint8
}

type CardinalLighting uint8

const (
	CardinalLightingDefault CardinalLighting = iota
	CardinalLightingNether
)

// EnvironmentAttributeMap is a dimension's environment attributes in order,
// their values undecoded.
type EnvironmentAttributeMap []codec.Entry[registry.EnvironmentAttribute, nbt.Tag]

func keepTag(tag nbt.Tag, _ codec.Ctx) (nbt.Tag, error) { return tag, nil }

var (
	decodeCardinalLighting = snakeCase[CardinalLighting]("default", "nether")
	decodeAttributeMap     = codec.OrderedMap(codec.Registry(registry.EnvironmentAttributeByName), keepTag)
	decodeTimelines        = registry.DecodeHolderSet(Decode[Timeline])
)

func DecodeDimensionType(tag nbt.Tag, ctx codec.Ctx) (DimensionKindElement, error) {
	var out DimensionKindElement
	monster := &codec.Struct{Fields: []codec.Field{
		codec.Required("monster_spawn_light_level", codec.Into(&out.MonsterSettings.MonsterSpawnLightLevel, keepTag)),
		codec.Required("monster_spawn_block_light_limit", codec.Into(&out.MonsterSettings.MonsterSpawnBlockLightLimit, codec.Uint8)),
	}}
	s := codec.Struct{
		Fields: []codec.Field{
			codec.Optional("has_fixed_time", codec.Into(&out.HasFixedTime, codec.Bool)),
			codec.Required("has_skylight", codec.Into(&out.HasSkylight, codec.Bool)),
			codec.Required("has_ceiling", codec.Into(&out.HasCeiling, codec.Bool)),
			codec.Required("has_ender_dragon_fight", codec.Into(&out.HasEnderDragonFight, codec.Bool)),
			codec.Required("coordinate_scale", codec.Into(&out.CoordinateScale, codec.Float32)),
			codec.Required("min_y", codec.Into(&out.MinY, codec.Int32)),
			codec.Required("height", codec.Into(&out.Height, codec.Uint32)),
			codec.Required("logical_height", codec.Into(&out.LogicalHeight, codec.Uint32)),
			codec.Required("infiniburn", codec.Into(&out.Infiniburn, decodeBlockKinds)),
			codec.Required("ambient_light", codec.Into(&out.AmbientLight, codec.Float32)),
			codec.Optional("skybox", codec.IntoPointer(&out.Skybox, codec.String)),
			codec.Optional("cardinal_light", codec.IntoPointer(&out.CardinalLight, decodeCardinalLighting)),
			codec.Optional("attributes", codec.Into((*[]codec.Entry[registry.EnvironmentAttribute, nbt.Tag])(&out.Attributes), decodeAttributeMap)),
			codec.Optional("timelines", codec.IntoPointer(&out.Timelines, decodeTimelines)),
			codec.Optional("default_clock", codec.IntoPointer(&out.DefaultClock, codec.Identifier)),
		},
		Flatten: []codec.MapCodec{monster, codec.FlattenMap(&out.Extra, codec.String, codec.Convert)},
	}
	err := s.Decode(tag, ctx)
	return out, err
}

// ChatTypeElement is a kind of chat message. Optional keys are required, as
// azalea has them.
type ChatTypeElement struct {
	Chat      ChatTypeData
	Narration ChatTypeData
}

type ChatTypeData struct {
	TranslationKey string
	Parameters     []string
	Style          *ChatTypeStyle
}

type ChatTypeStyle struct {
	Color         *string
	Bold          *bool
	Italic        *bool
	Underlined    *bool
	Strikethrough *bool
	Obfuscated    *bool
}

func DecodeChatType(tag nbt.Tag, ctx codec.Ctx) (ChatTypeElement, error) {
	var out ChatTypeElement
	return decodeStruct(&out, tag, ctx,
		codec.Required("chat", codec.Into(&out.Chat, decodeChatTypeData)),
		codec.Required("narration", codec.Into(&out.Narration, decodeChatTypeData)),
	)
}

func decodeChatTypeData(tag nbt.Tag, ctx codec.Ctx) (ChatTypeData, error) {
	var out ChatTypeData
	return decodeStruct(&out, tag, ctx,
		codec.Required("translation_key", codec.Into(&out.TranslationKey, codec.String)),
		codec.Required("parameters", codec.Into(&out.Parameters, codec.ListOf(codec.String))),
		codec.Required("style", codec.IntoPointer(&out.Style, decodeChatTypeStyle)),
	)
}

func decodeChatTypeStyle(tag nbt.Tag, ctx codec.Ctx) (ChatTypeStyle, error) {
	var out ChatTypeStyle
	return decodeStruct(&out, tag, ctx,
		codec.Required("color", codec.IntoPointer(&out.Color, codec.String)),
		codec.Required("bold", codec.IntoPointer(&out.Bold, codec.Bool)),
		codec.Required("italic", codec.IntoPointer(&out.Italic, codec.Bool)),
		codec.Required("underlined", codec.IntoPointer(&out.Underlined, codec.Bool)),
		codec.Required("strikethrough", codec.IntoPointer(&out.Strikethrough, codec.Bool)),
		codec.Required("obfuscated", codec.IntoPointer(&out.Obfuscated, codec.Bool)),
	)
}

// WorldTypeElement is a biome. Optional keys are required, as azalea has
// them.
type WorldTypeElement struct {
	HasPrecipitation    bool
	Temperature         float32
	TemperatureModifier *string
	Downfall            float32
	Effects             BiomeEffects
}

type BiomeEffects struct {
	SkyColor           uint32
	FogColor           uint32
	WaterColor         uint32
	WaterFogColor      uint32
	FoliageColor       *uint32
	GrassColor         *uint32
	GrassColorModifier *string
	Music              *BiomeMusic
	MoodSound          BiomeMoodSound
	AdditionsSound     *AdditionsSound
	AmbientSound       *core.Identifier
	Particle           *BiomeParticle
}

type BiomeMusic struct {
	ReplaceCurrentMusic bool
	MaxDelay            uint32
	MinDelay            uint32
	Sound               registry.SoundEvent
}

type BiomeMoodSound struct {
	TickDelay         uint32
	BlockSearchExtent uint32
	Offset            float32
	Sound             registry.SoundEvent
}

type AdditionsSound struct {
	TickChance float32
	Sound      registry.SoundEvent
}

type BiomeParticle struct {
	Probability float32
	Options     map[string]string
}

func DecodeBiome(tag nbt.Tag, ctx codec.Ctx) (WorldTypeElement, error) {
	var out WorldTypeElement
	return decodeStruct(&out, tag, ctx,
		codec.Required("has_precipitation", codec.Into(&out.HasPrecipitation, codec.Bool)),
		codec.Required("temperature", codec.Into(&out.Temperature, codec.Float32)),
		codec.Required("temperature_modifier", codec.IntoPointer(&out.TemperatureModifier, codec.String)),
		codec.Required("downfall", codec.Into(&out.Downfall, codec.Float32)),
		codec.Required("effects", codec.Into(&out.Effects, decodeBiomeEffects)),
	)
}

func decodeBiomeEffects(tag nbt.Tag, ctx codec.Ctx) (BiomeEffects, error) {
	var out BiomeEffects
	return decodeStruct(&out, tag, ctx,
		codec.Required("sky_color", codec.Into(&out.SkyColor, codec.Uint32)),
		codec.Required("fog_color", codec.Into(&out.FogColor, codec.Uint32)),
		codec.Required("water_color", codec.Into(&out.WaterColor, codec.Uint32)),
		codec.Required("water_fog_color", codec.Into(&out.WaterFogColor, codec.Uint32)),
		codec.Required("foliage_color", codec.IntoPointer(&out.FoliageColor, codec.Uint32)),
		codec.Required("grass_color", codec.IntoPointer(&out.GrassColor, codec.Uint32)),
		codec.Required("grass_color_modifier", codec.IntoPointer(&out.GrassColorModifier, codec.String)),
		codec.Required("music", codec.IntoPointer(&out.Music, decodeBiomeMusic)),
		codec.Required("mood_sound", codec.Into(&out.MoodSound, decodeBiomeMoodSound)),
		codec.Required("additions_sound", codec.IntoPointer(&out.AdditionsSound, decodeAdditionsSound)),
		codec.Required("ambient_sound", codec.IntoPointer(&out.AmbientSound, codec.Identifier)),
		codec.Required("particle", codec.IntoPointer(&out.Particle, decodeBiomeParticle)),
	)
}

func decodeBiomeMusic(tag nbt.Tag, ctx codec.Ctx) (BiomeMusic, error) {
	var out BiomeMusic
	return decodeStruct(&out, tag, ctx,
		codec.Required("replace_current_music", codec.Into(&out.ReplaceCurrentMusic, codec.Bool)),
		codec.Required("max_delay", codec.Into(&out.MaxDelay, codec.Uint32)),
		codec.Required("min_delay", codec.Into(&out.MinDelay, codec.Uint32)),
		codec.Required("sound", codec.Into(&out.Sound, decodeSoundEvent)),
	)
}

func decodeBiomeMoodSound(tag nbt.Tag, ctx codec.Ctx) (BiomeMoodSound, error) {
	var out BiomeMoodSound
	return decodeStruct(&out, tag, ctx,
		codec.Required("tick_delay", codec.Into(&out.TickDelay, codec.Uint32)),
		codec.Required("block_search_extent", codec.Into(&out.BlockSearchExtent, codec.Uint32)),
		codec.Required("offset", codec.Into(&out.Offset, codec.Float32)),
		codec.Required("sound", codec.Into(&out.Sound, decodeSoundEvent)),
	)
}

func decodeAdditionsSound(tag nbt.Tag, ctx codec.Ctx) (AdditionsSound, error) {
	var out AdditionsSound
	return decodeStruct(&out, tag, ctx,
		codec.Required("tick_chance", codec.Into(&out.TickChance, codec.Float32)),
		codec.Required("sound", codec.Into(&out.Sound, decodeSoundEvent)),
	)
}

func decodeBiomeParticle(tag nbt.Tag, ctx codec.Ctx) (BiomeParticle, error) {
	var out BiomeParticle
	return decodeStruct(&out, tag, ctx,
		codec.Required("probability", codec.Into(&out.Probability, codec.Float32)),
		codec.Required("options", codec.Into(&out.Options, decodeStringMap)),
	)
}

type TrimMaterialElement struct {
	AssetName              string
	Ingredient             core.Identifier
	ItemModelIndex         float32
	OverrideArmorMaterials map[string]string
	Description            *string
}

func DecodeTrimMaterial(tag nbt.Tag, ctx codec.Ctx) (TrimMaterialElement, error) {
	var out TrimMaterialElement
	return decodeStruct(&out, tag, ctx,
		codec.Required("asset_name", codec.Into(&out.AssetName, codec.String)),
		codec.Required("ingredient", codec.Into(&out.Ingredient, codec.Identifier)),
		codec.Required("item_model_index", codec.Into(&out.ItemModelIndex, codec.Float32)),
		codec.Required("override_armor_materials", codec.Into(&out.OverrideArmorMaterials, decodeStringMap)),
		codec.Required("description", codec.IntoPointer(&out.Description, codec.String)),
	)
}

// TrimPatternElement takes every key, which must all be strings.
type TrimPatternElement struct {
	Pattern map[string]string
}

func DecodeTrimPattern(tag nbt.Tag, ctx codec.Ctx) (TrimPatternElement, error) {
	var out TrimPatternElement
	s := codec.Struct{Flatten: []codec.MapCodec{codec.FlattenMap(&out.Pattern, codec.String, codec.String)}}
	err := s.Decode(tag, ctx)
	return out, err
}

type DamageTypeElement struct {
	MessageID        string
	Scaling          string
	Exhaustion       float32
	Effects          *string
	DeathMessageType *string
}

func DecodeDamageType(tag nbt.Tag, ctx codec.Ctx) (DamageTypeElement, error) {
	var out DamageTypeElement
	return decodeStruct(&out, tag, ctx,
		codec.Required("message_id", codec.Into(&out.MessageID, codec.String)),
		codec.Required("scaling", codec.Into(&out.Scaling, codec.String)),
		codec.Required("exhaustion", codec.Into(&out.Exhaustion, codec.Float32)),
		codec.Optional("effects", codec.IntoPointer(&out.Effects, codec.String)),
		codec.Optional("death_message_type", codec.IntoPointer(&out.DeathMessageType, codec.String)),
	)
}

func readText(r *buf.Reader) string { return r.Text() }

func writeText(w *buf.Writer, s string) { w.Text(s) }

func ReadDamageTypeElement(r *buf.Reader) DamageTypeElement {
	return DamageTypeElement{
		MessageID:        r.Text(),
		Scaling:          r.Text(),
		Exhaustion:       r.F32(),
		Effects:          buf.Option(r, readText),
		DeathMessageType: buf.Option(r, readText),
	}
}

func WriteDamageTypeElement(w *buf.Writer, v DamageTypeElement) {
	w.Text(v.MessageID)
	w.Text(v.Scaling)
	w.F32(v.Exhaustion)
	buf.WriteOption(w, v.Effects, writeText)
	buf.WriteOption(w, v.DeathMessageType, writeText)
}
