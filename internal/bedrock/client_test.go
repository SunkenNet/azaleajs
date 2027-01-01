package bedrock

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestProtocolPin(t *testing.T) {
	b, err := os.ReadFile("../../bedrock/target.json")
	if err != nil {
		t.Fatal(err)
	}
	var pin struct{ Protocol int }
	if json.Unmarshal(b, &pin) != nil || pin.Protocol != protocol.CurrentProtocol {
		t.Fatalf("target.json and protocol %d differ", protocol.CurrentProtocol)
	}
}

func TestNetworkPalette(t *testing.T) {
	br := world.DefaultBlockRegistry
	br.Finalize()
	terrain := newTerrain(true)
	// Version 9, absolute Y -1, one bit per block, first block solid.
	b := bytes.NewBuffer([]byte{9, 1, 255, 3})
	words := make([]byte, 512)
	words[0] = 1
	b.Write(words)
	protocol.WriteVarint32(b, 2)
	stone, ok := br.StateToRuntimeID("minecraft:stone", nil)
	if !ok {
		t.Fatal("missing stone")
	}
	for _, rid := range []uint32{br.AirRuntimeID(), stone} {
		hash, ok := br.RuntimeIDToHash(rid)
		if !ok {
			t.Fatal("missing network hash")
		}
		protocol.WriteVarint32(b, int32(hash))
	}
	truncated := bytes.NewBuffer(b.Bytes()[:50])
	if _, _, err := terrain.decode(truncated, 0); err == nil {
		t.Fatal("accepted short palette")
	}
	y, blocks, err := terrain.decode(b, 0)
	if err != nil || y != -1 || blocks == nil || blocks[1] != 0 || terrain.names[blocks[0]] != "stone" {
		t.Fatalf("decode failed %d %v", y, err)
	}
}

func TestWorldQueriesAndReplay(t *testing.T) {
	s := &session{terrain: newTerrain(false), pos: vec{-.5, 2.5, .5}}
	s.names = append(s.names, "red_concrete")
	s.columns[protocol.ChunkPos{-1, 0}] = new(column)
	s.palette[123] = 1
	s.update(protocol.BlockPos{-1, 2, 3}, 123)
	hit := s.raycast(s.pos, vec{-.5, 2.5, 4})
	if hit["face"] != "north" || hit["name"] != "red_concrete" {
		t.Fatal(hit)
	}
	if !s.visible(s.pos, vec{-.5, 2.5, 2}) || s.visible(s.pos, vec{-.5, 2.5, 4}) {
		t.Fatal("ray length")
	}
	col, err := s.exportColumn(-1, 0)
	if err != nil {
		t.Fatal(err)
	}
	sub := col["sections"].([]object)[0]
	if sub["palette"].([]string)[sub["indices"].([]uint16)[2*256+3*16+15]] != "minecraft:red_concrete" {
		t.Fatal("JS palette order")
	}
	dir := t.TempDir()
	if err := s.saveView(dir); err != nil {
		t.Fatal(err)
	}
	replay, err := loadView(filepath.Join(dir, "view-000.gz"))
	if err != nil {
		t.Fatal(err)
	}
	before := s.render(160, 90, defaults)
	after := replay.render(160, 90, defaults)
	if !bytes.Equal(before.Pix, after.Pix) || before.RGBAAt(80, 45).R <= before.RGBAAt(80, 45).B {
		t.Fatal("expected identical views of red block")
	}
	s.pos[1] = 32769.62
	if s.loaded() {
		t.Fatal("spawn sentinel reported as playable")
	}
}

func TestFixtureOrbit(t *testing.T) {
	b, err := os.ReadFile("../../bedrock/fixtures/orbit/particles/orbit.particle.json")
	if err != nil {
		t.Fatal(err)
	}
	s := &session{terrain: newTerrain(false), actors: map[uint64]*actor{}}
	s.usePacks(loadAssets([]layer{{name: "orbit", files: map[string][]byte{"particles/orbit.particle.json": b}}}))
	a := s.emit("azaleajs:orbit", vec{})
	if len(s.problemList) != 0 || len(s.active) != 1 || len(a.particles) != 48 {
		t.Fatal("wrong number of particles", s.problemList)
	}
	p := a.particles[0].position
	stepTicks(s, 20)
	q := a.particles[0].position
	if math.Abs(float64(p.Len())-1.2) > .001 || q.Sub(vec{-p[1], p[0], 0}).Len() > .001 {
		t.Fatal(p, q)
	}
	if stepTicks(s, 139); len(s.active) != 1 {
		t.Fatal("the effect ended early")
	}
	if stepTicks(s, 1); len(s.active) != 0 {
		t.Fatal("expired effect still active")
	}
	var expr molang
	if err = json.Unmarshal([]byte(`"math.unknown(1)"`), &expr); err == nil {
		t.Fatal("unsupported expression accepted")
	}
}

func TestActorMetadataAndVisibility(t *testing.T) {
	s := &session{terrain: newTerrain(false), actors: make(map[uint64]*actor), pos: vec{.5, 1.5, .5}}
	s.receive(&packet.AddActor{EntityUniqueID: 42, EntityRuntimeID: 7, EntityType: "example:probe", Position: vec{.5, 0, 4.5},
		EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(1.2), protocol.EntityDataKeyHeight: float32(1)},
		Attributes:     []protocol.AttributeValue{{Name: "minecraft:health", Value: 12}}})
	before := s.render(160, 90, defaults)
	s.receive(&packet.SetActorData{EntityRuntimeID: 7, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyHeight: float32(3)}})
	a := s.actors[7]
	if a == nil || a.Width != 1.2 || a.Height != 3 || a.Health == nil || *a.Health != 12 {
		t.Fatal(a)
	}
	after := s.render(160, 90, defaults)
	if before.RGBAAt(80, 45) == after.RGBAAt(80, 45) {
		t.Fatal("height change was invisible")
	}
	dir := t.TempDir()
	if err := s.saveView(dir); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadView(filepath.Join(dir, "view-000.gz"))
	if err != nil || !bytes.Equal(loaded.render(160, 90, defaults).Pix, after.Pix) {
		t.Fatal("replay lost actor bounds", err)
	}
	s.columns[protocol.ChunkPos{0, 0}] = new(column)
	s.names = append(s.names, "red_concrete")
	s.palette[123] = 1
	s.update(protocol.BlockPos{0, 1, 2}, 123)
	pixel := s.render(160, 90, defaults).RGBAAt(80, 45)
	if pixel.R <= pixel.B {
		t.Fatal("actor visible through wall")
	}
	if used, err := s.interact(7); err != nil || used {
		t.Fatal("interacted through wall", err)
	}
	s.receive(&packet.RemoveActor{EntityUniqueID: 42})
	if len(s.actors) != 0 {
		t.Fatal("actor not removed")
	}
}
