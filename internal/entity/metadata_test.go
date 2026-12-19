package entity

import (
	"errors"
	"reflect"
	"testing"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

func metaIndex(t *testing.T, kind registry.EntityKind, field string) uint8 {
	t.Helper()
	for _, f := range kind.Metadata() {
		if f.Name == field {
			return f.Index
		}
	}
	t.Fatalf("%s has no metadata field %s", kind, field)
	return 0
}

func TestNewMetadataKinds(t *testing.T) {
	for k := range registry.EntityKind(registry.NumEntityKind) {
		m := NewMetadata(k)
		if m == nil || m.AsEntity() == nil {
			t.Fatalf("%s: no metadata", k)
		}
		if got := m.AsEntity().AirSupply; got <= 0 {
			t.Errorf("%s: air supply %d", k, got)
		}
		_, living := LivingOf(m)
		if want := hasClass(k, "LivingEntity"); living != want {
			t.Errorf("%s: living %v, want %v", k, living, want)
		}
	}
}

func hasClass(k registry.EntityKind, class string) bool {
	for _, c := range k.ClassChain() {
		if c == class {
			return true
		}
	}
	return false
}

func TestPlayerMetadata(t *testing.T) {
	k := registry.EntityKindPlayer
	m := NewMetadata(k)
	p, ok := m.(*PlayerMetadata)
	if !ok {
		t.Fatalf("player metadata is %T", m)
	}
	if p.Health != 1 || p.AirSupply != 300 || p.Pose != PoseStanding || p.PlayerMainHand != ArmRight || p.PlayerModeCustomisation != 0 {
		t.Errorf("player defaults %+v", p)
	}
	name := chat.FormattedText(chat.Text("Steve"))
	err := ApplyMetadata(m, MetadataItems{
		{Index: metaIndex(t, k, "DATA_SHARED_FLAGS_ID"), Value: ByteValue(0x02 | 0x08 | 0x20)},
		{Index: metaIndex(t, k, "DATA_POSE"), Value: PoseCrouching},
		{Index: metaIndex(t, k, "DATA_HEALTH_ID"), Value: FloatValue(20)},
		{Index: metaIndex(t, k, "DATA_PLAYER_MODE_CUSTOMISATION"), Value: ByteValue(0x7f)},
		{Index: metaIndex(t, k, "DATA_PLAYER_MAIN_HAND"), Value: ArmLeft},
		{Index: 2, Value: OptionalFormattedTextValue{Text: &name}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !p.AbstractEntityShiftKeyDown || !p.Sprinting || !p.Invisible || p.OnFire || p.FallFlying || p.Swimming {
		t.Errorf("shared flags %+v", p.EntityMetadata)
	}
	if p.SharedFlags() != 0x2a {
		t.Errorf("shared flags byte %#x", p.SharedFlags())
	}
	if p.Pose != PoseCrouching || p.Health != 20 || p.MainHand() != ArmLeft {
		t.Errorf("player %+v", p)
	}
	if p.CustomName == nil || !reflect.DeepEqual(*p.CustomName, name) {
		t.Errorf("custom name %v", p.CustomName)
	}
	want := SkinParts{Cape: true, Jacket: true, LeftSleeve: true, RightSleeve: true, LeftPants: true, RightPants: true, Hat: true}
	if p.SkinParts() != want {
		t.Errorf("skin parts %+v", p.SkinParts())
	}
	if a, ok := AvatarOf(m); !ok || a != &p.AvatarMetadata {
		t.Error("AvatarOf")
	}
}

func TestSkinParts(t *testing.T) {
	for b := range 0x80 {
		if got := SkinPartsFromByte(uint8(b)).Byte(); got != uint8(b) {
			t.Errorf("%#x round-trips to %#x", b, got)
		}
	}
	if s := SkinPartsFromByte(0x41); !s.Cape || !s.Hat || s.Jacket {
		t.Errorf("%+v", s)
	}
}

func TestZombieMetadata(t *testing.T) {
	k := registry.EntityKindZombie
	m := NewMetadata(k)
	z := m.(*ZombieMetadata)
	err := ApplyMetadata(m, MetadataItems{
		{Index: metaIndex(t, k, "DATA_BABY_ID"), Value: BooleanValue(true)},
		{Index: metaIndex(t, k, "DATA_MOB_FLAGS_ID"), Value: ByteValue(0x1 | 0x4)},
		{Index: 200, Value: IntValue(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !z.ZombieBaby || !z.NoAi || !z.Aggressive || z.LeftHanded {
		t.Errorf("zombie %+v", z)
	}
	if l, ok := LivingOf(m); !ok || l.Health != 1 {
		t.Errorf("living %v %v", l, ok)
	}
}

func TestMetadataWrongType(t *testing.T) {
	k := registry.EntityKindZombie
	m := NewMetadata(k)
	z := m.(*ZombieMetadata)
	health := metaIndex(t, k, "DATA_HEALTH_ID")
	err := ApplyMetadata(m, MetadataItems{
		{Index: 1, Value: IntValue(10)},
		{Index: health, Value: IntValue(5)},
		{Index: 4, Value: BooleanValue(true)},
	})
	var wrong *WrongTypeError
	if !errors.As(err, &wrong) {
		t.Fatalf("error %v", err)
	}
	if wrong.Index != health || wrong.Field != "Health" || wrong.Value != IntValue(5) {
		t.Errorf("%+v", wrong)
	}
	if want := `Wrong type (WrongTypeError { v: Int(5), id: 9, struct_name: "Health" })`; err.Error() != want {
		t.Errorf("error text %q, want %q", err.Error(), want)
	}
	if z.AirSupply != 10 || z.Silent {
		t.Errorf("items around the bad one: air %d silent %v", z.AirSupply, z.Silent)
	}
	err = ApplyMetadata(m, MetadataItems{{Index: 0, Value: BooleanValue(true)}})
	if !errors.As(err, &wrong) || wrong.Field != "<bitfield>" {
		t.Errorf("bitfield error %v", err)
	}
}

func TestItemDisplayMetadata(t *testing.T) {
	k := registry.EntityKindItemDisplay
	m := NewMetadata(k)
	d := m.(*ItemDisplayMetadata)
	if d.Scale != (core.Vec3f32{X: 1, Y: 1, Z: 1}) || d.LeftRotation.W != 1 || d.RightRotation.W != 1 ||
		d.ViewRange != 1 || d.ShadowStrength != 1 || d.BrightnessOverride != -1 || d.GlowColorOverride != -1 {
		t.Errorf("display defaults %+v", d.DisplayMetadata)
	}
	if !d.ItemDisplayItemStack.IsEmpty() || d.ItemDisplayItemDisplay != 0 {
		t.Errorf("item display defaults %+v", d)
	}
	stack := item.NewItemStack(registry.ItemKindDiamond, 3)
	err := ApplyMetadata(m, MetadataItems{
		{Index: metaIndex(t, k, "DATA_ITEM_STACK_ID"), Value: ItemStackValue{Stack: stack}},
		{Index: metaIndex(t, k, "DATA_ITEM_DISPLAY_ID"), Value: ByteValue(5)},
		{Index: metaIndex(t, k, "DATA_SCALE_ID"), Value: Vector3Value{X: 2, Y: 3, Z: 4}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !d.ItemDisplayItemStack.Equal(stack) || d.ItemDisplayItemDisplay != 5 || d.Scale != (core.Vec3f32{X: 2, Y: 3, Z: 4}) {
		t.Errorf("item display %+v", d)
	}
	if _, ok := LivingOf(m); ok {
		t.Error("an item display is not living")
	}
}

func TestMetadataDefaultsPerKind(t *testing.T) {
	if got := NewMetadata(registry.EntityKindDolphin).AsEntity().AirSupply; got != 4800 {
		t.Errorf("dolphin air %d", got)
	}
	if got := NewMetadata(registry.EntityKindAxolotl).AsEntity().AirSupply; got != 6000 {
		t.Errorf("axolotl air %d", got)
	}
	if got := NewMetadata(registry.EntityKindTextDisplay).(*TextDisplayMetadata); got.TextOpacity != 255 || got.LineWidth != 200 {
		t.Errorf("text display %+v", got)
	}
	if got := NewMetadata(registry.EntityKindArmorStand).(*ArmorStandMetadata); got.HeadPose != (Rotations{}) || got.LeftArmPose != (Rotations{X: -10, Z: -10}) || got.RightLegPose != (Rotations{X: 1, Z: 1}) {
		t.Errorf("armor stand poses %+v", got)
	}
}
