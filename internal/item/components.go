package item

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

type CustomData struct {
	NBT nbt.Compound `codec:",transparent"`
}

func ReadCustomData(r *buf.Reader) CustomData       { return CustomData{nbt.ReadCompound(r)} }
func WriteCustomData(w *buf.Writer, c CustomData)   { nbt.WriteCompound(w, c.NBT) }
func (CustomData) Kind() registry.DataComponentKind { return registry.DataComponentKindCustomData }
func (c *CustomData) initCodecDefaults()            { c.NBT = nbt.Compound{} }

type MaxStackSize struct {
	Count int32 `codec:",transparent"`
}

func ReadMaxStackSize(r *buf.Reader) MaxStackSize     { return MaxStackSize{r.VarInt()} }
func WriteMaxStackSize(w *buf.Writer, c MaxStackSize) { w.VarInt(c.Count) }
func (MaxStackSize) Kind() registry.DataComponentKind { return registry.DataComponentKindMaxStackSize }

type MaxDamage struct {
	Amount int32 `codec:",transparent"`
}

func ReadMaxDamage(r *buf.Reader) MaxDamage        { return MaxDamage{r.VarInt()} }
func WriteMaxDamage(w *buf.Writer, c MaxDamage)    { w.VarInt(c.Amount) }
func (MaxDamage) Kind() registry.DataComponentKind { return registry.DataComponentKindMaxDamage }

type Damage struct {
	Amount int32 `codec:",transparent"`
}

func ReadDamage(r *buf.Reader) Damage           { return Damage{r.VarInt()} }
func WriteDamage(w *buf.Writer, c Damage)       { w.VarInt(c.Amount) }
func (Damage) Kind() registry.DataComponentKind { return registry.DataComponentKindDamage }

type Unbreakable struct{}

func ReadUnbreakable(*buf.Reader) Unbreakable        { return Unbreakable{} }
func WriteUnbreakable(*buf.Writer, Unbreakable)      {}
func (Unbreakable) Kind() registry.DataComponentKind { return registry.DataComponentKindUnbreakable }

type UseEffects struct {
	CanSprint          bool    `codec:"can_sprint"`
	InteractVibrations bool    `codec:"interact_vibrations"`
	SpeedMultiplier    float32 `codec:"speed_multiplier"`
}

func ReadUseEffects(r *buf.Reader) UseEffects {
	return UseEffects{CanSprint: r.Bool(), InteractVibrations: r.Bool(), SpeedMultiplier: r.F32()}
}

func WriteUseEffects(w *buf.Writer, c UseEffects) {
	w.Bool(c.CanSprint)
	w.Bool(c.InteractVibrations)
	w.F32(c.SpeedMultiplier)
}
func (UseEffects) Kind() registry.DataComponentKind { return registry.DataComponentKindUseEffects }
func (c *UseEffects) initCodecDefaults() {
	*c = UseEffects{CanSprint: false, InteractVibrations: true, SpeedMultiplier: 0.2}
}

type CustomName struct {
	Name chat.FormattedText `codec:",transparent"`
}

func ReadCustomName(r *buf.Reader) CustomName       { return CustomName{chat.Read(r)} }
func WriteCustomName(w *buf.Writer, c CustomName)   { chat.Write(w, c.Name) }
func (CustomName) Kind() registry.DataComponentKind { return registry.DataComponentKindCustomName }

type MinimumAttackCharge struct {
	Value float32 `codec:",transparent"`
}

func ReadMinimumAttackCharge(r *buf.Reader) MinimumAttackCharge     { return MinimumAttackCharge{r.F32()} }
func WriteMinimumAttackCharge(w *buf.Writer, c MinimumAttackCharge) { w.F32(c.Value) }
func (MinimumAttackCharge) Kind() registry.DataComponentKind {
	return registry.DataComponentKindMinimumAttackCharge
}

type DamageType struct {
	Value data.DamageKind `codec:",transparent"`
}

func ReadDamageType(r *buf.Reader) DamageType       { return DamageType{data.Read[data.DamageKind](r)} }
func WriteDamageType(w *buf.Writer, c DamageType)   { data.Write(w, c.Value) }
func (DamageType) Kind() registry.DataComponentKind { return registry.DataComponentKindDamageType }

type ItemName struct {
	Name chat.FormattedText `codec:",transparent"`
}

func ReadItemName(r *buf.Reader) ItemName         { return ItemName{chat.Read(r)} }
func WriteItemName(w *buf.Writer, c ItemName)     { chat.Write(w, c.Name) }
func (ItemName) Kind() registry.DataComponentKind { return registry.DataComponentKindItemName }

type ItemModel struct {
	ResourceLocation core.Identifier `codec:",transparent"`
}

func ReadItemModel(r *buf.Reader) ItemModel        { return ItemModel{core.ReadIdentifier(r)} }
func WriteItemModel(w *buf.Writer, c ItemModel)    { core.WriteIdentifier(w, c.ResourceLocation) }
func (ItemModel) Kind() registry.DataComponentKind { return registry.DataComponentKindItemModel }

type Lore struct {
	Lines []chat.FormattedText `codec:",transparent"`
}

func ReadLore(r *buf.Reader) Lore             { return Lore{buf.List(r, chat.Read)} }
func WriteLore(w *buf.Writer, c Lore)         { buf.WriteList(w, c.Lines, chat.Write) }
func (Lore) Kind() registry.DataComponentKind { return registry.DataComponentKindLore }

func (Rarity) Kind() registry.DataComponentKind { return registry.DataComponentKindRarity }

type Enchantments struct {
	Levels EnchantmentLevels `codec:",transparent"`
}

func ReadEnchantments(r *buf.Reader) Enchantments     { return Enchantments{ReadEnchantmentLevels(r)} }
func WriteEnchantments(w *buf.Writer, c Enchantments) { WriteEnchantmentLevels(w, c.Levels) }
func (Enchantments) Kind() registry.DataComponentKind { return registry.DataComponentKindEnchantments }

// BlockStateValueMatcher is an exact value (Range false) or a range with
// optional ends.
type BlockStateValueMatcher struct {
	Range bool
	Value string
	Min   *string
	Max   *string
}

func ReadBlockStateValueMatcher(r *buf.Reader) BlockStateValueMatcher {
	if readEnum[int32](r, 2) == 0 {
		return BlockStateValueMatcher{Value: r.Text()}
	}
	return BlockStateValueMatcher{Range: true, Min: buf.Option(r, (*buf.Reader).Text), Max: buf.Option(r, (*buf.Reader).Text)}
}

