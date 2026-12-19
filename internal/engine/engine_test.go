package engine

import (
	"net"
	"slices"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/registry"
)

// Listed in the server list, and the view distance sent as given (no clamp).
func TestClientInformationAllowsListingAndKeepsTheViewDistance(t *testing.T) {
	for _, distance := range []uint8{0, 1, 4, 12, 33, 255} {
		information := ClientInformation(distance)
		if !information.AllowsListing || information.ViewDistance != distance {
			t.Fatalf("%d: %+v", distance, information)
		}
	}
}

// `--host` as a player types it: a name with a port, a bare IP on the default port.
func TestResolvesAddressesAsAPlayerTypesThem(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	named, err := e.Resolve("localhost:25600")
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(named.Socket)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() || port != "25600" {
		t.Fatalf("%+v", named)
	}
	if named.Server != (ServerAddr{Host: "localhost", Port: 25600}) {
		t.Fatalf("the handshake names the address as typed: %+v", named.Server)
	}
	bare, err := e.Resolve("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if bare.Socket != "127.0.0.1:25565" {
		t.Fatal(bare.Socket)
	}
	if !e.IsResolved("localhost:25600") {
		t.Fatal("resolved once, then cached")
	}
	if _, err := e.Resolve("not a host:x"); err == nil || err.Error() != "not a server address: not a host:x" {
		t.Fatalf("%v", err)
	}
	if _, ok := ParseServerAddr(""); ok {
		t.Fatal("empty")
	}
}

// A server with a code of conduct sends it in the configuration phase and holds the player there until it accepts;
// a bot answers at once.
func TestABotAcceptsTheCodeOfConduct(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _ := spawnSim(t, e, "sim_conduct")
	accept := func(p config.ServerboundPacket) bool {
		_, ok := p.(*config.ServerboundAcceptCodeOfConduct)
		return ok
	}
	if _, ok := bot.WaitSentConfig(500*time.Millisecond, accept); ok {
		t.Fatal("nothing to accept yet")
	}
	if err := bot.Receive(&config.ClientboundCodeOfConduct{CodeOfConduct: "Be nice."}); err != nil {
		t.Fatal(err)
	}
	if _, ok := bot.WaitSentConfig(5*time.Second, accept); !ok {
		t.Fatal("the bot did not accept the code of conduct")
	}
}

// The metrics from a bot: its connect attempt, and the position packets it sends (every MovePlayer packet, the
// client's own and a script's, and nothing else); `moves`.
func TestABotCountsItsConnectAndItsPositionPackets(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _ := joinSim(t, e, "sim_metrics", 0, 0)
	stats := e.EngineStats()
	if stats.ConnectAttempts.Load() != 1 {
		t.Fatalf("connect attempts %d", stats.ConnectAttempts.Load())
	}
	// The bot's own movement packets settle once it stands still on the floor.
	time.Sleep(500 * time.Millisecond)
	before := stats.PositionPackets.Load()
	bot.Client.WritePacket(&game.ServerboundClientTickEnd{})
	bot.Client.WritePacket(&game.ServerboundMovePlayerRot{LookDirection: core.LookDirection{YRot: 90}, Flags: core.MoveFlags{OnGround: true}})
	if !waitUntil(5*time.Second, func() bool { return stats.PositionPackets.Load() >= before+1 }) {
		t.Fatalf("position packets %d (before %d)", stats.PositionPackets.Load(), before)
	}
	metrics := MetricsOf(stats)
	if metrics.ConnectAttempts != 1 || metrics.PositionPacketsSent < before+1 {
		t.Fatalf("%+v", metrics)
	}

	moves := stats.Moves.Load()
	positions := stats.PositionPackets.Load()
	bot.Client.WritePacket(&game.ServerboundPlayerInput{})
	bot.Client.WritePacket(&game.ServerboundPlayerCommand{EntityID: 1, Action: game.PlayerCommandActionStartSprinting})
	bot.Client.WritePacket(&game.ServerboundClientTickEnd{})
	if !waitUntil(5*time.Second, func() bool { return stats.Moves.Load() >= moves+2 }) {
		t.Fatalf("moves %d (before %d)", stats.Moves.Load(), moves)
	}
	time.Sleep(200 * time.Millisecond)
	counted := stats.Moves.Load() - moves
	extra := stats.PositionPackets.Load() - positions
	if counted != 2+extra {
		t.Fatalf("the input and the command, plus any position packet sent meanwhile: %d (positions %d)", counted, extra)
	}
}

// The order of ServerboundPlayerActionPacket.Action in the 26.3 server jar: a finished dig must say STOP (3).
func TestPlayerActionsUseThe263IDs(t *testing.T) {
	for want, action := range []game.PlayerActionKind{
		game.PlayerActionKindStartDestroyBlock, game.PlayerActionKindChangeDestroyDirection,
		game.PlayerActionKindAbortDestroyBlock, game.PlayerActionKindStopDestroyBlock,
		game.PlayerActionKindDropAllItems, game.PlayerActionKindDropItem, game.PlayerActionKindReleaseUseItem,
		game.PlayerActionKindSwapItemWithOffhand, game.PlayerActionKindStab,
	} {
		payload, err := common.Marshal(&game.ServerboundPlayerAction{Action: action})
		if err != nil {
			t.Fatal(err)
		}
		if payload[0] != byte(want) {
			t.Fatalf("action %d writes %d", want, payload[0])
		}
	}
}

