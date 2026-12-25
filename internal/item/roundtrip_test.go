package item

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

func id(s string) core.Identifier { return core.NewIdentifier(s) }

func sound(e registry.SoundEvent) SoundHolder {
	return registry.ReferenceHolder[registry.SoundEvent, core.CustomSound](e)
}

func directSound(name string, r *float32) SoundHolder {
	return registry.DirectHolder[registry.SoundEvent](core.CustomSound{SoundID: id(name), Range: r})
}

// sampleComponents is one value of every component, set away from its
// defaults wherever it has fields.
func sampleComponents() []Component {
	text := chat.FormattedText(chat.Text("hello"))
	stack := NewItemStack(registry.ItemKindDiamond, 3).WithComponent(RarityEpic)
	effect := MobEffectInstance{ID: registry.MobEffectSpeed, Details: MobEffectDetails{
		Amplifier: 2, Duration: 200, Ambient: true, ShowIcon: true,
		HiddenEffect: &MobEffectDetails{Amplifier: 1, Duration: 20},
	}}
	condition := &KineticWeaponCondition{MaxDurationTicks: 5, MinSpeed: 0.5, MinRelativeSpeed: 0.25}
	signText := SignText{
		Messages:                         [4]chat.FormattedText{chat.Text("a"), chat.Text("b"), chat.Text("c"), chat.Text("d")},
		FilteredMessagesForSerialization: &[4]chat.FormattedText{chat.Text("e"), chat.Text("f"), chat.Text("g"), chat.Text("h")},
		Color:                            DyeRed,
		HasGlowingText:                   true,
	}
	model := PlayerSkinPatch{Body: ptr(id("skin")), Model: ptr(PlayerModelSlim)}
	return []Component{
		CustomData{nbt.Compound{{Name: "a", Value: nbt.Int(1)}}},
		MaxStackSize{16},
		MaxDamage{250},
		Damage{12},
		Unbreakable{},
		UseEffects{CanSprint: true, InteractVibrations: false, SpeedMultiplier: 0.5},
		CustomName{text},
		MinimumAttackCharge{0.75},
		DamageType{3},
		ItemName{text},
		ItemModel{id("diamond_sword")},
		Lore{[]chat.FormattedText{chat.Text("one"), chat.Text("two")}},
		RarityUncommon,
		Enchantments{EnchantmentLevels{{1, 3}, {4, 1}}},
		CanPlaceOn{AdventureModePredicate{[]BlockPredicate{{
			Blocks: ptr(registry.DirectHolderSet(registry.BlockKindStone, registry.BlockKindDirt)),
			Properties: &[]BlockStatePropertyMatcher{
				{Name: "facing", ValueMatcher: BlockStateValueMatcher{Value: "north"}},
				{Name: "age", ValueMatcher: BlockStateValueMatcher{Range: true, Min: ptr("1"), Max: nil}},
			},
			NBT: &nbt.Compound{{Name: "x", Value: nbt.Byte(1)}},
		}}}},
		CanBreak{AdventureModePredicate{[]BlockPredicate{{Blocks: ptr(registry.NamedHolderSet[registry.BlockKind](id("mineable/axe")))}}}},
		AttributeModifiers{[]AttributeModifiersEntry{
			{Attribute: registry.AttributeScale, Modifier: AttributeModifier{ID: id("a:b"), Amount: 2, Operation: 2}, Slot: SlotGroupHead, Display: AttributeModifierDisplay{Kind: DisplayHidden}},
			{Attribute: registry.AttributeScale, Modifier: AttributeModifier{ID: id("a:c"), Amount: -1}, Slot: SlotGroupAny, Display: AttributeModifierDisplay{Kind: DisplayOverride, Text: text}},
		}},
		CustomModelData{Floats: []float32{1.5}, Flags: []bool{true, false}, Strings: []string{"s"}, Colors: []int32{0xff0000}},
		TooltipDisplay{HideTooltip: true, HiddenComponents: []registry.DataComponentKind{registry.DataComponentKindLore}},
		RepairCost{5},
		CreativeSlotLock{},
		EnchantmentGlintOverride{true},
		IntangibleProjectile{},
		Food{Nutrition: 4, Saturation: 2.4, CanAlwaysEat: true},
		Consumable{ConsumeSeconds: 3, Animation: UseAnimationDrink, Sound: directSound("custom:sip", ptr[float32](8)), HasConsumeParticles: false, OnConsumeEffects: []ConsumeEffect{
			ApplyEffects{Effects: []MobEffectInstance{effect}, Probability: 0.5},
			RemoveEffects{Effects: registry.DirectHolderSet(registry.MobEffectSpeed)},
			ClearAllEffects{},
			TeleportRandomly{Diameter: 8},
			PlaySound{Sound: registry.SoundEventEntityGenericEat},
		}},
		UseRemainder{stack},
		UseCooldown{Seconds: 1.5, CooldownGroup: ptr(id("group"))},
		DamageResistant{registry.NamedHolderSet[data.DamageKind](id("is_fire"))},
		Tool{Rules: []ToolRule{{Blocks: registry.DirectHolderSet(registry.BlockKindStone), Speed: ptr[float32](8), CorrectForDrops: ptr(true)}}, DefaultMiningSpeed: 2, DamagePerBlock: 3, CanDestroyBlocksInCreative: false},
		Weapon{ItemDamagePerAttack: 2, DisableBlockingForSeconds: 5},
		AttackRange{MinReach: 1, MaxReach: 4, MinCreativeReach: 1, MaxCreativeReach: 6, HitboxMargin: 0.5, MobFactor: 2},
		Enchantable{15},
		Equippable{Slot: EquipmentHead, EquipSound: registry.SoundEventEntityGenericEat, AssetID: ptr(id("asset")), CameraOverlay: ptr(id("overlay")),
			AllowedEntities: ptr(registry.DirectHolderSet(registry.EntityKindZombie)), Dispensable: false, Swappable: false, DamageOnHurt: false,
			EquipOnInteract: true, CanBeSheared: true, ShearingSound: registry.SoundEventEntityGenericEat},
		Repairable{registry.DirectHolderSet(registry.ItemKindDiamond)},
		Glider{},
		TooltipStyle{id("style")},
		DeathProtection{[]ConsumeEffect{ClearAllEffects{}, TeleportRandomly{Diameter: 4}}},
		BlocksAttacks{BlockDelaySeconds: 0.25, DisableCooldownScale: 2, DamageReductions: []DamageReduction{{HorizontalBlockingAngle: 45, Kind: ptr(registry.DirectHolderSet[data.DamageKind](1, 2)), Base: 1, Factor: 0.5}},
			ItemDamage: ItemDamageFunction{Threshold: 3, Base: 1, Factor: 2}, BypassedBy: ptr(registry.NamedHolderSet[data.DamageKind](id("bypasses_shield"))),
			BlockSound: ptr(sound(registry.SoundEventEntityGenericEat)), DisabledSound: ptr(directSound("x:y", nil))},
		PiercingWeapon{DealsKnockback: false, Dismounts: true, Sound: ptr(sound(registry.SoundEventEntityGenericEat))},
		KineticWeapon{ContactCooldownTicks: 4, DelayTicks: 2, DismountConditions: condition, DamageConditions: condition, ForwardMovement: 0.5, DamageMultiplier: 2, HitSound: ptr(sound(registry.SoundEventEntityGenericEat))},
		AttackAnimation{SwingAnimation{Kind: SwingStab, Duration: 17}},
		InteractAnimation{SwingAnimation{Kind: SwingNone, Duration: 3}},
		AdditionalTradeCost{-2},
		DispenseBehavior{"minecraft:boat"},
		BlockTransformer{2},
		VillagerFood{6},
		StoredEnchantments{EnchantmentLevels{{2, 5}}},
		Dye{DyeLime},
		DyedColor{0x123456},
		MapID{42},
		MapDecorations{nbt.Compound{{Name: "d", Value: nbt.Compound{{Name: "type", Value: nbt.String("x")}}}}},
		MapPostProcessingScale,
		ChargedProjectiles{[]ItemStack{stack, One(registry.ItemKindArrow)}},
		BundleContents{[]ItemStack{stack}},
		PotionContents{Potion: ptr(registry.PotionSwiftness), CustomColor: ptr[int32](0x00ff00), CustomEffects: []MobEffectInstance{effect}, CustomName: ptr("brew")},
		PotionDurationScale{0.25},
		SuspiciousStewEffects{[]SuspiciousStewEffect{{Effect: registry.MobEffectSpeed, Duration: 160}}},
		WritableBookContent{[]core.Filterable[string]{{Raw: "page", Filtered: ptr("p")}, {Raw: "two"}}},
		WrittenBookContent{Title: core.Filterable[string]{Raw: "Title"}, Author: "me", Generation: 2,
			Pages: []core.Filterable[chat.FormattedText]{{Raw: text, Filtered: &text}}, Resolved: true},
		Trim{Material: 1, Pattern: 2},
		DebugStickState{nbt.Compound{{Name: "minecraft:stone", Value: nbt.String("facing")}}},
		EntityData{EntityKind: registry.EntityKindZombie, Data: nbt.Compound{{Name: "Health", Value: nbt.Float(5)}}},
		BucketEntityData{nbt.Compound{{Name: "Age", Value: nbt.Int(-1)}}},
		BlockEntityData{EntityKind: registry.EntityKindZombie, Data: nbt.Compound{{Name: "x", Value: nbt.Long(1)}}},
		Instrument{DataHolder[data.Instrument, InstrumentData]{Direct: &InstrumentData{SoundEvent: sound(registry.SoundEventEntityGenericEat), UseDuration: 7, Range: 256, Description: text}}},
		ProvidesTrimMaterial{DataHolder[data.TrimMaterial, DirectTrimMaterial]{Direct: &DirectTrimMaterial{
			Assets:      MaterialAssetGroup{AssertName: "iron", OverrideArmorAssets: []OverrideArmorAsset{{id("iron"), "iron_darker"}}},
			Description: text,
		}}},
		OminousBottleAmplifier{3},
		JukeboxPlayable{DataHolder[data.JukeboxSong, JukeboxSongData]{Reference: 4}},
		ProvidesBannerPatterns{registry.NamedHolderSet[data.BannerPatternKind](id("pattern_item/globe"))},
		Recipes{[]core.Identifier{id("a"), id("b")}},
		LodestoneTracker{Target: &core.GlobalPos{Dimension: id("the_nether"), Pos: core.BlockPos{X: -5, Y: 64, Z: 9}}, Tracked: false},
		FireworkExplosion{Shape: ShapeCreeper, Colors: []int32{1, 2}, FadeColors: []int32{3}, HasTrail: true, HasTwinkle: true},
		Fireworks{FlightDuration: 2, Explosions: []FireworkExplosion{{Shape: ShapeStar}}},
		Profile{Full: &auth.GameProfile{UUID: core.UUID{1, 2, 3}, Name: "Steve", Properties: []auth.ProfileProperty{{Name: "textures", Value: "abc", Signature: ptr("sig")}}}, Skin: model},
		NoteBlockSound{id("block.note_block.bell")},
		BannerPatterns{[]BannerPatternLayer{{Pattern: 3, Color: 14}}},
		BaseColor{DyeBlue},
		PotDecorations{Back: ptr(One(registry.ItemKindBrick)), Front: ptr(stack)},
		Container{[]ItemStack{stack, {}, One(registry.ItemKindStone)}},
		BlockState{[]StringPair{{"honey_level", "3"}, {"facing", "east"}}},
		Bees{[]BeehiveOccupant{{EntityData: nbt.Compound{{Name: "id", Value: nbt.String("minecraft:bee")}}, TicksInHive: 10, MinTicksInHive: 600}}},
		Lock{"key"},
		ContainerLoot{nbt.Compound{{Name: "loot_table", Value: nbt.String("chests/x")}}},
		BreakSound{directSound("custom:break", nil)},
		VillagerVariant{registry.VillagerKindPlains},
		WolfVariant{2},
		WolfSoundVariant{1},
		WolfCollar{DyePink},
		FoxVariant{FoxSnow},
		SalmonLarge,
		ParrotVariant{ParrotGray},
		PatternClayfish,
		TropicalFishBaseColor{DyeCyan},
		TropicalFishPatternColor{DyePurple},
		MooshroomVariant{MooshroomBrown},
		RabbitVariant{RabbitEvil},
		PigVariant{1},
		PigSoundVariant{2},
		CowVariant{1},
		CowSoundVariant{3},
		ChickenVariant{2},
		ChickenSoundVariant{1},
		ZombieNautilusVariant{1},
		FrogVariant{2},
		HorseVariant{HorseDarkBrown},
		PaintingVariant{DataHolder[data.PaintingVariant, PaintingVariantData]{Direct: &PaintingVariantData{Width: 2, Height: 3, AssetID: id("kebab"), Title: &text}}},
		LlamaVariant{LlamaGray},
		AxolotlVariant{AxolotlBlue},
		CatVariant{4},
		CatSoundVariant{1},
		CatCollar{DyeBlack},
		SheepColor{DyeBrown},
		ShulkerColor{DyeGreen},
		SulfurCubeContent{One(registry.ItemKindStone)},
		ProvidesPotteryPattern{5},
		Compostable{ResolvableInt{IsReference: true, Reference: id("compostable/low")}},
		CookingFuel{BurnTime: ResolvableInt{Value: 200}, SpeedMultiplier: ResolvableFloat{IsReference: true, Reference: id("speed")}},
		BrewingFuel{Uses: ResolvableInt{IsReference: true, Reference: id("uses")}, SpeedMultiplier: ResolvableFloat{Value: 1.5}},
		MobVisibility{TargetingEntityTypes: registry.DirectHolderSet(registry.EntityKindZombie), Visibility: 0.5},
		SignTextFront{signText},
		SignTextBack{SignText{Messages: signText.Messages, Color: DyeWhite}},
		Waxed{},
		CushionColor{DyeOrange},
	}
}

