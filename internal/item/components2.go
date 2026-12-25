package item

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

type WritableBookContent struct {
	Pages []core.Filterable[string] `codec:"pages"`
}

func readFilterableString(r *buf.Reader) core.Filterable[string] {
	return core.ReadFilterable(r, (*buf.Reader).Text)
}

func writeFilterableString(w *buf.Writer, f core.Filterable[string]) {
	core.WriteFilterable(w, f, (*buf.Writer).Text)
}

func ReadWritableBookContent(r *buf.Reader) WritableBookContent {
	return WritableBookContent{buf.List(r, readFilterableString)}
}

func WriteWritableBookContent(w *buf.Writer, c WritableBookContent) {
	buf.WriteList(w, c.Pages, writeFilterableString)
}
func (WritableBookContent) Kind() registry.DataComponentKind {
	return registry.DataComponentKindWritableBookContent
}

type WrittenBookContent struct {
	Title      core.Filterable[string]               `codec:"title"`
	Author     string                                `codec:"author"`
	Generation int32                                 `codec:"generation,optional"`
	Pages      []core.Filterable[chat.FormattedText] `codec:"pages,optional"`
	Resolved   bool                                  `codec:"resolved,optional"`
}

func ReadWrittenBookContent(r *buf.Reader) WrittenBookContent {
	return WrittenBookContent{
		Title:      core.ReadFilterable(r, func(r *buf.Reader) string { return r.LimitedText(32) }),
		Author:     r.Text(),
		Generation: r.VarInt(),
		Pages: buf.List(r, func(r *buf.Reader) core.Filterable[chat.FormattedText] {
			return core.ReadFilterable(r, chat.Read)
		}),
		Resolved: r.Bool(),
	}
}

func WriteWrittenBookContent(w *buf.Writer, c WrittenBookContent) {
	core.WriteFilterable(w, c.Title, func(w *buf.Writer, s string) { w.LimitedText(s, 32) })
	w.Text(c.Author)
	w.VarInt(c.Generation)
	buf.WriteList(w, c.Pages, func(w *buf.Writer, f core.Filterable[chat.FormattedText]) {
		core.WriteFilterable(w, f, chat.Write)
	})
	w.Bool(c.Resolved)
}
func (WrittenBookContent) Kind() registry.DataComponentKind {
	return registry.DataComponentKindWrittenBookContent
}

type Trim struct {
	Material data.TrimMaterial `codec:"material"`
	Pattern  data.TrimPattern  `codec:"pattern"`
}

func ReadTrim(r *buf.Reader) Trim {
	return Trim{Material: data.Read[data.TrimMaterial](r), Pattern: data.Read[data.TrimPattern](r)}
}

func WriteTrim(w *buf.Writer, c Trim) {
	data.Write(w, c.Material)
	data.Write(w, c.Pattern)
}
func (Trim) Kind() registry.DataComponentKind { return registry.DataComponentKindTrim }

type DebugStickState struct {
	Properties nbt.Compound `codec:",transparent"`
}

func ReadDebugStickState(r *buf.Reader) DebugStickState     { return DebugStickState{nbt.ReadCompound(r)} }
func WriteDebugStickState(w *buf.Writer, c DebugStickState) { nbt.WriteCompound(w, c.Properties) }
func (c *DebugStickState) initCodecDefaults()               { c.Properties = nbt.Compound{} }
func (DebugStickState) Kind() registry.DataComponentKind {
	return registry.DataComponentKindDebugStickState
}

type EntityData struct {
	EntityKind registry.EntityKind `codec:"id"`
	Data       nbt.Compound        `codec:",flatten"`
}

func ReadEntityData(r *buf.Reader) EntityData {
	return EntityData{EntityKind: registry.Read[registry.EntityKind](r), Data: nbt.ReadCompound(r)}
}

func WriteEntityData(w *buf.Writer, c EntityData) {
	registry.Write(w, c.EntityKind)
	nbt.WriteCompound(w, c.Data)
}
func (c *EntityData) initCodecDefaults()            { c.Data = nbt.Compound{} }
func (EntityData) Kind() registry.DataComponentKind { return registry.DataComponentKindEntityData }

type BucketEntityData struct {
	Entity nbt.Compound `codec:",transparent"`
}

func ReadBucketEntityData(r *buf.Reader) BucketEntityData {
	return BucketEntityData{nbt.ReadCompound(r)}
}
func WriteBucketEntityData(w *buf.Writer, c BucketEntityData) { nbt.WriteCompound(w, c.Entity) }
func (c *BucketEntityData) initCodecDefaults()                { c.Entity = nbt.Compound{} }
func (BucketEntityData) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBucketEntityData
}

// BlockEntityData's kind is an EntityKind, as in azalea.
type BlockEntityData struct {
	EntityKind registry.EntityKind `codec:"id"`
	Data       nbt.Compound        `codec:",flatten"`
}

func ReadBlockEntityData(r *buf.Reader) BlockEntityData {
	return BlockEntityData{EntityKind: registry.Read[registry.EntityKind](r), Data: nbt.ReadCompound(r)}
}

func WriteBlockEntityData(w *buf.Writer, c BlockEntityData) {
	registry.Write(w, c.EntityKind)
	nbt.WriteCompound(w, c.Data)
}
func (c *BlockEntityData) initCodecDefaults() { c.Data = nbt.Compound{} }
func (BlockEntityData) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBlockEntityData
}

type InstrumentData struct {
	SoundEvent  SoundHolder        `codec:"sound_event"`
	UseDuration float32            `codec:"use_duration"`
	Range       float32            `codec:"range"`
	Description chat.FormattedText `codec:"description"`
}

func ReadInstrumentData(r *buf.Reader) InstrumentData {
	return InstrumentData{SoundEvent: ReadSoundHolder(r), UseDuration: r.F32(), Range: r.F32(), Description: chat.Read(r)}
}

func WriteInstrumentData(w *buf.Writer, d InstrumentData) {
	WriteSoundHolder(w, d.SoundEvent)
	w.F32(d.UseDuration)
	w.F32(d.Range)
	chat.Write(w, d.Description)
}

type Instrument struct {
	Value DataHolder[data.Instrument, InstrumentData] `codec:",transparent"`
}

func ReadInstrument(r *buf.Reader) Instrument {
	return Instrument{ReadDataHolder[data.Instrument](r, ReadInstrumentData)}
}
func WriteInstrument(w *buf.Writer, c Instrument)   { WriteDataHolder(w, c.Value, WriteInstrumentData) }
func (Instrument) Kind() registry.DataComponentKind { return registry.DataComponentKindInstrument }

type OverrideArmorAsset struct {
	Material core.Identifier
	Suffix   string
}

type MaterialAssetGroup struct {
	AssertName          string               `codec:"assert_name"`
	OverrideArmorAssets []OverrideArmorAsset `codec:"override_armor_assets,optional"`
}

func ReadMaterialAssetGroup(r *buf.Reader) MaterialAssetGroup {
	return MaterialAssetGroup{
		AssertName: r.Text(),
		OverrideArmorAssets: buf.List(r, func(r *buf.Reader) OverrideArmorAsset {
			return OverrideArmorAsset{core.ReadIdentifier(r), r.Text()}
		}),
	}
}

