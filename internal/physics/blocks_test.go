package physics

import (
	"bufio"
	"compress/gzip"
	"os"
	"strconv"
	"strings"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
)

type dumpedShape struct {
	cube   bool
	coords [3][]float64
	boxes  [][6]float64
}

type dumpedState struct {
	collision, outline int
	full, empty        bool
	fluidKind          string
	fluidAmount        uint8
	blocksMotion       bool
	friction, jump     float32
	probes             map[string]int
}

func parseFloats(t *testing.T, s string) []float64 {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]float64, len(parts))
	for i, p := range parts {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			t.Fatalf("bad float %q: %v", p, err)
		}
		out[i] = f
	}
	return out
}

func readBlockDump(t *testing.T) ([]dumpedShape, []dumpedState) {
	t.Helper()
	f, err := os.Open("testdata/azalea_blocks.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var shapes []dumpedShape
	var states []dumpedState
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch line[0] {
		case 'H':
			head, tail, _ := strings.Cut(line, " |")
			fields := strings.Fields(head)
			var s dumpedShape
			s.cube = fields[2] == "C"
			for a := range 3 {
				s.coords[a] = parseFloats(t, fields[3+a])
			}
			for _, b := range strings.Fields(tail) {
				v := parseFloats(t, b)
				s.boxes = append(s.boxes, [6]float64(v))
			}
			shapes = append(shapes, s)
		case 'S':
			fields := strings.Fields(line)
			atoi := func(s string) int {
				v, err := strconv.Atoi(s)
				if err != nil {
					t.Fatalf("bad int %q", s)
				}
				return v
			}
			f32 := func(s string) float32 {
				v, err := strconv.ParseFloat(s, 32)
				if err != nil {
					t.Fatalf("bad float %q", s)
				}
				return float32(v)
			}
			st := dumpedState{
				collision:    atoi(fields[2]),
				outline:      atoi(fields[3]),
				full:         fields[4] == "1",
				empty:        fields[5] == "1",
				fluidKind:    fields[6],
				fluidAmount:  uint8(atoi(fields[7])),
				blocksMotion: fields[8] == "1",
				friction:     f32(fields[9]),
				jump:         f32(fields[10]),
				probes:       map[string]int{},
			}
			for _, p := range fields[12:] {
				k, v, _ := strings.Cut(p, "=")
				st.probes[k] = atoi(v)
			}
			if atoi(fields[1]) != len(states) {
				t.Fatalf("state lines out of order at %s", fields[1])
			}
			states = append(states, st)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return shapes, states
}

func sameShape(want dumpedShape, got *VoxelShape) bool {
	if want.cube != got.IsCube() {
		return false
	}
	for a := range 3 {
		c := got.Coords(core.Axis(a))
		if len(c) != len(want.coords[a]) {
			return false
		}
		for i := range c {
			if c[i] != want.coords[a][i] {
				return false
			}
		}
	}
	boxes := got.ToAABBs()
	if len(boxes) != len(want.boxes) {
		return false
	}
	for i, b := range boxes {
		if [6]float64{b.Min.X, b.Min.Y, b.Min.Z, b.Max.X, b.Max.Y, b.Max.Z} != want.boxes[i] {
			return false
		}
	}
	return true
}

var fluidKindNames = map[FluidKind]string{FluidEmpty: "Empty", FluidWater: "Water", FluidLava: "Lava"}

// TestBlocksMatchAzalea checks every block state's shapes, offset shapes,
// fluid and friction against a dump from azalea itself.
func TestBlocksMatchAzalea(t *testing.T) {
	shapes, states := readBlockDump(t)
	if len(states) != int(block.StateCount) {
		t.Fatalf("azalea has %d states, block has %d", len(states), block.StateCount)
	}
	probes := map[string]core.BlockPos{"0": {X: 5, Y: 7, Z: -9}, "1": {X: -123, Y: 64, Z: 77}}
	failures := 0
	fail := func(format string, args ...any) {
		failures++
		if failures <= 20 {
			t.Errorf(format, args...)
		}
	}
	for id, want := range states {
		s := block.State(id)
		if !sameShape(shapes[want.collision], BaseCollisionShape(s)) {
			fail("%v: collision shape differs from azalea's shape %d", s, want.collision)
		}
		if !sameShape(shapes[want.outline], BaseOutlineShape(s)) {
			fail("%v: outline shape differs from azalea's shape %d", s, want.outline)
		}
		if s.IsCollisionFull() != want.full || s.IsCollisionEmpty() != want.empty {
			fail("%v: full/empty %v/%v, azalea %v/%v", s, s.IsCollisionFull(), s.IsCollisionEmpty(), want.full, want.empty)
		}
		fluid := FluidOf(s)
		if fluidKindNames[fluid.Kind] != want.fluidKind || fluid.Amount != want.fluidAmount {
			fail("%v: fluid %v, azalea %s %d", s, fluid, want.fluidKind, want.fluidAmount)
		}
		if LegacyBlocksMotion(s) != want.blocksMotion {
			fail("%v: blocks motion %v, azalea %v", s, LegacyBlocksMotion(s), want.blocksMotion)
		}
		b := s.Behavior()
		if b.Friction != want.friction || jumpFactorOf(s) != want.jump {
			fail("%v: friction/jump %v/%v, azalea %v/%v", s, b.Friction, jumpFactorOf(s), want.friction, want.jump)
		}
		for i, pos := range probes {
			wantCollision, wantOutline := want.collision, want.outline
			if v, ok := want.probes["c"+i]; ok {
				wantCollision = v
			}
			if v, ok := want.probes["o"+i]; ok {
				wantOutline = v
			}
			if !sameShape(shapes[wantCollision], CollisionShape(s, pos)) {
				fail("%v at %v: collision shape differs from azalea's shape %d", s, pos, wantCollision)
			}
			if !sameShape(shapes[wantOutline], OutlineShape(s, pos)) {
				fail("%v at %v: outline shape differs from azalea's shape %d", s, pos, wantOutline)
			}
		}
	}
	if failures > 0 {
		t.Fatalf("%d differences from azalea", failures)
	}
}
