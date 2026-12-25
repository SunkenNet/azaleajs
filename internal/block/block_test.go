package block

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"azaleajs/internal/registry"
)

func TestStone(t *testing.T) {
	s := Default(registry.BlockKindStone)
	if s != 1 || s.Block() != registry.BlockKindStone || !s.IsDefault() || len(s.Properties()) != 0 {
		t.Errorf("stone default state %d (%s)", s, s)
	}
	if s.String() != "minecraft:stone" {
		t.Errorf("stone formats as %s", s)
	}
	b := s.Behavior()
	if b.DestroyTime != 1.5 || b.ExplosionResistance != 6 || b.Friction != 0.6 || !s.Flags().Has(FlagRequiresCorrectToolForDrops) {
		t.Errorf("stone behaviour %+v flags %b", b, s.Flags())
	}
	if !s.IsCollisionFull() || Item(registry.BlockKindStone) != registry.ItemKindStone {
		t.Error("stone shape or item is wrong")
	}
	if !State(0).IsAir() || !State(0).IsCollisionEmpty() {
		t.Error("state 0 is not air")
	}
}

func TestOakLogAxis(t *testing.T) {
	first, count := States(registry.BlockKindOakLog)
	if first != 139 || count != 3 {
		t.Fatalf("oak_log states %d+%d", first, count)
	}
	def := Default(registry.BlockKindOakLog)
	if v, ok := def.Get(PropAxis); def != 140 || !ok || v != AxisY {
		t.Errorf("oak_log default %d axis %d", def, v)
	}
	if name, _ := State(139).ValueName(PropAxis); name != "x" {
		t.Errorf("state 139 axis %s", name)
	}
	if s, ok := def.With(PropAxis, AxisZ); !ok || s != 141 {
		t.Errorf("oak_log axis=z is %d", s)
	}
	if s, ok := Parse("minecraft:oak_log[axis=x]"); !ok || s != 139 {
		t.Errorf("parse oak_log[axis=x] = %d", s)
	}
	if p, ok := PropertyOf(registry.BlockKindOakLog, "axis"); !ok || p != PropAxis || p.Kind() != PropertyEnum {
		t.Errorf("oak_log axis property %d", p)
	}
	if _, ok := def.Get(PropFacingCardinal); ok {
		t.Error("oak_log has no facing")
	}
}

func TestDoor(t *testing.T) {
	_, count := States(registry.BlockKindOakDoor)
	if count != 64 {
		t.Errorf("oak_door has %d states", count)
	}
	s, ok := Lookup(registry.BlockKindOakDoor, map[string]string{"facing": "east", "half": "upper", "open": "true"})
	if !ok {
		t.Fatal("no open upper east door")
	}
	if open, _ := s.Bool(PropOpen); !open {
		t.Errorf("%s is not open", s)
	}
	closed, _ := s.WithBool(PropOpen, false)
	if open, _ := closed.Bool(PropOpen); open || closed.Block() != registry.BlockKindOakDoor {
		t.Errorf("%s is open", closed)
	}
	if back, ok := Parse(s.String()); !ok || back != s {
		t.Errorf("%s does not parse back", s)
	}
}

func TestIntProperty(t *testing.T) {
	s := Default(registry.BlockKindWheat)
	if age, ok := s.Int(PropAge0To7); !ok || age != 0 {
		t.Errorf("wheat age %d", age)
	}
	ripe, ok := s.WithInt(PropAge0To7, 7)
	if age, _ := ripe.Int(PropAge0To7); !ok || age != 7 {
		t.Errorf("ripe wheat age %d", age)
	}
	if _, ok := s.WithInt(PropAge0To7, 8); ok {
		t.Error("wheat age 8 accepted")
	}
}

func voxels(boxes []AABB) map[[3]int]bool {
	set := map[[3]int]bool{}
	for _, b := range boxes {
		for x := int(b.MinX * 16); x < int(b.MaxX*16); x++ {
			for y := int(b.MinY * 16); y < int(b.MaxY*16); y++ {
				for z := int(b.MinZ * 16); z < int(b.MaxZ*16); z++ {
					set[[3]int{x, y, z}] = true
				}
			}
		}
	}
	return set
}

