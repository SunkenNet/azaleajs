// Package bedrocktest has a small Bedrock server on this machine for tests: enough of one that a player joins, stands
// on a field of stone and gets the packets that a test sends.
package bedrocktest

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"runtime"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Serve starts the server and hands each player who joins to a function. It ends with the test.
func Serve(t testing.TB, player func(l *minecraft.Listener, c *minecraft.Conn)) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("needs a system that connects to itself over WebRTC, which the other test machines may not")
	}
	// The listener does not tell which port it took, so it is told one that was free a moment ago.
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	l, err := minecraft.ListenConfig{AuthenticationDisabled: true, StatusProvider: minecraft.NewStatusProvider("test", "test"), MaximumPlayers: 4,
		ErrorLog: slog.New(slog.NewTextHandler(io.Discard, nil))}.Listen("nethernet", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go player(l, c.(*minecraft.Conn))
		}
	}()
	return address
}

// Ground is the height of the field's top.
const Ground = 48

// Game is the world that a player joins, on the middle of the field.
func Game() minecraft.GameData {
	edge, side := []float32{0}, []float32{0, 1}
	shapes := protocol.VoxelShapes{
		NameMap: []protocol.VoxelShapeNameEntry{{Name: "minecraft:empty"}, {Name: "minecraft:unit_cube", ID: 1}},
		Shapes: []protocol.VoxelShape{{XCoordinates: edge, YCoordinates: edge, ZCoordinates: edge},
			{Cells: protocol.VoxelCells{XSize: 1, YSize: 1, ZSize: 1, Storage: []byte{1}}, XCoordinates: side, YCoordinates: side, ZCoordinates: side}},
	}
	return minecraft.GameData{VoxelShapes: shapes, WorldName: "test", EntityRuntimeID: 5, EntityUniqueID: 5, PlayerPosition: mgl32.Vec3{.5, Ground + 1.62, .5},
		PlayerGameMode: packet.GameTypeSurvival, ChunkRadius: 4, Time: 6000}
}

// Field sends the chunks around the middle: stone below Ground, air above.
func Field(c *minecraft.Conn) error {
	world.DefaultBlockRegistry.Finalize()
	stone, _ := world.DefaultBlockRegistry.StateToRuntimeID("minecraft:stone", nil)
	var b bytes.Buffer
	const sections = (Ground + 64) / 16
	for y := range sections {
		// Version 9, one layer, the height, and a palette with one entry.
		b.Write([]byte{9, 1, byte(int8(y - 4)), 1})
		protocol.WriteVarint32(&b, int32(stone))
	}
	for range 24 {
		b.WriteByte(1)
		protocol.WriteVarint32(&b, 1)
	}
	b.WriteByte(0)
	for x := int32(-2); x < 2; x++ {
		for z := int32(-2); z < 2; z++ {
			if err := c.WritePacket(&packet.LevelChunk{Position: protocol.ChunkPos{x, z}, SubChunkCount: sections, RawPayload: b.Bytes()}); err != nil {
				return err
			}
		}
	}
	return c.Flush()
}
