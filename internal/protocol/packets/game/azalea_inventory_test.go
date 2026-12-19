package game_test

import (
	"bytes"
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func TestReadWriteContainerSetContent(t *testing.T) {
	contents := []byte{
		1, 2, 63, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 1, 196, 6, 0, 0, 0,
	}
	p := decodePlay[*game.ClientboundContainerSetContent](t, packetid.PlayClientboundContainerSetContent, contents)
	if got := game.Encode(p); !bytes.Equal(got, contents) {
		t.Fatalf("re-encoded\n% x\nwant\n% x", got, contents)
	}
}

func TestReadHypixelParticles(t *testing.T) {
	contents := []byte{
		21, 255, 128, 0, 128, 63, 128, 0, 0, 1, 1, 192, 56, 174, 132, 32,
		0, 0, 0, 64, 80, 245, 194, 128, 0, 0, 0, 192, 14, 21, 162, 192,
		0, 0, 0, 63, 0, 128, 129, 0, 0, 0, 0, 63, 0, 128, 129, 63,
		128, 0, 0, 63, 128, 0, 0, 63, 128, 0, 0, 0, 0,
	}
	decodePlay[*game.ClientboundLevelParticles](t, packetid.PlayClientboundLevelParticles, contents)
}

func TestReadSetEntityData(t *testing.T) {
	contents := []byte{
		173, 179, 148, 8, 10, 17, 1, 28, 38, 124, 175, 198, 255,
	}
	decodePlay[*game.ClientboundSetEntityData](t, packetid.PlayClientboundSetEntityData, contents)
}

func TestReadLifestealNetSetEquipment(t *testing.T) {
	contents := []byte{
		1, 128, 0, 129, 0, 130, 0, 131, 0, 132, 0, 133, 0, 7, 0,
	}
	decodePlay[*game.ClientboundSetEquipment](t, packetid.PlayClientboundSetEquipment, contents)
}

func TestUpdateAdvancements(t *testing.T) {
	date := uint64(123456789)
	packet := &game.ClientboundUpdateAdvancements{
		ShouldReset: true,
		Added: []game.PositionedAdvancement{{
			Advancement: game.AdvancementHolder{
				ID: core.NewIdentifier("minecraft:test"),
				Value: game.Advancement{
					Display: &game.DisplayInfo{
						Title:       chat.Text("title"),
						Description: chat.Text("description"),
						Icon:        item.ItemStackTemplate{Kind: registry.ItemKindStone, Count: 1},
						Frame:       game.FrameTypeTask,
						ShowToast:   true,
					},
					Requirements: [][]string{},
				},
			},
			X: 1.23,
			Y: 3.21,
		}},
		Removed: []core.Identifier{core.NewIdentifier("minecraft:test2")},
		Progress: []buf.Pair[core.Identifier, []buf.Pair[string, game.CriterionProgress]]{{
			Key:   core.NewIdentifier("minecraft:test3"),
			Value: []buf.Pair[string, game.CriterionProgress]{{Key: "minecraft:test4", Value: game.CriterionProgress{Date: &date}}},
		}},
	}
	read := decodePlay[*game.ClientboundUpdateAdvancements](t, packetid.PlayClientboundUpdateAdvancements, game.Encode(packet))
	if read.ShouldReset != packet.ShouldReset || !reflect.DeepEqual(read.Removed, packet.Removed) {
		t.Fatalf("got %+v, want %+v", read, packet)
	}
	want, got := packet.Added[0].Advancement.Value, read.Added[0].Advancement.Value
	if !reflect.DeepEqual(got.ParentID, want.ParentID) {
		t.Fatalf("parent: got %v, want %v", got.ParentID, want.ParentID)
	}
	if !reflect.DeepEqual(got.Display.Title, want.Display.Title) || !reflect.DeepEqual(got.Display.Description, want.Display.Description) {
		t.Fatalf("display: got %+v, want %+v", got.Display, want.Display)
	}
}
