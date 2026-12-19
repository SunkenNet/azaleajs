package data

import (
	"reflect"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

func TestTypedElements(t *testing.T) {
	chat, err := DecodeChatType(fromJSON(t, `{"chat":{"translation_key":"chat.type.text","parameters":["sender","content"],"style":{"color":"gray","bold":false,"italic":true,"underlined":false,"strikethrough":false,"obfuscated":false}},"narration":{"translation_key":"chat.type.text.narrate","parameters":["sender","content"],"style":{"color":"white","bold":false,"italic":false,"underlined":false,"strikethrough":false,"obfuscated":false}}}`), nil)
	if err != nil || chat.Chat.TranslationKey != "chat.type.text" || !*chat.Chat.Style.Italic || *chat.Narration.Style.Color != "white" {
		t.Fatalf("chat %+v %v", chat, err)
	}
	if _, err := DecodeChatType(fromJSON(t, `{"chat":{"parameters":["sender","content"],"translation_key":"chat.type.text"},"narration":{"parameters":[],"translation_key":"x"}}`), nil); err == nil {
		t.Fatal("azalea requires style")
	}

	damage, err := DecodeDamageType(fromJSON(t, `{"exhaustion":0.1,"message_id":"arrow","scaling":"when_caused_by_living_non_player","effects":"burning"}`), nil)
	if err != nil || damage.MessageID != "arrow" || *damage.Effects != "burning" || damage.DeathMessageType != nil {
		t.Fatalf("damage %+v %v", damage, err)
	}
	w := &buf.Writer{}
	WriteDamageTypeElement(w, damage)
	r := buf.NewReader(w.B)
	if got := ReadDamageTypeElement(r); !reflect.DeepEqual(got, damage) || r.Err() != nil || r.Len() != 0 {
		t.Fatalf("damage wire %+v", got)
	}

	biome, err := DecodeBiome(fromJSON(t, `{"has_precipitation":true,"temperature":0.8,"temperature_modifier":"none","downfall":0.4,"effects":{"sky_color":7907327,"fog_color":12638463,"water_color":4159204,"water_fog_color":329011,"foliage_color":1,"grass_color":2,"grass_color_modifier":"none","music":{"replace_current_music":false,"max_delay":24000,"min_delay":12000,"sound":"minecraft:music.game"},"mood_sound":{"tick_delay":6000,"block_search_extent":8,"offset":2.0,"sound":"minecraft:ambient.cave"},"additions_sound":{"tick_chance":0.0111,"sound":"minecraft:ambient.cave"},"ambient_sound":"minecraft:ambient.cave","particle":{"probability":0.1,"options":{"type":"minecraft:ash"}}}}`), nil)
	if err != nil || biome.Effects.SkyColor != 7907327 || biome.Effects.Particle.Options["type"] != "minecraft:ash" || biome.Effects.Music.MaxDelay != 24000 {
		t.Fatalf("biome %+v %v", biome, err)
	}
	if mood, _ := registry.SoundEventByName("ambient.cave"); biome.Effects.MoodSound.Sound != mood {
		t.Fatal("mood sound")
	}

	material, err := DecodeTrimMaterial(fromJSON(t, `{"asset_name":"gold","ingredient":"minecraft:gold_ingot","item_model_index":0.6,"override_armor_materials":{"minecraft:gold":"gold_darker"},"description":"Gold"}`), nil)
	if err != nil || material.Ingredient != id("gold_ingot") || material.OverrideArmorMaterials["minecraft:gold"] != "gold_darker" {
		t.Fatalf("trim material %+v %v", material, err)
	}
	pattern, err := DecodeTrimPattern(fromJSON(t, `{"asset_id":"minecraft:coast","template_item":"minecraft:coast_armor_trim_smithing_template"}`), nil)
	if err != nil || len(pattern.Pattern) != 2 {
		t.Fatalf("trim pattern %+v %v", pattern, err)
	}
	if _, err := DecodeTrimPattern(fromJSON(t, `{"asset_id":"minecraft:coast","decal":false}`), nil); err == nil {
		t.Fatal("non-string keys of a trim pattern are unknown")
	}
}

func TestParticles(t *testing.T) {
	stone := block.Default(registry.BlockKindStone)
	cases := []struct {
		json string
		want Particle
	}{
		{`{"type":"minecraft:block","block_state":"minecraft:stone"}`, Particle{registry.ParticleKindBlock, BlockParticle{stone}}},
		{`{"type":"falling_dust","block_state":"stone"}`, Particle{registry.ParticleKindFallingDust, BlockParticle{stone}}},
		{`{"type":"minecraft:dust","color":[1.0,0.0,0.0],"scale":1.5}`, Particle{registry.ParticleKindDust, DustParticle{core.NewRgbColor(255, 0, 0), 1.5}}},
		{`{"type":"minecraft:dust_color_transition","from":16711680,"to":255,"scale":1}`, Particle{registry.ParticleKindDustColorTransition, DustColorTransitionParticle{0xff0000, 0xff, 1}}},
		{`{"type":"minecraft:entity_effect","color":-1}`, Particle{registry.ParticleKindEntityEffect, ColorParticle{0xffffffff}}},
		{`{"type":"minecraft:vibration","position":[1,2,3],"ticks":20}`, Particle{registry.ParticleKindVibration, VibrationParticle{core.BlockPos{X: 1, Y: 2, Z: 3}, 20}}},
		{`{"type":"minecraft:sculk_charge","roll":0.5}`, Particle{registry.ParticleKindSculkCharge, SculkChargeParticle{0.5}}},
		{`{"type":"minecraft:shriek","delay":3}`, Particle{registry.ParticleKindShriek, ShriekParticle{3}}},
		{`{"type":"minecraft:geyser_plume","water_blocks":4}`, Particle{registry.ParticleKindGeyserPlume, GeyserParticle{4}}},
		{`{"type":"minecraft:geyser_poof","water_blocks":4,"burst_impulse_base":0.5}`, Particle{registry.ParticleKindGeyserPoof, GeyserBaseParticle{4, 0.5}}},
		{`{"type":"minecraft:item","item":{"id":"minecraft:stone"}}`, Particle{registry.ParticleKindItem, ItemParticle{nbt.Compound{{Name: "id", Value: nbt.String("minecraft:stone")}}}}},
		{`{"type":"minecraft:flame"}`, Particle{Kind: registry.ParticleKindFlame}},
	}
	for _, c := range cases {
		got, err := DecodeParticle(fromJSON(t, c.json), nil)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v %v", c.json, got, err)
		}
	}
	for _, bad := range []string{
		`{"type":"minecraft:flame","scale":1}`,
		`{"type":"minecraft:dust","color":[1.0,0.0,0.0]}`,
		`{"type":"minecraft:not_a_particle"}`,
		`{"block_state":"stone"}`,
	} {
		if _, err := DecodeParticle(fromJSON(t, bad), nil); err == nil {
			t.Errorf("%s should fail", bad)
		}
	}
}

