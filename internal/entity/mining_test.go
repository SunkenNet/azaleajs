package entity

import (
	"math"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

func ticksToBreak(progress float32) int {
	if progress <= 0 {
		return -1
	}
	if progress >= 1 {
		return 0
	}
	return int(math.Ceil(1/float64(progress) - 1e-4))
}

// efficiencyV is the mining_efficiency the Efficiency V enchantment adds:
// level squared plus one.
func efficiencyV(attrs *Attributes) {
	inst, _ := attrs.Get(registry.AttributeMiningEfficiency)
	inst.Insert(modifier("enchantment.efficiency/mainhand", 26, core.AddValue))
}

func TestMining(t *testing.T) {
	stone := block.Default(registry.BlockKindStone)
	dirt := block.Default(registry.BlockKindDirt)
	obsidian := block.Default(registry.BlockKindObsidian)
	bedrock := block.Default(registry.BlockKindBedrock)
	iron := item.NewItemStack(registry.ItemKindIronPickaxe, 1)
	diamond := item.NewItemStack(registry.ItemKindDiamondPickaxe, 1)
	wooden := item.NewItemStack(registry.ItemKindWoodenPickaxe, 1)
	shovel := item.NewItemStack(registry.ItemKindIronShovel, 1)
	hand := item.ItemStack{}
	haste2 := ActiveEffects{registry.MobEffectHaste: {Amplifier: 1}}
	fatigue1 := ActiveEffects{registry.MobEffectMiningFatigue: {Amplifier: 0}}
	for _, c := range []struct {
		name        string
		state       block.State
		held        item.ItemStack
		efficiency  bool
		effects     ActiveEffects
		underwater  bool
		offGround   bool
		wantSpeed   float32
		wantTicks   int
		wantCorrect bool
	}{
		{name: "stone by hand", state: stone, held: hand, wantSpeed: 1, wantTicks: 150},
		{name: "stone, wooden pickaxe", state: stone, held: wooden, wantSpeed: 2, wantTicks: 23, wantCorrect: true},
		{name: "stone, iron pickaxe", state: stone, held: iron, wantSpeed: 6, wantTicks: 8, wantCorrect: true},
		{name: "stone, diamond pickaxe", state: stone, held: diamond, wantSpeed: 8, wantTicks: 6, wantCorrect: true},
		{name: "stone, iron pickaxe, efficiency V", state: stone, held: iron, efficiency: true, wantSpeed: 32, wantTicks: 2, wantCorrect: true},
		{name: "stone, iron pickaxe, haste II", state: stone, held: iron, effects: haste2, wantSpeed: 6 * 1.4, wantTicks: 6, wantCorrect: true},
		{name: "stone, iron pickaxe, efficiency V and haste II", state: stone, held: iron, efficiency: true, effects: haste2, wantSpeed: 32 * 1.4, wantTicks: 2, wantCorrect: true},
		{name: "stone, diamond pickaxe, efficiency V and haste II", state: stone, held: diamond, efficiency: true, effects: haste2, wantSpeed: 34 * 1.4, wantTicks: 0, wantCorrect: true},
		{name: "stone, iron pickaxe, mining fatigue", state: stone, held: iron, effects: fatigue1, wantSpeed: 6 * 0.3, wantTicks: 25, wantCorrect: true},
		{name: "stone, iron pickaxe, underwater", state: stone, held: iron, underwater: true, wantSpeed: 6 * 0.2, wantTicks: 38, wantCorrect: true},
		{name: "stone, iron pickaxe, in the air", state: stone, held: iron, offGround: true, wantSpeed: 6.0 / 5, wantTicks: 38, wantCorrect: true},
		{name: "stone, iron pickaxe, underwater and floating", state: stone, held: iron, underwater: true, offGround: true, wantSpeed: 6 * 0.2 / 5, wantTicks: 188, wantCorrect: true},
		{name: "dirt by hand", state: dirt, held: hand, wantSpeed: 1, wantTicks: 15, wantCorrect: true},
		{name: "dirt, iron shovel", state: dirt, held: shovel, wantSpeed: 6, wantTicks: 3, wantCorrect: true},
		{name: "dirt, iron pickaxe", state: dirt, held: iron, wantSpeed: 1, wantTicks: 15, wantCorrect: true},
		{name: "obsidian, iron pickaxe", state: obsidian, held: iron, wantSpeed: 6, wantTicks: 834},
		{name: "obsidian, diamond pickaxe", state: obsidian, held: diamond, wantSpeed: 8, wantTicks: 188, wantCorrect: true},
		{name: "bedrock", state: bedrock, held: diamond, wantSpeed: 1, wantTicks: -1},
	} {
		attrs := NewAttributes(registry.EntityKindPlayer)
		if c.efficiency {
			efficiencyV(&attrs)
		}
		m := Miner{Held: c.held, Attributes: &attrs, Effects: c.effects, OnGround: !c.offGround}
		if c.underwater {
			m.FluidOnEyes = FluidWater
		}
		if got := m.DestroySpeed(c.state.Block()); math.Abs(float64(got-c.wantSpeed)) > 1e-4 {
			t.Errorf("%s: speed %v, want %v", c.name, got, c.wantSpeed)
		}
		if got := HasCorrectToolForDrops(c.state, c.held, nil); got != c.wantCorrect && c.wantTicks != -1 {
			t.Errorf("%s: correct tool %v", c.name, got)
		}
		if got := ticksToBreak(m.MineProgress(c.state)); got != c.wantTicks {
			t.Errorf("%s: %d ticks (progress %v), want %d", c.name, got, m.MineProgress(c.state), c.wantTicks)
		}
	}
}

func TestMiningProgressValues(t *testing.T) {
	attrs := NewAttributes(registry.EntityKindPlayer)
	m := Miner{Held: item.NewItemStack(registry.ItemKindIronPickaxe, 1), Attributes: &attrs, OnGround: true}
	if got := m.MineProgress(block.Default(registry.BlockKindStone)); math.Abs(float64(got)-6.0/1.5/30) > 1e-6 {
		t.Errorf("stone with an iron pickaxe: %v per tick", got)
	}
	m.Held = item.NewItemStack(registry.ItemKindDiamondPickaxe, 1)
	m.Effects = ActiveEffects{registry.MobEffectHaste: {Amplifier: 1}}
	efficiencyV(&attrs)
	if got := m.MineProgress(block.Default(registry.BlockKindStone)); got < 1 {
		t.Errorf("diamond, efficiency V and haste II should break stone at once: %v", got)
	}
	empty := Miner{OnGround: true}
	if got := empty.DestroySpeed(registry.BlockKindStone); got != 1 {
		t.Errorf("a miner without attributes: %v", got)
	}
}

func TestBlockTags(t *testing.T) {
	pickaxe := core.MinecraftID("mineable/pickaxe")
	if !VanillaBlockTags.Contains(pickaxe, registry.BlockKindStone) || VanillaBlockTags.Contains(pickaxe, registry.BlockKindDirt) {
		t.Error("mineable/pickaxe")
	}
	if !VanillaBlockTags.Contains(core.MinecraftID("climbable"), registry.BlockKindLadder) {
		t.Error("climbable")
	}
	if !VanillaBlockTags.Contains(core.MinecraftID("trapdoors"), registry.BlockKindOakTrapdoor) {
		t.Error("trapdoors includes wooden_trapdoors")
	}
	if VanillaBlockTags.Contains(core.MinecraftID("no_such_tag"), registry.BlockKindStone) {
		t.Error("unknown tag")
	}
	if blocks, ok := VanillaBlockTag("minecraft:logs"); !ok || len(blocks) < 10 {
		t.Errorf("logs: %v %v", len(blocks), ok)
	}
	custom := TagSet{pickaxe: {registry.BlockKindDirt}}
	if !custom.Contains(pickaxe, registry.BlockKindDirt) || custom.Contains(pickaxe, registry.BlockKindStone) {
		t.Error("TagSet")
	}
	attrs := NewAttributes(registry.EntityKindPlayer)
	m := Miner{Held: item.NewItemStack(registry.ItemKindIronPickaxe, 1), Attributes: &attrs, OnGround: true, Tags: custom}
	if got := m.DestroySpeed(registry.BlockKindDirt); got != 6 {
		t.Errorf("custom tags: %v", got)
	}
}

func TestDimensions(t *testing.T) {
	player := registry.EntityKindPlayer
	for _, c := range []struct {
		kind registry.EntityKind
		pose Pose
		want Dimensions
	}{
		{player, PoseStanding, Dimensions{Width: 0.6, Height: 1.8, EyeHeight: 1.62}},
		{player, PoseCrouching, Dimensions{Width: 0.6, Height: 1.5, EyeHeight: 1.27}},
		{player, PoseSwimming, Dimensions{Width: 0.6, Height: 0.6, EyeHeight: 0.4}},
		{player, PoseFallFlying, Dimensions{Width: 0.6, Height: 0.6, EyeHeight: 0.4}},
		{player, PoseSpinAttack, Dimensions{Width: 0.6, Height: 0.6, EyeHeight: 0.4}},
		{player, PoseSleeping, Dimensions{Width: 0.2, Height: 0.2, EyeHeight: 0.2, Fixed: true}},
		{player, PoseDying, Dimensions{Width: 0.2, Height: 0.2, EyeHeight: 1.62, Fixed: true}},
		{registry.EntityKindMannequin, PoseCrouching, Dimensions{Width: 0.6, Height: 1.5, EyeHeight: 1.27}},
		{registry.EntityKindZombie, PoseStanding, Dimensions{Width: 0.6, Height: 1.95, EyeHeight: 1.74}},
		{registry.EntityKindZombie, PoseCrouching, Dimensions{Width: 0.6, Height: 1.95, EyeHeight: 1.74}},
		{registry.EntityKindVillager, PoseSleeping, Dimensions{Width: 0.2, Height: 0.2, EyeHeight: 0.2, Fixed: true}},
	} {
		if got := CalculateDimensions(c.kind, c.pose); got != c.want {
			t.Errorf("%s %d: %+v, want %+v", c.kind, c.pose, got, c.want)
		}
	}
	d := NewDimensions(1, 2)
	if d.EyeHeight != 1.7 || d.WithEyeHeight(1).EyeHeight != 1 || !d.AsFixed().Fixed {
		t.Errorf("%+v", d)
	}
	box := DimensionsOf(player).BoundingBox(core.Vec3{X: 1, Y: 64, Z: -1})
	half := float64(float32(0.6) / 2)
	want := core.AABB{Min: core.Vec3{X: 1 - half, Y: 64, Z: -1 - half}, Max: core.Vec3{X: 1 + half, Y: 64 + float64(float32(1.8)), Z: -1 + half}}
	if box != want {
		t.Errorf("box %+v, want %+v", box, want)
	}
}