func WriteMaterialAssetGroup(w *buf.Writer, g MaterialAssetGroup) {
	w.Text(g.AssertName)
	buf.WriteList(w, g.OverrideArmorAssets, func(w *buf.Writer, a OverrideArmorAsset) {
		core.WriteIdentifier(w, a.Material)
		w.Text(a.Suffix)
	})
}

type DirectTrimMaterial struct {
	Assets      MaterialAssetGroup `codec:",flatten"`
	Description chat.FormattedText `codec:"description"`
}

func ReadDirectTrimMaterial(r *buf.Reader) DirectTrimMaterial {
	return DirectTrimMaterial{Assets: ReadMaterialAssetGroup(r), Description: chat.Read(r)}
}

func WriteDirectTrimMaterial(w *buf.Writer, m DirectTrimMaterial) {
	WriteMaterialAssetGroup(w, m.Assets)
	chat.Write(w, m.Description)
}

type ProvidesTrimMaterial struct {
	Value DataHolder[data.TrimMaterial, DirectTrimMaterial] `codec:",transparent"`
}

func ReadProvidesTrimMaterial(r *buf.Reader) ProvidesTrimMaterial {
	return ProvidesTrimMaterial{ReadDataHolder[data.TrimMaterial](r, ReadDirectTrimMaterial)}
}
func WriteProvidesTrimMaterial(w *buf.Writer, c ProvidesTrimMaterial) {
	WriteDataHolder(w, c.Value, WriteDirectTrimMaterial)
}
func (ProvidesTrimMaterial) Kind() registry.DataComponentKind {
	return registry.DataComponentKindProvidesTrimMaterial
}

type OminousBottleAmplifier struct {
	Amplifier int32 `codec:",transparent"`
}

func ReadOminousBottleAmplifier(r *buf.Reader) OminousBottleAmplifier {
	return OminousBottleAmplifier{r.VarInt()}
}
func WriteOminousBottleAmplifier(w *buf.Writer, c OminousBottleAmplifier) { w.VarInt(c.Amplifier) }
func (OminousBottleAmplifier) Kind() registry.DataComponentKind {
	return registry.DataComponentKindOminousBottleAmplifier
}

type JukeboxSongData struct {
	SoundEvent       SoundHolder        `codec:"sound_event"`
	Description      chat.FormattedText `codec:"description"`
	LengthInSeconds  float32            `codec:"length_in_seconds"`
	ComparatorOutput int32              `codec:"comparator_output"`
}

func ReadJukeboxSongData(r *buf.Reader) JukeboxSongData {
	return JukeboxSongData{
		SoundEvent:       ReadSoundHolder(r),
		Description:      chat.Read(r),
		LengthInSeconds:  r.F32(),
		ComparatorOutput: r.VarInt(),
	}
}

func WriteJukeboxSongData(w *buf.Writer, d JukeboxSongData) {
	WriteSoundHolder(w, d.SoundEvent)
	chat.Write(w, d.Description)
	w.F32(d.LengthInSeconds)
	w.VarInt(d.ComparatorOutput)
}

type JukeboxPlayable struct {
	Value DataHolder[data.JukeboxSong, JukeboxSongData] `codec:",transparent"`
}

func ReadJukeboxPlayable(r *buf.Reader) JukeboxPlayable {
	return JukeboxPlayable{ReadDataHolder[data.JukeboxSong](r, ReadJukeboxSongData)}
}
func WriteJukeboxPlayable(w *buf.Writer, c JukeboxPlayable) {
	WriteDataHolder(w, c.Value, WriteJukeboxSongData)
}
func (JukeboxPlayable) Kind() registry.DataComponentKind {
	return registry.DataComponentKindJukeboxPlayable
}

type ProvidesBannerPatterns struct {
	Key registry.HolderSet[data.BannerPatternKind] `codec:",transparent"`
}

func ReadProvidesBannerPatterns(r *buf.Reader) ProvidesBannerPatterns {
	return ProvidesBannerPatterns{registry.ReadHolderSet(r, data.Read[data.BannerPatternKind])}
}
func WriteProvidesBannerPatterns(w *buf.Writer, c ProvidesBannerPatterns) {
	registry.WriteHolderSet(w, c.Key, data.Write[data.BannerPatternKind])
}
func (ProvidesBannerPatterns) Kind() registry.DataComponentKind {
	return registry.DataComponentKindProvidesBannerPatterns
}

type Recipes struct {
	Recipes []core.Identifier `codec:",transparent"`
}

func ReadRecipes(r *buf.Reader) Recipes          { return Recipes{buf.List(r, core.ReadIdentifier)} }
func WriteRecipes(w *buf.Writer, c Recipes)      { buf.WriteList(w, c.Recipes, core.WriteIdentifier) }
func (Recipes) Kind() registry.DataComponentKind { return registry.DataComponentKindRecipes }

type LodestoneTracker struct {
	Target  *core.GlobalPos `codec:"target,optional"`
	Tracked bool            `codec:"tracked,optional,default=true"`
}

func (c *LodestoneTracker) initCodecDefaults() { c.Tracked = true }

func ReadLodestoneTracker(r *buf.Reader) LodestoneTracker {
	return LodestoneTracker{Target: buf.Option(r, core.ReadGlobalPos), Tracked: r.Bool()}
}

func WriteLodestoneTracker(w *buf.Writer, c LodestoneTracker) {
	buf.WriteOption(w, c.Target, core.WriteGlobalPos)
	w.Bool(c.Tracked)
}
func (LodestoneTracker) Kind() registry.DataComponentKind {
	return registry.DataComponentKindLodestoneTracker
}

type FireworkExplosion struct {
	Shape      FireworkExplosionShape `codec:"shape"`
	Colors     []int32                `codec:"colors,optional"`
	FadeColors []int32                `codec:"fade_colors,optional"`
	HasTrail   bool                   `codec:"has_trail,optional"`
	HasTwinkle bool                   `codec:"has_twinkle,optional"`
}

func ReadFireworkExplosion(r *buf.Reader) FireworkExplosion {
	return FireworkExplosion{
		Shape:      readNamedEnum[FireworkExplosionShape](r),
		Colors:     readI32List(r),
		FadeColors: readI32List(r),
		HasTrail:   r.Bool(),
		HasTwinkle: r.Bool(),
	}
}

func WriteFireworkExplosion(w *buf.Writer, c FireworkExplosion) {
	writeEnum(w, c.Shape)
	writeI32List(w, c.Colors)
	writeI32List(w, c.FadeColors)
	w.Bool(c.HasTrail)
	w.Bool(c.HasTwinkle)
}
func (FireworkExplosion) Kind() registry.DataComponentKind {
	return registry.DataComponentKindFireworkExplosion
}

type Fireworks struct {
	FlightDuration int32               `codec:"flight_duration,optional"`
	Explosions     []FireworkExplosion `codec:"explosions"`
}