func WriteBlockStateValueMatcher(w *buf.Writer, m BlockStateValueMatcher) {
	if !m.Range {
		w.VarInt(0)
		w.Text(m.Value)
		return
	}
	w.VarInt(1)
	buf.WriteOption(w, m.Min, (*buf.Writer).Text)
	buf.WriteOption(w, m.Max, (*buf.Writer).Text)
}

type BlockStatePropertyMatcher struct {
	Name         string                 `codec:"name"`
	ValueMatcher BlockStateValueMatcher `codec:"value_matcher"`
}

func ReadBlockStatePropertyMatcher(r *buf.Reader) BlockStatePropertyMatcher {
	return BlockStatePropertyMatcher{Name: r.Text(), ValueMatcher: ReadBlockStateValueMatcher(r)}
}

func WriteBlockStatePropertyMatcher(w *buf.Writer, m BlockStatePropertyMatcher) {
	w.Text(m.Name)
	WriteBlockStateValueMatcher(w, m.ValueMatcher)
}

// BlockPredicate ends with vanilla's DataComponentMatchers, which azalea
// lacks: the components a block entity's item form must have exactly, then
// partial predicates on them.
type BlockPredicate struct {
	Blocks     *registry.HolderSet[registry.BlockKind] `codec:"blocks,optional"`
	Properties *[]BlockStatePropertyMatcher            `codec:"properties,optional"`
	NBT        *nbt.Compound                           `codec:"nbt,optional"`
	Components []Component                             `codec:"components,optional"`
	Predicates []ComponentPredicate                    `codec:"predicates,optional"`
}

// ComponentPredicate is a partial predicate on a component. Its type is a
// data_component_predicate_type id, or for a predicate that only asks that a
// component be present, that component's kind (AnyValueOf). Value is the
// predicate in its codec form.
type ComponentPredicate struct {
	AnyValueOf *registry.DataComponentKind `codec:"any_value_of,optional"`
	Type       uint32                      `codec:"type"`
	Value      nbt.Tag                     `codec:"value"`
}

func ReadComponentPredicate(r *buf.Reader) ComponentPredicate {
	var p ComponentPredicate
	if r.Bool() {
		p.Type = r.VarU32()
	} else {
		kind := registry.Read[registry.DataComponentKind](r)
		p.AnyValueOf = &kind
	}
	p.Value = nbt.ReadTag(r)
	return p
}

func WriteComponentPredicate(w *buf.Writer, p ComponentPredicate) {
	if p.AnyValueOf != nil {
		w.Bool(false)
		registry.Write(w, *p.AnyValueOf)
	} else {
		w.Bool(true)
		w.VarU32(p.Type)
	}
	nbt.WriteTag(w, p.Value)
}

func ReadBlockPredicate(r *buf.Reader) BlockPredicate {
	return BlockPredicate{
		Blocks: buf.Option(r, registry.ReadRegistryHolderSet[registry.BlockKind]),
		Properties: buf.Option(r, func(r *buf.Reader) []BlockStatePropertyMatcher {
			return buf.List(r, ReadBlockStatePropertyMatcher)
		}),
		NBT:        buf.Option(r, nbt.ReadCompound),
		Components: buf.List(r, ReadDataComponent),
		Predicates: buf.List(r, ReadComponentPredicate),
	}
}

func WriteBlockPredicate(w *buf.Writer, p BlockPredicate) {
	buf.WriteOption(w, p.Blocks, registry.WriteRegistryHolderSet[registry.BlockKind])
	buf.WriteOption(w, p.Properties, func(w *buf.Writer, v []BlockStatePropertyMatcher) {
		buf.WriteList(w, v, WriteBlockStatePropertyMatcher)
	})
	buf.WriteOption(w, p.NBT, nbt.WriteCompound)
	buf.WriteList(w, p.Components, WriteDataComponent)
	buf.WriteList(w, p.Predicates, WriteComponentPredicate)
}

// AdventureModePredicate's codec writes a lone predicate without its list.
type AdventureModePredicate struct {
	Predicates []BlockPredicate `codec:",transparent,compact"`
}

func ReadAdventureModePredicate(r *buf.Reader) AdventureModePredicate {
	return AdventureModePredicate{buf.List(r, ReadBlockPredicate)}
}

func WriteAdventureModePredicate(w *buf.Writer, p AdventureModePredicate) {
	buf.WriteList(w, p.Predicates, WriteBlockPredicate)
}

type CanPlaceOn struct {
	Predicate AdventureModePredicate `codec:",transparent"`
}

func ReadCanPlaceOn(r *buf.Reader) CanPlaceOn       { return CanPlaceOn{ReadAdventureModePredicate(r)} }
func WriteCanPlaceOn(w *buf.Writer, c CanPlaceOn)   { WriteAdventureModePredicate(w, c.Predicate) }
func (CanPlaceOn) Kind() registry.DataComponentKind { return registry.DataComponentKindCanPlaceOn }

type CanBreak struct {
	Predicate AdventureModePredicate `codec:",transparent"`
}

func ReadCanBreak(r *buf.Reader) CanBreak         { return CanBreak{ReadAdventureModePredicate(r)} }
func WriteCanBreak(w *buf.Writer, c CanBreak)     { WriteAdventureModePredicate(w, c.Predicate) }
func (CanBreak) Kind() registry.DataComponentKind { return registry.DataComponentKindCanBreak }

// AttributeModifier is the item component form of a modifier, also used by
// the update_attributes packet. azalea-entity has another with a different
// wire form.
type AttributeModifier struct {
	ID        core.Identifier                 `codec:"id"`
	Amount    float64                         `codec:"amount"`
	Operation core.AttributeModifierOperation `codec:"operation"`
}

func ReadAttributeModifier(r *buf.Reader) AttributeModifier {
	return AttributeModifier{
		ID:        core.ReadIdentifier(r),
		Amount:    r.F64(),
		Operation: core.ReadAttributeModifierOperation(r),
	}
}

func WriteAttributeModifier(w *buf.Writer, m AttributeModifier) {
	core.WriteIdentifier(w, m.ID)
	w.F64(m.Amount)
	core.WriteAttributeModifierOperation(w, m.Operation)
}

type AttributeModifierDisplayKind int32

const (
	DisplayDefault AttributeModifierDisplayKind = iota
	DisplayHidden
	DisplayOverride
)

// AttributeModifierDisplay is how a modifier shows in the tooltip; Text is
// only used by DisplayOverride.
type AttributeModifierDisplay struct {
	Kind AttributeModifierDisplayKind
	Text chat.FormattedText
}

func ReadAttributeModifierDisplay(r *buf.Reader) AttributeModifierDisplay {
	kind := readEnum[AttributeModifierDisplayKind](r, 3)
	if kind == DisplayOverride {
		return AttributeModifierDisplay{Kind: kind, Text: chat.Read(r)}
	}
	return AttributeModifierDisplay{Kind: kind}
}

