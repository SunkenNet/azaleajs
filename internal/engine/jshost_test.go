package engine

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
)

// startJSHost is a script host over e with the engine's game data, as azaleajs-js's tests start one.
func startJSHost(t *testing.T, e *Engine, scenario string) *js.Host {
	t.Helper()
	var stderr io.Writer = io.Discard
	if os.Getenv("AZALEAJS_TEST_STDERR") != "" {
		stderr = os.Stderr
	}
	host, err := js.StartHost(e, js.HostConfig{Threads: 1, Cwd: t.TempDir(), Scenario: scenario, Game: HostGameData{},
		Stdout: io.Discard, Stderr: stderr})
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	t.Cleanup(host.Stop)
	return host
}

func evalJS(t *testing.T, host *js.Host, code string) jsonv.Value {
	t.Helper()
	value, err := host.Call(0, "__azaleajs_eval", jsonv.Obj("code", code), 120*time.Second)
	if err != nil {
		t.Fatalf("eval: %v\n%s", err, code)
	}
	return value
}

// waitJS evaluates code every 50 ms until it gives something other than null or false.
func waitJS(t *testing.T, host *js.Host, code string, timeout time.Duration) jsonv.Value {
	t.Helper()
	until := time.Now().Add(timeout)
	for {
		value := evalJS(t, host, code)
		if value != nil && value != false {
			return value
		}
		if time.Now().After(until) {
			t.Fatalf("timed out waiting for: %s", code)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// packetVariant is the name of a serverbound packet as azalea's ServerboundGamePacket variant (UseItemOn for
// ServerboundUseItemOn), which the Rust tests match on.
func packetVariant(p game.ServerboundPacket) string {
	name := fmt.Sprintf("%T", p)
	name = name[strings.LastIndexByte(name, '.')+1:]
	return strings.TrimPrefix(name, "Serverbound")
}

func waitSentVariant(t *testing.T, bot *SimulatedBot, name string) game.ServerboundPacket {
	t.Helper()
	packet, ok := bot.WaitSent(5*time.Second, func(p game.ServerboundPacket) bool { return packetVariant(p) == name })
	if !ok {
		t.Fatalf("the bot did not send %s", name)
	}
	return packet
}

// jsSimBot joins a simulated bot from JavaScript (Client.join with simulated: true, after setup ran in the same
// runtime) and puts it in the overworld at (x, 64, z) on a stone floor. setup must return the bot's id.
func jsSimBot(t *testing.T, e *Engine, host *js.Host, setup string, x, z int32) *SimulatedBot {
	t.Helper()
	id, ok := jsonv.AsU64(evalJS(t, host, setup))
	if !ok {
		t.Fatal("setup gives no bot id")
	}
	bot, ok := e.SimulatedBot(js.BotID(id), 10*time.Second)
	if !ok {
		t.Fatal("no simulated bot")
	}
	if err := bot.JoinWorld(x, z); err != nil {
		t.Fatal(err)
	}
	return bot
}

func TestAScriptJoinsASimulatedBot(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	host := startJSHost(t, e, "simulation")
	jsSimBot(t, e, host, `
		const { Client } = await import('azaleajs:client');
		const client = Client.join({ username: 'js_sim', simulated: true });
		globalThis.client = client;
		globalThis.spawned = false;
		client.on('spawn', () => { globalThis.spawned = true; });
		return client._id;`, 0, 0)
	waitJS(t, host, "return globalThis.spawned;", 10*time.Second)
	position := waitJS(t, host, "const p = client.position(); return p.y === 64 ? [p.x, p.y, p.z] : null;", 10*time.Second)
	if got := jsonv.Marshal(position); got != "[0.5,64,0.5]" {
		t.Fatalf("position %s", got)
	}
}