func ReadFireworks(r *buf.Reader) Fireworks {
	return Fireworks{FlightDuration: r.VarInt(), Explosions: buf.LimitedList(r, 256, ReadFireworkExplosion)}
}

func WriteFireworks(w *buf.Writer, c Fireworks) {
	w.VarInt(c.FlightDuration)
	if len(c.Explosions) > 256 {
		w.Failf("fireworks: %d explosions is more than 256", len(c.Explosions))
		return
	}
	buf.WriteList(w, c.Explosions, WriteFireworkExplosion)
}
func (Fireworks) Kind() registry.DataComponentKind { return registry.DataComponentKindFireworks }

type NoteBlockSound struct {
	Sound core.Identifier `codec:",transparent"`
}

func ReadNoteBlockSound(r *buf.Reader) NoteBlockSound     { return NoteBlockSound{core.ReadIdentifier(r)} }
func WriteNoteBlockSound(w *buf.Writer, c NoteBlockSound) { core.WriteIdentifier(w, c.Sound) }
func (NoteBlockSound) Kind() registry.DataComponentKind {
	return registry.DataComponentKindNoteBlockSound
}

type BannerPatternLayer struct {
	Pattern int32 `codec:"pattern"`
	Color   int32 `codec:"color"`
}

func ReadBannerPatternLayer(r *buf.Reader) BannerPatternLayer {
	return BannerPatternLayer{Pattern: r.VarInt(), Color: r.VarInt()}
}

func WriteBannerPatternLayer(w *buf.Writer, l BannerPatternLayer) {
	w.VarInt(l.Pattern)
	w.VarInt(l.Color)
}

type BannerPatterns struct {
	Patterns []BannerPatternLayer `codec:",transparent"`
}

func ReadBannerPatterns(r *buf.Reader) BannerPatterns {
	return BannerPatterns{buf.List(r, ReadBannerPatternLayer)}
}
func WriteBannerPatterns(w *buf.Writer, c BannerPatterns) {
	buf.WriteList(w, c.Patterns, WriteBannerPatternLayer)
}
func (BannerPatterns) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBannerPatterns
}

type BaseColor struct {
	Color DyeColor `codec:",transparent"`
}

func ReadBaseColor(r *buf.Reader) BaseColor        { return BaseColor{ReadDyeColor(r)} }
func WriteBaseColor(w *buf.Writer, c BaseColor)    { WriteDyeColor(w, c.Color) }
func (BaseColor) Kind() registry.DataComponentKind { return registry.DataComponentKindBaseColor }

type PotDecorations struct {
	Back  *ItemStack `codec:"back"`
	Left  *ItemStack `codec:"left"`
	Right *ItemStack `codec:"right"`
	Front *ItemStack `codec:"front"`
}

func ReadPotDecorations(r *buf.Reader) PotDecorations {
	return PotDecorations{
		Back:  ReadOptionalTemplateStack(r),
		Left:  ReadOptionalTemplateStack(r),
		Right: ReadOptionalTemplateStack(r),
		Front: ReadOptionalTemplateStack(r),
	}
}

func WritePotDecorations(w *buf.Writer, c PotDecorations) {
	WriteOptionalTemplateStack(w, c.Back)
	WriteOptionalTemplateStack(w, c.Left)
	WriteOptionalTemplateStack(w, c.Right)
	WriteOptionalTemplateStack(w, c.Front)
}
func (PotDecorations) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPotDecorations
}

type Container struct {
	Items []ItemStack `codec:",transparent"`
}

// Vanilla 26.3 sends the slots as optional item stack templates, not as
// stacks; an empty stack stands for an absent slot.
func ReadContainer(r *buf.Reader) Container {
	return Container{buf.LimitedList(r, 256, readContainerSlot)}
}

func WriteContainer(w *buf.Writer, c Container) { buf.WriteList(w, c.Items, writeContainerSlot) }

func readContainerSlot(r *buf.Reader) ItemStack {
	if !r.Bool() {
		return ItemStack{}
	}
	return ReadTemplateStack(r)
}

func writeContainerSlot(w *buf.Writer, s ItemStack) {
	w.Bool(s.IsPresent())
	if s.IsPresent() {
		WriteTemplateStack(w, s)
	}
}

func (Container) Kind() registry.DataComponentKind { return registry.DataComponentKindContainer }

type BlockState struct {
	Properties []StringPair `codec:",transparent"`
}

func ReadBlockState(r *buf.Reader) BlockState       { return BlockState{readStringPairs(r)} }
func WriteBlockState(w *buf.Writer, c BlockState)   { writeStringPairs(w, c.Properties) }
func (BlockState) Kind() registry.DataComponentKind { return registry.DataComponentKindBlockState }

type BeehiveOccupant struct {
	EntityData     nbt.Compound `codec:"entity_data,optional"`
	TicksInHive    int32        `codec:"ticks_in_hive"`
	MinTicksInHive int32        `codec:"min_ticks_in_hive"`
}

func ReadBeehiveOccupant(r *buf.Reader) BeehiveOccupant {
	return BeehiveOccupant{EntityData: nbt.ReadCompound(r), TicksInHive: r.VarInt(), MinTicksInHive: r.VarInt()}
}

func WriteBeehiveOccupant(w *buf.Writer, o BeehiveOccupant) {
	nbt.WriteCompound(w, o.EntityData)
	w.VarInt(o.TicksInHive)
	w.VarInt(o.MinTicksInHive)
}

type Bees struct {
	Occupants []BeehiveOccupant `codec:",transparent"`
}

func ReadBees(r *buf.Reader) Bees             { return Bees{buf.List(r, ReadBeehiveOccupant)} }
func WriteBees(w *buf.Writer, c Bees)         { buf.WriteList(w, c.Occupants, WriteBeehiveOccupant) }
func (Bees) Kind() registry.DataComponentKind { return registry.DataComponentKindBees }

type Lock struct {
	Key string `codec:"key"`
}

func ReadLock(r *buf.Reader) Lock             { return Lock{r.Text()} }
func WriteLock(w *buf.Writer, c Lock)         { w.Text(c.Key) }
func (Lock) Kind() registry.DataComponentKind { return registry.DataComponentKindLock }

type ContainerLoot struct {
	LootTable nbt.Compound `codec:"loot_table"`
}

func ReadContainerLoot(r *buf.Reader) ContainerLoot     { return ContainerLoot{nbt.ReadCompound(r)} }
func WriteContainerLoot(w *buf.Writer, c ContainerLoot) { nbt.WriteCompound(w, c.LootTable) }
func (c *ContainerLoot) initCodecDefaults()             { c.LootTable = nbt.Compound{} }
func (ContainerLoot) Kind() registry.DataComponentKind {
	return registry.DataComponentKindContainerLoot
}

type BreakSound struct {
	Sound SoundHolder `codec:",transparent"`
}

func ReadBreakSound(r *buf.Reader) BreakSound       { return BreakSound{ReadSoundHolder(r)} }
func WriteBreakSound(w *buf.Writer, c BreakSound)   { WriteSoundHolder(w, c.Sound) }
func (BreakSound) Kind() registry.DataComponentKind { return registry.DataComponentKindBreakSound }

