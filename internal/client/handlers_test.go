package client_test

import (
	"testing"

	"azaleajs/internal/auth"
	"azaleajs/internal/chat"
	"azaleajs/internal/client"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func loggedIn(t *testing.T) (*simtest.Simulation, *simtest.SentPackets) {
	t.Helper()
	s := simtest.New(packetid.Play)
	sent := simtest.NewSentPackets(s)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	sent.Clear()
	return s, sent
}

func TestContainerSetSlotTargets(t *testing.T) {
	s, _ := loggedIn(t)
	stone := item.NewItemStack(registry.ItemKindStone, 5)
	dirt := item.NewItemStack(registry.ItemKindDirt, 2)
	s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: -1, Slot: 0, ItemStack: stone})
	s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: -2, Slot: 9, ItemStack: dirt})
	s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: 0, StateID: 7, Slot: 36, ItemStack: stone})
	s.Update()
	inv := inventoryOf(t, s.Client)
	if !inv.Carried.Equal(stone) {
		t.Fatalf("carried %+v", inv.Carried)
	}
	if got, _ := inv.InventoryMenu.Slot(9); !got.Equal(dirt) {
		t.Fatalf("slot 9 %+v", got)
	}
	if got, _ := inv.InventoryMenu.Slot(36); !got.Equal(stone) {
		t.Fatalf("hotbar slot 36 %+v", got)
	}
	// A hotbar slot of window 0 skips the state id, as in azalea.
	if inv.StateID != 0 {
		t.Fatalf("state id %d", inv.StateID)
	}
	s.ReceivePacket(&game.ClientboundContainerSetSlot{ContainerID: 0, StateID: 9, Slot: 10, ItemStack: dirt})
	s.Update()
	if inv := inventoryOf(t, s.Client); inv.StateID != 9 {
		t.Fatalf("state id %d", inv.StateID)
	}
	if held, _ := s.Client.HeldItem(); !held.Equal(stone) {
		t.Fatalf("held %+v", held)
	}
}

func TestTabListAddUpdateRemove(t *testing.T) {
	s, _ := loggedIn(t)
	var events []client.Event
	id := simtest.UUID(99)
	s.ReceivePacket(&game.ClientboundPlayerInfoUpdate{
		Actions: game.ActionEnumSet{AddPlayer: true, UpdateLatency: true, UpdateGameMode: true},
		Entries: []game.PlayerInfoEntry{{Profile: auth.GameProfile{UUID: id, Name: "other"}, Latency: 40, GameMode: core.Creative}},
	})
	s.Update()
	events = append(events, s.Events()...)
	info, ok := s.Client.TabList()[id]
	if !ok || info.Profile.Name != "other" || info.Latency != 40 || info.GameMode != core.Creative {
		t.Fatalf("tab list entry %+v %v", info, ok)
	}
	if got, ok := s.Client.PlayerUUIDByUsername("other"); !ok || got != id {
		t.Fatal("player not found by name")
	}
	s.ReceivePacket(&game.ClientboundPlayerInfoUpdate{
		Actions: game.ActionEnumSet{UpdateLatency: true},
		Entries: []game.PlayerInfoEntry{{Profile: auth.GameProfile{UUID: id}, Latency: 80}},
	})
	s.Update()
	events = append(events, s.Events()...)
	if info := s.Client.TabList()[id]; info.Latency != 80 || info.Profile.Name != "other" {
		t.Fatalf("updated entry %+v", info)
	}
	s.ReceivePacket(&game.ClientboundPlayerInfoRemove{ProfileIds: []core.UUID{id}})
	s.Update()
	events = append(events, s.Events()...)
	if _, ok := s.Client.TabList()[id]; ok {
		t.Fatal("entry not removed")
	}
	var adds, updates, removes int
	for _, e := range events {
		switch e.(type) {
		case client.AddPlayerEvent:
			adds++
		case client.UpdatePlayerEvent:
			updates++
		case client.RemovePlayerEvent:
			removes++
		}
	}
	if adds != 1 || updates != 1 || removes != 1 {
		t.Fatalf("add %d update %d remove %d events", adds, updates, removes)
	}
}

