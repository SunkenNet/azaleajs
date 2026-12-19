package entity

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/particle"
	"azaleajs/internal/registry"
)

func ptr[T any](v T) *T { return &v }

func sampleValues() []DataValue {
	text := chat.FormattedText(chat.Text("name"))
	dust := particle.Particle{Kind: registry.ParticleKindDust, Data: particle.DustParticle{Color: 0xff0000, Scale: 1}}
	return []DataValue{
		ByteValue(0x81),
		IntValue(-300),
		LongValue(1 << 40),
		FloatValue(1.5),
		StringValue("hello"),
		FormattedTextValue{text},
		OptionalFormattedTextValue{&text},
		ItemStackValue{item.NewItemStack(registry.ItemKindDiamond, 5)},
		BooleanValue(true),
		Rotations{1, 2, 3},
		BlockPosValue{X: -1, Y: 64, Z: 7},
		OptionalBlockPosValue{&core.BlockPos{X: 3, Y: 4, Z: 5}},
		DirectionValue(core.Direction(2)),
		OptionalLivingEntityReferenceValue{&core.UUID{9, 8, 7}},
		BlockStateValue(block.Default(registry.BlockKindStone)),
		OptionalBlockStateValue(0),
		ParticleValue{dust},
		ParticlesValue{dust, {Kind: registry.ParticleKindFlame}},
		VillagerData{Kind: registry.VillagerKindPlains, Profession: 3, Level: 4},
		OptionalUnsignedInt{ptr[uint32](0)},
		PoseCrouching,
		CatVariantValue(1),
		CatSoundVariantValue(2),
		CowVariantValue(3),
		CowSoundVariantValue(4),
		WolfVariantValue(5),
		WolfSoundVariantValue(6),
		FrogVariantValue(7),
		PigVariantValue(8),
		PigSoundVariantValue(9),
		ChickenVariantValue(10),
		ChickenSoundVariantValue(11),
		ZombieNautilusVariantValue(12),
		OptionalGlobalPosValue{&core.GlobalPos{Dimension: core.NewIdentifier("overworld"), Pos: core.BlockPos{X: 1}}},
		PaintingVariantValue(13),
		SnifferDigging,
		ArmadilloScared,
		CopperGolemDroppingNoItem,
		WeatheringCopperOxidized,
		Vector3Value{X: 0.5, Y: 1, Z: -2},
		Quaternion{0, 0, 0, 1},
		ResolvableProfileValue{item.Profile{Partial: item.PartialProfile{Name: ptr("Alex")}}},
		ArmLeft,
		DyeColorValue(item.DyeRed),
	}
}