type VillagerVariant struct {
	Variant registry.VillagerKind `codec:",transparent"`
}

func ReadVillagerVariant(r *buf.Reader) VillagerVariant {
	return VillagerVariant{registry.Read[registry.VillagerKind](r)}
}
func WriteVillagerVariant(w *buf.Writer, c VillagerVariant) { registry.Write(w, c.Variant) }
func (VillagerVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindVillagerVariant
}

type WolfVariant struct {
	Variant data.WolfVariant `codec:",transparent"`
}

func ReadWolfVariant(r *buf.Reader) WolfVariant      { return WolfVariant{data.Read[data.WolfVariant](r)} }
func WriteWolfVariant(w *buf.Writer, c WolfVariant)  { data.Write(w, c.Variant) }
func (WolfVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindWolfVariant }

type WolfSoundVariant struct {
	Variant data.WolfSoundVariant `codec:",transparent"`
}

func ReadWolfSoundVariant(r *buf.Reader) WolfSoundVariant {
	return WolfSoundVariant{data.Read[data.WolfSoundVariant](r)}
}
func WriteWolfSoundVariant(w *buf.Writer, c WolfSoundVariant) { data.Write(w, c.Variant) }
func (WolfSoundVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindWolfSoundVariant
}

type WolfCollar struct {
	Color DyeColor `codec:",transparent"`
}

func ReadWolfCollar(r *buf.Reader) WolfCollar       { return WolfCollar{ReadDyeColor(r)} }
func WriteWolfCollar(w *buf.Writer, c WolfCollar)   { WriteDyeColor(w, c.Color) }
func (WolfCollar) Kind() registry.DataComponentKind { return registry.DataComponentKindWolfCollar }

type FoxVariant struct {
	Variant FoxVariantKind `codec:",transparent"`
}

func ReadFoxVariant(r *buf.Reader) FoxVariant       { return FoxVariant{readNamedEnum[FoxVariantKind](r)} }
func WriteFoxVariant(w *buf.Writer, c FoxVariant)   { writeEnum(w, c.Variant) }
func (FoxVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindFoxVariant }

func (SalmonSize) Kind() registry.DataComponentKind { return registry.DataComponentKindSalmonSize }

type ParrotVariant struct {
	Variant ParrotVariantKind `codec:",transparent"`
}

func ReadParrotVariant(r *buf.Reader) ParrotVariant {
	return ParrotVariant{readNamedEnum[ParrotVariantKind](r)}
}
func WriteParrotVariant(w *buf.Writer, c ParrotVariant) { writeEnum(w, c.Variant) }
func (ParrotVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindParrotVariant
}

func (TropicalFishPattern) Kind() registry.DataComponentKind {
	return registry.DataComponentKindTropicalFishPattern
}

type TropicalFishBaseColor struct {
	Color DyeColor `codec:",transparent"`
}

func ReadTropicalFishBaseColor(r *buf.Reader) TropicalFishBaseColor {
	return TropicalFishBaseColor{ReadDyeColor(r)}
}
func WriteTropicalFishBaseColor(w *buf.Writer, c TropicalFishBaseColor) { WriteDyeColor(w, c.Color) }
func (TropicalFishBaseColor) Kind() registry.DataComponentKind {
	return registry.DataComponentKindTropicalFishBaseColor
}

type TropicalFishPatternColor struct {
	Color DyeColor `codec:",transparent"`
}

func ReadTropicalFishPatternColor(r *buf.Reader) TropicalFishPatternColor {
	return TropicalFishPatternColor{ReadDyeColor(r)}
}
func WriteTropicalFishPatternColor(w *buf.Writer, c TropicalFishPatternColor) {
	WriteDyeColor(w, c.Color)
}
func (TropicalFishPatternColor) Kind() registry.DataComponentKind {
	return registry.DataComponentKindTropicalFishPatternColor
}

type MooshroomVariant struct {
	Variant MooshroomVariantKind `codec:",transparent"`
}

func ReadMooshroomVariant(r *buf.Reader) MooshroomVariant {
	return MooshroomVariant{readNamedEnum[MooshroomVariantKind](r)}
}
func WriteMooshroomVariant(w *buf.Writer, c MooshroomVariant) {
	writeEnum(w, c.Variant)
}
func (MooshroomVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindMooshroomVariant
}

type RabbitVariant struct {
	Variant RabbitVariantKind `codec:",transparent"`
}

func ReadRabbitVariant(r *buf.Reader) RabbitVariant {
	return RabbitVariant{readNamedEnum[RabbitVariantKind](r)}
}
func WriteRabbitVariant(w *buf.Writer, c RabbitVariant) { writeEnum(w, c.Variant) }
func (RabbitVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindRabbitVariant
}

type PigVariant struct {
	Variant data.PigVariant `codec:",transparent"`
}

func ReadPigVariant(r *buf.Reader) PigVariant       { return PigVariant{data.Read[data.PigVariant](r)} }
func WritePigVariant(w *buf.Writer, c PigVariant)   { data.Write(w, c.Variant) }
func (PigVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindPigVariant }

type PigSoundVariant struct {
	Value data.PigSoundVariant `codec:",transparent"`
}

func ReadPigSoundVariant(r *buf.Reader) PigSoundVariant {
	return PigSoundVariant{data.Read[data.PigSoundVariant](r)}
}
func WritePigSoundVariant(w *buf.Writer, c PigSoundVariant) { data.Write(w, c.Value) }
func (PigSoundVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPigSoundVariant
}

type CowVariant struct {
	Variant data.CowVariant `codec:",transparent"`
}

func ReadCowVariant(r *buf.Reader) CowVariant       { return CowVariant{data.Read[data.CowVariant](r)} }
func WriteCowVariant(w *buf.Writer, c CowVariant)   { data.Write(w, c.Variant) }
func (CowVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindCowVariant }

type CowSoundVariant struct {
	Value data.CowSoundVariant `codec:",transparent"`
}

func ReadCowSoundVariant(r *buf.Reader) CowSoundVariant {
	return CowSoundVariant{data.Read[data.CowSoundVariant](r)}
}
func WriteCowSoundVariant(w *buf.Writer, c CowSoundVariant) { data.Write(w, c.Value) }
func (CowSoundVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindCowSoundVariant
}

type ChickenVariant struct {
	Data data.ChickenVariant `codec:",transparent"`
}

func ReadChickenVariant(r *buf.Reader) ChickenVariant {
	return ChickenVariant{data.Read[data.ChickenVariant](r)}
}
func WriteChickenVariant(w *buf.Writer, c ChickenVariant) { data.Write(w, c.Data) }
func (ChickenVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindChickenVariant
}

type ChickenSoundVariant struct {
	Value data.ChickenSoundVariant `codec:",transparent"`
}

func ReadChickenSoundVariant(r *buf.Reader) ChickenSoundVariant {
	return ChickenSoundVariant{data.Read[data.ChickenSoundVariant](r)}
}
func WriteChickenSoundVariant(w *buf.Writer, c ChickenSoundVariant) { data.Write(w, c.Value) }
func (ChickenSoundVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindChickenSoundVariant
}