func TestLevelBasedValues(t *testing.T) {
	cases := []struct {
		json  string
		level int32
		want  float32
	}{
		{`{"v":2.5}`, 3, 2.5},
		{`{"v":{"type":"minecraft:linear","base":2,"per_level_above_first":0.5}}`, 3, 3},
		{`{"v":{"type":"minecraft:levels_squared","added":1}}`, 3, 10},
		{`{"v":{"type":"minecraft:clamped","value":{"type":"minecraft:linear","base":2,"per_level_above_first":2},"min":0,"max":5}}`, 4, 5},
		{`{"v":{"type":"minecraft:fraction","numerator":1,"denominator":4}}`, 1, 0.25},
		{`{"v":{"type":"minecraft:fraction","numerator":1,"denominator":0}}`, 1, 0},
		{`{"v":{"type":"minecraft:exponent","base":2,"power":{"type":"minecraft:linear","base":1,"per_level_above_first":1}}}`, 3, 8},
		{`{"v":{"type":"minecraft:lookup","values":[1,2],"fallback":7}}`, 2, 2},
		{`{"v":{"type":"minecraft:lookup","values":[1,2],"fallback":7}}`, 3, 7},
		{`{"v":{"type":"minecraft:lookup","values":[1,2],"fallback":7}}`, 0, 7},
	}
	for _, c := range cases {
		v, err := DecodeLevelBasedValue(get(fromJSON(t, c.json), "v"), nil)
		if err != nil {
			t.Fatalf("%s: %v", c.json, err)
		}
		if got := v.Calculate(c.level); got != c.want {
			t.Errorf("%s at %d: got %v, want %v", c.json, c.level, got, c.want)
		}
	}
	if _, err := DecodeLevelBasedValue(fromJSON(t, `{"type":"minecraft:linear","base":1}`), nil); err == nil {
		t.Error("missing per_level_above_first")
	}
}

