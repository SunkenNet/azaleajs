package client_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/client"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/handshake"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/protocol/packets/status"
)

// fakeServer is the server end of a pipe: login is read in step with the
// client, so encryption and compression switch on at the right packet;
// configuration and play packets are read by a goroutine.
type fakeServer struct {
	t  *testing.T
	cn *conn.Conn
	in chan common.Packet
}

func (s *fakeServer) send(p common.Packet) {
	s.t.Helper()
	payload, err := common.Marshal(p)
	if err != nil {
		s.t.Errorf("marshal %T: %v", p, err)
		return
	}
	if err := s.cn.WritePacket(conn.Packet{ID: p.ID(), Payload: payload}); err != nil {
		s.t.Errorf("write %T: %v", p, err)
	}
}

func readAs[P common.Packet](t *testing.T, cn *conn.Conn, newPacket func(int32) (P, bool)) P {
	t.Helper()
	pk, err := cn.ReadPacket()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	p, ok := newPacket(pk.ID)
	if !ok {
		t.Fatalf("unknown packet id %d", pk.ID)
	}
	if err := unmarshal(p, pk.Payload); err != nil {
		t.Fatalf("decode %T: %v", p, err)
	}
	return p
}

func (s *fakeServer) readLoop() {
	play := false
	defer close(s.in)
	for {
		pk, err := s.cn.ReadPacket()
		if err != nil {
			return
		}
		var p common.Packet
		var ok bool
		if play {
			p, ok = game.NewServerbound(pk.ID)
		} else {
			p, ok = config.NewServerbound(pk.ID)
		}
		if !ok {
			s.t.Errorf("unknown serverbound packet %d (play %v)", pk.ID, play)
			return
		}
		if err := unmarshal(p, pk.Payload); err != nil {
			s.t.Errorf("decode %T: %v", p, err)
			return
		}
		if _, done := p.(*config.ServerboundFinishConfiguration); done {
			play = true
		}
		s.in <- p
	}
}

// await waits for a packet that check accepts, skipping others.
func (s *fakeServer) await(what string, check func(common.Packet) bool) common.Packet {
	s.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case p, ok := <-s.in:
			if !ok {
				s.t.Fatalf("connection closed waiting for %s", what)
			}
			if check(p) {
				return p
			}
		case <-timeout:
			s.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func awaitPacket[P common.Packet](s *fakeServer) P {
	s.t.Helper()
	return s.await("a packet", func(p common.Packet) bool {
		_, ok := p.(P)
		return ok
	}).(P)
}

// serveLogin runs the login and configuration states with encryption and
// compression.
func serveLogin(t *testing.T, nc net.Conn, profile auth.GameProfile) *fakeServer {
	cn := conn.New(nc)
	intention := readAs(t, cn, handshake.NewServerbound).(*handshake.ServerboundIntention)
	if intention.ProtocolVersion != client.ProtocolVersion || intention.Intention != handshake.IntentionLogin {
		t.Fatalf("intention %+v", intention)
	}
	hello := readAs(t, cn, login.NewServerbound).(*login.ServerboundHello)
	if hello.Name != profile.Name || hello.ProfileID != profile.UUID {
		t.Fatalf("hello %+v", hello)
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{t: t, cn: cn, in: make(chan common.Packet, 4096)}
	params := crypto.SessionParams{ProtocolVersion: client.ProtocolVersion, Salt: 42, ServerName: "server", ServerKey: der, ClientName: profile.Name}
	s.send(&login.ClientboundKey{Salt: params.Salt, ServerID: params.ServerName, PublicKey: der})
	answer := readAs(t, cn, login.NewServerbound).(*login.ServerboundKey)
	session, err := crypto.ServerSession(params, key, answer.ClientKey)
	if err != nil || session.Signature != answer.Signature {
		t.Fatalf("the client's signature is not ours: %v", err)
	}
	s.send(&login.ClientboundApplyOptions{Options: login.OptionEncryption})
	_ = readAs(t, cn, login.NewServerbound).(*login.ServerboundOptionsApplied)
	cn.SetEncryption(session.Inbound, session.Outbound)
	s.send(&login.ClientboundSetupCompression{CompressionThreshold: 64})
	s.send(&login.ClientboundLoginFinished{GameProfile: profile, Options: login.OptionCompression})
	_ = readAs(t, cn, login.NewServerbound).(*login.ServerboundLoginAcknowledged)
	cn.SetCompressionThreshold(64)
	go s.readLoop()

	brand := awaitPacket[*config.ServerboundCustomPayload](s)
	if brand.Identifier != core.MinecraftID("brand") || string(brand.Data) != "\x07vanilla" {
		t.Fatalf("brand %+v", brand)
	}
	awaitPacket[*config.ServerboundClientInformation](s)
	s.send(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("dimension_type"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("overworld"), Value: simtest.DimensionTypeNBT(-64, 384)}},
	})
	s.send(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("world_clock"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("overworld"), Value: nbt.Compound{}}},
	})
	s.send(&config.ClientboundFinishConfiguration{})
	awaitPacket[*config.ServerboundFinishConfiguration](s)
	return s
}