type ZombieNautilusVariant struct {
	Value data.ZombieNautilusVariant `codec:",transparent"`
}

func ReadZombieNautilusVariant(r *buf.Reader) ZombieNautilusVariant {
	return ZombieNautilusVariant{data.Read[data.ZombieNautilusVariant](r)}
}
func WriteZombieNautilusVariant(w *buf.Writer, c ZombieNautilusVariant) { data.Write(w, c.Value) }
func (ZombieNautilusVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindZombieNautilusVariant
}

type FrogVariant struct {
	Variant data.FrogVariant `codec:",transparent"`
}

func ReadFrogVariant(r *buf.Reader) FrogVariant      { return FrogVariant{data.Read[data.FrogVariant](r)} }
func WriteFrogVariant(w *buf.Writer, c FrogVariant)  { data.Write(w, c.Variant) }
func (FrogVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindFrogVariant }

type HorseVariant struct {
	Variant HorseVariantKind `codec:",transparent"`
}

func ReadHorseVariant(r *buf.Reader) HorseVariant {
	return HorseVariant{readNamedEnum[HorseVariantKind](r)}
}
func WriteHorseVariant(w *buf.Writer, c HorseVariant) { writeEnum(w, c.Variant) }
func (HorseVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindHorseVariant }

type PaintingVariantData struct {
	Width   int32               `codec:"width"`
	Height  int32               `codec:"height"`
	AssetID core.Identifier     `codec:"asset_id"`
	Title   *chat.FormattedText `codec:"title,optional"`
	Author  *chat.FormattedText `codec:"author,optional"`
}

func ReadPaintingVariantData(r *buf.Reader) PaintingVariantData {
	return PaintingVariantData{
		Width:   r.VarInt(),
		Height:  r.VarInt(),
		AssetID: core.ReadIdentifier(r),
		Title:   buf.Option(r, chat.Read),
		Author:  buf.Option(r, chat.Read),
	}
}

func WritePaintingVariantData(w *buf.Writer, d PaintingVariantData) {
	w.VarInt(d.Width)
	w.VarInt(d.Height)
	core.WriteIdentifier(w, d.AssetID)
	buf.WriteOption(w, d.Title, chat.Write)
	buf.WriteOption(w, d.Author, chat.Write)
}

type PaintingVariant struct {
	Variant DataHolder[data.PaintingVariant, PaintingVariantData] `codec:",transparent"`
}

func ReadPaintingVariant(r *buf.Reader) PaintingVariant {
	return PaintingVariant{ReadDataHolder[data.PaintingVariant](r, ReadPaintingVariantData)}
}
func WritePaintingVariant(w *buf.Writer, c PaintingVariant) {
	WriteDataHolder(w, c.Variant, WritePaintingVariantData)
}
func (PaintingVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPaintingVariant
}

type LlamaVariant struct {
	Variant LlamaVariantKind `codec:",transparent"`
}

func ReadLlamaVariant(r *buf.Reader) LlamaVariant {
	return LlamaVariant{readNamedEnum[LlamaVariantKind](r)}
}
func WriteLlamaVariant(w *buf.Writer, c LlamaVariant) { writeEnum(w, c.Variant) }
func (LlamaVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindLlamaVariant }

type AxolotlVariant struct {
	Variant AxolotlVariantKind `codec:",transparent"`
}

func ReadAxolotlVariant(r *buf.Reader) AxolotlVariant {
	return AxolotlVariant{readNamedEnum[AxolotlVariantKind](r)}
}
func WriteAxolotlVariant(w *buf.Writer, c AxolotlVariant) { writeEnum(w, c.Variant) }
func (AxolotlVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindAxolotlVariant
}

type CatVariant struct {
	Variant data.CatVariant `codec:",transparent"`
}

func ReadCatVariant(r *buf.Reader) CatVariant       { return CatVariant{data.Read[data.CatVariant](r)} }
func WriteCatVariant(w *buf.Writer, c CatVariant)   { data.Write(w, c.Variant) }
func (CatVariant) Kind() registry.DataComponentKind { return registry.DataComponentKindCatVariant }

type CatSoundVariant struct {
	Value data.CatSoundVariant `codec:",transparent"`
}

func ReadCatSoundVariant(r *buf.Reader) CatSoundVariant {
	return CatSoundVariant{data.Read[data.CatSoundVariant](r)}
}
func WriteCatSoundVariant(w *buf.Writer, c CatSoundVariant) { data.Write(w, c.Value) }
func (CatSoundVariant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindCatSoundVariant
}

type CatCollar struct {
	Color DyeColor `codec:",transparent"`
}

func ReadCatCollar(r *buf.Reader) CatCollar        { return CatCollar{ReadDyeColor(r)} }
func WriteCatCollar(w *buf.Writer, c CatCollar)    { WriteDyeColor(w, c.Color) }
func (CatCollar) Kind() registry.DataComponentKind { return registry.DataComponentKindCatCollar }

type SheepColor struct {
	Color DyeColor `codec:",transparent"`
}

func ReadSheepColor(r *buf.Reader) SheepColor       { return SheepColor{ReadDyeColor(r)} }
func WriteSheepColor(w *buf.Writer, c SheepColor)   { WriteDyeColor(w, c.Color) }
func (SheepColor) Kind() registry.DataComponentKind { return registry.DataComponentKindSheepColor }

type ShulkerColor struct {
	Color DyeColor `codec:",transparent"`
}

func ReadShulkerColor(r *buf.Reader) ShulkerColor     { return ShulkerColor{ReadDyeColor(r)} }
func WriteShulkerColor(w *buf.Writer, c ShulkerColor) { WriteDyeColor(w, c.Color) }
func (ShulkerColor) Kind() registry.DataComponentKind { return registry.DataComponentKindShulkerColor }

type SulfurCubeContent struct {
	AbsorbedBlockItemStack ItemStack `codec:",transparent"`
}

func ReadSulfurCubeContent(r *buf.Reader) SulfurCubeContent {
	return SulfurCubeContent{ReadTemplateStack(r)}
}
func WriteSulfurCubeContent(w *buf.Writer, c SulfurCubeContent) {
	WriteTemplateStack(w, c.AbsorbedBlockItemStack)
}
func (SulfurCubeContent) Kind() registry.DataComponentKind {
	return registry.DataComponentKindSulfurCubeContent
}

type ProvidesPotteryPattern struct {
	Value data.DecoratedPotPattern `codec:"value,inline"`
}

func ReadProvidesPotteryPattern(r *buf.Reader) ProvidesPotteryPattern {
	return ProvidesPotteryPattern{data.Read[data.DecoratedPotPattern](r)}
}
func WriteProvidesPotteryPattern(w *buf.Writer, c ProvidesPotteryPattern) { data.Write(w, c.Value) }
func (ProvidesPotteryPattern) Kind() registry.DataComponentKind {
	return registry.DataComponentKindProvidesPotteryPattern
}

