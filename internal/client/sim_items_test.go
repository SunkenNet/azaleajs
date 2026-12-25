package client_test

import (
	"testing"

	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/nbt"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

const chestSlot = 6

func airborneSimulation(t *testing.T) *simtest.Simulation {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	s.ReceivePacket(&game.ClientboundSetChunkCacheCenter{X: 0, Z: 0})
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.ReceivePacket(teleport(core.Vec3{X: 0.5, Y: 100, Z: 0.5}))
	s.Tick()
	s.Tick()
	s.Client.SetJumping(true)
	s.Tick()
	s.Client.SetJumping(false)
	s.Tick()
	return s
}

func equipChest(s *simtest.Simulation, stack item.ItemStack) {
	s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: 0, StateID: 1, Slot: chestSlot, ItemStack: stack})
	s.Tick()
}

func pressJump(t *testing.T, s *simtest.Simulation, sent *simtest.SentPackets) (fallFlying, sentStart bool) {
	t.Helper()
	s.Client.SetJumping(true)
	s.Tick()
	s.Tick()
	var jumpSent bool
	s.Client.ViewBody(func(b *physics.Body) {
		jumpSent = b.Player.LastSentInput != nil && b.Player.LastSentInput.Jump
		fallFlying = b.Player.FallFlying
	})
	if !jumpSent {
		t.Fatal("the jump input should have been sent")
	}
	for {
		p, ok := sent.Next()
		if !ok {
			break
		}
		if c, ok := p.(*game.ServerboundPlayerCommand); ok && c.Action == game.PlayerCommandActionStartFallFlying {
			sentStart = true
		}
	}
	return fallFlying, sentStart
}

func TestElytraStartsWhenAllowed(t *testing.T) {
	s := airborneSimulation(t)
	sent := simtest.NewSentPackets(s)
	equipChest(s, item.One(registry.ItemKindElytra))
	sent.Clear()
	fallFlying, started := pressJump(t, s, sent)
	if !fallFlying {
		t.Fatal("control: healthy elytra should start gliding")
	}
	if !started {
		t.Fatal("control: StartFallFlying should be sent")
	}
}

func TestElytraDoesNotStartWhileLevitating(t *testing.T) {
	s := airborneSimulation(t)
	sent := simtest.NewSentPackets(s)
	equipChest(s, item.One(registry.ItemKindElytra))
	s.ReceivePacket(&game.ClientboundUpdateMobEffect{
		EntityID:  s.MinecraftEntityID(),
		MobEffect: registry.MobEffectLevitation,
		Data:      entity.MobEffectData{Amplifier: 0, Duration: 200},
	})
	s.Tick()
	sent.Clear()
	fallFlying, started := pressJump(t, s, sent)
	if fallFlying {
		t.Fatal("vanilla does not start gliding while levitating")
	}
	if started {
		t.Fatal("vanilla would not send StartFallFlying while levitating")
	}
}

func TestElytraDoesNotStartWhenAboutToBreak(t *testing.T) {
	s := airborneSimulation(t)
	sent := simtest.NewSentPackets(s)
	elytra := item.One(registry.ItemKindElytra).WithComponent(item.Damage{Amount: 431})
	if m, ok := item.GetComponent[item.MaxDamage](elytra); !ok || m.Amount != 432 {
		t.Fatalf("test setup: elytra should be damageable, max damage %v %v", m, ok)
	}
	equipChest(s, elytra)
	sent.Clear()
	fallFlying, started := pressJump(t, s, sent)
	if fallFlying {
		t.Fatal("vanilla does not start gliding with an elytra that is about to break")
	}
	if started {
		t.Fatal("vanilla would not send StartFallFlying with a broken elytra")
	}
}

func efficiencyEnchantmentNBT() nbt.Compound {
	return nbt.Compound{
		{Name: "description", Value: nbt.Compound{{Name: "translate", Value: nbt.String("enchantment.minecraft.efficiency")}}},
		{Name: "anvil_cost", Value: nbt.Int(1)},
		{Name: "max_cost", Value: nbt.Compound{{Name: "base", Value: nbt.Int(51)}, {Name: "per_level_above_first", Value: nbt.Int(10)}}},
		{Name: "min_cost", Value: nbt.Compound{{Name: "base", Value: nbt.Int(1)}, {Name: "per_level_above_first", Value: nbt.Int(10)}}},
		{Name: "effects", Value: nbt.Compound{{Name: "minecraft:attributes", Value: nbt.Compound{
			{Name: "operation", Value: nbt.String("add_value")},
			{Name: "attribute", Value: nbt.String("minecraft:mining_efficiency")},
			{Name: "amount", Value: nbt.Compound{{Name: "type", Value: nbt.String("minecraft:levels_squared")}, {Name: "added", Value: nbt.Float(1)}}},
			{Name: "id", Value: nbt.String("minecraft:enchantment.efficiency")},
		}}}},
		{Name: "max_level", Value: nbt.Int(5)},
		{Name: "weight", Value: nbt.Int(10)},
		{Name: "slots", Value: nbt.List{ElementID: nbt.StringID, Elements: []nbt.Tag{nbt.String("mainhand")}}},
		{Name: "supported_items", Value: nbt.String("#minecraft:enchantable/mining")},
	}
}

func TestEnchantments(t *testing.T) {
	s := simtest.New(packetid.Configuration)
	simtest.ReceiveDefaultRegistries(s)
	s.ReceivePacket(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("minecraft:enchantment"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("minecraft:efficiency"), Value: efficiencyEnchantmentNBT()}},
	})
	s.ReceivePacket(&config.ClientboundUpdateTags{Tags: common.TagMap{{
		Key: core.NewIdentifier("item"), Value: []common.Tags{{Name: core.NewIdentifier("enchantable/mining")}},
	}}})
	s.Tick()
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.Tick()
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()

	efficiency := func() float64 {
		var v float64
		if !s.Client.ViewSelf(func(e *entity.Entity) { v = e.Attributes.Value(registry.AttributeMiningEfficiency) }) {
			t.Fatal("no entity")
		}
		return v
	}
	setHotbar := func(stateID uint32, stack item.ItemStack) {
		s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: 0, StateID: stateID, Slot: 36, ItemStack: stack})
		s.Tick()
	}
	if e := efficiency(); e != 0 {
		t.Fatalf("efficiency %v, want 0", e)
	}
	setHotbar(1, item.One(registry.ItemKindDiamondPickaxe))
	if e := efficiency(); e != 0 {
		t.Fatalf("efficiency with a plain pickaxe %v, want 0", e)
	}
	enchanted := item.One(registry.ItemKindDiamondPickaxe).WithComponent(item.Enchantments{Levels: item.EnchantmentLevels{{Enchantment: data.Enchantment(0), Level: 1}}})
	setHotbar(2, enchanted)
	if e := efficiency(); e != 2 {
		t.Fatalf("efficiency with efficiency I %v, want 2", e)
	}
	setHotbar(1, item.One(registry.ItemKindDiamondPickaxe))
	if e := efficiency(); e != 0 {
		t.Fatalf("efficiency after removing the enchantment %v, want 0", e)
	}
}