func TestStairCollision(t *testing.T) {
	s, ok := Parse("oak_stairs[facing=north,half=bottom,shape=straight,waterlogged=false]")
	if !ok {
		t.Fatal("no stair state")
	}
	got := voxels(s.CollisionShape().Boxes())
	want := voxels([]AABB{{0, 0, 0, 1, 0.5, 1}, {0, 0.5, 0, 1, 1, 0.5}})
	if len(got) != len(want) {
		t.Fatalf("stair shape %v", s.CollisionShape().Boxes())
	}
	for v := range want {
		if !got[v] {
			t.Fatalf("stair shape %v", s.CollisionShape().Boxes())
		}
	}
	if s.OutlineShape() != s.CollisionShape() {
		t.Error("stair outline differs from its collision")
	}
}

func TestBehaviour(t *testing.T) {
	if f := Default(registry.BlockKindIce).Behavior().Friction; f != 0.98 {
		t.Errorf("ice friction %v", f)
	}
	if b := BehaviorOf(registry.BlockKindSoulSand); b.SpeedFactor != 0.4 {
		t.Errorf("soul sand speed factor %v", b.SpeedFactor)
	}
	if b := BehaviorOf(registry.BlockKindHoneyBlock); b.SpeedFactor != 0.4 || b.JumpFactor != 0.5 {
		t.Errorf("honey %+v", b)
	}
	if b := BehaviorOf(registry.BlockKindShortGrass); b.Offset != OffsetXYZ && b.Offset != OffsetXZ {
		t.Errorf("short grass offset %d", b.Offset)
	}
	water := Default(registry.BlockKindWater).Fluid()
	if water.Kind != registry.FluidWater || water.Amount != 8 || !water.IsSource() {
		t.Errorf("water %+v", water)
	}
	if l := Default(registry.BlockKindGlowstone).LightEmission(); l != 15 {
		t.Errorf("glowstone light %d", l)
	}
	wet, _ := Parse("oak_stairs[waterlogged=true]")
	if wet.Fluid().Kind != registry.FluidWater {
		t.Errorf("waterlogged stairs hold %+v", wet.Fluid())
	}
}

func reportsDir() string {
	if dir := os.Getenv("AZALEAJS_REPORTS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "azaleajs", "reports", "26.4.1", "reports")
}

func TestMatchesReport(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(reportsDir(), "blocks.json"))
	if err != nil {
		t.Skipf("no blocks report (%v); set AZALEAJS_REPORTS", err)
	}
	var report map[string]struct {
		States []struct {
			ID         State             `json:"id"`
			Default    bool              `json:"default"`
			Properties map[string]string `json:"properties"`
		} `json:"states"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	states := 0
	for name, b := range report {
		k, ok := registry.BlockKindByName(name)
		if !ok {
			t.Errorf("no block %s", name)
			continue
		}
		for _, st := range b.States {
			states++
			if st.ID.Block() != k || st.ID.IsDefault() != st.Default {
				t.Errorf("state %d: block %s default %v", st.ID, st.ID.Block(), st.ID.IsDefault())
			}
			if len(st.ID.Properties()) != len(st.Properties) {
				t.Errorf("state %d: %d properties, report has %d", st.ID, len(st.ID.Properties()), len(st.Properties))
			}
			for prop, value := range st.Properties {
				p, ok := PropertyOf(k, prop)
				if !ok {
					t.Errorf("%s has no property %s", name, prop)
					continue
				}
				if got, _ := st.ID.ValueName(p); got != value {
					t.Errorf("state %d: %s=%s, report has %s", st.ID, prop, got, value)
				}
			}
			if back, ok := Lookup(k, st.Properties); !ok || back != st.ID {
				t.Errorf("state %d looks up as %d", st.ID, back)
			}
			if back, ok := Parse(st.ID.String()); !ok || back != st.ID {
				t.Errorf("state %d (%s) parses as %d", st.ID, st.ID, back)
			}
		}
	}
	if states != StateCount {
		t.Errorf("report has %d states, the package %d", states, StateCount)
	}
}

func TestEveryStateRoundTrips(t *testing.T) {
	for s := range State(StateCount) {
		k := s.Block()
		first, count := States(k)
		if s < first || int(s-first) >= count {
			t.Fatalf("state %d outside %s's range", s, k)
		}
		for _, p := range s.Properties() {
			v, ok := s.Get(p)
			if !ok {
				t.Fatalf("state %d lacks %s", s, p)
			}
			if back, ok := s.With(p, v); !ok || back != s {
				t.Fatalf("state %d with its own %s is %d", s, p, back)
			}
		}
		if len(s.CollisionShape().Boxes()) == 0 != s.IsCollisionEmpty() {
			t.Fatalf("state %d: empty collision disagrees", s)
		}
	}
	if State(StateCount).Valid() || State(StateCount).Block() != registry.BlockKindAir {
		t.Error("an out-of-range state is valid")
	}
}
