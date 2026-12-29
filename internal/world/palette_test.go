package world

import (
	"math/rand/v2"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/registry/data"
)

func TestResize0BitsTo1(t *testing.T) {
	c := NewPalettedContainer[block.State](BlockStateStrategy)
	if c.BitsPerEntry() != 0 || c.Get(0) != 0 || c.Kind() != SingleValue {
		t.Fatalf("new container: %d bits, %v, %v", c.BitsPerEntry(), c.Get(0), c.Kind())
	}
	c.Set(0, 1)
	if c.Get(0) != 1 || c.Kind() != Linear {
		t.Fatalf("after set: %v, %v", c.Get(0), c.Kind())
	}
}

// azalea grows a linear block palette through 1, 2 and 3 bits; the
// client keeps every linear block palette at 4 bits, so this port of
// test_resize_0_bits_to_5 expects 0, then 4, then 5.
func TestResize0BitsTo5(t *testing.T) {
	c := NewPalettedContainer[block.State](BlockStateStrategy)
	c.Set(0, 0)
	if c.BitsPerEntry() != 0 {
		t.Fatalf("0: %d bits", c.BitsPerEntry())
	}
	for v := 1; v <= 15; v++ {
		c.Set(v, block.State(v))
		if c.BitsPerEntry() != 4 || c.Kind() != Linear {
			t.Fatalf("%d: %d bits %v", v, c.BitsPerEntry(), c.Kind())
		}
	}
	c.Set(16, 16)
	if c.BitsPerEntry() != 5 || c.Kind() != Hashmap {
		t.Fatalf("16: %d bits %v", c.BitsPerEntry(), c.Kind())
	}
	for v := range 17 {
		if got := c.Get(v); got != block.State(v) {
			t.Fatalf("Get(%d) = %d after resizes", v, got)
		}
	}
}

func TestCoordsFromIndex(t *testing.T) {
	c := NewPalettedContainer[block.State](BlockStateStrategy)
	for x := range 16 {
		for y := range 16 {
			for z := range 16 {
				gx, gy, gz := c.PosFromIndex(c.IndexFromPos(x, y, z))
				if gx != x || gy != y || gz != z {
					t.Fatalf("%d %d %d -> %d %d %d", x, y, z, gx, gy, gz)
				}
			}
		}
	}
	b := NewPalettedContainer[data.Biome](BiomeStrategy(0))
	if b.IndexFromPos(1, 2, 3) != (2*16+3)*16+1 {
		t.Error("biome index is y, z, x at 4 bits each, one biome a block")
	}
}

func TestBlockStateThresholds(t *testing.T) {
	c := NewPalettedContainer[block.State](BlockStateStrategy)
	wantBits := func(distinct int) (int, PaletteKind) {
		switch {
		case distinct == 1:
			return 0, SingleValue
		case distinct <= 16:
			return 4, Linear
		case distinct <= 256:
			bits := 5
			for 1<<bits < distinct {
				bits++
			}
			return bits, Hashmap
		}
		return 16, Global
	}
	for i := 1; i < 600; i++ {
		c.Set(i, block.State(i*37))
		bits, kind := wantBits(i + 1)
		if c.BitsPerEntry() != bits || c.Kind() != kind {
			t.Fatalf("%d distinct: %d bits %v, want %d %v", i+1, c.BitsPerEntry(), c.Kind(), bits, kind)
		}
	}
	for i := 1; i < 600; i++ {
		if c.Get(i) != block.State(i*37) || c.Get(0) != 0 {
			t.Fatalf("value %d lost across upgrades", i)
		}
	}
}

func TestBiomeThresholds(t *testing.T) {
	for _, tc := range []struct{ registry int }{{68}, {0}} {
		c := NewPalettedContainer[data.Biome](BiomeStrategy(tc.registry))
		steps := []struct {
			bits int
			kind PaletteKind
		}{{1, Linear}, {2, Linear}, {2, Linear}, {3, Linear}, {3, Linear}, {3, Linear}, {3, Linear}, {4, Linear}, {4, Linear},
			{4, Linear}, {4, Linear}, {4, Linear}, {4, Linear}, {4, Linear}, {4, Linear}, {5, Hashmap}}
		for i, step := range steps {
			value := data.Biome(i+1) * 5
			c.Set(i+1, value)
			if c.BitsPerEntry() != step.bits || c.Kind() != step.kind {
				t.Fatalf("registry %d, %d distinct: %d bits %v, want %d %v", tc.registry, i+2, c.BitsPerEntry(), c.Kind(), step.bits, step.kind)
			}
		}
		for i := range steps {
			if c.Get(i+1) != data.Biome(i+1)*5 {
				t.Fatalf("biome %d lost", i+1)
			}
		}
	}
}

func roundTripContainer[T ~uint32](t *testing.T, c PalettedContainer[T], strategy Strategy) {
	t.Helper()
	var w buf.Writer
	c.Write(&w)
	r := buf.NewReader(w.B)
	back := ReadPalettedContainer[T](r, strategy)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	var again buf.Writer
	back.Write(&again)
	if string(again.B) != string(w.B) {
		t.Fatal("wire form does not round-trip")
	}
	for i := range strategy.Entries() {
		if back.Get(i) != c.Get(i) {
			t.Fatalf("value %d differs", i)
		}
	}
}