// A packet that does not decode is passed over and counted as `decode_skipped`.
func TestAPacketThatDoesNotDecodeIsSkipped(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _ := spawnSim(t, e, "sim_skip")
	// Packet id 0x7f is no configuration packet.
	bot.Client.InjectPacket(conn.Packet{ID: 0x7f, Payload: []byte{1, 2, 3}})
	stats := e.EngineStats()
	if !waitUntil(5*time.Second, func() bool { return stats.DecodeSkipped.Load() == 1 }) {
		t.Fatalf("decode skipped %d", stats.DecodeSkipped.Load())
	}
	if stats.BadStream.Load() != 0 {
		t.Fatal("no bad stream")
	}
}

func frame(body []byte) []byte {
	return append(buf.AppendVarInt(nil, int32(len(body))), body...)
}

func rawPacket(t *testing.T, p common.Packet) []byte {
	t.Helper()
	payload, err := common.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return append(buf.AppendVarInt(nil, p.ID()), payload...)
}

// A stream that can no longer be read (a compressed frame under the threshold) is a `bad_stream`, ends the
// connection, and is kept for the run's `<bot>: bad stream in <state>` line.
func TestAStreamThatCannotBeReadIsABadStream(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	served := make(chan struct{})
	go func() {
		defer close(served)
		socket, err := listener.Accept()
		if err != nil {
			return
		}
		defer socket.Close()
		socket.SetReadDeadline(time.Now().Add(10 * time.Second))
		buffer := make([]byte, 4096)
		socket.Read(buffer)
		uuid := core.OfflineUUID("sim_badstream")
		socket.Write(frame(rawPacket(t, &login.ClientboundLoginCompression{CompressionThreshold: 256})))
		// Under the threshold: a data length of 0, then the packet as is.
		finished := rawPacket(t, &login.ClientboundLoginFinished{GameProfile: auth.GameProfile{UUID: uuid, Name: "sim_badstream"}, SessionID: uuid})
		socket.Write(frame(append([]byte{0}, finished...)))
		time.Sleep(500 * time.Millisecond)
		socket.Read(buffer)
		socket.Write(frame([]byte{5, 1, 2, 3, 4, 5}))
		time.Sleep(3 * time.Second)
	}()

	e := Start()
	defer e.Close()
	sink := newSink()
	id := e.NextBotID()
	e.Spawn(id, js.BotSpec{Username: "sim_badstream", Address: listener.Addr().String(), Auth: js.AuthOffline{}, ViewDistance: 4}, sink)
	stats := e.EngineStats()
	if !waitUntil(10*time.Second, func() bool { return stats.BadStream.Load() == 1 }) {
		t.Fatal("no bad stream counted")
	}
	if got := stats.TakeBadStreams(); !slices.Equal(got, []js.BadStream{{Bot: "sim_badstream", State: "config"}}) {
		t.Fatalf("%+v", got)
	}
	ended := false
	until := time.After(10 * time.Second)
	for !ended {
		select {
		case message := <-sink.messages:
			_, ended = message.(js.Ended)
		case <-until:
			t.Fatal("the bot did not end after a bad stream")
		}
	}
	<-served
}

const pigID = 900

func pigX(bot *SimulatedBot) (float64, bool) {
	handle, ok := bot.Client.EntityByMinecraftID(pigID)
	if !ok {
		return 0, false
	}
	var x float64
	found := false
	bot.Client.Store().View(handle, func(e *entity.Entity) { x, found = e.Position.X, true })
	return x, found
}

func addPig(t *testing.T, bot *SimulatedBot) {
	t.Helper()
	pig := simtest.MakeBasicAddEntity(registry.EntityKindPig, pigID, core.Vec3{X: 3.5, Y: 64, Z: 3.5})
	pig.UUID = simtest.UUID(pigID)
	if err := bot.Receive(pig); err != nil {
		t.Fatal(err)
	}
}

func movePig(t *testing.T, bot *SimulatedBot, x float64) {
	t.Helper()
	if err := bot.Receive(&game.ClientboundEntityPositionSync{
		EntityID: pigID,
		Position: game.PositionPathLinear{Value: core.Vec3{X: x, Y: 64, Z: 3.5}},
		OnGround: true,
	}); err != nil {
		t.Fatal(err)
	}
}

// An entity in a world two bots share: the bot that loaded it second takes over its updates once the first one stops
// getting them, instead of the entity freezing where it was.
func TestTheSecondBotTakesOverAnEntitysUpdates(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	first, _ := joinSim(t, e, "sim_share_a", 0, 0)
	second, _ := joinSim(t, e, "sim_share_b", 0, 0)

	addPig(t, first)
	if !waitUntil(5*time.Second, func() bool { _, ok := pigX(first); return ok }) {
		t.Fatal("the first bot has no pig")
	}
	for _, x := range []float64{4.5, 5.5} {
		movePig(t, first, x)
		if !waitUntil(5*time.Second, func() bool { got, _ := pigX(first); return got == x }) {
			t.Fatalf("the first bot moves it to %v", x)
		}
	}
	addPig(t, second)
	if !waitUntil(5*time.Second, func() bool { _, ok := pigX(second); return ok }) {
		t.Fatal("the second bot has no pig")
	}
	if err := first.Receive(&game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{pigID}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	movePig(t, second, 7.5)
	if !waitUntil(5*time.Second, func() bool { got, _ := pigX(second); return got == 7.5 }) {
		got, _ := pigX(second)
		t.Fatalf("the second bot applies the pig's updates once it alone gets them: it is at %v", got)
	}
	movePig(t, second, 9.5)
	if !waitUntil(5*time.Second, func() bool { got, _ := pigX(second); return got == 9.5 }) {
		t.Fatal("both get the next one: applied once, not lost")
	}
}