func TestKeepAliveAndCookies(t *testing.T) {
	s, sent := loggedIn(t)
	s.ReceivePacket(&game.ClientboundKeepAlive{KeepAliveID: 1234})
	s.Update()
	k := simtest.ExpectType[*game.ServerboundKeepAlive](t, sent)
	if k.KeepAliveID != 1234 {
		t.Fatalf("keep alive %d", k.KeepAliveID)
	}
	key := core.NewIdentifier("azalea:cookie")
	s.ReceivePacket(&game.ClientboundStoreCookie{Key: key, Payload: []byte{1, 2, 3}})
	s.ReceivePacket(&game.ClientboundCookieRequest{Key: key})
	s.ReceivePacket(&game.ClientboundCookieRequest{Key: core.NewIdentifier("azalea:missing")})
	s.Update()
	got := simtest.ExpectType[*game.ServerboundCookieResponse](t, sent)
	if got.Payload == nil || string(*got.Payload) != "\x01\x02\x03" {
		t.Fatalf("stored cookie %+v", got)
	}
	if missing := simtest.ExpectType[*game.ServerboundCookieResponse](t, sent); missing.Payload != nil {
		t.Fatalf("missing cookie %+v", missing)
	}
	sent.ExpectEmpty(t)
}

func TestResourcePackAccepted(t *testing.T) {
	s, sent := loggedIn(t)
	id := simtest.UUID(5)
	s.ReceivePacket(&game.ClientboundResourcePackPush{UUID: id, URL: "http://example.invalid/pack.zip", Prompt: chat.Text("p")})
	s.Update()
	accepted := simtest.ExpectType[*game.ServerboundResourcePack](t, sent)
	loaded := simtest.ExpectType[*game.ServerboundResourcePack](t, sent)
	if accepted.UUID != id || accepted.Action != game.ResourcePackActionAccepted || loaded.Action != game.ResourcePackActionSuccessfullyLoaded {
		t.Fatalf("resource pack replies %+v %+v", accepted, loaded)
	}
}

func TestChatRouting(t *testing.T) {
	s, sent := loggedIn(t)
	s.Client.Chat("hello")
	s.Client.Chat("/say hi")
	s.Client.WriteChatPacket("/not a command")
	s.Client.WriteCommandPacket("tp 0 0 0")
	s.Update()
	if m := simtest.ExpectType[*game.ServerboundChat](t, sent); m.Message != "hello" {
		t.Fatalf("chat %q", m.Message)
	}
	if m := simtest.ExpectType[*game.ServerboundChatCommand](t, sent); m.Command != "say hi" {
		t.Fatalf("command %q", m.Command)
	}
	if m := simtest.ExpectType[*game.ServerboundChat](t, sent); m.Message != "/not a command" {
		t.Fatalf("chat %q", m.Message)
	}
	if m := simtest.ExpectType[*game.ServerboundChatCommand](t, sent); m.Command != "tp 0 0 0" {
		t.Fatalf("command %q", m.Command)
	}
}

func TestDeathAndAutoRespawn(t *testing.T) {
	s, sent := loggedIn(t)
	s.Events()
	s.ReceivePacket(&game.ClientboundSetHealth{Health: 0, Food: 20, Saturation: 5})
	s.Update()
	deaths := 0
	for _, e := range s.Events() {
		if _, ok := e.(client.DeathEvent); ok {
			deaths++
		}
	}
	if deaths == 0 || !s.Client.Dead() {
		t.Fatalf("deaths %d dead %v", deaths, s.Client.Dead())
	}
	sent.Expect(t, "PerformRespawn", func(p game.ServerboundPacket) bool {
		c, ok := p.(*game.ServerboundClientCommand)
		return ok && c.Action == game.ClientCommandActionPerformRespawn
	})
}

func TestLeavesOverAValueOfAnotherType(t *testing.T) {
	s, _ := loggedIn(t)
	s.Events()
	s.ReceivePacket(&game.ClientboundAddEntity{EntityID: 7, UUID: simtest.UUID(7), EntityType: registry.EntityKindPlayer})
	s.ReceivePacket(&game.ClientboundSetEntityData{EntityID: 7, PackedItems: entity.MetadataItems{{Index: 17, Value: entity.ResolvableProfileValue{}}}})
	s.Update()
	for _, e := range s.Events() {
		if d, ok := e.(client.DisconnectEvent); ok && d.Reason != nil {
			return
		}
	}
	t.Fatal("still there")
}

func TestSetHeldSlot(t *testing.T) {
	s, sent := loggedIn(t)
	s.ReceivePacket(&game.ClientboundSetHeldSlot{Slot: 4})
	s.Tick()
	if slot, _ := s.Client.SelectedHotbarSlot(); slot != 4 {
		t.Fatalf("slot %d", slot)
	}
	sent.Clear()
	s.Client.SetSelectedHotbarSlot(2)
	s.Tick()
	sent.Expect(t, "SetCarriedItem 2", func(p game.ServerboundPacket) bool {
		c, ok := p.(*game.ServerboundSetCarriedItem)
		return ok && c.Slot == 2
	})
}
