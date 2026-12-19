package client_test

import (
	"testing"

	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

// BenchmarkClientTick is one frame of a logged-in client: a packet for an entity it sees, then a game tick of a
// player walking back and forth on a stone floor.
func BenchmarkClientTick(b *testing.B) {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	for x := int32(0); x < 16; x++ {
		for z := int32(0); z < 16; z++ {
			s.World().SetBlockState(core.BlockPos{X: x, Y: 63, Z: z}, stone())
		}
	}
	s.ReceivePacket(teleport(core.Vec3{X: 8.5, Y: 64, Z: 8.5}))
	s.ReceivePacket(simtest.MakeBasicAddEntity(registry.EntityKindCow, 123, core.Vec3{X: 4.5, Y: 64, Z: 4.5}))
	for range 20 {
		s.Tick()
	}
	motion := &game.ClientboundSetEntityMotion{EntityID: 123, Delta: core.LpVec3FromVec3(core.Vec3{X: 0.1})}
	payload, err := common.Marshal(motion)
	if err != nil {
		b.Fatal(err)
	}
	packet := conn.Packet{ID: motion.ID(), Payload: payload}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		switch i % 40 {
		case 0:
			s.Client.Walk(physics.WalkForward)
		case 20:
			s.Client.Walk(physics.WalkBackward)
		}
		s.Client.InjectPacket(packet)
		s.Tick()
	}
}