func WriteAttributeModifierDisplay(w *buf.Writer, d AttributeModifierDisplay) {
	writeEnum(w, d.Kind)
	if d.Kind == DisplayOverride {
		chat.Write(w, d.Text)
	}
}

type AttributeModifiersEntry struct {
	Attribute registry.Attribute       `codec:"type"`
	Modifier  AttributeModifier        `codec:",flatten"`
	Slot      EquipmentSlotGroup       `codec:"slot"`
	Display   AttributeModifierDisplay `codec:"display,optional"`
}

func ReadAttributeModifiersEntry(r *buf.Reader) AttributeModifiersEntry {
	return AttributeModifiersEntry{
		Attribute: registry.Read[registry.Attribute](r),
		Modifier:  ReadAttributeModifier(r),
		Slot:      readNamedEnum[EquipmentSlotGroup](r),
		Display:   ReadAttributeModifierDisplay(r),
	}
}

func WriteAttributeModifiersEntry(w *buf.Writer, e AttributeModifiersEntry) {
	registry.Write(w, e.Attribute)
	WriteAttributeModifier(w, e.Modifier)
	writeEnum(w, e.Slot)
	WriteAttributeModifierDisplay(w, e.Display)
}

type AttributeModifiers struct {
	Modifiers []AttributeModifiersEntry `codec:",transparent"`
}

func ReadAttributeModifiers(r *buf.Reader) AttributeModifiers {
	return AttributeModifiers{buf.List(r, ReadAttributeModifiersEntry)}
}

func WriteAttributeModifiers(w *buf.Writer, c AttributeModifiers) {
	buf.WriteList(w, c.Modifiers, WriteAttributeModifiersEntry)
}
func (AttributeModifiers) Kind() registry.DataComponentKind {
	return registry.DataComponentKindAttributeModifiers
}

type CustomModelData struct {
	Floats  []float32 `codec:"floats,optional"`
	Flags   []bool    `codec:"flags,optional"`
	Strings []string  `codec:"strings,optional"`
	Colors  []int32   `codec:"colors,optional"`
}

func ReadCustomModelData(r *buf.Reader) CustomModelData {
	return CustomModelData{
		Floats:  buf.List(r, (*buf.Reader).F32),
		Flags:   buf.List(r, (*buf.Reader).Bool),
		Strings: buf.List(r, (*buf.Reader).Text),
		Colors:  readI32List(r),
	}
}

func WriteCustomModelData(w *buf.Writer, c CustomModelData) {
	buf.WriteList(w, c.Floats, (*buf.Writer).F32)
	buf.WriteList(w, c.Flags, (*buf.Writer).Bool)
	buf.WriteList(w, c.Strings, (*buf.Writer).Text)
	writeI32List(w, c.Colors)
}
func (CustomModelData) Kind() registry.DataComponentKind {
	return registry.DataComponentKindCustomModelData
}

type TooltipDisplay struct {
	HideTooltip      bool                         `codec:"hide_tooltip,optional"`
	HiddenComponents []registry.DataComponentKind `codec:"hidden_components,optional"`
}

func ReadTooltipDisplay(r *buf.Reader) TooltipDisplay {
	r.Bool() // split_lines
	return TooltipDisplay{HideTooltip: r.Bool(), HiddenComponents: buf.List(r, registry.Read[registry.DataComponentKind])}
}

func WriteTooltipDisplay(w *buf.Writer, c TooltipDisplay) {
	w.Bool(true)
	w.Bool(c.HideTooltip)
	buf.WriteList(w, c.HiddenComponents, registry.Write[registry.DataComponentKind])
}
func (TooltipDisplay) Kind() registry.DataComponentKind {
	return registry.DataComponentKindTooltipDisplay
}

type RepairCost struct {
	Cost uint32 `codec:",transparent"`
}

func ReadRepairCost(r *buf.Reader) RepairCost       { return RepairCost{r.VarU32()} }
func WriteRepairCost(w *buf.Writer, c RepairCost)   { w.VarU32(c.Cost) }
func (RepairCost) Kind() registry.DataComponentKind { return registry.DataComponentKindRepairCost }

type CreativeSlotLock struct{}

func ReadCreativeSlotLock(*buf.Reader) CreativeSlotLock   { return CreativeSlotLock{} }
func WriteCreativeSlotLock(*buf.Writer, CreativeSlotLock) {}
func (CreativeSlotLock) Kind() registry.DataComponentKind {
	return registry.DataComponentKindCreativeSlotLock
}

type EnchantmentGlintOverride struct {
	ShowGlint bool `codec:",transparent"`
}

func ReadEnchantmentGlintOverride(r *buf.Reader) EnchantmentGlintOverride {
	return EnchantmentGlintOverride{r.Bool()}
}
func WriteEnchantmentGlintOverride(w *buf.Writer, c EnchantmentGlintOverride) { w.Bool(c.ShowGlint) }
func (EnchantmentGlintOverride) Kind() registry.DataComponentKind {
	return registry.DataComponentKindEnchantmentGlintOverride
}

type IntangibleProjectile struct{}

func ReadIntangibleProjectile(*buf.Reader) IntangibleProjectile   { return IntangibleProjectile{} }
func WriteIntangibleProjectile(*buf.Writer, IntangibleProjectile) {}
func (IntangibleProjectile) Kind() registry.DataComponentKind {
	return registry.DataComponentKindIntangibleProjectile
}

type MobEffectDetails struct {
	Amplifier     int32             `codec:"amplifier,optional"`
	Duration      int32             `codec:"duration,optional"`
	Ambient       bool              `codec:"ambient,optional"`
	ShowParticles bool              `codec:"show_particles,optional"`
	ShowIcon      bool              `codec:"show_icon"`
	HiddenEffect  *MobEffectDetails `codec:"hidden_effect,optional"`
}

func (d *MobEffectDetails) initCodecDefaults() {
	*d = MobEffectDetails{ShowParticles: true, ShowIcon: true}
}

func ReadMobEffectDetails(r *buf.Reader) MobEffectDetails {
	if !r.Enter() {
		r.Leave()
		return MobEffectDetails{}
	}
	defer r.Leave()
	return MobEffectDetails{
		Amplifier:     r.VarInt(),
		Duration:      r.VarInt(),
		Ambient:       r.Bool(),
		ShowParticles: r.Bool(),
		ShowIcon:      r.Bool(),
		HiddenEffect:  buf.Option(r, ReadMobEffectDetails),
	}
}

