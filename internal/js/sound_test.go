package js

import (
	"io"
	"math"
	"strconv"
	"testing"

	"azaleajs/internal/js/jsonv"
)

func soundRuntime(t testing.TB) *runtimeLoop {
	t.Helper()
	resolver := ScriptResolver{Dirs: NewScriptDirs(nil), Cwd: t.TempDir()}
	m, err := newVM(&moduleLoader{resolve: resolver.ResolveName, load: ModuleSource})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.close)
	engine := newFakeEngine()
	shared := &Shared{Engine: engine, Engines: []Engine{engine}, Game: NoGameData{}, Stderr: io.Discard, report: NewReport("sound")}
	state := &rtState{clock: NewScriptClock(engine.sprint)}
	bots := newBotMailbox()
	if err := install(m, state, shared, bots); err != nil {
		t.Fatal(err)
	}
	if err := m.evalModule(`
      import { registerBot } from 'azaleajs:runtime';
      import { EventEmitter } from 'azaleajs:events';
      import { Senses } from 'azaleajs:senses';
      const client = new EventEmitter();
      client.position = () => ({ x: 0, y: 64, z: 0 });
      client.health = () => 20;
      const senses = new Senses({});
      senses.attach(client);
      globalThis.heard = 0;
      registerBot(1, {
        onEvent(name, data) {
          client.emit(name, data);
          globalThis.heard++;
          globalThis.last = data;
        },
      });
    `); err != nil {
		t.Fatal(err)
	}
	return &runtimeLoop{machine: m, state: state, shared: shared, bots: bots}
}

// A nearby footstep delivered through the same runtime and hearing listener as a player.
func BenchmarkPositionedSound(b *testing.B) {
	r := soundRuntime(b)
	b.ReportAllocs()
	for b.Loop() {
		r.handleBotMessage(PositionedSound{ID: 1, Name: "block.stone.step", X: 49, Y: 512, Z: -20, Volume: 1, Pitch: 0.5})
	}
	if err := r.machine.evalScript("if (heard !== " + strconv.Itoa(b.N) + ") throw new Error('missing sound')"); err != nil {
		b.Fatal(err)
	}
}

func TestSoundDispatch(t *testing.T) {
	r := soundRuntime(t)
	sound := PositionedSound{ID: 1, Name: "block.stone.step", X: 49, Y: 512, Z: -20, Volume: 1, Pitch: 0.5}
	r.handleBotMessage(sound)
	if err := r.machine.evalScript(`
   if (heard !== 1 || JSON.stringify(last) !== '{"name":"block.stone.step","position":{"x":6.125,"y":64,"z":-2.5},"volume":1,"pitch":0.5}') throw Error(JSON.stringify(last));
   globalThis.first = last;
 `); err != nil {
		t.Fatal(err)
	}
	r.handleBotMessage(Event{ID: 1, Name: "other", Data: jsonv.Obj("id", jsonv.Int(7))})
	if err := r.machine.evalScript("if (heard !== 2 || last.id !== 7) throw Error('out of order')"); err != nil {
		t.Fatal(err)
	}
	sound.Pitch = float32(math.Inf(1))
	sound.Volume = float32(math.NaN())
	r.handleBotMessage(sound)
	if err := r.machine.evalScript("if (heard !== 3 || last.pitch !== null || last.volume !== null || first.pitch !== 0.5) throw Error('sound changed')"); err != nil {
		t.Fatal(err)
	}
}
