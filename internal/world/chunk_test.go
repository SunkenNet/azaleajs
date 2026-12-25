package world

import (
	"strconv"
	"strings"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

func statesHash(s *Section) uint64 {
	hash := uint64(0xcbf29ce484222325)
	for i := range 4096 {
		id := uint32(s.States.Get(i))
		for b := range 4 {
			hash ^= uint64(id >> (8 * b) & 0xff)
			hash *= 0x100000001b3
		}
	}
	return hash
}

func TestVanillaChunkPayload(t *testing.T) {
	fx, payload := readChunkFixture(t)
	if fx.Version != "26.4.1" || fx.Protocol != 779 || fx.StateCount != block.StateCount {
		t.Fatalf("fixture is %s/%d with %d states", fx.Version, fx.Protocol, fx.StateCount)
	}
	r := buf.NewReader(payload)
	d := ReadChunkData(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	if len(d.Buffer) != fx.BufferLength {
		t.Fatalf("buffer is %d bytes, vanilla wrote %d", len(d.Buffer), fx.BufferLength)
	}
	var w buf.Writer
	WriteChunkData(&w, d)
	if string(w.B) != string(payload) {
		t.Fatal("chunk data does not write back byte for byte")
	}

	chunk, err := ReadChunkFromData(d, fx.Height, fx.MinY, BiomeStrategy(fx.BiomeCount))
	if err != nil {
		t.Fatal(err)
	}
	if len(chunk.Sections) != int(fx.Height/16) {
		t.Fatalf("%d sections", len(chunk.Sections))
	}
	for i, want := range fx.Sections {
		s := &chunk.Sections[i]
		if got := strconv.FormatUint(statesHash(s), 10); got != want.StatesHash {
			t.Errorf("section %d: block states differ from vanilla's", i)
		}
		if int(s.BlockCount) != want.NonAir {
			t.Errorf("section %d: block count %d, vanilla %d", i, s.BlockCount, want.NonAir)
		}
		for j, biome := range want.Biomes {
			// the fixture has every fifth of a section's biomes
			if got := s.Biomes.Get(j * 5); uint32(got) != biome {
				t.Fatalf("section %d biome %d = %d, vanilla %d", i, j*5, got, biome)
			}
		}
	}
	for _, p := range fx.Probes {
		state, ok := chunk.GetBlockState(core.ChunkBlockPos{X: uint8(p.X), Y: p.Y, Z: uint8(p.Z)}, fx.MinY)
		if !ok || uint32(state) != p.State {
			t.Errorf("%d %d %d = %v (%d), vanilla %s (%d)", p.X, p.Y, p.Z, state, state, p.Name, p.State)
		}
	}

	if len(chunk.Heightmaps) != len(fx.Heightmaps) {
		t.Fatalf("%d heightmaps, vanilla sent %d", len(chunk.Heightmaps), len(fx.Heightmaps))
	}
	for name, heights := range fx.Heightmaps {
		kind, ok := core.ParseHeightmapKind(name)
		if !ok {
			t.Fatalf("heightmap %s", name)
		}
		h, ok := chunk.Heightmap(kind)
		if !ok {
			t.Fatalf("no %s heightmap", name)
		}
		for i, want := range heights {
			if got := h.FirstAvailableAtIndex(i); got != want {
				t.Fatalf("%s column %d = %d, vanilla %d", name, i, got, want)
			}
		}
	}
	surface, _ := chunk.Heightmap(core.WorldSurface)
	for z := range uint8(16) {
		for x := range uint8(16) {
			want := fx.MinY
			for y := fx.MinY + int32(fx.Height) - 1; y >= fx.MinY; y-- {
				if s, _ := chunk.GetBlockState(core.ChunkBlockPos{X: x, Y: y, Z: z}, fx.MinY); !s.IsAir() {
					want = y + 1
					break
				}
			}
			if got := surface.FirstAvailable(x, z); got != want {
				t.Fatalf("WORLD_SURFACE at %d %d is %d, the blocks say %d", x, z, got, want)
			}
		}
	}

	if len(chunk.BlockEntities) != len(fx.BlockEntities) {
		t.Fatalf("%d block entities", len(chunk.BlockEntities))
	}
	for i, want := range fx.BlockEntities {
		got := chunk.BlockEntities[i]
		name := strings.TrimPrefix(got.Kind.Name(), "minecraft:")
		if got.PackedXZ != want.PackedXZ || got.Y != want.Y || int32(got.Kind) != want.Type ||
			name != strings.TrimPrefix(want.Name, "minecraft:") || (got.Tag != nil) != want.HasTag {
			t.Errorf("block entity %d = %+v, vanilla %+v", i, got, want)
		}
	}
	sign := chunk.BlockEntities[1]
	if pos := sign.Pos(core.ChunkPos{X: -2, Z: 3}); pos != (core.BlockPos{X: -32 + 15, Y: 100, Z: 48}) {
		t.Errorf("sign at %v", pos)
	}
	if note, ok := sign.Tag.Get("note"); !ok || note != nbt.String("fixture") {
		t.Errorf("sign tag note = %v", note)
	}
}

func TestChunkPayloadBuiltInTest(t *testing.T) {
	const height, minY = 256, -32
	chunk := NewChunkWithSections(height / 16)
	stone := block.Default(registry.BlockKindStone)
	glass := block.Default(registry.BlockKindGlass)
	for x := range uint8(16) {
		for z := range uint8(16) {
			chunk.SetBlockState(core.ChunkBlockPos{X: x, Y: minY, Z: z}, stone, minY)
		}
	}
	chunk.SetBlockState(core.ChunkBlockPos{X: 4, Y: 100, Z: 9}, glass, minY)
	for i := range chunk.Sections {
		chunk.Sections[i].Biomes.Set(i*255, data.Biome(i))
	}

	var sections buf.Writer
	for i := range chunk.Sections {
		chunk.Sections[i].Write(&sections)
	}
	heights, _ := NewHeightmap(core.MotionBlocking, height, minY, nil)
	heights.SetHeight(4, 9, 101)
	in := ChunkData{
		Heightmaps: []HeightmapData{{Kind: core.MotionBlocking, Data: heights.Data.Data()}},
		Buffer:     sections.B,
		BlockEntities: []BlockEntity{
			{PackedXZ: 4<<4 | 9, Y: 100, Kind: registry.BlockEntityKindChest},
			{PackedXZ: 0, Y: -32, Kind: registry.BlockEntityKindSign, Tag: &nbt.Compound{{Name: "a", Value: nbt.Int(7)}}},
		},
	}
	var w buf.Writer
	WriteChunkData(&w, in)
	r := buf.NewReader(w.B)
	out := ReadChunkData(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	parsed, err := ReadChunkFromData(out, height, minY, BiomeStrategy(0))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := parsed.GetBlockState(core.ChunkBlockPos{X: 4, Y: 100, Z: 9}, minY); s != glass {
		t.Errorf("glass reads as %v", s)
	}
	if s, _ := parsed.GetBlockState(core.ChunkBlockPos{X: 15, Y: minY, Z: 15}, minY); s != stone {
		t.Errorf("floor reads as %v", s)
	}
	if _, ok := parsed.GetBlockState(core.ChunkBlockPos{Y: minY + height}, minY); ok {
		t.Error("above the world reads")
	}
	if h, ok := parsed.Heightmap(core.MotionBlocking); !ok || h.FirstAvailable(4, 9) != 101 || h.FirstAvailable(0, 0) != minY {
		t.Error("heightmap")
	}
	if parsed.Sections[0].BlockCount != 256 {
		t.Errorf("floor section counts %d", parsed.Sections[0].BlockCount)
	}
	if len(parsed.BlockEntities) != 2 || parsed.BlockEntities[1].Tag == nil || parsed.BlockEntities[0].Tag != nil {
		t.Errorf("block entities %+v", parsed.BlockEntities)
	}
	for i := range parsed.Sections {
		x, y, z := parsed.Sections[i].Biomes.PosFromIndex(i * 255)
		blockY := minY + int32(i)*16 + int32(y)
		biome, ok := parsed.GetBiome(core.ChunkBlockPos{X: uint8(x), Y: blockY, Z: uint8(z)}, minY)
		if !ok || biome != data.Biome(i) {
			t.Fatalf("biome in section %d = %d", i, biome)
		}
	}

	short := ChunkData{Buffer: sections.B[:len(sections.B)-1]}
	if _, err := ReadChunkFromData(short, height, minY, BiomeStrategy(0)); err == nil {
		t.Error("a truncated sections buffer reads")
	}
	bad := heightmapDataOf(t, core.WorldSurface, 3)
	if c := ReadChunk(buf.NewReader(sections.B), height, minY, []HeightmapData{bad}, BiomeStrategy(0)); c.Heightmaps[0].FirstAvailable(0, 0) != minY {
		t.Error("a heightmap of the wrong length is kept empty")
	}
}

func heightmapDataOf(t *testing.T, kind core.HeightmapKind, longs int) HeightmapData {
	t.Helper()
	data := make([]uint64, longs)
	for i := range data {
		data[i] = ^uint64(0)
	}
	return HeightmapData{Kind: kind, Data: data}
}

func TestHeightmapUpdate(t *testing.T) {
	const minY = -64
	chunk := NewChunk()
	h, ok := NewHeightmap(core.MotionBlockingNoLeaves, 384, minY, make([]uint64, BitStorageLength(9, 256)))
	if !ok {
		t.Fatal("heightmap length")
	}
	chunk.Heightmaps = []Heightmap{h}
	other, _ := NewHeightmap(core.WorldSurface, 384, minY, nil)
	chunk.Heightmaps = append(chunk.Heightmaps, other)
	stone := block.Default(registry.BlockKindStone)
	leaves := block.Default(registry.BlockKindOakLeaves)
	set := func(y int32, s block.State) { chunk.SetBlockState(core.ChunkBlockPos{X: 2, Y: y, Z: 3}, s, minY) }
	get := func(kind core.HeightmapKind) int32 {
		h, _ := chunk.Heightmap(kind)
		return h.FirstAvailable(2, 3)
	}

	set(10, stone)
	set(20, leaves)
	if get(core.MotionBlockingNoLeaves) != 11 || get(core.WorldSurface) != 21 {
		t.Fatalf("after placing: %d %d", get(core.MotionBlockingNoLeaves), get(core.WorldSurface))
	}
	set(20, 0)
	if get(core.WorldSurface) != 11 {
		t.Fatalf("removing the top scans down: %d", get(core.WorldSurface))
	}
	set(10, 0)
	if get(core.WorldSurface) != minY || get(core.MotionBlockingNoLeaves) != minY {
		t.Fatal("an empty column is at min_y")
	}
	waterlogged, _ := block.Default(registry.BlockKindOakSlab).WithBool(block.PropWaterlogged, true)
	if !IsHeightmapOpaque(core.MotionBlocking, waterlogged) || IsHeightmapOpaque(core.MotionBlockingNoLeaves, leaves) ||
		!IsHeightmapOpaque(core.MotionBlocking, leaves) || IsHeightmapOpaque(core.WorldSurface, 0) {
		t.Error("opacity")
	}
	h2, _ := chunk.Heightmap(core.WorldSurface)
	n := 0
	for pos := range h2.HighestTakenAll() {
		if pos.Y != minY-1 {
			t.Fatalf("column %v", pos)
		}
		n++
	}
	if n != 256 {
		t.Fatal("256 columns")
	}
}

func TestCalculateChunkStorageRange(t *testing.T) {
	if CalculateChunkStorageRange(0) != 5 || CalculateChunkStorageRange(10) != 13 {
		t.Error("range")
	}
}