func roundTrip[T any](t *testing.T, v T, write func(*buf.Writer, T), read func(*buf.Reader) T) T {
	t.Helper()
	w := newWriter()
	write(w, v)
	if err := w.Err(); err != nil {
		t.Fatalf("writing %T: %v", v, err)
	}
	r := newReader(w.B)
	back := read(r)
	if err := r.Done(); err != nil {
		t.Fatalf("reading %T: %v", v, err)
	}
	w2 := newWriter()
	write(w2, back)
	if !bytes.Equal(w.B, w2.B) {
		t.Fatalf("%T: rewritten bytes differ:\n%x\n%x", v, w.B, w2.B)
	}
	return back
}

func testRegistries(t *testing.T) *data.RegistryHolder {
	t.Helper()
	h := &data.RegistryHolder{}
	entries := make([]data.RegistryEntry, 8)
	for i := range entries {
		entries[i] = data.RegistryEntry{Key: id("entry_" + string(rune('a'+i))), Value: &nbt.Compound{}}
	}
	for _, name := range []string{
		"trim_pattern", "trim_material", "wolf_variant", "wolf_sound_variant", "pig_variant", "frog_variant",
		"cat_variant", "cow_variant", "chicken_variant", "zombie_nautilus_variant", "painting_variant", "damage_type",
		"jukebox_song", "instrument", "pig_sound_variant", "cat_sound_variant", "cow_sound_variant",
		"chicken_sound_variant", "banner_pattern", "decorated_pot_pattern", "block_transformer",
	} {
		if err := h.Append(id(name), entries); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestEveryComponentRoundTrips(t *testing.T) {
	samples := sampleComponents()
	seen := map[registry.DataComponentKind]bool{}
	registries := testRegistries(t)
	for _, c := range samples {
		kind := c.Kind()
		if seen[kind] {
			t.Errorf("%s sampled twice", kind)
		}
		seen[kind] = true
		if componentCodecs[kind].read == nil {
			t.Errorf("%s has no reader", kind)
			continue
		}
		if got := componentCodecs[kind].typ; got != reflect.TypeOf(c) {
			t.Errorf("%s reads as %s, sample is %T", kind, got, c)
		}
		back := roundTrip(t, c, WriteDataComponent, ReadDataComponent)
		if !componentsEqual(c, back) {
			t.Errorf("%s: read back %#v, want %#v", kind, back, c)
		}
		if _, err := Checksum(c, registries); err != nil && !strings.Contains(err.Error(), "enchantment") {
			t.Errorf("%s: checksum: %v", kind, err)
		}
	}
	for kind := registry.DataComponentKind(0); kind < registry.NumDataComponentKind; kind++ {
		if !seen[kind] {
			t.Errorf("no sample of %s", kind)
		}
	}
}

func TestItemStackWire(t *testing.T) {
	w := newWriter()
	WriteItemStack(w, ItemStack{})
	if !bytes.Equal(w.B, []byte{0}) {
		t.Fatalf("empty stack wrote %x", w.B)
	}
	w = newWriter()
	WriteItemStack(w, NewItemStack(registry.ItemKindStone, 0))
	if !bytes.Equal(w.B, []byte{0}) {
		t.Fatalf("zero count wrote %x", w.B)
	}
	stack := NewItemStack(registry.ItemKindStone, 2).WithComponent(MaxStackSize{16}).WithoutComponent(registry.DataComponentKindLore)
	w = newWriter()
	WriteItemStack(w, stack)
	want := []byte{2, byte(registry.ItemKindStone), 1, 1, byte(registry.DataComponentKindMaxStackSize), 16, byte(registry.DataComponentKindLore)}
	if !bytes.Equal(w.B, want) {
		t.Fatalf("stack wrote %x, want %x", w.B, want)
	}
	back := roundTrip(t, stack, WriteItemStack, ReadItemStack)
	if !back.Equal(stack) {
		t.Fatalf("read back %+v", back)
	}
	r := newReader([]byte{0xff, 0xff, 0xff, 0xff, 0x0f})
	if s := ReadItemStack(r); !s.IsEmpty() || r.Err() != nil {
		t.Fatalf("negative count read as %+v, %v", s, r.Err())
	}
	template := ItemStackTemplate{Kind: registry.ItemKindDiamond, Count: 3, Components: NewDataComponentPatch(PatchEntry{Kind: registry.DataComponentKindRarity, Value: RarityRare})}
	tb := roundTrip(t, template, WriteItemStackTemplate, ReadItemStackTemplate)
	if !valuesEqualAny(tb, template) {
		t.Fatalf("template read back %+v", tb)
	}
	opt := roundTrip(t, &stack, WriteOptionalItemStack, ReadOptionalItemStack)
	if opt == nil || !opt.Equal(stack) {
		t.Fatal("optional stack")
	}
}

func TestMalformedComponents(t *testing.T) {
	// An unknown kind that is a valid VarInt but past the registry reads as
	// CustomData, as azalea's derived enum read does; the bytes after it are
	// then NBT.
	w := newWriter()
	w.VarInt(1)
	w.VarInt(int32(registry.ItemKindStone))
	w.VarInt(1)
	w.VarInt(0)
	w.VarInt(int32(registry.NumDataComponentKind) + 5)
	nbt.WriteCompound(w, nbt.Compound{{Name: "k", Value: nbt.Int(7)}})
	r := newReader(w.B)
	s := ReadItemStack(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.Components.Get(registry.DataComponentKindCustomData); !ok || len(c.(CustomData).NBT) != 1 {
		t.Fatalf("unknown kind read as %+v", s.Components.Entries())
	}
	for _, c := range sampleComponents() {
		w := newWriter()
		WriteDataComponent(w, c)
		for cut := 1; cut < len(w.B); cut++ {
			r := newReader(w.B[:cut])
			ReadDataComponent(r)
			if r.Err() == nil && r.Done() == nil {
				t.Errorf("%s truncated to %d of %d bytes read without error", c.Kind(), cut, len(w.B))
				break
			}
		}
	}
	r = newReader([]byte{1, byte(registry.ItemKindStone)})
	ReadItemStack(r)
	var eof *buf.EOFError
	if !errors.As(r.Err(), &eof) {
		t.Fatalf("truncated stack: %v", r.Err())
	}
}

func TestGetComponent(t *testing.T) {
	item := One(registry.ItemKindMap).WithComponent(MapID{1})
	got, ok := GetComponent[MapID](item)
	if !ok || got.ID != 1 {
		t.Fatalf("map id %+v %v", got, ok)
	}
	size, ok := GetComponent[MaxStackSize](One(registry.ItemKindEnderPearl))
	if !ok || size.Count != 16 {
		t.Fatalf("ender pearl max stack size %+v %v", size, ok)
	}
	if MaxStackSizeOf(registry.ItemKindDiamondSword) != 1 || MaxStackSizeOf(registry.ItemKindStone) != 64 {
		t.Fatal("max stack sizes")
	}
}

func TestChecksumNamesDataEntries(t *testing.T) {
	sum, err := Checksum(DamageType{3}, testRegistries(t))
	if err != nil {
		t.Fatal(err)
	}
	if sum != hashString("minecraft:entry_d") {
		t.Fatalf("damage type 3 hashed to %d", sum)
	}
}
