package entity

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

// MobEffectData is the state of one effect on an entity, as the
// update_mob_effect packet sends it.
type MobEffectData struct {
	Amplifier int32
	Duration  int32
	Flags     MobEffectFlags
}

// MobEffectFlags is one byte on the wire: bits 0 to 3 in field order.
type MobEffectFlags struct {
	Ambient       bool
	ShowParticles bool
	ShowIcon      bool
	Blend         bool
}

func ReadMobEffectFlags(r *buf.Reader) MobEffectFlags {
	b := r.U8()
	return MobEffectFlags{
		Ambient:       b&1 != 0,
		ShowParticles: b&2 != 0,
		ShowIcon:      b&4 != 0,
		Blend:         b&8 != 0,
	}
}

func WriteMobEffectFlags(w *buf.Writer, f MobEffectFlags) {
	w.U8(packBits(f.Ambient, f.ShowParticles, f.ShowIcon, f.Blend))
}

func ReadMobEffectData(r *buf.Reader) MobEffectData {
	return MobEffectData{Amplifier: r.VarInt(), Duration: r.VarInt(), Flags: ReadMobEffectFlags(r)}
}

func WriteMobEffectData(w *buf.Writer, d MobEffectData) {
	w.VarInt(d.Amplifier)
	w.VarInt(d.Duration)
	WriteMobEffectFlags(w, d.Flags)
}

// ActiveEffects is the effects on an entity.
type ActiveEffects map[registry.MobEffect]MobEffectData

// Level is the amplifier of effect, when the entity has it.
func (a ActiveEffects) Level(effect registry.MobEffect) (int32, bool) {
	d, ok := a[effect]
	return d.Amplifier, ok
}

// DigSpeedAmplifier is the greater amplifier of haste and conduit power,
// when the entity has either.
func (a ActiveEffects) DigSpeedAmplifier() (int32, bool) {
	levelPlusOne := func(e registry.MobEffect) int32 {
		if l, ok := a.Level(e); ok {
			return l + 1
		}
		return 0
	}
	best := max(levelPlusOne(registry.MobEffectHaste), levelPlusOne(registry.MobEffectConduitPower))
	if best > 0 {
		return best - 1, true
	}
	return 0, false
}

// AttributeTemplate is the modifier an effect applies at amplifier 0.
type AttributeTemplate struct {
	Modifier item.AttributeModifier
}

func newTemplate(id string, amount float64, op core.AttributeModifierOperation) AttributeTemplate {
	return AttributeTemplate{item.AttributeModifier{ID: core.NewIdentifier(id), Amount: amount, Operation: op}}
}

// Create is the modifier at an amplifier: the amount times amplifier + 1.
func (t AttributeTemplate) Create(amplifier int32) item.AttributeModifier {
	m := t.Modifier
	m.Amount = float64(m.Amount * float64(amplifier+1))
	return m
}

const (
	addValue           core.AttributeModifierOperation = 0
	addMultipliedTotal core.AttributeModifierOperation = 2
)

// AttributeModifierForEffect is the attribute an effect modifies and how.
// Some amounts are f32 literals widened to f64, as in the game.
func AttributeModifierForEffect(effect registry.MobEffect) (registry.Attribute, AttributeTemplate, bool) {
	switch effect {
	case registry.MobEffectSpeed:
		return registry.AttributeMovementSpeed, newTemplate("effect.speed", float64(float32(0.2)), addMultipliedTotal), true
	case registry.MobEffectSlowness:
		return registry.AttributeMovementSpeed, newTemplate("effect.slowness", float64(float32(-0.15)), addMultipliedTotal), true
	case registry.MobEffectHaste:
		return registry.AttributeAttackSpeed, newTemplate("effect.haste", float64(float32(0.1)), addMultipliedTotal), true
	case registry.MobEffectMiningFatigue:
		return registry.AttributeAttackSpeed, newTemplate("effect.mining_fatigue", float64(float32(-0.1)), addMultipliedTotal), true
	case registry.MobEffectStrength:
		return registry.AttributeAttackDamage, newTemplate("effect.strength", 3, addValue), true
	case registry.MobEffectJumpBoost:
		return registry.AttributeSafeFallDistance, newTemplate("effect.jump_boost", 1, addValue), true
	case registry.MobEffectInvisibility:
		return registry.AttributeWaypointTransmitRange, newTemplate("effect.waypoint_transmit_range_hide", -1, addMultipliedTotal), true
	case registry.MobEffectWeakness:
		return registry.AttributeAttackDamage, newTemplate("effect.weakness", -4, addValue), true
	case registry.MobEffectHealthBoost:
		return registry.AttributeMaxHealth, newTemplate("effect.health_boost", 4, addValue), true
	case registry.MobEffectAbsorption:
		return registry.AttributeMaxAbsorption, newTemplate("effect.absorption", 4, addValue), true
	case registry.MobEffectLuck:
		return registry.AttributeLuck, newTemplate("effect.luck", 1, addValue), true
	case registry.MobEffectUnluck:
		return registry.AttributeLuck, newTemplate("effect.unluck", -1, addValue), true
	}
	return 0, AttributeTemplate{}, false
}