func TestValueEffectsAndFloatProviders(t *testing.T) {
	v, err := DecodeValueEffect(fromJSON(t, `{"type":"minecraft:all_of","effects":[{"type":"minecraft:set","value":1},{"type":"minecraft:multiply","factor":2},{"type":"minecraft:remove_binomial","chance":0.5},{"type":"minecraft:exponential","base":2,"exponent":3}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []registry.EnchantmentValueEffectKind
	for _, e := range v.(ValueAllOf).Effects {
		kinds = append(kinds, e.Kind())
	}
	want := []registry.EnchantmentValueEffectKind{
		registry.EnchantmentValueEffectKindSet, registry.EnchantmentValueEffectKindMultiply,
		registry.EnchantmentValueEffectKindRemoveBinomial, registry.EnchantmentValueEffectKindExponential,
	}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds %v", kinds)
	}

	floats := []struct {
		json string
		want FloatProvider
	}{
		{`{"f":0.5}`, ConstantFloat(0.5)},
		{`{"f":{"type":"minecraft:uniform","min_inclusive":0.8,"max_exclusive":1.2}}`, UniformFloat{0.8, 1.2}},
		{`{"f":{"type":"minecraft:clamped_normal","mean":1,"deviation":0.5,"min":0,"max":2}}`, ClampedNormalFloat{1, 0.5, 0, 2}},
		{`{"f":{"type":"minecraft:trapezoid","min":0,"max":4,"plateau":2}}`, TrapezoidFloat{0, 4, 2}},
	}
	for _, c := range floats {
		got, err := DecodeFloatProvider(get(fromJSON(t, c.json), "f"), nil)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v", c.json, got, err)
		}
	}
	if _, err := DecodeFloatProvider(fromJSON(t, `{"type":"minecraft:constant","value":1}`), nil); err == nil {
		t.Error("constant is not a dispatched float provider")
	}
}

const entityEffects = `{"type":"minecraft:all_of","effects":[
	{"type":"minecraft:apply_mob_effect","to_apply":"minecraft:slowness","min_duration":1.5,"max_duration":{"type":"minecraft:linear","base":1.5,"per_level_above_first":0.5},"min_amplifier":3,"max_amplifier":3},
	{"type":"minecraft:damage_entity","min_damage":1,"max_damage":2,"damage_type":"minecraft:magic"},
	{"type":"minecraft:explode","damage_type":"minecraft:magic","radius":2,"block_interaction":"none","offset":[0,1,0],"block_particles":[{"particle":{"type":"minecraft:poof"}}]},
	{"type":"minecraft:ignite","duration":4},
	{"type":"minecraft:apply_impulse","direction":[0,0,1],"coordinate_scale":[1,0,1],"magnitude":2},
	{"type":"minecraft:apply_exhaustion","amount":1},
	{"type":"minecraft:play_sound","sound":"minecraft:item.trident.thunder","volume":5,"pitch":{"type":"minecraft:uniform","min_inclusive":0.8,"max_exclusive":1.2}},
	{"type":"minecraft:play_sound","sound":[{"sound_id":"custom:boom","range":16}],"volume":1,"pitch":1},
	{"type":"minecraft:replace_block","block_state":{"type":"minecraft:simple_state_provider","state":{"Name":"minecraft:fire"}},"predicate":{"type":"minecraft:matching_blocks","blocks":"minecraft:air"},"offset":[0,1,0],"trigger_game_event":"minecraft:block_place"},
	{"type":"minecraft:replace_disk","radius":3,"height":1,"block_state":{"type":"x"}},
	{"type":"minecraft:run_function","function":"custom:fn"},
	{"type":"minecraft:set_block_properties","properties":{"lit":"true"},"offset":[0,0,0]},
	{"type":"minecraft:spawn_particles","particle":{"type":"minecraft:flame"},"horizontal_position":{"type":"in_bounding_box"},"vertical_position":{"type":"entity_position","offset":0.5},"horizontal_velocity":{"movement_scale":-1},"vertical_velocity":{"base":0.1},"speed":1},
	{"type":"minecraft:summon_entity","entity":"minecraft:lightning_bolt","join_team":false},
	{"type":"minecraft:change_item_damage","amount":2}
]}`

func TestEntityEffects(t *testing.T) {
	var h RegistryHolder
	if err := h.Append(id("minecraft:damage_type"), []RegistryEntry{entry(t, "minecraft:magic", `{"exhaustion":0,"message_id":"magic","scaling":"never"}`)}); err != nil {
		t.Fatal(err)
	}
	effect, err := DecodeEntityEffect(fromJSON(t, entityEffects), &h)
	if err != nil {
		t.Fatal(err)
	}
	effects := effect.(EntityAllOf).Effects
	wantKinds := []registry.EnchantmentEntityEffectKind{
		registry.EnchantmentEntityEffectKindApplyMobEffect, registry.EnchantmentEntityEffectKindDamageEntity,
		registry.EnchantmentEntityEffectKindExplode, registry.EnchantmentEntityEffectKindIgnite,
		registry.EnchantmentEntityEffectKindApplyImpulse, registry.EnchantmentEntityEffectKindApplyExhaustion,
		registry.EnchantmentEntityEffectKindPlaySound, registry.EnchantmentEntityEffectKindPlaySound,
		registry.EnchantmentEntityEffectKindReplaceBlock, registry.EnchantmentEntityEffectKindReplaceDisk,
		registry.EnchantmentEntityEffectKindRunFunction, registry.EnchantmentEntityEffectKindSetBlockProperties,
		registry.EnchantmentEntityEffectKindSpawnParticles, registry.EnchantmentEntityEffectKindSummonEntity,
		registry.EnchantmentEntityEffectKindChangeItemDamage,
	}
	if len(effects) != len(wantKinds) {
		t.Fatalf("%d effects", len(effects))
	}
	for i, e := range effects {
		if e.Kind() != wantKinds[i] {
			t.Errorf("effect %d is %v", i, e.Kind())
		}
	}
	mob := effects[0].(ApplyMobEffect)
	if !mob.ToApply.Named || mob.ToApply.Key != id("slowness") || mob.MaxDuration.Calculate(2) != 2 {
		t.Fatalf("mob effect %+v", mob)
	}
	if d := effects[1].(DamageEntity); d.DamageType != id("magic") {
		t.Fatal(d)
	}
	explode := effects[2].(Explode)
	if explode.DamageType == nil || *explode.DamageType != 0 || explode.Offset != (core.Vec3{Y: 1}) || explode.KnockbackMultiplier != nil {
		t.Fatalf("explode %+v", explode)
	}
	if info := explode.BlockParticles[0]; info.Scaling != 1 || info.Speed != 1 || info.Particle.Kind != registry.ParticleKindPoof {
		t.Fatalf("block particles %+v", explode.BlockParticles)
	}
	sound := effects[6].(PlaySound)
	if len(sound.Sound) != 1 || sound.Sound[0].Direct != nil || sound.Volume != ConstantFloat(5) || sound.Pitch != (UniformFloat{0.8, 1.2}) {
		t.Fatalf("play sound %+v", sound)
	}
	custom := effects[7].(PlaySound)
	if custom.Sound[0].Direct == nil || custom.Sound[0].Direct.SoundID != id("custom:boom") || *custom.Sound[0].Direct.Range != 16 {
		t.Fatalf("custom sound %+v", custom)
	}
	replace := effects[8].(ReplaceBlock)
	if replace.Offset != (core.Vec3i{Y: 1}) || replace.TriggerGameEvent == nil {
		t.Fatalf("replace block %+v", replace)
	}
	if props := effects[11].(SetBlockProperties); props.Properties["lit"] != "true" || props.Offset == nil {
		t.Fatalf("set block properties %+v", props)
	}
	spawn := effects[12].(SpawnParticles)
	if spawn.HorizontalVelocity.MovementScale != -1 || spawn.HorizontalVelocity.Base != ConstantFloat(0) || *spawn.VerticalPosition.Offset != 0.5 || spawn.VerticalVelocity.Base != ConstantFloat(0.1) {
		t.Fatalf("spawn particles %+v", spawn)
	}
	summon := effects[13].(SummonEntity)
	if summon.JoinTeam == nil || *summon.JoinTeam || !summon.Entity.Named {
		t.Fatalf("summon %+v", summon)
	}

	if _, err := DecodeEntityEffect(fromJSON(t, `{"type":"minecraft:explode","damage_type":"minecraft:magic","radius":2,"block_interaction":"none"}`), nil); err == nil {
		t.Fatal("damage_type resolves through the registry holder")
	}
	if _, err := DecodeEntityEffect(fromJSON(t, `{"type":"minecraft:play_sound","sound":{"sound_id":"custom:boom"},"volume":1,"pitch":1}`), nil); err == nil {
		t.Fatal("azalea requires a custom sound's range")
	}
	if _, err := DecodeEntityEffect(fromJSON(t, `{"type":"minecraft:ignite","duration":4,"extra":1}`), nil); err == nil {
		t.Fatal("unknown key")
	}
}

func TestDataRegistryWire(t *testing.T) {
	w := &buf.Writer{}
	Write(w, Enchantment(300))
	Write(w, Biome(2))
	r := buf.NewReader(w.B)
	if Read[Enchantment](r) != 300 || Read[Biome](r) != 2 || r.Err() != nil || r.Len() != 0 {
		t.Fatal("round trip")
	}
	sets := []registry.HolderSet[Enchantment]{
		registry.DirectHolderSet[Enchantment](1, 2),
		registry.NamedHolderSet[Enchantment](id("minecraft:exclusive_set/armor")),
	}
	w = &buf.Writer{}
	for _, s := range sets {
		registry.WriteHolderSet(w, s, Write[Enchantment])
	}
	r = buf.NewReader(w.B)
	for _, want := range sets {
		if got := registry.ReadHolderSet(r, Read[Enchantment]); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v", got)
		}
	}
}