func WriteMobEffectDetails(w *buf.Writer, d MobEffectDetails) {
	w.VarInt(d.Amplifier)
	w.VarInt(d.Duration)
	w.Bool(d.Ambient)
	w.Bool(d.ShowParticles)
	w.Bool(d.ShowIcon)
	buf.WriteOption(w, d.HiddenEffect, WriteMobEffectDetails)
}

type MobEffectInstance struct {
	ID      registry.MobEffect `codec:"id"`
	Details MobEffectDetails   `codec:",flatten"`
}

func ReadMobEffectInstance(r *buf.Reader) MobEffectInstance {
	return MobEffectInstance{ID: registry.Read[registry.MobEffect](r), Details: ReadMobEffectDetails(r)}
}

func WriteMobEffectInstance(w *buf.Writer, e MobEffectInstance) {
	registry.Write(w, e.ID)
	WriteMobEffectDetails(w, e.Details)
}

type PossibleEffect struct {
	Effect      MobEffectInstance `codec:"effect"`
	Probability float32           `codec:"probability"`
}

type Food struct {
	Nutrition    int32   `codec:"nutrition"`
	Saturation   float32 `codec:"saturation"`
	CanAlwaysEat bool    `codec:"can_always_eat,optional"`
}

func ReadFood(r *buf.Reader) Food {
	return Food{Nutrition: r.VarInt(), Saturation: r.F32(), CanAlwaysEat: r.Bool()}
}

func WriteFood(w *buf.Writer, c Food) {
	w.VarInt(c.Nutrition)
	w.F32(c.Saturation)
	w.Bool(c.CanAlwaysEat)
}
func (Food) Kind() registry.DataComponentKind { return registry.DataComponentKindFood }

type SoundHolder = registry.Holder[registry.SoundEvent, core.CustomSound]

func ReadSoundHolder(r *buf.Reader) SoundHolder {
	return registry.ReadHolder[registry.SoundEvent](r, core.ReadCustomSound)
}

func readSoundOrNone(r *buf.Reader) SoundHolder {
	if !r.Bool() {
		return SoundHolder{}
	}
	return ReadSoundHolder(r)
}

func readEquipSound(r *buf.Reader) registry.SoundEvent {
	return readSoundOrNone(r).Reference
}

func WriteSoundHolder(w *buf.Writer, h SoundHolder) {
	registry.WriteHolder(w, h, core.WriteCustomSound)
}

type Consumable struct {
	ConsumeSeconds      float32          `codec:"consume_seconds,optional"`
	Animation           ItemUseAnimation `codec:"animation,optional"`
	Sound               SoundHolder      `codec:"sound,optional,default=entity.generic.eat"`
	HasConsumeParticles bool             `codec:"has_consume_particles,optional"`
	OnConsumeEffects    []ConsumeEffect  `codec:"on_consume_effects,optional"`
}

func (c *Consumable) initCodecDefaults() {
	*c = Consumable{
		ConsumeSeconds:      1.6,
		Animation:           UseAnimationEat,
		Sound:               registry.ReferenceHolder[registry.SoundEvent, core.CustomSound](registry.SoundEventEntityGenericEat),
		HasConsumeParticles: true,
	}
}

func ReadConsumable(r *buf.Reader) Consumable {
	return Consumable{
		ConsumeSeconds:      r.F32(),
		Animation:           readNamedEnum[ItemUseAnimation](r),
		Sound:               readSoundOrNone(r),
		HasConsumeParticles: r.Bool(),
		OnConsumeEffects:    buf.List(r, ReadConsumeEffect),
	}
}

func WriteConsumable(w *buf.Writer, c Consumable) {
	w.F32(c.ConsumeSeconds)
	writeEnum(w, c.Animation)
	w.Bool(true)
	WriteSoundHolder(w, c.Sound)
	w.Bool(c.HasConsumeParticles)
	buf.WriteList(w, c.OnConsumeEffects, WriteConsumeEffect)
}
func (Consumable) Kind() registry.DataComponentKind { return registry.DataComponentKindConsumable }

type UseRemainder struct {
	ConvertInto ItemStack `codec:",transparent"`
}

func ReadUseRemainder(r *buf.Reader) UseRemainder     { return UseRemainder{ReadTemplateStack(r)} }
func WriteUseRemainder(w *buf.Writer, c UseRemainder) { WriteTemplateStack(w, c.ConvertInto) }
func (UseRemainder) Kind() registry.DataComponentKind { return registry.DataComponentKindUseRemainder }

type UseCooldown struct {
	Seconds       float32          `codec:"seconds"`
	CooldownGroup *core.Identifier `codec:"cooldown_group,optional"`
}

func ReadUseCooldown(r *buf.Reader) UseCooldown {
	return UseCooldown{Seconds: r.F32(), CooldownGroup: readIdentifierOption(r)}
}

func WriteUseCooldown(w *buf.Writer, c UseCooldown) {
	w.F32(c.Seconds)
	writeIdentifierOption(w, c.CooldownGroup)
}
func (UseCooldown) Kind() registry.DataComponentKind { return registry.DataComponentKindUseCooldown }

type DamageResistant struct {
	Types registry.HolderSet[data.DamageKind] `codec:"types"`
}

func ReadDamageResistant(r *buf.Reader) DamageResistant {
	return DamageResistant{registry.ReadHolderSet(r, data.Read[data.DamageKind])}
}

func WriteDamageResistant(w *buf.Writer, c DamageResistant) {
	registry.WriteHolderSet(w, c.Types, data.Write[data.DamageKind])
}
func (DamageResistant) Kind() registry.DataComponentKind {
	return registry.DataComponentKindDamageResistant
}

type ToolRule struct {
	Blocks          registry.HolderSet[registry.BlockKind] `codec:"blocks"`
	Speed           *float32                               `codec:"speed,optional"`
	CorrectForDrops *bool                                  `codec:"correct_for_drops,optional"`
}

func ReadToolRule(r *buf.Reader) ToolRule {
	return ToolRule{
		Blocks:          registry.ReadRegistryHolderSet[registry.BlockKind](r),
		Speed:           buf.Option(r, (*buf.Reader).F32),
		CorrectForDrops: buf.Option(r, (*buf.Reader).Bool),
	}
}

func WriteToolRule(w *buf.Writer, t ToolRule) {
	registry.WriteRegistryHolderSet(w, t.Blocks)
	buf.WriteOption(w, t.Speed, (*buf.Writer).F32)
	buf.WriteOption(w, t.CorrectForDrops, (*buf.Writer).Bool)
}

type Tool struct {
	Rules                      []ToolRule `codec:"rules"`
	DefaultMiningSpeed         float32    `codec:"default_mining_speed,optional"`
	DamagePerBlock             int32      `codec:"damage_per_block,optional"`
	CanDestroyBlocksInCreative bool       `codec:"can_destroy_blocks_in_creative,optional"`
}

