package particle

import (
	"bytes"
	"reflect"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

func sample(k registry.ParticleKind) Data {
	switch DataFor(k).(type) {
	case BlockParticle:
		return BlockParticle{block.Default(registry.BlockKindStone)}
	case DustParticle:
		return DustParticle{core.NewRgbColor(255, 0, 0), 1.5}
	case DustColorTransitionParticle:
		return DustColorTransitionParticle{core.NewRgbColor(1, 2, 3), core.NewRgbColor(4, 5, 6), 0.5}
	case ColorParticle:
		return ColorParticle{0x80ff00ff}
	case PowerParticle:
		return PowerParticle{1.5}
	case SpellParticle:
		return SpellParticle{0xff00ff00, 0.75}
	case TrailParticle:
		return TrailParticle{core.Vec3{X: 1, Y: 80, Z: -2}, 0xffff0000, 20}
	case ItemParticle:
		return ItemParticle{item.ItemStackTemplate{Kind: registry.ItemKindDiamond, Count: 2}}
	case VibrationParticle:
		return VibrationParticle{PositionSource{IsEntity: true, EntityID: 42, YOffset: 1.5}, 20}
	case SculkChargeParticle:
		return SculkChargeParticle{3.14}
	case ShriekParticle:
		return ShriekParticle{7}
	case GeyserParticle:
		return GeyserParticle{5}
	case GeyserBaseParticle:
		return GeyserBaseParticle{6, 0.25}
	}
	return nil
}

func TestEveryParticleRoundTrips(t *testing.T) {
	withData := 0
	for k := registry.ParticleKind(0); k < registry.NumParticleKind; k++ {
		p := Particle{Kind: k, Data: sample(k)}
		if p.Data != nil {
			withData++
		}
		w := &buf.Writer{}
		WriteParticle(w, p)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		r := buf.NewReader(w.B)
		back := ReadParticle(r)
		if err := r.Done(); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		if back.Kind != p.Kind || reflect.TypeOf(back.Data) != reflect.TypeOf(p.Data) {
			t.Fatalf("%s read back as %+v", k, back)
		}
		w2 := &buf.Writer{}
		WriteParticle(w2, back)
		if !bytes.Equal(w.B, w2.B) {
			t.Fatalf("%s: rewritten bytes differ", k)
		}
	}
	if withData != 22 {
		t.Fatalf("%d kinds have options, want 22", withData)
	}
}

func TestParticleBytes(t *testing.T) {
	w := &buf.Writer{}
	WriteParticle(w, Particle{Kind: registry.ParticleKindDust, Data: DustParticle{0x010203, 2}})
	want := []byte{byte(registry.ParticleKindDust), 0, 1, 2, 3, 0x40, 0, 0, 0}
	if !bytes.Equal(w.B, want) {
		t.Fatalf("dust wrote %x, want %x", w.B, want)
	}
	w = &buf.Writer{}
	WriteParticle(w, Particle{Kind: registry.ParticleKindVibration, Data: VibrationParticle{PositionSource{Block: core.BlockPos{X: 0, Y: 1, Z: 0}}, 3}})
	want = []byte{byte(registry.ParticleKindVibration), 0, 0, 0, 0, 0, 0, 0, 0, 1, 3}
	if !bytes.Equal(w.B, want) {
		t.Fatalf("vibration wrote %x, want %x", w.B, want)
	}
}

func TestParticleMalformed(t *testing.T) {
	r := buf.NewReader([]byte{0xff, 0x01})
	if p := ReadParticle(r); r.Done() != nil || p.Kind != registry.ParticleKindAngryVillager {
		t.Fatalf("unknown kind read as %+v, %v", p, r.Err())
	}
	r = buf.NewReader([]byte{byte(registry.ParticleKindBlock), 0xff, 0xff, 0xff, 0xff, 0x07})
	ReadParticle(r)
	if r.Err() == nil {
		t.Fatal("invalid block state read")
	}
	r = buf.NewReader([]byte{byte(registry.ParticleKindDust), 0, 1})
	ReadParticle(r)
	if r.Err() == nil {
		t.Fatal("truncated dust read")
	}
	w := &buf.Writer{}
	WriteParticle(w, Particle{Kind: registry.ParticleKindDust, Data: ShriekParticle{}})
	if w.Err() == nil {
		t.Fatal("wrong options written")
	}
	w = &buf.Writer{}
	WriteParticle(w, Particle{Kind: registry.ParticleKindFlame, Data: ShriekParticle{}})
	if w.Err() == nil {
		t.Fatal("options written for a kind without")
	}
}
