package game_test

import (
	"testing"

	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/packettest"
)

func benchChunk() *game.ClientboundLevelChunkWithLight {
	p := packettest.New[game.ClientboundLevelChunkWithLight](1)
	p.ChunkData.Buffer = make([]byte, 16384)
	for i := range p.ChunkData.Heightmaps {
		p.ChunkData.Heightmaps[i].Data = make([]uint64, 37)
	}
	light := make([][]uint8, 26)
	for i := range light {
		light[i] = make([]uint8, 2048)
	}
	p.LightData.SkyUpdates, p.LightData.BlockUpdates = light, light[:4]
	return &p
}

func hotPackets() map[string]game.ClientboundPacket {
	return map[string]game.ClientboundPacket{
		"LevelChunkWithLight": benchChunk(),
		"MoveEntityPos":       &game.ClientboundMoveEntityPos{EntityID: 812, Delta: game.VecDeltaLinear{}},
		"MoveEntityPosRot":    &game.ClientboundMoveEntityPosRot{EntityID: 812, Delta: game.VecDeltaLinear{}},
		"MoveEntityRot":       new(packettest.New[game.ClientboundMoveEntityRot](1)),
		"EntityPositionSync":  new(packettest.New[game.ClientboundEntityPositionSync](1)),
		"SetEntityMotion":     new(packettest.New[game.ClientboundSetEntityMotion](1)),
		"RotateHead":          new(packettest.New[game.ClientboundRotateHead](1)),
		"BlockUpdate":         new(packettest.New[game.ClientboundBlockUpdate](1)),
		"SectionBlocksUpdate": new(packettest.New[game.ClientboundSectionBlocksUpdate](1)),
		"SetEntityData":       new(packettest.New[game.ClientboundSetEntityData](1)),
	}
}

func BenchmarkDecodeHot(b *testing.B) {
	for name, p := range hotPackets() {
		payload := common.Encode(p)
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(payload)))
			for b.Loop() {
				if _, err := game.DecodeClientbound(p.ID(), payload); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkEncodeHot(b *testing.B) {
	for name, p := range hotPackets() {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				common.Encode(p)
			}
		})
	}
}