// ResolvableInt is a constant, or when IsReference is set, a reference to a
// context int provider.
type ResolvableInt struct {
	IsReference bool
	Reference   core.Identifier
	Value       int32
}

func ReadResolvableInt(r *buf.Reader) ResolvableInt {
	if readEnum[int32](r, 2) == 0 {
		return ResolvableInt{IsReference: true, Reference: core.ReadIdentifier(r)}
	}
	return ResolvableInt{Value: r.I32()}
}

func WriteResolvableInt(w *buf.Writer, v ResolvableInt) {
	if v.IsReference {
		w.VarInt(0)
		core.WriteIdentifier(w, v.Reference)
		return
	}
	w.VarInt(1)
	w.I32(v.Value)
}

type ResolvableFloat struct {
	IsReference bool
	Reference   core.Identifier
	Value       float32
}

func ReadResolvableFloat(r *buf.Reader) ResolvableFloat {
	if readEnum[int32](r, 2) == 0 {
		return ResolvableFloat{IsReference: true, Reference: core.ReadIdentifier(r)}
	}
	return ResolvableFloat{Value: r.F32()}
}

func WriteResolvableFloat(w *buf.Writer, v ResolvableFloat) {
	if v.IsReference {
		w.VarInt(0)
		core.WriteIdentifier(w, v.Reference)
		return
	}
	w.VarInt(1)
	w.F32(v.Value)
}

type Compostable struct {
	Layers ResolvableInt `codec:"layers"`
}

func ReadCompostable(r *buf.Reader) Compostable      { return Compostable{ReadResolvableInt(r)} }
func WriteCompostable(w *buf.Writer, c Compostable)  { WriteResolvableInt(w, c.Layers) }
func (Compostable) Kind() registry.DataComponentKind { return registry.DataComponentKindCompostable }

type CookingFuel struct {
	BurnTime        ResolvableInt   `codec:"burn_time"`
	SpeedMultiplier ResolvableFloat `codec:"speed_multiplier"`
}

func ReadCookingFuel(r *buf.Reader) CookingFuel {
	return CookingFuel{BurnTime: ReadResolvableInt(r), SpeedMultiplier: ReadResolvableFloat(r)}
}

func WriteCookingFuel(w *buf.Writer, c CookingFuel) {
	WriteResolvableInt(w, c.BurnTime)
	WriteResolvableFloat(w, c.SpeedMultiplier)
}
func (CookingFuel) Kind() registry.DataComponentKind { return registry.DataComponentKindCookingFuel }

type BrewingFuel struct {
	Uses            ResolvableInt   `codec:"uses"`
	SpeedMultiplier ResolvableFloat `codec:"speed_multiplier"`
}

func ReadBrewingFuel(r *buf.Reader) BrewingFuel {
	return BrewingFuel{Uses: ReadResolvableInt(r), SpeedMultiplier: ReadResolvableFloat(r)}
}

func WriteBrewingFuel(w *buf.Writer, c BrewingFuel) {
	WriteResolvableInt(w, c.Uses)
	WriteResolvableFloat(w, c.SpeedMultiplier)
}
func (BrewingFuel) Kind() registry.DataComponentKind { return registry.DataComponentKindBrewingFuel }

type MobVisibility struct {
	TargetingEntityTypes registry.HolderSet[registry.EntityKind] `codec:"targeting_entity_types"`
	Visibility           float32                                 `codec:"visibility"`
}

func ReadMobVisibility(r *buf.Reader) MobVisibility {
	return MobVisibility{
		TargetingEntityTypes: registry.ReadRegistryHolderSet[registry.EntityKind](r),
		Visibility:           r.F32(),
	}
}

func WriteMobVisibility(w *buf.Writer, c MobVisibility) {
	registry.WriteRegistryHolderSet(w, c.TargetingEntityTypes)
	w.F32(c.Visibility)
}
func (MobVisibility) Kind() registry.DataComponentKind {
	return registry.DataComponentKindMobVisibility
}

type SignText struct {
	Messages                         [4]chat.FormattedText  `codec:"messages"`
	FilteredMessagesForSerialization *[4]chat.FormattedText `codec:"filtered_messages_for_serialization"`
	Color                            DyeColor               `codec:"color"`
	HasGlowingText                   bool                   `codec:"has_glowing_text"`
}

func readSignMessages(r *buf.Reader) [4]chat.FormattedText {
	var m [4]chat.FormattedText
	for i := range m {
		m[i] = chat.Read(r)
	}
	return m
}

func writeSignMessages(w *buf.Writer, m [4]chat.FormattedText) {
	for _, line := range m {
		chat.Write(w, line)
	}
}

func ReadSignText(r *buf.Reader) SignText {
	return SignText{
		Messages:                         readSignMessages(r),
		FilteredMessagesForSerialization: buf.Option(r, readSignMessages),
		Color:                            ReadDyeColor(r),
		HasGlowingText:                   r.Bool(),
	}
}

func WriteSignText(w *buf.Writer, s SignText) {
	writeSignMessages(w, s.Messages)
	buf.WriteOption(w, s.FilteredMessagesForSerialization, writeSignMessages)
	WriteDyeColor(w, s.Color)
	w.Bool(s.HasGlowingText)
}

type SignTextFront struct {
	Value SignText `codec:",transparent"`
}

func ReadSignTextFront(r *buf.Reader) SignTextFront     { return SignTextFront{ReadSignText(r)} }
func WriteSignTextFront(w *buf.Writer, c SignTextFront) { WriteSignText(w, c.Value) }
func (SignTextFront) Kind() registry.DataComponentKind {
	return registry.DataComponentKindSignTextFront
}

type SignTextBack struct {
	Value SignText `codec:",transparent"`
}

func ReadSignTextBack(r *buf.Reader) SignTextBack     { return SignTextBack{ReadSignText(r)} }
func WriteSignTextBack(w *buf.Writer, c SignTextBack) { WriteSignText(w, c.Value) }
func (SignTextBack) Kind() registry.DataComponentKind { return registry.DataComponentKindSignTextBack }

type Waxed struct{}

func ReadWaxed(*buf.Reader) Waxed              { return Waxed{} }
func WriteWaxed(*buf.Writer, Waxed)            {}
func (Waxed) Kind() registry.DataComponentKind { return registry.DataComponentKindWaxed }

type CushionColor struct {
	Value DyeColor `codec:"value,inline"`
}

func ReadCushionColor(r *buf.Reader) CushionColor     { return CushionColor{ReadDyeColor(r)} }
func WriteCushionColor(w *buf.Writer, c CushionColor) { WriteDyeColor(w, c.Value) }
func (CushionColor) Kind() registry.DataComponentKind { return registry.DataComponentKindCushionColor }

func (c Profile) Kind() registry.DataComponentKind { return registry.DataComponentKindProfile }

// componentCodecs is filled in by init because reading a component can read
// item stacks, which read components.
var componentCodecs [registry.NumDataComponentKind]componentCodec

