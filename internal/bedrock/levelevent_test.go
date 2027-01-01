package bedrock

import (
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// looseNBT is a compound without its frame, as LevelEventGeneric carries it.
func looseNBT(t *testing.T, v map[string]any) []byte {
	t.Helper()
	b, err := nbt.MarshalEncoding(v, nbt.NetworkLittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	return b[2 : len(b)-1]
}

func TestLevelEvents(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	put(t, s, 0, 4, 3, "minecraft:stone", nil)
	where := vec{.5, 5, 3.5}
	stone := s.names[s.block(0, 4, 3)]
	if stone != "stone" {
		t.Fatal(stone)
	}
	emitted := func(name string) *emitter {
		t.Helper()
		for _, e := range s.active {
			if e.name == burstPrefix+name {
				return e
			}
		}
		t.Errorf("no puff of %s", name)
		return nil
	}
	event := func(kind, data int32) {
		t.Helper()
		s.active = nil
		receive(t, s, &packet.LevelEvent{EventType: kind, Position: where, EventData: data})
		stepTicks(s, 1)
	}
	event(packet.LevelEventParticlesExplosion, 0)
	emitted("explosion")
	event(packet.LevelEventParticlesPotionSplash, 0x3366ff)
	if e := emitted("magic"); e != nil && math.Abs(e.vars["b"].n-1) > 1e-6 {
		t.Error("the colour of the potion", e.vars)
	}
	event(packet.LevelEventParticleLegacyEvent|packet.ParticleTypeHeart, 0)
	emitted("heart")
	raw, _ := s.registered.network("minecraft:grass_block", map[string]any{}, s.hashed)
	event(packet.LevelEventParticlesDestroyBlock, int32(raw))
	if e := emitted("debris"); e != nil && !(e.vars["g"].n > e.vars["r"].n && e.vars["g"].n > e.vars["b"].n) {
		t.Error("pieces of grass are green", e.vars)
	}
	event(1_000_001, 7)
	events := s.topic(t, "level_events")
	last := len(events.([]object)) - 1
	if name := at(t, events, last, "event"); name != "event_1000001" {
		t.Error("an unknown event is kept by its number", name)
	}

	// A crack grows with the share of the work that each tick does.
	block := protocol.BlockPos{0, 4, 3}
	here := vec{0, 4, 3}
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventStartBlockCracking, Position: here, EventData: 65535 / 20})
	before, _ := s.renderAtSize(vec{.5, 5, 0}, vec{.5, 4.5, 3}, 320, 180)
	stepTicksScreen(s, 10)
	if p := s.screen.cracks[block].progress(s.tick); math.Abs(p-.5) > .01 {
		t.Error("half way after half the time", p)
	}
	after, _ := s.renderAtSize(vec{.5, 5, 0}, vec{.5, 4.5, 3}, 320, 180)
	picture(t, "block-cracks", after)
	n := 0
	for i := 0; i < len(after.Pix); i += 4 {
		n += boolInt(after.Pix[i] != before.Pix[i])
	}
	if n < 100 {
		t.Error("the crack covers pixels:", n)
	}
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventUpdateBlockCracking, Position: here, EventData: 65535 / 5})
	stepTicksScreen(s, 1)
	if p := s.screen.cracks[block].progress(s.tick); math.Abs(p-.7) > .01 {
		t.Error("a faster tool goes on from there", p)
	}
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventStopBlockCracking, Position: here})
	if len(s.screen.cracks) != 0 {
		t.Error("the crack is gone when the player stops")
	}

	// An event with fields of its own.
	receive(t, s, &packet.LevelEventGeneric{EventID: packet.LevelEventParticlesBlockExplosion, SerialisedEventData: looseNBT(t, map[string]any{"originX": float32(2), "originY": float32(5), "originZ": float32(3), "size": int32(4)})},
		&packet.LevelEventGeneric{EventID: 2026, SerialisedEventData: []byte{5, 200}})
	events = s.topic(t, "level_events")
	last = len(events.([]object)) - 1
	if e := events.([]object)[last-1]; at(t, e, "event") != "block_explosion" || at(t, e, "position", 0) != 2. || at(t, e, "fields", "size") != 4. {
		t.Error(e)
	}
	if got := strings.Join(s.problemList, "\n"); !strings.Contains(got, "LevelEventGeneric 2026") {
		t.Error("broken fields are told:", got)
	}
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventStartRaining, EventData: 65535})
	stepTicks(s, 1)
	if at(t, s.topic(t, "sky"), "rain") == 0. {
		t.Error("it does not rain")
	}
}
