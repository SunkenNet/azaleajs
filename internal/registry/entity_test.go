package registry

import (
	"testing"
)

func TestEntityDimensions(t *testing.T) {
	for _, c := range []struct {
		kind EntityKind
		want EntityDimensions
	}{
		{EntityKindZombie, EntityDimensions{Width: 0.6, Height: 1.95, EyeHeight: 1.74}},
		{EntityKindPlayer, EntityDimensions{Width: 0.6, Height: 1.8, EyeHeight: 1.62}},
	} {
		if got := c.kind.Dimensions(); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.kind, got, c.want)
		}
	}
	if EntityKindZombie.Category() != MobCategoryMonster || EntityKindZombie.Category().String() != "monster" {
		t.Errorf("zombie category %s", EntityKindZombie.Category())
	}
	if !EntityKindBlaze.FireImmune() || EntityKindZombie.FireImmune() {
		t.Error("fire immunity is wrong")
	}
	if EntityKindPlayer.ClientTrackingRange() != 32 {
		t.Errorf("player tracking range %d", EntityKindPlayer.ClientTrackingRange())
	}
}

func TestEntityMetadata(t *testing.T) {
	zombie := EntityKindZombie.Metadata()
	if len(zombie) != 19 {
		t.Fatalf("zombie has %d fields", len(zombie))
	}
	base := []struct {
		serializer DataSerializer
		def        string
	}{
		{DataSerializerByte, "0"},
		{DataSerializerInt, "300"},
		{DataSerializerOptionalComponent, "none"},
		{DataSerializerBoolean, "false"},
		{DataSerializerBoolean, "false"},
		{DataSerializerBoolean, "false"},
		{DataSerializerPose, "standing"},
		{DataSerializerInt, "0"},
	}
	for i, want := range base {
		f := zombie[i]
		if int(f.Index) != i || f.Serializer != want.serializer || f.Class != "Entity" || !f.HasDefault || f.Default != want.def {
			t.Errorf("zombie field %d: %+v", i, f)
		}
	}
	if f := zombie[16]; f.Class != "Zombie" || f.Serializer != DataSerializerBoolean || f.Default != "false" {
		t.Errorf("zombie field 16: %+v", f)
	}
	if got := EntityKindZombie.ClassChain(); got[0] != "Zombie" || got[len(got)-1] != "Entity" {
		t.Errorf("zombie class chain %v", got)
	}
	if f := EntityKindDolphin.Metadata()[1]; f.Default != "4800" {
		t.Errorf("dolphin air supply default %q", f.Default)
	}
	for k := range EntityKind(NumEntityKind) {
		fields := k.Metadata()
		if len(fields) < len(base) {
			t.Errorf("%s has %d fields", k, len(fields))
		}
		for i, f := range fields {
			if int(f.Index) != i || !f.Serializer.Valid() || f.Name == "" {
				t.Errorf("%s field %d: %+v", k, i, f)
			}
		}
	}
}