func init() {
	componentCodecs = [...]componentCodec{
		registry.DataComponentKindCustomData:               newCodec(ReadCustomData, WriteCustomData),
		registry.DataComponentKindMaxStackSize:             newCodec(ReadMaxStackSize, WriteMaxStackSize),
		registry.DataComponentKindMaxDamage:                newCodec(ReadMaxDamage, WriteMaxDamage),
		registry.DataComponentKindDamage:                   newCodec(ReadDamage, WriteDamage),
		registry.DataComponentKindUnbreakable:              newCodec(ReadUnbreakable, WriteUnbreakable),
		registry.DataComponentKindUseEffects:               newCodec(ReadUseEffects, WriteUseEffects),
		registry.DataComponentKindCustomName:               newCodec(ReadCustomName, WriteCustomName),
		registry.DataComponentKindMinimumAttackCharge:      newCodec(ReadMinimumAttackCharge, WriteMinimumAttackCharge),
		registry.DataComponentKindDamageType:               newCodec(ReadDamageType, WriteDamageType),
		registry.DataComponentKindItemName:                 newCodec(ReadItemName, WriteItemName),
		registry.DataComponentKindItemModel:                newCodec(ReadItemModel, WriteItemModel),
		registry.DataComponentKindLore:                     newCodec(ReadLore, WriteLore),
		registry.DataComponentKindRarity:                   newCodec(readNamedEnum[Rarity], writeEnum[Rarity]),
		registry.DataComponentKindEnchantments:             newCodec(ReadEnchantments, WriteEnchantments),
		registry.DataComponentKindCanPlaceOn:               newCodec(ReadCanPlaceOn, WriteCanPlaceOn),
		registry.DataComponentKindCanBreak:                 newCodec(ReadCanBreak, WriteCanBreak),
		registry.DataComponentKindAttributeModifiers:       newCodec(ReadAttributeModifiers, WriteAttributeModifiers),
		registry.DataComponentKindCustomModelData:          newCodec(ReadCustomModelData, WriteCustomModelData),
		registry.DataComponentKindTooltipDisplay:           newCodec(ReadTooltipDisplay, WriteTooltipDisplay),
		registry.DataComponentKindRepairCost:               newCodec(ReadRepairCost, WriteRepairCost),
		registry.DataComponentKindCreativeSlotLock:         newCodec(ReadCreativeSlotLock, WriteCreativeSlotLock),
		registry.DataComponentKindEnchantmentGlintOverride: newCodec(ReadEnchantmentGlintOverride, WriteEnchantmentGlintOverride),
		registry.DataComponentKindIntangibleProjectile:     newCodec(ReadIntangibleProjectile, WriteIntangibleProjectile),
		registry.DataComponentKindFood:                     newCodec(ReadFood, WriteFood),
		registry.DataComponentKindConsumable:               newCodec(ReadConsumable, WriteConsumable),
		registry.DataComponentKindUseRemainder:             newCodec(ReadUseRemainder, WriteUseRemainder),
		registry.DataComponentKindUseCooldown:              newCodec(ReadUseCooldown, WriteUseCooldown),
		registry.DataComponentKindDamageResistant:          newCodec(ReadDamageResistant, WriteDamageResistant),
		registry.DataComponentKindTool:                     newCodec(ReadTool, WriteTool),
		registry.DataComponentKindWeapon:                   newCodec(ReadWeapon, WriteWeapon),
		registry.DataComponentKindAttackRange:              newCodec(ReadAttackRange, WriteAttackRange),
		registry.DataComponentKindEnchantable:              newCodec(ReadEnchantable, WriteEnchantable),
		registry.DataComponentKindEquippable:               newCodec(ReadEquippable, WriteEquippable),
		registry.DataComponentKindRepairable:               newCodec(ReadRepairable, WriteRepairable),
		registry.DataComponentKindGlider:                   newCodec(ReadGlider, WriteGlider),
		registry.DataComponentKindTooltipStyle:             newCodec(ReadTooltipStyle, WriteTooltipStyle),
		registry.DataComponentKindDeathProtection:          newCodec(ReadDeathProtection, WriteDeathProtection),
		registry.DataComponentKindBlocksAttacks:            newCodec(ReadBlocksAttacks, WriteBlocksAttacks),
		registry.DataComponentKindPiercingWeapon:           newCodec(ReadPiercingWeapon, WritePiercingWeapon),
		registry.DataComponentKindKineticWeapon:            newCodec(ReadKineticWeapon, WriteKineticWeapon),
		registry.DataComponentKindAttackAnimation:          newCodec(ReadAttackAnimation, WriteAttackAnimation),
		registry.DataComponentKindInteractAnimation:        newCodec(ReadInteractAnimation, WriteInteractAnimation),
		registry.DataComponentKindAdditionalTradeCost:      newCodec(ReadAdditionalTradeCost, WriteAdditionalTradeCost),
		registry.DataComponentKindDispenseBehavior:         newCodec(ReadDispenseBehavior, WriteDispenseBehavior),
		registry.DataComponentKindBlockTransformer:         newCodec(ReadBlockTransformer, WriteBlockTransformer),
		registry.DataComponentKindVillagerFood:             newCodec(ReadVillagerFood, WriteVillagerFood),
		registry.DataComponentKindStoredEnchantments:       newCodec(ReadStoredEnchantments, WriteStoredEnchantments),
		registry.DataComponentKindDye:                      newCodec(ReadDye, WriteDye),
		registry.DataComponentKindDyedColor:                newCodec(ReadDyedColor, WriteDyedColor),
		registry.DataComponentKindMapId:                    newCodec(ReadMapID, WriteMapID),
		registry.DataComponentKindMapDecorations:           newCodec(ReadMapDecorations, WriteMapDecorations),
		registry.DataComponentKindMapPostProcessing:        newCodec(readNamedEnum[MapPostProcessing], writeEnum[MapPostProcessing]),
		registry.DataComponentKindChargedProjectiles:       newCodec(ReadChargedProjectiles, WriteChargedProjectiles),
		registry.DataComponentKindBundleContents:           newCodec(ReadBundleContents, WriteBundleContents),
		registry.DataComponentKindPotionContents:           newCodec(ReadPotionContents, WritePotionContents),
		registry.DataComponentKindPotionDurationScale:      newCodec(ReadPotionDurationScale, WritePotionDurationScale),
		registry.DataComponentKindSuspiciousStewEffects:    newCodec(ReadSuspiciousStewEffects, WriteSuspiciousStewEffects),
		registry.DataComponentKindWritableBookContent:      newCodec(ReadWritableBookContent, WriteWritableBookContent),
		registry.DataComponentKindWrittenBookContent:       newCodec(ReadWrittenBookContent, WriteWrittenBookContent),
		registry.DataComponentKindTrim:                     newCodec(ReadTrim, WriteTrim),
		registry.DataComponentKindDebugStickState:          newCodec(ReadDebugStickState, WriteDebugStickState),
		registry.DataComponentKindEntityData:               newCodec(ReadEntityData, WriteEntityData),
		registry.DataComponentKindBucketEntityData:         newCodec(ReadBucketEntityData, WriteBucketEntityData),
		registry.DataComponentKindBlockEntityData:          newCodec(ReadBlockEntityData, WriteBlockEntityData),
		registry.DataComponentKindInstrument:               newCodec(ReadInstrument, WriteInstrument),
		registry.DataComponentKindProvidesTrimMaterial:     newCodec(ReadProvidesTrimMaterial, WriteProvidesTrimMaterial),
		registry.DataComponentKindOminousBottleAmplifier:   newCodec(ReadOminousBottleAmplifier, WriteOminousBottleAmplifier),
		registry.DataComponentKindJukeboxPlayable:          newCodec(ReadJukeboxPlayable, WriteJukeboxPlayable),
		registry.DataComponentKindProvidesBannerPatterns:   newCodec(ReadProvidesBannerPatterns, WriteProvidesBannerPatterns),
		registry.DataComponentKindRecipes:                  newCodec(ReadRecipes, WriteRecipes),
		registry.DataComponentKindLodestoneTracker:         newCodec(ReadLodestoneTracker, WriteLodestoneTracker),
		registry.DataComponentKindFireworkExplosion:        newCodec(ReadFireworkExplosion, WriteFireworkExplosion),
		registry.DataComponentKindFireworks:                newCodec(ReadFireworks, WriteFireworks),
		registry.DataComponentKindProfile:                  newCodec(ReadProfile, WriteProfile),
		registry.DataComponentKindNoteBlockSound:           newCodec(ReadNoteBlockSound, WriteNoteBlockSound),
		registry.DataComponentKindBannerPatterns:           newCodec(ReadBannerPatterns, WriteBannerPatterns),
		registry.DataComponentKindBaseColor:                newCodec(ReadBaseColor, WriteBaseColor),
		registry.DataComponentKindPotDecorations:           newCodec(ReadPotDecorations, WritePotDecorations),
		registry.DataComponentKindContainer:                newCodec(ReadContainer, WriteContainer),
		registry.DataComponentKindBlockState:               newCodec(ReadBlockState, WriteBlockState),
		registry.DataComponentKindBees:                     newCodec(ReadBees, WriteBees),
		registry.DataComponentKindLock:                     newCodec(ReadLock, WriteLock),
		registry.DataComponentKindContainerLoot:            newCodec(ReadContainerLoot, WriteContainerLoot),
		registry.DataComponentKindBreakSound:               newCodec(ReadBreakSound, WriteBreakSound),
		registry.DataComponentKindVillagerVariant:          newCodec(ReadVillagerVariant, WriteVillagerVariant),
		registry.DataComponentKindWolfVariant:              newCodec(ReadWolfVariant, WriteWolfVariant),
		registry.DataComponentKindWolfSoundVariant:         newCodec(ReadWolfSoundVariant, WriteWolfSoundVariant),
		registry.DataComponentKindWolfCollar:               newCodec(ReadWolfCollar, WriteWolfCollar),
		registry.DataComponentKindFoxVariant:               newCodec(ReadFoxVariant, WriteFoxVariant),
		registry.DataComponentKindSalmonSize:               newCodec(readNamedEnum[SalmonSize], writeEnum[SalmonSize]),
		registry.DataComponentKindParrotVariant:            newCodec(ReadParrotVariant, WriteParrotVariant),
		registry.DataComponentKindTropicalFishPattern:      newCodec(readNamedEnum[TropicalFishPattern], writeEnum[TropicalFishPattern]),
		registry.DataComponentKindTropicalFishBaseColor:    newCodec(ReadTropicalFishBaseColor, WriteTropicalFishBaseColor),
		registry.DataComponentKindTropicalFishPatternColor: newCodec(ReadTropicalFishPatternColor, WriteTropicalFishPatternColor),
		registry.DataComponentKindMooshroomVariant:         newCodec(ReadMooshroomVariant, WriteMooshroomVariant),
		registry.DataComponentKindRabbitVariant:            newCodec(ReadRabbitVariant, WriteRabbitVariant),
		registry.DataComponentKindPigVariant:               newCodec(ReadPigVariant, WritePigVariant),
		registry.DataComponentKindPigSoundVariant:          newCodec(ReadPigSoundVariant, WritePigSoundVariant),
		registry.DataComponentKindCowVariant:               newCodec(ReadCowVariant, WriteCowVariant),
		registry.DataComponentKindCowSoundVariant:          newCodec(ReadCowSoundVariant, WriteCowSoundVariant),
		registry.DataComponentKindChickenVariant:           newCodec(ReadChickenVariant, WriteChickenVariant),
		registry.DataComponentKindChickenSoundVariant:      newCodec(ReadChickenSoundVariant, WriteChickenSoundVariant),
		registry.DataComponentKindZombieNautilusVariant:    newCodec(ReadZombieNautilusVariant, WriteZombieNautilusVariant),
		registry.DataComponentKindFrogVariant:              newCodec(ReadFrogVariant, WriteFrogVariant),
		registry.DataComponentKindHorseVariant:             newCodec(ReadHorseVariant, WriteHorseVariant),
		registry.DataComponentKindPaintingVariant:          newCodec(ReadPaintingVariant, WritePaintingVariant),
		registry.DataComponentKindLlamaVariant:             newCodec(ReadLlamaVariant, WriteLlamaVariant),
		registry.DataComponentKindAxolotlVariant:           newCodec(ReadAxolotlVariant, WriteAxolotlVariant),
		registry.DataComponentKindCatVariant:               newCodec(ReadCatVariant, WriteCatVariant),
		registry.DataComponentKindCatSoundVariant:          newCodec(ReadCatSoundVariant, WriteCatSoundVariant),
		registry.DataComponentKindCatCollar:                newCodec(ReadCatCollar, WriteCatCollar),
		registry.DataComponentKindSheepColor:               newCodec(ReadSheepColor, WriteSheepColor),
		registry.DataComponentKindShulkerColor:             newCodec(ReadShulkerColor, WriteShulkerColor),
		registry.DataComponentKindSulfurCubeContent:        newCodec(ReadSulfurCubeContent, WriteSulfurCubeContent),
		registry.DataComponentKindProvidesPotteryPattern:   newCodec(ReadProvidesPotteryPattern, WriteProvidesPotteryPattern),
		registry.DataComponentKindCompostable:              newCodec(ReadCompostable, WriteCompostable),
		registry.DataComponentKindCookingFuel:              newCodec(ReadCookingFuel, WriteCookingFuel),
		registry.DataComponentKindBrewingFuel:              newCodec(ReadBrewingFuel, WriteBrewingFuel),
		registry.DataComponentKindMobVisibility:            newCodec(ReadMobVisibility, WriteMobVisibility),
		registry.DataComponentKindSignTextFront:            newCodec(ReadSignTextFront, WriteSignTextFront),
		registry.DataComponentKindSignTextBack:             newCodec(ReadSignTextBack, WriteSignTextBack),
		registry.DataComponentKindWaxed:                    newCodec(ReadWaxed, WriteWaxed),
		registry.DataComponentKindCushionColor:             newCodec(ReadCushionColor, WriteCushionColor),
	}
}
