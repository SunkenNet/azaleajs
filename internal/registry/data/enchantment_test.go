package data

import (
	"reflect"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

const sharpness = `{"anvil_cost":1,"description":{"translate":"enchantment.minecraft.sharpness"},"effects":{"minecraft:damage":[{"effect":{"type":"minecraft:add","value":{"type":"minecraft:linear","base":1.0,"per_level_above_first":0.5}}}]},"exclusive_set":"#minecraft:exclusive_set/damage","max_cost":{"base":21,"per_level_above_first":11},"max_level":5,"min_cost":{"base":1,"per_level_above_first":11},"primary_items":"#minecraft:enchantable/melee_weapon","slots":["mainhand"],"supported_items":"#minecraft:enchantable/sharp_weapon","weight":10}`

const efficiency = `{"anvil_cost":1,"description":{"translate":"enchantment.minecraft.efficiency"},"effects":{"minecraft:attributes":[{"amount":{"type":"minecraft:levels_squared","added":1.0},"attribute":"minecraft:mining_efficiency","id":"minecraft:enchantment.efficiency","operation":"add_value"}]},"max_cost":{"base":51,"per_level_above_first":10},"max_level":5,"min_cost":{"base":1,"per_level_above_first":10},"slots":["mainhand"],"supported_items":"#minecraft:enchantable/mining","weight":10}`

const windBurst = `{"anvil_cost":4,"description":{"translate":"enchantment.minecraft.wind_burst"},"effects":{"minecraft:post_attack":[{"affected":"attacker","effect":{"type":"minecraft:explode","block_interaction":"trigger","immune_blocks":"#minecraft:blocks_wind_charge_explosions","knockback_multiplier":{"type":"minecraft:lookup","fallback":{"type":"minecraft:linear","base":1.5,"per_level_above_first":0.35},"values":[1.2,1.75,2.2]},"large_particle":{"type":"minecraft:gust_emitter_large"},"radius":3.5,"small_particle":{"type":"minecraft:gust_emitter_small"},"sound":"minecraft:entity.wind_charge.wind_burst"},"enchanted":"attacker","requirements":{"type":"minecraft:entity_properties","entity":"direct_attacker","predicate":{"minecraft:flags":{"is_flying":false},"minecraft:movement":{"fall_distance":{"min":1.5}}}}}]},"max_cost":{"base":65,"per_level_above_first":9},"max_level":3,"min_cost":{"base":15,"per_level_above_first":9},"slots":["mainhand"],"supported_items":"#minecraft:enchantable/mace","weight":2}`

const quickCharge = `{"anvil_cost":2,"description":{"translate":"enchantment.minecraft.quick_charge"},"effects":{"minecraft:crossbow_charge_time":{"type":"minecraft:add","value":{"type":"minecraft:linear","base":-0.25,"per_level_above_first":-0.25}},"minecraft:crossbow_charging_sounds":[{"end":"minecraft:item.crossbow.loading_end","start":"minecraft:item.crossbow.quick_charge_1"},{"end":"minecraft:item.crossbow.loading_end","start":"minecraft:item.crossbow.quick_charge_2"},{"end":"minecraft:item.crossbow.loading_end","start":"minecraft:item.crossbow.quick_charge_3"}]},"max_cost":{"base":50,"per_level_above_first":0},"max_level":3,"min_cost":{"base":12,"per_level_above_first":20},"slots":["mainhand","offhand"],"supported_items":"#minecraft:enchantable/crossbow","weight":5}`

func TestEnchantments(t *testing.T) {
	var h RegistryHolder
	err := h.Append(id("minecraft:enchantment"), []RegistryEntry{
		entry(t, "minecraft:sharpness", sharpness),
		entry(t, "minecraft:efficiency", efficiency),
		entry(t, "minecraft:wind_burst", windBurst),
		entry(t, "minecraft:quick_charge", quickCharge),
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.Enchantment.Len() != 4 {
		t.Fatalf("%d enchantments", h.Enchantment.Len())
	}

	_, sharp, _ := h.EnchantmentData(Enchantment(0))
	if !sharp.ExclusiveSet.Named || sharp.ExclusiveSet.Key != id("#minecraft:exclusive_set/damage") || sharp.Description == nil {
		t.Fatalf("sharpness %+v", sharp)
	}
	damage, ok := EffectsOf[ConditionalValueEffects](sharp.Effects, registry.EnchantmentEffectComponentKindDamage)
	if !ok || len(damage) != 1 || damage[0].Requirements != nil {
		t.Fatalf("damage %+v", sharp.Effects)
	}
	if got := damage[0].Effect.(ValueAdd).Value.Calculate(5); got != 3 {
		t.Fatalf("sharpness V adds %v", got)
	}

	_, eff, _ := h.EnchantmentData(Enchantment(1))
	attrs, ok := EffectsOf[AttributeEffects](eff.Effects, registry.EnchantmentEffectComponentKindAttributes)
	if !ok || len(attrs) != 1 || attrs[0].ID != id("minecraft:enchantment.efficiency") || attrs[0].Operation != core.AddValue {
		t.Fatalf("attributes %+v", eff.Effects)
	}
	if attr, _ := registry.AttributeByName("mining_efficiency"); attrs[0].Attribute != attr || attrs[0].Amount.Calculate(3) != 10 {
		t.Fatalf("attribute %+v", attrs[0])
	}

	_, wind, _ := h.EnchantmentData(Enchantment(2))
	post, ok := EffectsOf[TargetedEntityEffects](wind.Effects, registry.EnchantmentEffectComponentKindPostAttack)
	if !ok || len(post) != 1 || post[0].Enchanted != EnchantmentTargetAttacker || post[0].Affected != EnchantmentTargetAttacker {
		t.Fatalf("post attack %+v", wind.Effects)
	}
	if req, ok := post[0].Requirements.(OtherCondition); !ok || req.Kind() != registry.LootConditionKindEntityProperties {
		t.Fatalf("requirements %+v", post[0].Requirements)
	}
	explode := post[0].Effect.(Explode)
	if explode.BlockInteraction != ExplosionInteractionTrigger || explode.Radius.Calculate(1) != 3.5 || !explode.ImmuneBlocks.Named {
		t.Fatalf("explode %+v", explode)
	}
	k := explode.KnockbackMultiplier
	if got := []float32{k.Calculate(1), k.Calculate(3), k.Calculate(4)}; !reflect.DeepEqual(got, []float32{1.2, 2.2, float32(1.5) + float32(0.35)*3}) {
		t.Fatalf("knockback %v", got)
	}
	if explode.SmallParticle.Kind != registry.ParticleKindGustEmitterSmall || explode.LargeParticle.Data != nil || explode.Sound == nil {
		t.Fatalf("particles %+v %+v", explode.SmallParticle, explode.LargeParticle)
	}

	_, quick, _ := h.EnchantmentData(Enchantment(3))
	charge, ok := EffectsOf[ValueEffects](quick.Effects, registry.EnchantmentEffectComponentKindCrossbowChargeTime)
	if !ok || len(charge) != 1 || charge[0].(ValueAdd).Value.Calculate(2) != -0.5 {
		t.Fatalf("charge time %+v", quick.Effects)
	}
	sounds, ok := EffectsOf[CrossbowChargingSounds](quick.Effects, registry.EnchantmentEffectComponentKindCrossbowChargingSounds)
	if !ok || len(sounds) != 1 || len(sounds[0]) != 3 || sounds[0][0].Mid != nil || sounds[0][2].Start == nil {
		t.Fatalf("charging sounds %+v", sounds)
	}
	if quick.Effects[0].Kind != registry.EnchantmentEffectComponentKindCrossbowChargeTime {
		t.Fatal("effects keep their order")
	}
}

func TestEnchantmentExclusiveSetResolves(t *testing.T) {
	var h RegistryHolder
	err := h.Append(id("minecraft:enchantment"), []RegistryEntry{
		entry(t, "minecraft:sharpness", `{"description":"Sharpness"}`),
		entry(t, "minecraft:smite", `{"description":"Smite","exclusive_set":["minecraft:sharpness"]}`),
	})
	if err == nil || h.Enchantment.Len() != 1 {
		t.Fatalf("an entry resolves only against registries sent before: %v %d", err, h.Enchantment.Len())
	}
	err = h.Append(id("minecraft:enchantment"), []RegistryEntry{
		entry(t, "minecraft:smite", `{"description":"Smite","exclusive_set":["minecraft:sharpness"],"weight":5}`),
		entry(t, "minecraft:bane", `{"description":"Bane","exclusive_set":"minecraft:smite"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, smite, _ := h.EnchantmentData(Enchantment(1))
	if !reflect.DeepEqual(smite.ExclusiveSet.Contents, []Enchantment{0}) {
		t.Fatalf("smite exclusive set %+v", smite.ExclusiveSet)
	}
	_, bane, _ := h.EnchantmentData(Enchantment(2))
	if !bane.ExclusiveSet.Named {
		t.Fatalf("a string is a tag name %+v", bane.ExclusiveSet)
	}
	if bane.Description == nil || len(bane.Effects) != 0 {
		t.Fatalf("bane %+v", bane)
	}
}

func TestEnchantmentWithUnsupportedEffectIsSkipped(t *testing.T) {
	var h RegistryHolder
	err := h.Append(id("minecraft:enchantment"), []RegistryEntry{
		entry(t, "minecraft:odd", `{"description":"x","effects":{"minecraft:damage":[{"effect":{"type":"minecraft:cube"}}]}}`),
		entry(t, "minecraft:missing", `{"effects":{}}`),
	})
	if err == nil || h.Enchantment.Len() != 0 {
		t.Fatalf("%v %d", err, h.Enchantment.Len())
	}
}

func TestLootConditionsAndOtherComponents(t *testing.T) {
	cond, err := DecodeLootItemCondition(fromJSON(t, `{"type":"minecraft:inverted","term":{"type":"minecraft:any_of","terms":[{"type":"minecraft:random_chance","chance":0.5},{"type":"minecraft:all_of","terms":{"type":"minecraft:weather_check","raining":true}}]}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	anyOf := cond.(InvertedCondition).Term.(AnyOfCondition)
	if len(anyOf.Terms.Contents) != 2 || anyOf.Terms.Contents[0].Kind() != registry.LootConditionKindRandomChance {
		t.Fatalf("any of %+v", anyOf)
	}
	if allOf := anyOf.Terms.Contents[1].(AllOfCondition); len(allOf.Terms.Contents) != 1 {
		t.Fatalf("all of %+v", allOf)
	}
	if _, err := DecodeLootItemCondition(fromJSON(t, `{"type":"minecraft:inverted","term":{"type":"minecraft:random_chance"},"x":1}`), nil); err == nil {
		t.Fatal("inverted takes no unknown keys")
	}

	effects, err := DecodeEffects(fromJSON(t, `{
		"minecraft:damage_immunity":[{"effect":{},"requirements":{"type":"minecraft:damage_source_properties","predicate":{"tags":[]}}}],
		"minecraft:equipment_drops":{"enchanted":"victim","effect":{"type":"minecraft:add","value":0.01}},
		"minecraft:location_changed":{"effect":{"type":"minecraft:attribute","amount":1}},
		"minecraft:trident_sound":["minecraft:item.trident.riptide_1"],
		"minecraft:prevent_equipment_drop":{},
		"minecraft:prevent_armor_change":[{},{"x":1}],
		"minecraft:tick":{"effect":{"type":"minecraft:ignite","duration":1}}
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(effects) != 7 {
		t.Fatalf("%d effects", len(effects))
	}
	if v, ok := EffectsOf[DamageImmunityEffects](effects, registry.EnchantmentEffectComponentKindDamageImmunity); !ok || len(v) != 1 || v[0].Requirements == nil {
		t.Fatalf("damage immunity %+v", v)
	}
	if v, ok := EffectsOf[EquipmentDropsEffects](effects, registry.EnchantmentEffectComponentKindEquipmentDrops); !ok || v[0].Enchanted != NonDamageEnchantmentTargetVictim {
		t.Fatalf("equipment drops %+v", v)
	}
	if v, ok := EffectsOf[TridentSounds](effects, registry.EnchantmentEffectComponentKindTridentSound); !ok || len(v) != 1 || len(v[0]) != 1 {
		t.Fatalf("trident sound %+v", v)
	}
	if v, ok := EffectsOf[MarkerEffects](effects, registry.EnchantmentEffectComponentKindPreventArmorChange); !ok || len(v) != 2 {
		t.Fatalf("prevent armor change %+v", v)
	}
	if _, ok := EffectsOf[ValueEffects](effects, registry.EnchantmentEffectComponentKindTick); ok {
		t.Fatal("wrong slice type")
	}
	if _, err := DecodeEffects(fromJSON(t, `{"minecraft:damage_immunity":{"effect":{"x":1}}}`), nil); err == nil {
		t.Fatal("damage immunity's effect is an empty struct")
	}
	if _, err := DecodeEffects(fromJSON(t, `{"minecraft:not_an_effect":{}}`), nil); err == nil {
		t.Fatal("unknown effect kind")
	}
}
