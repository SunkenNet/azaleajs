package world

import (
	"reflect"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

func TestSectionIndex(t *testing.T) {
	for _, tc := range []struct {
		y, minY int32
		want    uint32
	}{
		{0, 0, 0}, {128, 0, 8}, {127, 0, 7}, {0, -64, 4}, {-64, -64, 0}, {-49, -64, 0}, {-48, -64, 1}, {128, -64, 12},
	} {
		if got := SectionIndex(tc.y, tc.minY); got != tc.want {
			t.Errorf("SectionIndex(%d, %d) = %d, want %d", tc.y, tc.minY, got, tc.want)
		}
	}
}

func TestSerializeAndDeserializeSection(t *testing.T) {
	states := NewPalettedContainer[block.State](BlockStateStrategy)
	maxState := block.State(block.StateCount - 1)
	states.Set(states.IndexFromPos(1, 2, 3), maxState)
	states.Set(states.IndexFromPos(4, 5, 6), maxState)
	section := NewSection()
	section.BlockCount = 2
	section.States = states

	var w buf.Writer
	section.Write(&w)
	r := buf.NewReader(w.B)
	back := ReadSection(r, BiomeStrategy(0))
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(section, back) {
		t.Fatalf("section changed across the wire:\n%+v\n%+v", section, back)
	}
}

func TestVanillaSectionsRoundTripByteForByte(t *testing.T) {
	fx, payload := readChunkFixture(t)
	r := buf.NewReader(payload)
	d := ReadChunkData(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	biomes := BiomeStrategy(fx.BiomeCount)
	for i, want := range fx.Sections {
		raw := d.Buffer[want.Start:want.End]
		sr := buf.NewReader(raw)
		section := ReadSection(sr, biomes)
		if err := sr.Done(); err != nil {
			t.Fatalf("section %d: %v", i, err)
		}
		if section.States.BitsPerEntry() != want.StatesBits || section.Biomes.BitsPerEntry() != want.BiomesBits {
			t.Errorf("section %d: %d/%d bits, vanilla %d/%d", i,
				section.States.BitsPerEntry(), section.Biomes.BitsPerEntry(), want.StatesBits, want.BiomesBits)
		}
		var w buf.Writer
		section.Write(&w)
		if string(w.B) != string(raw) {
			t.Fatalf("section %d does not write back byte for byte", i)
		}
	}
}

func TestSectionBlockCount(t *testing.T) {
	s := NewSection()
	stone := block.Default(registry.BlockKindStone)
	pos := core.ChunkSectionBlockPos{X: 1, Y: 2, Z: 3}
	if prev := s.GetAndSetBlockState(pos, stone); prev != 0 || s.BlockCount != 1 {
		t.Fatalf("placing: prev %v, count %d", prev, s.BlockCount)
	}
	s.GetAndSetBlockState(pos, block.Default(registry.BlockKindDirt))
	if s.BlockCount != 1 {
		t.Fatalf("replacing keeps the count: %d", s.BlockCount)
	}
	s.GetAndSetBlockState(pos, 0)
	s.GetAndSetBlockState(pos, 0)
	if s.BlockCount != 0 || s.GetBlockState(pos) != 0 {
		t.Fatalf("clearing: count %d", s.BlockCount)
	}
	biomePos := core.ChunkSectionBlockPos{X: 13, Y: 1, Z: 6}
	s.SetBiome(biomePos, 9)
	if s.GetBiome(core.ChunkSectionBlockPos{X: 12, Y: 1, Z: 6}) != 0 {
		t.Error("the block beside it has the biome too")
	}
	if s.GetBiome(biomePos) != 9 || s.GetAndSetBiome(biomePos, 4) != 9 || s.GetBiome(biomePos) != 4 {
		t.Error("biomes")
	}
}