// snake turns a Go type name like OptionalBlockPosValue into
// optional_block_pos.
func snake(name string) string {
	name = strings.TrimSuffix(name, "Value")
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

var serializerNameExceptions = map[string]string{
	"formatted_text":          "component",
	"optional_formatted_text": "optional_component",
	"resolvable_profile":      "resolvable_profile",
}

// TestSerializersMatchRegistry checks that each value type's serializer id,
// which comes from azalea's EntityDataValue order, names the same type as
// the game's serializer registry that cmd/gen extracted.
func TestSerializersMatchRegistry(t *testing.T) {
	samples := sampleValues()
	if len(samples) != len(dataReaders) {
		t.Fatalf("%d samples, %d serializers", len(samples), len(dataReaders))
	}
	for i, v := range samples {
		s := v.Serializer()
		if int(s) != i {
			t.Errorf("sample %d (%T) has serializer %d", i, v, s)
		}
		if !s.Valid() {
			t.Errorf("%T: serializer %d not in the registry", v, s)
			continue
		}
		name := snake(reflect.TypeOf(v).Name())
		if alias, ok := serializerNameExceptions[name]; ok {
			name = alias
		}
		if name != s.String() {
			switch {
			case strings.HasSuffix(s.String(), name), strings.HasSuffix(name, s.String()):
			default:
				t.Errorf("%T is serializer %d, which the registry calls %q", v, s, s.String())
			}
		}
	}
	if registry.DataSerializer(len(dataReaders)).Valid() {
		t.Errorf("the registry has more serializers than the %d here", len(dataReaders))
	}
}

func TestMetadataItemsEverySerializer(t *testing.T) {
	var items MetadataItems
	for i, v := range sampleValues() {
		items = append(items, DataItem{Index: uint8(i * 3), Value: v})
	}
	w := &buf.Writer{}
	WriteMetadataItems(w, items)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	if w.B[len(w.B)-1] != 0xff {
		t.Fatal("no terminator")
	}
	r := buf.NewReader(w.B)
	back := ReadMetadataItems(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	if len(back) != len(items) {
		t.Fatalf("read %d items, want %d", len(back), len(items))
	}
	for i := range items {
		if back[i].Index != items[i].Index || reflect.TypeOf(back[i].Value) != reflect.TypeOf(items[i].Value) {
			t.Errorf("item %d read back as %+v", i, back[i])
		}
	}
	w2 := &buf.Writer{}
	WriteMetadataItems(w2, back)
	if !bytes.Equal(w.B, w2.B) {
		t.Fatal("rewritten bytes differ")
	}
	if v, ok := back.Get(3); !ok || v != IntValue(-300) {
		t.Fatalf("index 3 is %v", v)
	}
}

func TestMetadataBytes(t *testing.T) {
	w := &buf.Writer{}
	WriteMetadataItems(w, MetadataItems{{0, ByteValue(0x20)}, {2, OptionalUnsignedInt{}}, {7, BooleanValue(true)}})
	want := []byte{0, 0, 0x20, 2, 19, 0, 7, 8, 1, 0xff}
	if !bytes.Equal(w.B, want) {
		t.Fatalf("wrote %x, want %x", w.B, want)
	}
	w = &buf.Writer{}
	WriteMetadataItems(w, nil)
	if !bytes.Equal(w.B, []byte{0xff}) {
		t.Fatalf("empty wrote %x", w.B)
	}
	w = &buf.Writer{}
	WriteMetadataItems(w, MetadataItems{{0xff, ByteValue(0)}})
	if w.Err() == nil {
		t.Fatal("index 0xff written")
	}
}

func TestMetadataMalformed(t *testing.T) {
	r := buf.NewReader([]byte{4, 100, 9, 0xff})
	items := ReadMetadataItems(r)
	if err := r.Done(); err != nil || len(items) != 1 || items[0].Value != ByteValue(9) {
		t.Fatalf("unknown serializer read as %+v, %v", items, r.Err())
	}
	full := &buf.Writer{}
	var items2 MetadataItems
	for i, v := range sampleValues() {
		items2 = append(items2, DataItem{Index: uint8(i), Value: v})
	}
	WriteMetadataItems(full, items2)
	for cut := range len(full.B) {
		r := buf.NewReader(full.B[:cut])
		ReadMetadataItems(r)
		if r.Err() == nil {
			t.Fatalf("truncated to %d of %d bytes read without error", cut, len(full.B))
		}
	}
	r = buf.NewReader([]byte{0, byte(registry.DataSerializerBlockState), 0xff, 0xff, 0xff, 0xff, 0x0f, 0xff})
	ReadMetadataItems(r)
	if r.Err() == nil {
		t.Fatal("invalid block state read")
	}
}

func TestMobEffectData(t *testing.T) {
	d := MobEffectData{Amplifier: 1, Duration: 600, Flags: MobEffectFlags{ShowParticles: true, ShowIcon: true}}
	w := &buf.Writer{}
	WriteMobEffectData(w, d)
	if !bytes.Equal(w.B, []byte{1, 0xd8, 0x04, 6}) {
		t.Fatalf("wrote %x", w.B)
	}
	r := buf.NewReader(w.B)
	if back := ReadMobEffectData(r); back != d || r.Done() != nil {
		t.Fatalf("read back %+v", back)
	}
	flags := ReadMobEffectFlags(buf.NewReader([]byte{0x0f}))
	if flags != (MobEffectFlags{true, true, true, true}) {
		t.Fatalf("flags %+v", flags)
	}
}

func TestActiveEffects(t *testing.T) {
	effects := ActiveEffects{}
	if _, ok := effects.DigSpeedAmplifier(); ok {
		t.Fatal("dig speed without effects")
	}
	effects[registry.MobEffectHaste] = MobEffectData{Amplifier: 1}
	effects[registry.MobEffectConduitPower] = MobEffectData{Amplifier: 0}
	if a, ok := effects.DigSpeedAmplifier(); !ok || a != 1 {
		t.Fatalf("dig speed %d %v", a, ok)
	}
	effects[registry.MobEffectConduitPower] = MobEffectData{Amplifier: 3}
	if a, _ := effects.DigSpeedAmplifier(); a != 3 {
		t.Fatalf("dig speed %d", a)
	}
}

func TestAttributeModifierForEffect(t *testing.T) {
	attr, tmpl, ok := AttributeModifierForEffect(registry.MobEffectSpeed)
	if !ok || attr != registry.AttributeMovementSpeed {
		t.Fatal("speed")
	}
	m := tmpl.Create(1)
	if m.ID.String() != "minecraft:effect.speed" || m.Amount != float64(float32(0.2))*2 || m.Operation != addMultipliedTotal {
		t.Fatalf("speed II modifier %+v", m)
	}
	if _, _, ok := AttributeModifierForEffect(registry.MobEffectNightVision); ok {
		t.Fatal("night vision has a modifier")
	}
}

func TestPlayerAbilities(t *testing.T) {
	a := PlayerAbilities{Flying: true, CanFly: true, FlyingSpeed: 0.05, WalkingSpeed: 0.1}
	w := &buf.Writer{}
	WritePlayerAbilities(w, a)
	if w.B[0] != 6 || len(w.B) != 9 {
		t.Fatalf("wrote %x", w.B)
	}
	r := buf.NewReader(w.B)
	if back := ReadPlayerAbilities(r); back != a || r.Done() != nil {
		t.Fatalf("read back %+v", back)
	}
}

func TestHumanoidArm(t *testing.T) {
	for _, arm := range []HumanoidArm{ArmLeft, ArmRight} {
		w := &buf.Writer{}
		WriteHumanoidArm(w, arm)
		if back := ReadHumanoidArm(buf.NewReader(w.B)); back != arm {
			t.Fatalf("%d read back as %d", arm, back)
		}
	}
	if ReadHumanoidArm(buf.NewReader([]byte{5})) != ArmLeft {
		t.Fatal("unknown arm")
	}
}

func TestVecDeltaCodec(t *testing.T) {
	c := NewVecDeltaCodec(core.Vec3{X: 10, Y: 64.5, Z: -3.25})
	to := core.Vec3{X: 10.5, Y: 64.5, Z: -4}
	d := core.PositionDelta8{XA: int16(c.EncodeX(to)), YA: int16(c.EncodeY(to)), ZA: int16(c.EncodeZ(to))}
	if d != (core.PositionDelta8{XA: 2048, YA: 0, ZA: -3072}) {
		t.Fatalf("delta %+v", d)
	}
	if got := c.Decode(d); got != to {
		t.Fatalf("decoded %+v", got)
	}
	odd := NewVecDeltaCodec(core.Vec3{X: 0.1, Y: 0.2, Z: 0.3})
	if got := odd.Decode(core.PositionDelta8{XA: 1}); got.Y != 0.2 || got.Z != 0.3 || got.X != float64(411)/4096 {
		t.Fatalf("decoded %+v", got)
	}
	if odd.Decode(core.PositionDelta8{}) != odd.Base() {
		t.Fatal("zero delta moved")
	}
	odd.SetBase(to)
	if odd.Base() != to {
		t.Fatal("set base")
	}
}