func (t *Tool) initCodecDefaults() {
	*t = Tool{DefaultMiningSpeed: 1, DamagePerBlock: 1, CanDestroyBlocksInCreative: true}
}

func ReadTool(r *buf.Reader) Tool {
	return Tool{
		Rules:                      buf.List(r, ReadToolRule),
		DefaultMiningSpeed:         r.F32(),
		DamagePerBlock:             r.VarInt(),
		CanDestroyBlocksInCreative: r.Bool(),
	}
}

func WriteTool(w *buf.Writer, t Tool) {
	buf.WriteList(w, t.Rules, WriteToolRule)
	w.F32(t.DefaultMiningSpeed)
	w.VarInt(t.DamagePerBlock)
	w.Bool(t.CanDestroyBlocksInCreative)
}
func (Tool) Kind() registry.DataComponentKind { return registry.DataComponentKindTool }

type Weapon struct {
	ItemDamagePerAttack       int32   `codec:"item_damage_per_attack,optional,default=1"`
	DisableBlockingForSeconds float32 `codec:"disable_blocking_for_seconds,optional"`
}

func (c *Weapon) initCodecDefaults() { *c = Weapon{ItemDamagePerAttack: 1} }

func ReadWeapon(r *buf.Reader) Weapon {
	return Weapon{ItemDamagePerAttack: r.VarInt(), DisableBlockingForSeconds: r.F32()}
}

func WriteWeapon(w *buf.Writer, c Weapon) {
	w.VarInt(c.ItemDamagePerAttack)
	w.F32(c.DisableBlockingForSeconds)
}
func (Weapon) Kind() registry.DataComponentKind { return registry.DataComponentKindWeapon }

type AttackRange struct {
	MinReach         float32 `codec:"min_reach"`
	MaxReach         float32 `codec:"max_reach"`
	MinCreativeReach float32 `codec:"min_creative_reach"`
	MaxCreativeReach float32 `codec:"max_creative_reach"`
	HitboxMargin     float32 `codec:"hitbox_margin"`
	MobFactor        float32 `codec:"mob_factor"`
}

func (c *AttackRange) initCodecDefaults() {
	*c = AttackRange{MaxReach: 3, MaxCreativeReach: 5, HitboxMargin: 0.3, MobFactor: 1}
}

func ReadAttackRange(r *buf.Reader) AttackRange {
	return AttackRange{r.F32(), r.F32(), r.F32(), r.F32(), r.F32(), r.F32()}
}

func WriteAttackRange(w *buf.Writer, c AttackRange) {
	w.F32(c.MinReach)
	w.F32(c.MaxReach)
	w.F32(c.MinCreativeReach)
	w.F32(c.MaxCreativeReach)
	w.F32(c.HitboxMargin)
	w.F32(c.MobFactor)
}
func (AttackRange) Kind() registry.DataComponentKind { return registry.DataComponentKindAttackRange }

type Enchantable struct {
	Value uint32 `codec:"value"`
}

func ReadEnchantable(r *buf.Reader) Enchantable      { return Enchantable{r.VarU32()} }
func WriteEnchantable(w *buf.Writer, c Enchantable)  { w.VarU32(c.Value) }
func (Enchantable) Kind() registry.DataComponentKind { return registry.DataComponentKindEnchantable }

type Equippable struct {
	Slot            EquipmentSlot                            `codec:"slot"`
	EquipSound      registry.SoundEvent                      `codec:"equip_sound,optional,default=item.armor.equip_generic"`
	AssetID         *core.Identifier                         `codec:"asset_id,optional"`
	CameraOverlay   *core.Identifier                         `codec:"camera_overlay,optional"`
	AllowedEntities *registry.HolderSet[registry.EntityKind] `codec:"allowed_entities,optional"`
	Dispensable     bool                                     `codec:"dispensable,optional,default=true"`
	Swappable       bool                                     `codec:"swappable,optional,default=true"`
	DamageOnHurt    bool                                     `codec:"damage_on_hurt,optional,default=true"`
	EquipOnInteract bool                                     `codec:"equip_on_interact,optional"`
	CanBeSheared    bool                                     `codec:"can_be_sheared,optional"`
	ShearingSound   registry.SoundEvent                      `codec:"shearing_sound,optional,default=item.shears.snip"`
}

func (c *Equippable) initCodecDefaults() {
	*c = Equippable{
		Slot:          EquipmentBody,
		EquipSound:    registry.SoundEventItemArmorEquipGeneric,
		Dispensable:   true,
		Swappable:     true,
		DamageOnHurt:  true,
		ShearingSound: registry.SoundEventItemShearsSnip,
	}
}

func ReadEquippable(r *buf.Reader) Equippable {
	return Equippable{
		Slot:            readNamedEnum[EquipmentSlot](r),
		EquipSound:      readEquipSound(r),
		AssetID:         readIdentifierOption(r),
		CameraOverlay:   readIdentifierOption(r),
		AllowedEntities: buf.Option(r, registry.ReadRegistryHolderSet[registry.EntityKind]),
		Dispensable:     r.Bool(),
		Swappable:       r.Bool(),
		DamageOnHurt:    r.Bool(),
		EquipOnInteract: r.Bool(),
		CanBeSheared:    r.Bool(),
		ShearingSound:   readEquipSound(r),
	}
}

func WriteEquippable(w *buf.Writer, c Equippable) {
	writeEnum(w, c.Slot)
	w.Bool(true)
	WriteSoundHolder(w, registry.ReferenceHolder[registry.SoundEvent, core.CustomSound](c.EquipSound))
	writeIdentifierOption(w, c.AssetID)
	writeIdentifierOption(w, c.CameraOverlay)
	buf.WriteOption(w, c.AllowedEntities, registry.WriteRegistryHolderSet[registry.EntityKind])
	w.Bool(c.Dispensable)
	w.Bool(c.Swappable)
	w.Bool(c.DamageOnHurt)
	w.Bool(c.EquipOnInteract)
	w.Bool(c.CanBeSheared)
	w.Bool(true)
	WriteSoundHolder(w, registry.ReferenceHolder[registry.SoundEvent, core.CustomSound](c.ShearingSound))
}
func (Equippable) Kind() registry.DataComponentKind { return registry.DataComponentKindEquippable }

type Repairable struct {
	Items registry.HolderSet[registry.ItemKind] `codec:"items"`
}

func ReadRepairable(r *buf.Reader) Repairable {
	return Repairable{registry.ReadRegistryHolderSet[registry.ItemKind](r)}
}
func WriteRepairable(w *buf.Writer, c Repairable)   { registry.WriteRegistryHolderSet(w, c.Items) }
func (Repairable) Kind() registry.DataComponentKind { return registry.DataComponentKindRepairable }

