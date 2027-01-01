package bedrock

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// localServer is a small server on this machine that hands each player who
// joins to a function.
func localServer(t *testing.T, serve func(l *minecraft.Listener, c *minecraft.Conn)) string {
	t.Helper()
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	free.Close()
	l, err := minecraft.ListenConfig{AuthenticationDisabled: true, StatusProvider: minecraft.NewStatusProvider("test", "test"), MaximumPlayers: 4,
		ErrorLog: slog.New(slog.NewTextHandler(io.Discard, nil))}.Listen("nethernet", addr)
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
			go serve(l, c.(*minecraft.Conn))
		}
	}()
	return addr
}

func testGame() minecraft.GameData {
	return minecraft.GameData{WorldName: "test", EntityRuntimeID: 5, EntityUniqueID: 5, PlayerPosition: vec{.5, 70, .5}, PlayerGameMode: packet.GameTypeSurvival, ChunkRadius: 4, Time: 1000,
		CustomBlocks: []protocol.BlockEntry{{Name: "test:block", Properties: map[string]any{"components": map[string]any{}}}},
		Items:        []protocol.ItemEntry{{Name: "test:item", RuntimeID: 4000, Data: map[string]any{}}}}
}

// control asks a running session, as a script does.
type control struct {
	t     *testing.T
	calls chan Call
	ended chan error
}

func startPlay(t *testing.T, addr string) *control {
	c := &control{t, make(chan Call), make(chan error, 1)}
	go func() { c.ended <- Play(addr, "Tester", c.calls) }()
	return c
}

func (c *control) ask(r object) (Reply, bool) {
	c.t.Helper()
	data, _ := json.Marshal(r)
	reply := make(chan Reply, 1)
	select {
	case c.calls <- Call{data, reply}:
	case err := <-c.ended:
		c.ended <- err
		return Reply{}, false
	case <-time.After(20 * time.Second):
		c.t.Fatal("the session takes no request")
	}
	select {
	case r := <-reply:
		return r, true
	case <-time.After(20 * time.Second):
		c.t.Fatal("no answer to", r)
	}
	return Reply{}, false
}

// until asks for the state until it is as wanted.
func (c *control) until(what string, ok func(state map[string]any) bool) map[string]any {
	c.t.Helper()
	var state map[string]any
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		r, alive := c.ask(object{"cmd": "state"})
		if !alive {
			c.t.Fatalf("the session ended while waiting for %s: %v, last %v", what, <-c.ended, state["session"])
		}
		state = nil
		if json.Unmarshal(r.Result, &state) == nil && ok(state) {
			return state
		}
	}
	c.t.Fatalf("no %s: %v", what, state)
	return nil
}

func TestPlayOverALocalConnection(t *testing.T) {
	received := make(chan packet.Packet, 1024)
	second := localServer(t, func(l *minecraft.Listener, c *minecraft.Conn) {
		d := testGame()
		d.WorldName, d.Dimension = "second", 1
		if c.StartGame(d) != nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
		_ = l.Disconnect(c, "the second server closes")
	})
	host, port, _ := net.SplitHostPort(second)
	first := localServer(t, func(_ *minecraft.Listener, c *minecraft.Conn) {
		if c.StartGame(testGame()) != nil {
			return
		}
		_ = c.WritePacket(&packet.NetworkStackLatency{Timestamp: 1234000000, NeedsResponse: true})
		_ = c.WritePacket(&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "hello"})
		_ = c.WritePacket(&packet.LabTable{})
		_ = c.Flush()
		for {
			pk, err := c.ReadPacket()
			if err != nil {
				return
			}
			select {
			case received <- pk:
			default:
			}
			if chat, ok := pk.(*packet.Text); ok && chat.Message == "move me" {
				n := uint16(0)
				for _, d := range port {
					n = n*10 + uint16(d-'0')
				}
				_ = c.WritePacket(&packet.Transfer{Address: host, Port: n})
				_ = c.Flush()
			}
		}
	})
	c := startPlay(t, first)
	state := c.until("title", func(s map[string]any) bool {
		return s["in_world"] == true && at(t, s, "hud", "title", "text") == "hello" && s["frame_count"].(float64) > 5
	})
	if at(t, state, "packets", "received", "StartGame") != 1. || !slices.Contains(at(t, state, "packets", "ignored").([]any), any("LabTable")) || at(t, state, "session", "latency_answers") != 1. {
		t.Error("the packets of the join count too", state["packets"], state["session"])
	}
	r, _ := c.ask(object{"cmd": "registry", "kind": "blocks"})
	if !strings.Contains(string(r.Result), "test:block") {
		t.Error("the custom block", r)
	}
	if r, _ := c.ask(object{"cmd": "nonsense"}); !r.Failed || !strings.Contains(r.Error, "unsupported command") {
		t.Error(r)
	}
	c.ask(object{"cmd": "chat", "text": "move me"})
	moved := c.until("second world", func(s map[string]any) bool { return s["dimension"] == 1. })
	if at(t, moved, "in_world") != true {
		t.Error("the session goes on in the second server", moved["session"])
	}
	latency, inputs := false, 0
	for len(received) > 0 {
		switch p := (<-received).(type) {
		case *packet.NetworkStackLatency:
			latency = p.Timestamp == 1234000000
		case *packet.PlayerAuthInput:
			inputs++
		}
	}
	if !latency || inputs < 2 {
		t.Error("the answer to the latency, and the input of each tick", latency, inputs)
	}
	last := c.until("disconnect", func(s map[string]any) bool { return s["in_world"] == false && s["disconnect"] != nil })
	if at(t, last, "disconnect", "message") != "the second server closes" {
		t.Error(last["disconnect"])
	}
	select {
	case err := <-c.ended:
		if err == nil || !strings.Contains(err.Error(), "the second server closes") {
			t.Error("the reason is in the error", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("play goes on after the disconnect")
	}
}

func TestPlayTellsWhyItCannotJoin(t *testing.T) {
	addr := localServer(t, func(l *minecraft.Listener, c *minecraft.Conn) { _ = l.Disconnect(c, "the server is full") })
	c := startPlay(t, addr)
	select {
	case err := <-c.ended:
		if err == nil || !strings.Contains(err.Error(), "the server is full") {
			t.Error(err)
		}
	case <-time.After(40 * time.Second):
		t.Error("play does not give up")
	}
}
