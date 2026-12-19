package core

import (
	"bytes"
	"errors"
	"math"
	"testing"

	"azaleajs/internal/buf"
)

func TestBitset(t *testing.T) {
	s := NewBitSet(64)
	if s.Index(0) || s.Index(1) || s.Index(2) {
		t.Fatal("new bitset has bits")
	}
	s.Set(1)
	if s.Index(0) || !s.Index(1) || s.Index(2) {
		t.Fatal("set")
	}
}

func TestBitsetClear(t *testing.T) {
	s := NewBitSet(128)
	for _, i := range []int{62, 63, 64, 65, 66} {
		s.Set(i)
	}
	s.Clear(63, 65)
	if !s.Index(62) || s.Index(63) || s.Index(64) || !s.Index(65) || !s.Index(66) {
		t.Fatal(s.Ones())
	}
}

func TestBitsetClear2(t *testing.T) {
	s := NewBitSet(128)
	for _, i := range []int{64, 65, 66, 67, 68} {
		s.Set(i)
	}
	s.Clear(65, 67)
	if !s.Index(64) || s.Index(65) || s.Index(66) || !s.Index(67) || !s.Index(68) {
		t.Fatal(s.Ones())
	}
}

func TestBitsetMore(t *testing.T) {
	s := NewBitSet(130)
	if s.Len() != 192 {
		t.Fatalf("len %d", s.Len())
	}
	for i := range 70 {
		s.Set(i)
	}
	if s.NextClearBit(3) != 70 || s.NextClearBit(500) != 500 {
		t.Fatal("next clear bit")
	}
	s.Clear(0, 1000)
	if len(s.Ones()) != 0 {
		t.Fatal("clearing past the end clears to the end")
	}
	full := BitSetFromWords([]uint64{^uint64(0)})
	if full.NextClearBit(0) != 64 {
		t.Fatal("a full set's next clear bit is its length")
	}
	if _, ok := s.Get(192); ok {
		t.Fatal("get past the end")
	}
	if b := BitSetFromBytes([]byte{1, 0, 0, 0, 0, 0, 0, 0, 2}); !b.Index(0) || !b.Index(65) || len(b.Ones()) != 2 {
		t.Fatal("from bytes")
	}
	w := &buf.Writer{}
	WriteBitSet(w, BitSetFromWords([]uint64{5}))
	if !bytes.Equal(w.B, []byte{1, 0, 0, 0, 0, 0, 0, 0, 5}) {
		t.Fatalf("% x", w.B)
	}
	if got := ReadBitSet(buf.NewReader(w.B)); !got.Equal(BitSetFromWords([]uint64{5})) {
		t.Fatal("read")
	}
}

func TestFixedBitSet(t *testing.T) {
	s := NewFixedBitSet(20)
	if s.ByteLen() != 3 {
		t.Fatal("byte len")
	}
	s.Set(0)
	s.Set(9)
	s.SetTo(19, true)
	s.SetTo(0, false)
	w := &buf.Writer{}
	WriteFixedBitSet(w, s)
	if !bytes.Equal(w.B, []byte{0, 2, 8}) {
		t.Fatalf("% x", w.B)
	}
	if got := ReadFixedBitSet(buf.NewReader(w.B), 20); !got.Equal(s) || !got.Index(9) || got.Index(0) {
		t.Fatal("read")
	}
	v := NewFixedBitSet(32)
	v.Set(0)
	w = &buf.Writer{}
	WriteFixedBitSetVar(w, v)
	if !bytes.Equal(w.B, []byte{0x80, 0x80, 0x80, 0x08}) {
		t.Fatalf("var % x", w.B)
	}
	if !ReadFixedBitSetVar(buf.NewReader(w.B)).Equal(v) {
		t.Fatal("read var")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("setting past the size must panic")
		}
	}()
	s.Set(20)
}