type Glider struct{}

func ReadGlider(*buf.Reader) Glider             { return Glider{} }
func WriteGlider(*buf.Writer, Glider)           {}
func (Glider) Kind() registry.DataComponentKind { return registry.DataComponentKindGlider }

type TooltipStyle struct {
	ResourceLocation core.Identifier `codec:",transparent"`
}

func ReadTooltipStyle(r *buf.Reader) TooltipStyle     { return TooltipStyle{core.ReadIdentifier(r)} }
func WriteTooltipStyle(w *buf.Writer, c TooltipStyle) { core.WriteIdentifier(w, c.ResourceLocation) }
func (TooltipStyle) Kind() registry.DataComponentKind { return registry.DataComponentKindTooltipStyle }

type DeathProtection struct {
	DeathEffects []ConsumeEffect `codec:"death_effects"`
}

func ReadDeathProtection(r *buf.Reader) DeathProtection {
	return DeathProtection{buf.List(r, ReadConsumeEffect)}
}

func WriteDeathProtection(w *buf.Writer, c DeathProtection) {
	buf.WriteList(w, c.DeathEffects, WriteConsumeEffect)
}
func (DeathProtection) Kind() registry.DataComponentKind {
	return registry.DataComponentKindDeathProtection
}

type DamageReduction struct {
	HorizontalBlockingAngle float32                              `codec:"horizontal_blocking_angle,optional,default=90"`
	Kind                    *registry.HolderSet[data.DamageKind] `codec:"kind,optional"`
	Base                    float32                              `codec:"base"`
	Factor                  float32                              `codec:"factor"`
}

func (c *DamageReduction) initCodecDefaults() { c.HorizontalBlockingAngle = 90 }

func ReadDamageReduction(r *buf.Reader) DamageReduction {
	return DamageReduction{
		HorizontalBlockingAngle: r.F32(),
		Kind: buf.Option(r, func(r *buf.Reader) registry.HolderSet[data.DamageKind] {
			return registry.ReadHolderSet(r, data.Read[data.DamageKind])
		}),
		Base:   r.F32(),
		Factor: r.F32(),
	}
}

func WriteDamageReduction(w *buf.Writer, d DamageReduction) {
	w.F32(d.HorizontalBlockingAngle)
	buf.WriteOption(w, d.Kind, writeDamageKindSet)
	w.F32(d.Base)
	w.F32(d.Factor)
}

func writeDamageKindSet(w *buf.Writer, s registry.HolderSet[data.DamageKind]) {
	registry.WriteHolderSet(w, s, data.Write[data.DamageKind])
}

func readDamageKindSet(r *buf.Reader) registry.HolderSet[data.DamageKind] {
	return registry.ReadHolderSet(r, data.Read[data.DamageKind])
}

type ItemDamageFunction struct {
	Threshold float32 `codec:"threshold"`
	Base      float32 `codec:"base"`
	Factor    float32 `codec:"factor"`
}

func NewItemDamageFunction() ItemDamageFunction {
	return ItemDamageFunction{Threshold: 1, Base: 0, Factor: 1}
}

func (f *ItemDamageFunction) initCodecDefaults()  { *f = NewItemDamageFunction() }
func (f ItemDamageFunction) isCodecDefault() bool { return f == NewItemDamageFunction() }

func ReadItemDamageFunction(r *buf.Reader) ItemDamageFunction {
	return ItemDamageFunction{r.F32(), r.F32(), r.F32()}
}

func WriteItemDamageFunction(w *buf.Writer, f ItemDamageFunction) {
	w.F32(f.Threshold)
	w.F32(f.Base)
	w.F32(f.Factor)
}

type BlocksAttacks struct {
	BlockDelaySeconds    float32                              `codec:"block_delay_seconds,optional"`
	DisableCooldownScale float32                              `codec:"disable_cooldown_scale,optional,default=1"`
	DamageReductions     []DamageReduction                    `codec:"damage_reductions,optional"`
	ItemDamage           ItemDamageFunction                   `codec:"item_damage,optional"`
	BypassedBy           *registry.HolderSet[data.DamageKind] `codec:"bypassed_by,optional"`
	BlockSound           *SoundHolder                         `codec:"block_sound,optional"`
	DisabledSound        *SoundHolder                         `codec:"disabled_sound,optional"`
}

func (c *BlocksAttacks) initCodecDefaults() {
	*c = BlocksAttacks{
		DisableCooldownScale: 1,
		DamageReductions:     []DamageReduction{{HorizontalBlockingAngle: 90, Base: 0, Factor: 1}},
		ItemDamage:           NewItemDamageFunction(),
	}
}

func ReadBlocksAttacks(r *buf.Reader) BlocksAttacks {
	return BlocksAttacks{
		BlockDelaySeconds:    r.F32(),
		DisableCooldownScale: r.F32(),
		DamageReductions:     buf.List(r, ReadDamageReduction),
		ItemDamage:           ReadItemDamageFunction(r),
		BypassedBy:           buf.Option(r, readDamageKindSet),
		BlockSound:           buf.Option(r, ReadSoundHolder),
		DisabledSound:        buf.Option(r, ReadSoundHolder),
	}
}

func WriteBlocksAttacks(w *buf.Writer, c BlocksAttacks) {
	w.F32(c.BlockDelaySeconds)
	w.F32(c.DisableCooldownScale)
	buf.WriteList(w, c.DamageReductions, WriteDamageReduction)
	WriteItemDamageFunction(w, c.ItemDamage)
	buf.WriteOption(w, c.BypassedBy, writeDamageKindSet)
	buf.WriteOption(w, c.BlockSound, WriteSoundHolder)
	buf.WriteOption(w, c.DisabledSound, WriteSoundHolder)
}
func (BlocksAttacks) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBlocksAttacks
}

type PiercingWeapon struct {
	DealsKnockback bool         `codec:"deals_knockback"`
	Dismounts      bool         `codec:"dismounts"`
	Sound          *SoundHolder `codec:"sound"`
	HitSound       *SoundHolder `codec:"hit_sound"`
}

func (c *PiercingWeapon) initCodecDefaults() { *c = PiercingWeapon{DealsKnockback: true} }

func ReadPiercingWeapon(r *buf.Reader) PiercingWeapon {
	return PiercingWeapon{
		DealsKnockback: r.Bool(),
		Dismounts:      r.Bool(),
		Sound:          buf.Option(r, ReadSoundHolder),
		HitSound:       buf.Option(r, ReadSoundHolder),
	}
}

