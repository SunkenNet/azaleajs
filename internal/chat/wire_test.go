package chat

import (
	"bytes"
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
)

func nbtString(key, value string) []byte {
	b := []byte{8, 0, byte(len(key))}
	b = append(b, key...)
	b = append(b, 0, byte(len(value)))
	return append(b, value...)
}

func nbtCompound(entries ...[]byte) []byte {
	b := []byte{10}
	for _, e := range entries {
		b = append(b, e...)
	}
	return append(b, 0)
}

func readWire(t *testing.T, raw []byte) FormattedText {
	t.Helper()
	r := buf.NewReader(raw)
	c := Read(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	return c
}

func written(t FormattedText) []byte {
	var w buf.Writer
	Write(&w, t)
	return w.B
}

func TestWriteKeepsTheWireFormOfAnUnchangedComponent(t *testing.T) {
	raw := nbtCompound(nbtString("color", "gold"), nbtString("text", "Blade"))
	c := readWire(t, raw)
	if canonical, _ := nbt.Encode(ToNBT(c)); bytes.Equal(canonical, raw) {
		t.Fatal("the codec writes vanilla's key order, so this test checks nothing")
	}
	if got := written(c); !bytes.Equal(got, raw) {
		t.Fatalf("wrote % x, want % x", got, raw)
	}

	changed := c.(TextComponent)
	changed.Text = "Sword"
	want, _ := nbt.Encode(ToNBT(changed))
	if got := written(changed); !bytes.Equal(got, want) {
		t.Fatalf("a changed component wrote % x, want the codec's % x", got, want)
	}
}

func TestReadKeepsNoWireFormWhenTheCodecMatches(t *testing.T) {
	raw, _ := nbt.Encode(ToNBT(TextComponent{Text: "plain"}))
	if c := readWire(t, raw); BaseOf(c).wire != nil {
		t.Fatal("kept a wire form the codec reproduces")
	}
}

func TestReadVanillaFlatObjects(t *testing.T) {
	blocks := "minecraft:blocks"
	for _, tc := range []struct {
		raw  []byte
		want ObjectInfo
	}{
		{nbtCompound(nbtString("sprite", "item/diamond")), AtlasObject{Sprite: "minecraft:item/diamond"}},
		{nbtCompound(nbtString("atlas", blocks), nbtString("sprite", "block/stone"), nbtString("object", "atlas")),
			AtlasObject{Atlas: &blocks, Sprite: "minecraft:block/stone"}},
		{nbtCompound(append([]byte{10, 0, 6}, append([]byte("player"), nbtString("name", "Steve")...)...), []byte{0}), PlayerObject{Hat: true}},
		{nbtCompound(append([]byte{10, 0, 6}, append([]byte("player"), nbtString("name", "Alex")...)...), []byte{0, 1, 0, 3, 'h', 'a', 't', 0}),
			PlayerObject{Hat: false}},
	} {
		c := readWire(t, tc.raw)
		object, ok := c.(ObjectComponent)
		if !ok || !reflect.DeepEqual(object.Object, tc.want) {
			t.Errorf("% x read as %#v, want object %#v", tc.raw, c, tc.want)
			continue
		}
		if got := written(c); !bytes.Equal(got, tc.raw) {
			t.Errorf("wrote % x, want % x", got, tc.raw)
		}
	}
}

func TestReadSignedShadowColor(t *testing.T) {
	raw := nbtCompound(nbtString("text", "a"), []byte{3, 0, 12, 's', 'h', 'a', 'd', 'o', 'w', '_', 'c', 'o', 'l', 'o', 'r', 0xff, 0x00, 0xff, 0x00})
	c := readWire(t, raw)
	if shadow := BaseOf(c).Style.ShadowColor; shadow == nil || *shadow != 0xff00ff00 {
		t.Fatalf("shadow color %v, want ff00ff00", shadow)
	}
	if got := written(c); !bytes.Equal(got, raw) {
		t.Fatalf("wrote % x, want % x", got, raw)
	}
}