func TestPalettedContainerWireForms(t *testing.T) {
	single := NewSingleValueContainer[block.State](BlockStateStrategy, 1)
	var w buf.Writer
	single.Write(&w)
	if string(w.B) != "\x00\x01" {
		t.Fatalf("single value: % x, want a bits byte and a VarInt with no data array", w.B)
	}
	roundTripContainer(t, single, BlockStateStrategy)

	linear := NewPalettedContainer[block.State](BlockStateStrategy)
	linear.Set(5, 9)
	w = buf.Writer{}
	linear.Write(&w)
	if w.B[0] != 4 || w.B[1] != 2 || len(w.B) != 1+1+2+256*8 {
		t.Fatalf("linear: bits %d, palette %d, %d bytes", w.B[0], w.B[1], len(w.B))
	}
	roundTripContainer(t, linear, BlockStateStrategy)

	global := NewPalettedContainer[block.State](BlockStateStrategy)
	for i := range 4096 {
		global.Set(i, block.State(i*7%block.StateCount))
	}
	w = buf.Writer{}
	global.Write(&w)
	if w.B[0] != 16 || len(w.B) != 1+1024*8 {
		t.Fatalf("global: bits %d, %d bytes", w.B[0], len(w.B))
	}
	roundTripContainer(t, global, BlockStateStrategy)

	biomes := NewPalettedContainer[data.Biome](BiomeStrategy(67))
	biomes.Set(3, 2)
	roundTripContainer(t, biomes, BiomeStrategy(67))
}

func TestReadSizesStorageByMemoryBits(t *testing.T) {
	var w buf.Writer
	w.U8(2)
	w.Length(1)
	w.VarU32(1)
	for range 256 {
		w.U64(0)
	}
	r := buf.NewReader(w.B)
	c := ReadPalettedContainer[block.State](r, BlockStateStrategy)
	if err := r.Done(); err != nil || c.BitsPerEntry() != 4 || c.Kind() != Linear {
		t.Fatalf("a 2-bit block palette reads as 4 bits: %v, %d bits", err, c.BitsPerEntry())
	}

	w = buf.Writer{}
	w.U8(15)
	for range 1024 {
		w.U64(0)
	}
	r = buf.NewReader(w.B)
	c = ReadPalettedContainer[block.State](r, BlockStateStrategy)
	if err := r.Done(); err != nil || c.BitsPerEntry() != 16 || c.Kind() != Global {
		t.Fatalf("a global palette reads at the registry's 16 bits: %v, %d bits", err, c.BitsPerEntry())
	}
}

func TestReadRejectsMalformed(t *testing.T) {
	cases := map[string]func(*buf.Writer){
		"linear palette over 16": func(w *buf.Writer) {
			w.U8(4)
			w.Length(17)
			for range 17 {
				w.VarU32(1)
			}
		},
		"palette state past the registry": func(w *buf.Writer) {
			w.U8(0)
			w.VarU32(block.StateCount)
		},
		"global state past the registry": func(w *buf.Writer) {
			w.U8(16)
			w.U64(0xffff)
			for range 1023 {
				w.U64(0)
			}
		},
		"truncated data": func(w *buf.Writer) {
			w.U8(4)
			w.Length(1)
			w.VarU32(0)
			w.U64(0)
		},
	}
	for name, write := range cases {
		var w buf.Writer
		write(&w)
		r := buf.NewReader(w.B)
		ReadPalettedContainer[block.State](r, BlockStateStrategy)
		if r.Err() == nil {
			t.Errorf("%s: read without error", name)
		}
	}
}

func TestMaybeHasAndClone(t *testing.T) {
	c := NewPalettedContainer[block.State](BlockStateStrategy)
	c.Set(1, 5)
	if !c.MaybeHas(func(s block.State) bool { return s == 5 }) || c.MaybeHas(func(s block.State) bool { return s == 6 }) {
		t.Error("MaybeHas looks at the palette")
	}
	clone := c.Clone()
	clone.Set(1, 6)
	if c.Get(1) != 5 || clone.Get(1) != 6 {
		t.Error("Clone shares memory")
	}
}

func TestGetRunMatchesGet(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 9))
	for _, distinct := range []int{1, 2, 15, 16, 17, 40, 100, 250, 400} {
		c := NewPalettedContainer[block.State](BlockStateStrategy)
		for i := range 4096 {
			c.Set(i, block.State(rng.IntN(distinct)))
		}
		for range 2000 {
			index := rng.IntN(4097)
			got := make([]block.State, rng.IntN(min(40, 4097-index)))
			c.GetRun(index, got)
			for i, value := range got {
				if want := c.Get(index + i); value != want {
					t.Fatalf("%d bits: entry %d is %d, want %d", c.BitsPerEntry(), index+i, value, want)
				}
			}
		}
	}
}