func WritePiercingWeapon(w *buf.Writer, c PiercingWeapon) {
	w.Bool(c.DealsKnockback)
	w.Bool(c.Dismounts)
	buf.WriteOption(w, c.Sound, WriteSoundHolder)
	buf.WriteOption(w, c.HitSound, WriteSoundHolder)
}
func (PiercingWeapon) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPiercingWeapon
}

type KineticWeaponCondition struct {
	MaxDurationTicks int32   `codec:"max_duration_ticks"`
	MinSpeed         float32 `codec:"min_speed"`
	MinRelativeSpeed float32 `codec:"min_relative_speed"`
}

func ReadKineticWeaponCondition(r *buf.Reader) KineticWeaponCondition {
	return KineticWeaponCondition{MaxDurationTicks: r.VarInt(), MinSpeed: r.F32(), MinRelativeSpeed: r.F32()}
}

func WriteKineticWeaponCondition(w *buf.Writer, c KineticWeaponCondition) {
	w.VarInt(c.MaxDurationTicks)
	w.F32(c.MinSpeed)
	w.F32(c.MinRelativeSpeed)
}

type KineticWeapon struct {
	ContactCooldownTicks int32                   `codec:"contact_cooldown_ticks"`
	DelayTicks           int32                   `codec:"delay_ticks"`
	DismountConditions   *KineticWeaponCondition `codec:"dismount_conditions"`
	KnockbackConditions  *KineticWeaponCondition `codec:"knockback_conditions"`
	DamageConditions     *KineticWeaponCondition `codec:"damage_conditions"`
	ForwardMovement      float32                 `codec:"forward_movement"`
	DamageMultiplier     float32                 `codec:"damage_multiplier"`
	Sound                *SoundHolder            `codec:"sound"`
	HitSound             *SoundHolder            `codec:"hit_sound"`
}

func (c *KineticWeapon) initCodecDefaults() {
	*c = KineticWeapon{ContactCooldownTicks: 10, DamageMultiplier: 1}
}

func ReadKineticWeapon(r *buf.Reader) KineticWeapon {
	return KineticWeapon{
		ContactCooldownTicks: r.VarInt(),
		DelayTicks:           r.VarInt(),
		DismountConditions:   buf.Option(r, ReadKineticWeaponCondition),
		KnockbackConditions:  buf.Option(r, ReadKineticWeaponCondition),
		DamageConditions:     buf.Option(r, ReadKineticWeaponCondition),
		ForwardMovement:      r.F32(),
		DamageMultiplier:     r.F32(),
		Sound:                buf.Option(r, ReadSoundHolder),
		HitSound:             buf.Option(r, ReadSoundHolder),
	}
}

func WriteKineticWeapon(w *buf.Writer, c KineticWeapon) {
	w.VarInt(c.ContactCooldownTicks)
	w.VarInt(c.DelayTicks)
	buf.WriteOption(w, c.DismountConditions, WriteKineticWeaponCondition)
	buf.WriteOption(w, c.KnockbackConditions, WriteKineticWeaponCondition)
	buf.WriteOption(w, c.DamageConditions, WriteKineticWeaponCondition)
	w.F32(c.ForwardMovement)
	w.F32(c.DamageMultiplier)
	buf.WriteOption(w, c.Sound, WriteSoundHolder)
	buf.WriteOption(w, c.HitSound, WriteSoundHolder)
}
func (KineticWeapon) Kind() registry.DataComponentKind {
	return registry.DataComponentKindKineticWeapon
}

type SwingAnimation struct {
	Kind     SwingAnimationKind `codec:"type"`
	Duration int32              `codec:"duration"`
}

func NewSwingAnimation() SwingAnimation { return SwingAnimation{Kind: SwingWhack, Duration: 6} }

func (c *SwingAnimation) initCodecDefaults() { *c = NewSwingAnimation() }

func ReadSwingAnimation(r *buf.Reader) SwingAnimation {
	return SwingAnimation{Kind: readNamedEnum[SwingAnimationKind](r), Duration: r.VarInt()}
}

func WriteSwingAnimation(w *buf.Writer, s SwingAnimation) {
	writeEnum(w, s.Kind)
	w.VarInt(s.Duration)
}

type AttackAnimation struct {
	Value SwingAnimation `codec:"value,inline"`
}

func ReadAttackAnimation(r *buf.Reader) AttackAnimation {
	return AttackAnimation{ReadSwingAnimation(r)}
}
func WriteAttackAnimation(w *buf.Writer, c AttackAnimation) { WriteSwingAnimation(w, c.Value) }
func (c *AttackAnimation) initCodecDefaults()               { c.Value = NewSwingAnimation() }
func (AttackAnimation) Kind() registry.DataComponentKind {
	return registry.DataComponentKindAttackAnimation
}

type InteractAnimation struct {
	Value SwingAnimation `codec:"value,inline"`
}

func ReadInteractAnimation(r *buf.Reader) InteractAnimation {
	return InteractAnimation{ReadSwingAnimation(r)}
}
func WriteInteractAnimation(w *buf.Writer, c InteractAnimation) { WriteSwingAnimation(w, c.Value) }
func (c *InteractAnimation) initCodecDefaults()                 { c.Value = NewSwingAnimation() }
func (InteractAnimation) Kind() registry.DataComponentKind {
	return registry.DataComponentKindInteractAnimation
}

type AdditionalTradeCost struct {
	Cost int32 `codec:",transparent"`
}

func ReadAdditionalTradeCost(r *buf.Reader) AdditionalTradeCost {
	return AdditionalTradeCost{r.VarInt()}
}
func WriteAdditionalTradeCost(w *buf.Writer, c AdditionalTradeCost) { w.VarInt(c.Cost) }
func (AdditionalTradeCost) Kind() registry.DataComponentKind {
	return registry.DataComponentKindAdditionalTradeCost
}

type BlockTransformer struct {
	Value data.BlockTransformer `codec:"value,inline"`
}

func ReadBlockTransformer(r *buf.Reader) BlockTransformer {
	return BlockTransformer{data.Read[data.BlockTransformer](r)}
}
func WriteBlockTransformer(w *buf.Writer, c BlockTransformer) { data.Write(w, c.Value) }
func (BlockTransformer) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBlockTransformer
}

// DispenseBehavior names what a dispenser does with the item. It travels as NBT.
type DispenseBehavior struct {
	Value string `codec:",transparent"`
}

func ReadDispenseBehavior(r *buf.Reader) DispenseBehavior {
	if tag := r.U8(); r.Err() == nil && tag != 8 {
		r.Failf("a dispense behavior is a string, not tag %d", tag)
	}
	return DispenseBehavior{string(r.Bytes(int(r.U16())))}
}

func WriteDispenseBehavior(w *buf.Writer, c DispenseBehavior) {
	w.U8(8)
	w.U16(uint16(len(c.Value)))
	w.B = append(w.B, c.Value...)
}

