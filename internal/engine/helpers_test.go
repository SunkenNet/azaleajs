package engine

import (
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
)

type chanSink struct{ messages chan js.BotMsg }

func newSink() chanSink { return chanSink{messages: make(chan js.BotMsg, 1<<16)} }

func (s chanSink) Send(message js.BotMsg) {
	select {
	case s.messages <- message:
	default:
	}
}

// started waits for the bot's Started and gives its ops.
func (s chanSink) started(t *testing.T) *BotCtl {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case message := <-s.messages:
			switch message := message.(type) {
			case js.Started:
				return message.Ctl.(*BotCtl)
			case js.Ended:
				t.Fatalf("the bot ended: %s", message.Reason)
			}
		case <-timeout:
			t.Fatal("no Started within 10 s")
		}
	}
}

// eventNamed waits for an event of the bot, up to timeout.
func (s chanSink) eventNamed(name string, timeout time.Duration) (js.Event, bool) {
	until := time.After(timeout)
	for {
		select {
		case message := <-s.messages:
			if event, ok := message.(js.Event); ok && event.Name == name {
				return event, true
			}
		case <-until:
			return js.Event{}, false
		}
	}
}

func waitUntil(timeout time.Duration, condition func() bool) bool {
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		if condition() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func simSpec(name string) js.BotSpec {
	return js.BotSpec{Username: name, Address: "127.0.0.1:25565", Auth: js.AuthOffline{}, ViewDistance: 4, Simulated: true}
}

func spawnSim(t *testing.T, e *Engine, name string) (*SimulatedBot, chanSink) {
	t.Helper()
	sink := newSink()
	id := e.NextBotID()
	e.Spawn(id, simSpec(name), sink)
	bot, ok := e.SimulatedBot(id, 10*time.Second)
	if !ok {
		t.Fatal("no simulated bot")
	}
	return bot, sink
}

// joinSim is a simulated bot in the overworld at (x, 64, z), on a stone floor.
func joinSim(t *testing.T, e *Engine, name string, x, z int32) (*SimulatedBot, chanSink) {
	t.Helper()
	bot, sink := spawnSim(t, e, name)
	if err := bot.JoinWorld(x, z); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(10*time.Second, func() bool { _, ok := bot.Client.Entity(); return ok }) {
		t.Fatal("the bot has no entity")
	}
	return bot, sink
}

func call(t *testing.T, ctl *BotCtl, op string, args jsonv.Value) jsonv.Value {
	t.Helper()
	result, err := Call(ctl, op, args)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	done, ok := result.(js.Done)
	if !ok {
		t.Fatalf("%s is pending", op)
	}
	if text, ok := done.Value.(jsonv.Raw); ok {
		return parse(t, string(text))
	}
	return done.Value
}

func callJSON(t *testing.T, ctl *BotCtl, op string, args string) string {
	t.Helper()
	return jsonv.Marshal(call(t, ctl, op, parse(t, args)))
}

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	value, err := jsonv.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// settle polls a pending op every 10 ms until it settles, up to timeout.
func settle(t *testing.T, result js.OpResult, timeout time.Duration) (jsonv.Value, error) {
	t.Helper()
	pending, ok := result.(js.Pending)
	if !ok {
		return result.(js.Done).Value, nil
	}
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		settled, value, err := pending.Poll()
		if settled {
			return value, err
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the op did not settle within %v", timeout)
	return nil, nil
}

func isTickEnd(packet game.ServerboundPacket) bool {
	_, ok := packet.(*game.ServerboundClientTickEnd)
	return ok
}

func countTickEnds(bot *SimulatedBot) int {
	count := 0
	for _, packet := range bot.TakeSent() {
		if isTickEnd(packet) {
			count++
		}
	}
	return count
}
