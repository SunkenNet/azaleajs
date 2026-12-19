package item

import (
	"testing"

	"azaleajs/internal/registry"
)

func TestEveryDefaultComponentDecodes(t *testing.T) {
	for i := range defaultComponentValues {
		c, err := defaultValueAt(uint16(i))
		if err != nil {
			t.Errorf("%v", err)
			continue
		}
		if c.Kind() != defaultComponentValues[i].kind {
			t.Errorf("%s decoded as %s", defaultComponentValues[i].kind, c.Kind())
		}
		roundTrip(t, c, WriteDataComponent, ReadDataComponent)
	}
}

func TestDefaultComponents(t *testing.T) {
	sword, err := DefaultComponents(registry.ItemKindDiamondSword)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[registry.DataComponentKind]bool{}
	for _, c := range sword {
		kinds[c.Kind()] = true
	}
	for _, want := range []registry.DataComponentKind{
		registry.DataComponentKindMaxDamage, registry.DataComponentKindTool, registry.DataComponentKindWeapon,
		registry.DataComponentKindAttributeModifiers, registry.DataComponentKindRepairable,
	} {
		if !kinds[want] {
			t.Errorf("diamond sword has no default %s", want)
		}
	}
	damage, ok := DefaultComponent[MaxDamage](registry.ItemKindDiamondSword)
	if !ok || damage.Amount != 1561 {
		t.Errorf("diamond sword max damage %+v", damage)
	}
	tool, ok := DefaultComponent[Tool](registry.ItemKindDiamondPickaxe)
	if !ok || len(tool.Rules) == 0 || !tool.Rules[0].Blocks.Named {
		t.Errorf("diamond pickaxe tool %+v", tool)
	}
	food, ok := DefaultComponent[Food](registry.ItemKindApple)
	if !ok || food.Nutrition != 4 || food.Saturation != 2.4 {
		t.Errorf("apple food %+v", food)
	}
	consumable, ok := DefaultComponent[Consumable](registry.ItemKindApple)
	if !ok || consumable.ConsumeSeconds != 1.6 || consumable.Animation != UseAnimationEat ||
		consumable.Sound.Reference != registry.SoundEventEntityGenericEat || !consumable.HasConsumeParticles {
		t.Errorf("apple consumable %+v", consumable)
	}
	if _, ok := DefaultComponent[Food](registry.ItemKindStone); ok {
		t.Error("stone has food")
	}
	if c, _ := DefaultComponents(registry.ItemKindAir); len(c) != 0 && c[0] == nil {
		t.Error("air defaults")
	}
}
