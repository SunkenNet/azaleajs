package engine

import "testing"

func TestCategories(t *testing.T) {
	cases := map[string]string{"minecraft:zombie": "hostile", "cow": "animal", "minecraft:player": "player", "item": "object"}
	for name, want := range cases {
		if got := EntityCategory(name); got != want {
			t.Errorf("EntityCategory(%q) = %q, want %q", name, got, want)
		}
	}
	if points, ok := FoodPoints("minecraft:bread"); !ok || points != 5 {
		t.Errorf("bread: %d %v", points, ok)
	}
	if _, ok := FoodPoints("stone"); ok {
		t.Error("stone is no food")
	}
}