type eventLog struct {
	mu     sync.Mutex
	events []client.Event
	wake   chan struct{}
}

func newEventLog() *eventLog { return &eventLog{wake: make(chan struct{}, 1)} }

func (l *eventLog) handle(_ *client.Client, e client.Event) {
	l.mu.Lock()
	l.events = append(l.events, e)
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// await waits for an event that check accepts, from the start of the log.
func (l *eventLog) await(t *testing.T, what string, check func(client.Event) bool) client.Event {
	t.Helper()
	return l.awaitWithin(t, what, 5*time.Second, check)
}

func (l *eventLog) awaitWithin(t *testing.T, what string, within time.Duration, check func(client.Event) bool) client.Event {
	t.Helper()
	timeout := time.After(within)
	seen := 0
	for {
		l.mu.Lock()
		events := l.events[seen:]
		seen = len(l.events)
		l.mu.Unlock()
		for _, e := range events {
			if check(e) {
				return e
			}
		}
		select {
		case <-l.wake:
		case <-timeout:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func awaitEvent[E client.Event](t *testing.T, l *eventLog) E {
	t.Helper()
	var zero E
	return l.await(t, fmt.Sprintf("event %T", zero), func(e client.Event) bool {
		_, ok := e.(E)
		return ok
	}).(E)
}

func pipeDial(server chan<- net.Conn) func(context.Context, string) (net.Conn, error) {
	return func(context.Context, string) (net.Conn, error) {
		a, b := net.Pipe()
		server <- b
		return a, nil
	}
}

func TestPipeJoinLoginConfigPlay(t *testing.T) {
	serverConns := make(chan net.Conn, 1)
	events := newEventLog()
	account := client.OfflineAccount("pipebot")
	c := client.Start(client.Options{
		Account: account,
		Address: "fake.invalid:25565",
		Dial:    pipeDial(serverConns),
		Handler: events.handle,
		Logger:  simtest.QuietLogger(),
	})
	defer c.Close()
	var nc net.Conn
	select {
	case nc = <-serverConns:
	case <-time.After(5 * time.Second):
		t.Fatal("client never dialed")
	}
	defer nc.Close()
	profile := auth.GameProfile{UUID: account.UUID(), Name: "pipebot"}
	s := serveLogin(t, nc, profile)

	s.send(&game.ClientboundLogin{
		EntityID:    7,
		MaxPlayers:  20,
		ChunkRadius: 8,
		Common:      common.CommonPlayerSpawnInfo{Dimension: core.NewIdentifier("minecraft:overworld"), GameType: core.Survival, SeaLevel: 63},
	})
	s.send(&game.ClientboundSetChunkCacheCenter{})
	s.send(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.send(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 0, Y: 63, Z: 0}, BlockState: stone()})
	s.send(&game.ClientboundPlayerPosition{TeleportID: 3, Change: core.PositionMoveRotation{Pos: core.Vec3{X: 0.5, Y: 64, Z: 0.5}}})
	awaitEvent[client.LoginEvent](t, events)
	accept := awaitPacket[*game.ServerboundAcceptTeleportation](s)
	if accept.TeleportID != 3 {
		t.Fatalf("accept %+v", accept)
	}
	awaitEvent[client.SpawnEvent](t, events)
	if id, _ := c.MinecraftID(); id != 7 {
		t.Fatalf("entity id %d", id)
	}

	s.send(&game.ClientboundKeepAlive{KeepAliveID: 42})
	s.await("keep alive 42", func(p common.Packet) bool {
		k, ok := p.(*game.ServerboundKeepAlive)
		return ok && k.KeepAliveID == 42
	})

	s.send(&game.ClientboundSystemChat{Content: chat.Text("hello there")})
	ev := awaitEvent[client.ChatEvent](t, events)
	if ev.Packet.Content() != "hello there" {
		t.Fatalf("chat %q", ev.Packet.Content())
	}
	c.Chat("hi")
	s.await("chat hi", func(p common.Packet) bool {
		m, ok := p.(*game.ServerboundChat)
		return ok && m.Message == "hi"
	})
	c.Chat("/say yo")
	s.await("command say yo", func(p common.Packet) bool {
		m, ok := p.(*game.ServerboundChatCommand)
		return ok && m.Command == "say yo"
	})

	s.await("a tick end", func(p common.Packet) bool {
		_, ok := p.(*game.ServerboundClientTickEnd)
		return ok
	})
	if c.TicksConnected() == 0 {
		t.Fatal("no ticks counted")
	}

	s.send(&game.ClientboundDisconnect{Reason: chat.Text("bye")})
	d := awaitEvent[client.DisconnectEvent](t, events)
	if chat.Plain(d.Reason) != "bye" {
		t.Fatalf("disconnect reason %q", chat.Plain(d.Reason))
	}
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("client didn't stop after the disconnect")
	}
	if c.LoggedIn() {
		t.Fatal("still logged in after disconnecting")
	}
}

// gatedConn takes nothing more from the client while its gate is locked.
type gatedConn struct {
	net.Conn
	gate sync.Mutex
}

func (g *gatedConn) Read(p []byte) (int, error) {
	g.gate.Lock()
	defer g.gate.Unlock()
	return g.Conn.Read(p)
}

// TestASlowSocketHoldsUpNobody has a server that stops reading one of two
// bots: both go on ticking, and what the slow one sent arrives in the end.
func TestASlowSocketHoldsUpNobody(t *testing.T) {
	serverConns := make(chan net.Conn, 1)
	var ticks sync.Map
	count := func(c *client.Client) int32 {
		n, _ := ticks.LoadOrStore(c, new(atomic.Int32))
		return n.(*atomic.Int32).Load()
	}
	swarm := client.NewSwarm(client.SwarmOptions{
		Address: "fake.invalid:25565", Dial: pipeDial(serverConns), Logger: simtest.QuietLogger(), ReconnectDelay: -1,
		Handler: func(c *client.Client, e client.Event) {
			if _, ok := e.(client.TickEvent); ok {
				n, _ := ticks.LoadOrStore(c, new(atomic.Int32))
				n.(*atomic.Int32).Add(1)
			}
		},
	})
	defer swarm.Close()
	var bots []*client.Client
	var servers []*fakeServer
	var gates []*gatedConn
	for i, name := range []string{"slow", "quick"} {
		account := client.OfflineAccount(name)
		bots = append(bots, swarm.Add(account, nil))
		nc := &gatedConn{Conn: <-serverConns}
		defer nc.Close()
		s := serveLogin(t, nc, auth.GameProfile{UUID: account.UUID(), Name: name})
		s.send(&game.ClientboundLogin{
			EntityID: core.MinecraftEntityID(7 + i), MaxPlayers: 20, ChunkRadius: 8,
			Common: common.CommonPlayerSpawnInfo{Dimension: core.NewIdentifier("minecraft:overworld"), GameType: core.Survival, SeaLevel: 63},
		})
		awaitPacket[*game.ServerboundClientTickEnd](s)
		servers, gates = append(servers, s), append(gates, nc)
	}

	gates[0].gate.Lock()
	time.Sleep(100 * time.Millisecond)
	before := []int32{count(bots[0]), count(bots[1])}
	bots[0].Chat("is anybody there")
	until := time.Now().Add(5 * time.Second)
	for i, bot := range bots {
		for count(bot) < before[i]+20 {
			if time.Now().After(until) {
				t.Fatalf("bot %d ticked %d times while the server read nothing of bot 0", i, count(bot)-before[i])
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	gates[0].gate.Unlock()
	servers[0].await("the chat message", func(p common.Packet) bool {
		m, ok := p.(*game.ServerboundChat)
		return ok && m.Message == "is anybody there"
	})
}

func TestPipeLoginDisconnect(t *testing.T) {
	serverConns := make(chan net.Conn, 1)
	go func() {
		nc := <-serverConns
		defer nc.Close()
		cn := conn.New(nc)
		if _, err := cn.ReadPacket(); err != nil {
			return
		}
		if _, err := cn.ReadPacket(); err != nil {
			return
		}
		payload, _ := common.Marshal(&login.ClientboundLoginDisconnect{Reason: chat.Text("full")})
		cn.WritePacket(conn.Packet{ID: (&login.ClientboundLoginDisconnect{}).ID(), Payload: payload})
	}()
	_, err := client.Join(context.Background(), client.Options{
		Address: "fake.invalid",
		Dial:    pipeDial(serverConns),
		Logger:  simtest.QuietLogger(),
	})
	var de *client.DisconnectError
	if !errors.As(err, &de) || chat.Plain(de.Reason) != "full" {
		t.Fatalf("err %v", err)
	}
}

// Disconnecting while the connection is still being made cancels it
// (patch 0008).
func TestDisconnectCancelsPendingConnection(t *testing.T) {
	dialing := make(chan struct{})
	c := client.Start(client.Options{
		Address: "fake.invalid",
		Logger:  simtest.QuietLogger(),
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			close(dialing)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	<-dialing
	c.Disconnect()
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the pending connection wasn't cancelled")
	}
}

func TestPingStatus(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		cn := conn.New(nc)
		intention := readAs(t, cn, handshake.NewServerbound).(*handshake.ServerboundIntention)
		if intention.Intention != handshake.IntentionStatus {
			t.Errorf("intention %+v", intention)
			return
		}
		_ = readAs(t, cn, status.NewServerbound).(*status.ServerboundStatusRequest)
		online := &status.Players{Max: 20, Online: 3}
		s := &fakeServer{t: t, cn: cn}
		s.send(&status.ClientboundStatusResponse{Description: chat.Text("a server"), Players: online, Version: &status.Version{Name: client.VersionName, Protocol: client.ProtocolVersion}})
		ping := readAs(t, cn, status.NewServerbound).(*status.ServerboundPingRequest)
		s.send(&status.ClientboundPongResponse{Time: ping.Time})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := client.Ping(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if got.Response == nil || got.Response.Players.Online != 3 || chat.Plain(got.Response.Description) != "a server" {
		t.Fatalf("status %+v", got.Response)
	}
}

func unmarshal(p common.Packet, payload []byte) error {
	r := buf.NewReader(payload)
	p.Read(r)
	return r.Err()
}
