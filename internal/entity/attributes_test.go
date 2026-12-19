package entity

import (
	"errors"
	"math"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

func modifier(id string, amount float64, op core.AttributeModifierOperation) item.AttributeModifier {
	return item.AttributeModifier{ID: core.NewIdentifier(id), Amount: amount, Operation: op}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestAttributeCalculate(t *testing.T) {
	for _, c := range []struct {
		name      string
		attribute registry.Attribute
		base      float64
		modifiers []item.AttributeModifier
		want      float64
	}{
		{"bare", registry.AttributeAttackDamage, 2, nil, 2},
		{"add", registry.AttributeAttackDamage, 2, []item.AttributeModifier{
			modifier("a", 3, core.AddValue), modifier("b", -1, core.AddValue),
		}, 4},
		{"multiply base", registry.AttributeAttackDamage, 2, []item.AttributeModifier{
			modifier("a", 0.5, core.AddMultipliedBase), modifier("b", 0.25, core.AddMultipliedBase),
		}, 3.5},
		{"multiply total", registry.AttributeAttackDamage, 2, []item.AttributeModifier{
			modifier("a", 0.5, core.AddMultipliedTotal), modifier("b", 1, core.AddMultipliedTotal),
		}, 6},
		// The game adds every add_value first, multiplies that sum by the
		// add_multiplied_base amounts, then the whole by add_multiplied_total.
		{"all three", registry.AttributeAttackDamage, 2, []item.AttributeModifier{
			modifier("total", 0.5, core.AddMultipliedTotal),
			modifier("base", 1, core.AddMultipliedBase),
			modifier("add", 2, core.AddValue),
		}, (2 + 2) * 2 * 1.5},
		{"sprinting", registry.AttributeMovementSpeed, 0.10000000149011612, []item.AttributeModifier{SprintingModifier()},
			0.10000000149011612 * (1 + float64(float32(0.3)))},
		{"clamped high", registry.AttributeArmor, 25, []item.AttributeModifier{modifier("a", 10, core.AddValue)}, 30},
		{"clamped low", registry.AttributeMaxHealth, 20, []item.AttributeModifier{modifier("a", -1, core.AddMultipliedTotal)}, 1},
	} {
		inst := NewAttributeInstance(c.attribute, c.base)
		for _, m := range c.modifiers {
			inst.Insert(m)
		}
		if got := inst.Calculate(); !near(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAttributeModifiers(t *testing.T) {
	inst := NewAttributeInstance(registry.AttributeAttackSpeed, 4)
	if _, replaced := inst.Insert(modifier("a", 1, core.AddValue)); replaced {
		t.Error("first insert replaced")
	}
	prev, replaced := inst.Insert(modifier("a", 2, core.AddValue))
	if !replaced || prev.Amount != 1 || inst.Calculate() != 6 {
		t.Errorf("replace: %v %v %v", prev, replaced, inst.Calculate())
	}
	if err := inst.TryInsert(modifier("a", 5, core.AddValue)); !errors.Is(err, ErrAlreadyPresent) {
		t.Errorf("TryInsert: %v", err)
	}
	if err := inst.TryInsert(modifier("b", 1, core.AddValue)); err != nil || len(inst.Modifiers()) != 2 {
		t.Errorf("TryInsert b: %v %v", err, inst.Modifiers())
	}
	copied := inst
	if _, ok := inst.Remove(core.NewIdentifier("a")); !ok || inst.Calculate() != 5 {
		t.Errorf("remove: %v", inst.Calculate())
	}
	if copied.Calculate() != 7 {
		t.Errorf("a copy saw the removal: %v", copied.Calculate())
	}
	if _, ok := inst.Modifier(core.NewIdentifier("a")); ok {
		t.Error("removed modifier still there")
	}
	inst.ClearModifiers()
	if inst.Calculate() != 4 {
		t.Errorf("cleared: %v", inst.Calculate())
	}
}

// azalea's Attributes::new values for a player.
func TestPlayerAttributes(t *testing.T) {
	attrs := NewAttributes(registry.EntityKindPlayer)
	for a, want := range map[registry.Attribute]float64{
		registry.AttributeMovementSpeed:           0.10000000149011612,
		registry.AttributeSneakingSpeed:           0.3,
		registry.AttributeAttackSpeed:             4,
		registry.AttributeWaterMovementEfficiency: 0,
		registry.AttributeMiningEfficiency:        0,
		registry.AttributeBlockBreakSpeed:         1,
		registry.AttributeSubmergedMiningSpeed:    0.2,
		registry.AttributeEntityInteractionRange:  3,
		registry.AttributeBlockInteractionRange:   4.5,
		registry.AttributeStepHeight:              0.6,
		registry.AttributeGravity:                 0.08,
		registry.AttributeJumpStrength:            0.41999998688697815,
		registry.AttributeAttackDamage:            1,
		registry.AttributeMaxHealth:               20,
	} {
		if !attrs.Has(a) {
			t.Errorf("player lacks %s", a)
		}
		if got := attrs.Value(a); !near(got, want) {
			t.Errorf("player %s = %v, want %v", a, got, want)
		}
	}
	if attrs.Has(registry.AttributeFollowRange) {
		t.Error("a player has follow_range")
	}
}

func TestEntityAttributes(t *testing.T) {
	zombie := NewAttributes(registry.EntityKindZombie)
	for a, want := range map[registry.Attribute]float64{
		registry.AttributeMovementSpeed:       0.23000000417232513,
		registry.AttributeFollowRange:         35,
		registry.AttributeAttackDamage:        3,
		registry.AttributeArmor:               2,
		registry.AttributeSpawnReinforcements: 0,
		registry.AttributeMaxHealth:           20,
		registry.AttributeStepHeight:          0.6,
	} {
		if got := zombie.Value(a); !zombie.Has(a) || !near(got, want) {
			t.Errorf("zombie %s = %v (has %v), want %v", a, got, zombie.Has(a), want)
		}
	}
	none := NewAttributes(registry.EntityKindArrow)
	if len(none.All()) != 0 {
		t.Errorf("an arrow has attributes %v", none.All())
	}
	if got := none.Value(registry.AttributeGravity); got != 0.08 {
		t.Errorf("missing attribute value %v, want its default", got)
	}
	inst := none.Ensure(registry.AttributeScale)
	inst.Base = 2
	if none.Value(registry.AttributeScale) != 2 || !none.Has(registry.AttributeScale) {
		t.Error("Ensure")
	}
	cloned := zombie.Clone()
	inst, _ = cloned.Get(registry.AttributeArmor)
	inst.Base = 10
	if zombie.Value(registry.AttributeArmor) != 2 {
		t.Error("Clone shares instances")
	}
	if lo, hi := AttributeRange(registry.AttributeGravity); lo != -1 || hi != 1 {
		t.Errorf("gravity range %v %v", lo, hi)
	}
	if !AttributeSyncable(registry.AttributeMovementSpeed) || AttributeSyncable(registry.AttributeFollowRange) {
		t.Error("syncable")
	}
}

func TestEffectModifiesAttribute(t *testing.T) {
	e := New(core.UUID{1}, 1, core.Vec3{}, registry.EntityKindPlayer, world0)
	e.AddEffect(registry.MobEffectSpeed, MobEffectData{Amplifier: 1})
	want := 0.10000000149011612 * (1 + float64(float32(0.2))*2)
	if got := e.Attributes.Value(registry.AttributeMovementSpeed); !near(got, want) {
		t.Errorf("speed II: %v, want %v", got, want)
	}
	e.RemoveEffects(registry.MobEffectSpeed)
	if got := e.Attributes.Value(registry.AttributeMovementSpeed); !near(got, 0.10000000149011612) {
		t.Errorf("after removing speed: %v", got)
	}
	if len(e.Effects) != 0 {
		t.Errorf("effects %v", e.Effects)
	}
}