func TestDifficultyFromName(t *testing.T) {
	for name, want := range map[string]Difficulty{"peaceful": Peaceful, "easy": Easy, "normal": Normal, "hard": Hard} {
		if got, err := DifficultyFromName(name); err != nil || got != want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	var invalid *InvalidDifficultyError
	if _, err := DifficultyFromName("invalid"); !errors.As(err, &invalid) {
		t.Error("invalid")
	}
}

func TestDifficultyID(t *testing.T) {
	if Peaceful.ID() != 0 || Easy.ID() != 1 || Normal.ID() != 2 || Hard.ID() != 3 {
		t.Fatal("ids")
	}
	if DifficultyByID(6) != Normal {
		t.Fatal("ids wrap")
	}
}

func TestDifficultyName(t *testing.T) {
	if Peaceful.Name() != "peaceful" || Easy.Name() != "easy" || Normal.Name() != "normal" || Hard.Name() != "hard" {
		t.Fatal("names")
	}
}

func TestGcd(t *testing.T) {
	for _, c := range [][3]uint32{{0, 0, 0}, {1, 1, 1}, {0, 1, 1}, {1, 0, 1}, {12, 8, 4}, {8, 12, 4}, {12, 9, 3}, {9, 12, 3}, {12, 7, 1}, {7, 12, 1}} {
		if got := Gcd(c[0], c[1]); got != c[2] {
			t.Errorf("gcd(%d, %d) = %d", c[0], c[1], got)
		}
	}
	if Lcm(4, 6) != 12 {
		t.Error("lcm")
	}
}

func TestSin(t *testing.T) {
	const pi = float32(math.Pi)
	for _, x := range []float32{0, pi / 2, pi, pi * 2, pi * 3 / 2, -pi / 2, -pi, -pi * 2, -pi * 3 / 2} {
		if a, b := Sin(x), float32(math.Sin(float64(x))); math.Abs(float64(a-b)) >= 0.01 {
			t.Errorf("sin(%v) failed, %v != %v", x, a, b)
		}
		if a, b := Cos(x), float32(math.Cos(float64(x))); math.Abs(float64(a-b)) >= 0.01 {
			t.Errorf("cos(%v) failed, %v != %v", x, a, b)
		}
	}
	if Sin(float32(math.NaN())) != 0 {
		t.Error("sin of NaN reads entry 0")
	}
}

func TestMathHelpers(t *testing.T) {
	if CeilLog2(0) != 0 || CeilLog2(1) != 0 || CeilLog2(2) != 1 || CeilLog2(5) != 3 || CeilLog2(8) != 3 {
		t.Error("ceil log2")
	}
	if got := BinarySearch(0, 100, func(v int) bool { return v*v >= 50 }); got != 8 {
		t.Errorf("binary search %d", got)
	}
	if Fract(-1.25) != 0.75 || Fract(2.5) != 0.5 {
		t.Error("fract")
	}
	if CeilLong(1.0) != 1 || CeilLong(1.1) != 2 || CeilLong(-1.1) != -1 {
		t.Error("ceil long")
	}
	if Sign(-3) != -1 || Sign(0) != 0 || SignAsInt(2) != 1 || SignAsInt(math.NaN()) != 0 {
		t.Error("sign")
	}
	if GetSeed(BlockPos{}) != 0 || GetSeed(BlockPos{1, 0, 0}) == GetSeed(BlockPos{0, 0, 1}) {
		t.Error("seed")
	}
}

func TestIdentifiers(t *testing.T) {
	for _, c := range []struct{ in, namespace, path, text string }{
		{"abcdef:ghijkl", "abcdef", "ghijkl", "abcdef:ghijkl"},
		{"azalea", "minecraft", "azalea", "minecraft:azalea"},
		{":azalea", "minecraft", "azalea", "minecraft:azalea"},
		{"azalea:", "azalea", "", "azalea:"},
		{":a:b", "minecraft", "a:b", "minecraft:a:b"},
		{"#minecraft:logs", "#minecraft", "logs", "#minecraft:logs"},
	} {
		id := NewIdentifier(c.in)
		if id.Namespace() != c.namespace || id.Path() != c.path || id.String() != c.text {
			t.Errorf("%q: %q %q %q", c.in, id.Namespace(), id.Path(), id)
		}
	}
	if NewIdentifier("minecraft:stone") != NewIdentifier("stone") || !NewIdentifier("minecraft:stone").Is("stone") {
		t.Error("the minecraft namespace is the default")
	}
	if (Identifier{}).String() != "minecraft:" {
		t.Error("zero identifier")
	}
}

func TestIdentifierWire(t *testing.T) {
	w := &buf.Writer{}
	WriteIdentifier(w, NewIdentifier("dirt"))
	if string(w.B[1:]) != "minecraft:dirt" {
		t.Fatalf("%q", w.B)
	}
	if got := ReadIdentifier(buf.NewReader(w.B)); got != NewIdentifier("minecraft:dirt") {
		t.Fatalf("got %v", got)
	}
}

func TestIdentifierValidation(t *testing.T) {
	for _, ok := range []string{"stone", "minecraft:stone", "my_mod:blocks/oak-log.v2", ":stone", "a:", "0.9:x"} {
		if _, err := ParseIdentifier(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"Stone", "minecraft:Stone", "my mod:x", "a/b:c", "#minecraft:logs", "minecraft:x:y", "é:x", "x:é"} {
		if _, err := ParseIdentifier(bad); err == nil {
			t.Errorf("%q must not parse", bad)
		}
	}
	if !IsValidPath("a/b.c-d_e") || IsValidNamespace("a/b") {
		t.Error("namespaces have no slash")
	}
	id, _ := ParseIdentifier(":stone")
	if id != MinecraftID("stone") {
		t.Error("a leading colon is the default namespace")
	}
}

func TestGameModeWire(t *testing.T) {
	w := &buf.Writer{}
	WriteGameMode(w, Spectator)
	w.VarInt(7)
	w.VarInt(300)
	r := buf.NewReader(w.B)
	if ReadGameMode(r) != Spectator || ReadGameMode(r) != Survival || ReadGameMode(r) != Survival || r.Done() != nil {
		t.Fatal("unknown game modes read as survival")
	}
	w = &buf.Writer{}
	WriteOptionalGameMode(w, OptionalGameMode{})
	WriteOptionalGameMode(w, SomeGameMode(Creative))
	r = buf.NewReader(w.B)
	if m := ReadOptionalGameMode(r); m.Valid {
		t.Fatal("none")
	}
	if m := ReadOptionalGameMode(r); !m.Valid || m.Mode != Creative {
		t.Fatal("creative")
	}
	if r := buf.NewReader([]byte{9}); ReadOptionalGameMode(r).Valid || r.Err() == nil {
		t.Fatal("an unknown optional game mode is an error")
	}
	if Adventure.ShortNameKey() != "selectWorld.gameMode.adventure" || !Spectator.IsBlockPlacingRestricted() || Creative.IsBlockPlacingRestricted() {
		t.Fatal("names")
	}
}

func TestEnumsWire(t *testing.T) {
	w := &buf.Writer{}
	WriteHeightmapKind(w, MotionBlocking)
	WriteSoundSource(w, SoundPlayers)
	WriteAttributeModifierOperation(w, AddMultipliedTotal)
	WriteObjectiveCriteria(w, ObjectiveHearts)
	WriteDifficulty(w, Hard)
	if !bytes.Equal(w.B, []byte{4, 7, 2, 1, 3}) {
		t.Fatalf("% x", w.B)
	}
	r := buf.NewReader(w.B)
	if ReadHeightmapKind(r) != MotionBlocking || ReadSoundSource(r) != SoundPlayers || ReadAttributeModifierOperation(r) != AddMultipliedTotal || ReadObjectiveCriteria(r) != ObjectiveHearts || ReadDifficulty(r) != Hard {
		t.Fatal("read")
	}
	if k, ok := ParseHeightmapKind("MOTION_BLOCKING_NO_LEAVES"); !ok || k.String() != "MOTION_BLOCKING_NO_LEAVES" {
		t.Fatal("heightmap names")
	}
	if o, ok := ParseAttributeModifierOperation("add_multiplied_base"); !ok || o != AddMultipliedBase {
		t.Fatal("operation names")
	}
}

func TestEntityIDs(t *testing.T) {
	w := &buf.Writer{}
	WriteOptionalEntityID(w, OptionalEntityID{})
	WriteOptionalEntityID(w, SomeEntityID(41))
	WriteMinecraftEntityIDVar(w, 300)
	WriteMinecraftEntityID(w, -2)
	r := buf.NewReader(w.B)
	if ReadOptionalEntityID(r).Valid || ReadOptionalEntityID(r) != SomeEntityID(41) || ReadMinecraftEntityIDVar(r) != 300 || ReadMinecraftEntityID(r) != -2 || r.Done() != nil {
		t.Fatal("entity ids")
	}
	if w.B[1] != 42 {
		t.Fatal("an optional entity id is the id plus one")
	}
}

func TestFilterableAndCustomSound(t *testing.T) {
	filtered := "***"
	f := Filterable[string]{Raw: "hello", Filtered: &filtered}
	w := &buf.Writer{}
	WriteFilterable(w, f, (*buf.Writer).Text)
	g := ReadFilterable(buf.NewReader(w.B), (*buf.Reader).Text)
	if g.Raw != "hello" || g.Filtered == nil || *g.Filtered != "***" {
		t.Fatal("filterable")
	}
	r := float32(16)
	s := CustomSound{SoundID: NewIdentifier("minecraft:asfasdfsdfg"), Range: &r}
	w = &buf.Writer{}
	WriteCustomSound(w, s)
	got := ReadCustomSound(buf.NewReader(w.B))
	if got.SoundID != s.SoundID || got.Range == nil || *got.Range != 16 {
		t.Fatal("custom sound")
	}
}

func TestColors(t *testing.T) {
	c := NewRgbColor(0x12, 0x34, 0x56)
	if c != 0x123456 || c.Red() != 0x12 || c.Green() != 0x34 || c.Blue() != 0x56 {
		t.Fatal("rgb")
	}
	if RgbColorFromFloats(1, 0.5, 0) != NewRgbColor(255, 127, 0) {
		t.Fatal("rgb from floats truncates")
	}
	a := NewArgbColor(0x80, 1, 2, 3)
	w := &buf.Writer{}
	WriteArgbColor(w, a)
	if !bytes.Equal(w.B, []byte{0x80, 1, 2, 3}) || ReadArgbColor(buf.NewReader(w.B)).Alpha() != 0x80 {
		t.Fatal("argb")
	}
}

func TestLookDirection(t *testing.T) {
	if l := NewLookDirection(400, 100); l.XRot != 90 || l.YRot != 400 {
		t.Fatalf("clamp %v", l)
	}
	l := LookDirection{350, 0}.Update(LookDirection{10, 45})
	if math.Abs(float64(l.YRot-370)) > 0.15 || math.Abs(float64(l.XRot-45)) > 0.15 {
		t.Fatalf("update turns the short way round: %v", l)
	}
	if steps := float64(l.YRot-350) / 0.15; math.Abs(steps-math.Round(steps)) > 1e-3 {
		t.Fatalf("update moves in whole sensitivity steps: %v", l)
	}
	c := CompactLookDirection{YRot: -128, XRot: 64}.LookDirection()
	if c.YRot != -180 || c.XRot != 90 {
		t.Fatalf("compact %v", c)
	}
	if RotationToByte(-180) != -128 || RotationToByte(359) != -1 || RotationToByte(90) != 64 {
		t.Fatal("rotation to byte")
	}
	w := &buf.Writer{}
	WriteLookDirection(w, LookDirection{1, 2})
	WriteCompactLookDirection(w, CompactLookDirection{3, 4})
	r := buf.NewReader(w.B)
	if ReadLookDirection(r) != (LookDirection{1, 2}) || ReadCompactLookDirection(r) != (CompactLookDirection{3, 4}) || r.Done() != nil {
		t.Fatal("wire")
	}
}

func TestRelativeMovements(t *testing.T) {
	vanilla := []byte{0, 0, 1, 0x07}
	m := ReadRelativeMovements(buf.NewReader(vanilla))
	if !m.X || !m.Y || !m.Z || m.YRot || m.XRot || m.DeltaX || !m.RotateDelta {
		t.Fatalf("read %+v", m)
	}
	w := &buf.Writer{}
	WriteRelativeMovements(w, m)
	if !bytes.Equal(w.B, vanilla) {
		t.Fatalf("wrote % x", w.B)
	}
	change := PositionMoveRotation{Pos: Vec3{1, 2, 3}, Delta: Vec3{0, 0.5, 0}, LookDirection: LookDirection{90, 10}}
	pos, look, vel := RelativeMovements{X: true, YRot: true, DeltaY: true}.Apply(change, Vec3{10, 10, 10}, LookDirection{0, 0}, Vec3{1, 1, 1})
	if pos != (Vec3{11, 2, 3}) || look != (LookDirection{90, 10}) || vel != (Vec3{0, 1.5, 0}) {
		t.Fatalf("apply %v %v %v", pos, look, vel)
	}
	w = &buf.Writer{}
	WriteMoveFlags(w, MoveFlags{OnGround: true, HorizontalCollision: true})
	if w.B[0] != 3 || ReadMoveFlags(buf.NewReader(w.B)) != (MoveFlags{true, true}) {
		t.Fatal("move flags")
	}
}