func (DispenseBehavior) Kind() registry.DataComponentKind {
	return registry.DataComponentKindDispenseBehavior
}

type VillagerFood struct {
	Nutrition int32 `codec:"nutrition"`
}

func ReadVillagerFood(r *buf.Reader) VillagerFood     { return VillagerFood{r.VarInt()} }
func WriteVillagerFood(w *buf.Writer, c VillagerFood) { w.VarInt(c.Nutrition) }
func (VillagerFood) Kind() registry.DataComponentKind { return registry.DataComponentKindVillagerFood }

type StoredEnchantments struct {
	Enchantments EnchantmentLevels `codec:",transparent"`
}

func ReadStoredEnchantments(r *buf.Reader) StoredEnchantments {
	return StoredEnchantments{ReadEnchantmentLevels(r)}
}
func WriteStoredEnchantments(w *buf.Writer, c StoredEnchantments) {
	WriteEnchantmentLevels(w, c.Enchantments)
}
func (StoredEnchantments) Kind() registry.DataComponentKind {
	return registry.DataComponentKindStoredEnchantments
}

type Dye struct {
	Color DyeColor `codec:",transparent"`
}

func ReadDye(r *buf.Reader) Dye              { return Dye{ReadDyeColor(r)} }
func WriteDye(w *buf.Writer, c Dye)          { WriteDyeColor(w, c.Color) }
func (Dye) Kind() registry.DataComponentKind { return registry.DataComponentKindDye }

type DyedColor struct {
	RGB int32 `codec:",transparent"`
}

func ReadDyedColor(r *buf.Reader) DyedColor        { return DyedColor{r.I32()} }
func WriteDyedColor(w *buf.Writer, c DyedColor)    { w.I32(c.RGB) }
func (DyedColor) Kind() registry.DataComponentKind { return registry.DataComponentKindDyedColor }

type MapID struct {
	ID int32 `codec:",transparent"`
}

func ReadMapID(r *buf.Reader) MapID            { return MapID{r.VarInt()} }
func WriteMapID(w *buf.Writer, c MapID)        { w.VarInt(c.ID) }
func (MapID) Kind() registry.DataComponentKind { return registry.DataComponentKindMapId }

type MapDecorations struct {
	Decorations nbt.Compound `codec:",transparent"`
}

func ReadMapDecorations(r *buf.Reader) MapDecorations     { return MapDecorations{nbt.ReadCompound(r)} }
func WriteMapDecorations(w *buf.Writer, c MapDecorations) { nbt.WriteCompound(w, c.Decorations) }
func (c *MapDecorations) initCodecDefaults()              { c.Decorations = nbt.Compound{} }
func (MapDecorations) Kind() registry.DataComponentKind {
	return registry.DataComponentKindMapDecorations
}

func (MapPostProcessing) Kind() registry.DataComponentKind {
	return registry.DataComponentKindMapPostProcessing
}

type ChargedProjectiles struct {
	Items []ItemStack `codec:",transparent"`
}

func ReadChargedProjectiles(r *buf.Reader) ChargedProjectiles {
	return ChargedProjectiles{buf.LimitedList(r, 1024, ReadTemplateStack)}
}
func WriteChargedProjectiles(w *buf.Writer, c ChargedProjectiles) {
	buf.WriteList(w, c.Items, WriteTemplateStack)
}
func (ChargedProjectiles) Kind() registry.DataComponentKind {
	return registry.DataComponentKindChargedProjectiles
}

type BundleContents struct {
	Items []ItemStack `codec:",transparent"`
}

func ReadBundleContents(r *buf.Reader) BundleContents {
	return BundleContents{buf.List(r, ReadTemplateStack)}
}
func WriteBundleContents(w *buf.Writer, c BundleContents) {
	buf.WriteList(w, c.Items, WriteTemplateStack)
}
func (BundleContents) Kind() registry.DataComponentKind {
	return registry.DataComponentKindBundleContents
}

type PotionContents struct {
	Potion        *registry.Potion    `codec:"potion,optional"`
	CustomColor   *int32              `codec:"custom_color,optional"`
	CustomEffects []MobEffectInstance `codec:"custom_effects,optional"`
	CustomName    *string             `codec:"custom_name,optional"`
}

func ReadPotionContents(r *buf.Reader) PotionContents {
	return PotionContents{
		Potion:        buf.Option(r, registry.Read[registry.Potion]),
		CustomColor:   buf.Option(r, (*buf.Reader).I32),
		CustomEffects: buf.List(r, ReadMobEffectInstance),
		CustomName:    buf.Option(r, (*buf.Reader).Text),
	}
}

func WritePotionContents(w *buf.Writer, c PotionContents) {
	buf.WriteOption(w, c.Potion, registry.Write[registry.Potion])
	buf.WriteOption(w, c.CustomColor, (*buf.Writer).I32)
	buf.WriteList(w, c.CustomEffects, WriteMobEffectInstance)
	buf.WriteOption(w, c.CustomName, (*buf.Writer).Text)
}
func (PotionContents) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPotionContents
}

type PotionDurationScale struct {
	Value float32 `codec:",transparent"`
}

func ReadPotionDurationScale(r *buf.Reader) PotionDurationScale     { return PotionDurationScale{r.F32()} }
func WritePotionDurationScale(w *buf.Writer, c PotionDurationScale) { w.F32(c.Value) }
func (PotionDurationScale) Kind() registry.DataComponentKind {
	return registry.DataComponentKindPotionDurationScale
}

type SuspiciousStewEffect struct {
	Effect   registry.MobEffect `codec:"id"`
	Duration int32              `codec:"duration,optional"`
}

func ReadSuspiciousStewEffect(r *buf.Reader) SuspiciousStewEffect {
	return SuspiciousStewEffect{Effect: registry.Read[registry.MobEffect](r), Duration: r.VarInt()}
}

func WriteSuspiciousStewEffect(w *buf.Writer, e SuspiciousStewEffect) {
	registry.Write(w, e.Effect)
	w.VarInt(e.Duration)
}

type SuspiciousStewEffects struct {
	Effects []SuspiciousStewEffect `codec:",transparent"`
}

func ReadSuspiciousStewEffects(r *buf.Reader) SuspiciousStewEffects {
	return SuspiciousStewEffects{buf.List(r, ReadSuspiciousStewEffect)}
}
func WriteSuspiciousStewEffects(w *buf.Writer, c SuspiciousStewEffects) {
	buf.WriteList(w, c.Effects, WriteSuspiciousStewEffect)
}
func (SuspiciousStewEffects) Kind() registry.DataComponentKind {
	return registry.DataComponentKindSuspiciousStewEffects
}
