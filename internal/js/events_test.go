package js

import (
	"fmt"
	"io"
	"sync/atomic"
	"testing"

	"azaleajs/internal/js/jsonv"
)

// clientRuntime is a runtime with one bot of the real Client class, `client`, whose messages the test hands over.
func clientRuntime(t testing.TB) (*runtimeLoop, BotID) {
	t.Helper()
	resolver := ScriptResolver{Dirs: NewScriptDirs(nil), Cwd: t.TempDir()}
	m, err := newVM(&moduleLoader{resolve: resolver.ResolveName, load: ModuleSource})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.close)
	engine := newFakeEngine()
	engine.still = true
	shared := &Shared{Engine: engine, Engines: []Engine{engine}, Game: NoGameData{}, Stderr: io.Discard, Load: make([]atomic.Uint64, 1),
		report: NewReport("events")}
	bots := newBotMailbox()
	state := &rtState{ctls: map[BotID]Backend{}, names: map[BotID]string{}, clock: NewScriptClock(engine.sprint)}
	if err := install(m, state, shared, bots); err != nil {
		t.Fatal(err)
	}
	if err := m.evalModule(`
      import { Client } from 'azaleajs:client';
      globalThis.Client = Client;
      globalThis.client = Client.join({ username: 'one', simulated: true });
      globalThis.heard = [];
      globalThis.hear = (name) => client.on(name, (data) => heard.push(name + ' ' + JSON.stringify(data)));
      globalThis.expect = (...want) => {
        const got = JSON.stringify(heard);
        heard.length = 0;
        if (got !== JSON.stringify(want)) { throw new Error('heard ' + got + ', want ' + JSON.stringify(want)); }
      };
    `); err != nil {
		t.Fatal(err)
	}
	r := &runtimeLoop{machine: m, state: state, shared: shared, bots: bots}
	r.drain()
	return r, BotID(engine.nextID.Load())
}

func (r *runtimeLoop) eval(t testing.TB, code string) {
	t.Helper()
	if err := r.machine.evalScript(code + "; undefined"); err != nil {
		t.Fatal(err)
	}
}

// drain hands over what is queued.
func (r *runtimeLoop) drain() (handled int) {
	for {
		message, ok := r.bots.TryRecv()
		if !ok {
			return handled
		}
		handled += r.handleBotMessage(message)
	}
}

func TestBlockUpdatesAreAnEventForEachBlock(t *testing.T) {
	r, id := clientRuntime(t)
	r.eval(t, "client.on('blockUpdate', ({ position, state }) => { heard.push(position.x + ',' + position.y + ',' + position.z + ' ' + state);"+
		"if (position.x === 5) { throw new Error('a listener fails'); } })")
	r.eval(t, "hear('other')")
	r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{1, -2, 3, 0}})
	r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{5, 6, 7, 0, 8, 9, 10, 0}})
	r.bots.Send(BlockUpdates{ID: id + 1, Blocks: []int32{0, 0, 0, 0}})
	r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{11, 12, 13, 0}})
	r.bots.Send(Event{ID: id, Name: "other", Data: jsonv.Int(1)})
	r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{14, 15, 16, 0}})
	// The first two are one message, as nothing came between them.
	if handled := r.drain(); handled != 5 {
		t.Errorf("%d messages", handled)
	}
	r.eval(t, "expect('1,-2,3 null', '5,6,7 null', '8,9,10 null', '11,12,13 null', 'other 1', '14,15,16 null')")
	r.eval(t, "client.on('blockUpdate', () => client._onEnded('quit'))")
	r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{1, 1, 1, 0, 2, 2, 2, 0}})
	r.drain()
	r.eval(t, "expect('1,1,1 null')")
}

// The engine keeps events to itself once one found no listener, until there is one again.
func TestEventsNobodyListensTo(t *testing.T) {
	r, id := clientRuntime(t)
	event := func(name string, n int) {
		r.bots.Send(Event{ID: id, Name: name, Data: jsonv.Obj("n", jsonv.Int(int64(n)))})
	}
	deaf := func(names ...string) {
		t.Helper()
		if got := r.bots.deaf[id]; len(got) != len(names) {
			t.Fatalf("deaf to %v, want %v", got, names)
		}
		for _, name := range names {
			if _, ok := r.bots.deaf[id][name]; !ok {
				t.Fatalf("not deaf to %s", name)
			}
		}
	}
	woken := func() bool {
		select {
		case <-r.bots.notify:
			return true
		default:
			return false
		}
	}
	r.drain()
	event("takeItemEntity", 1)
	event("addEntity", 2)
	r.bots.Send(PositionedSound{ID: id, Name: "a"})
	r.drain()
	deaf("takeItemEntity", "addEntity", "sound")
	woken()
	event("takeItemEntity", 3)
	r.bots.Send(PositionedSound{ID: id, Name: "a"})
	if woken() {
		t.Error("woken for nothing")
	}
	// Queued before there is a listener, handed over after: heard, as the listener came with an earlier message.
	r.eval(t, "client.once('spawn', () => hear('takeItemEntity'))")
	r.drain()
	event("spawn", 0)
	event("takeItemEntity", 4)
	r.drain()
	deaf("addEntity", "sound")
	r.eval(t, `expect('takeItemEntity {"n":4}')`)
	event("takeItemEntity", 5)
	if !woken() {
		t.Error("not woken for an event with a listener")
	}
	r.drain()
	r.eval(t, `expect('takeItemEntity {"n":5}'); client.removeAllListeners('takeItemEntity')`)
	event("takeItemEntity", 6)
	r.drain()
	deaf("addEntity", "sound", "takeItemEntity")
	// The client keeps these itself, whoever listens.
	r.bots.Send(Event{ID: id, Name: "gameEvent", Data: jsonv.Obj("event", "StartRaining")})
	r.bots.Send(Event{ID: id, Name: "gameEvent", Data: jsonv.Obj("event", "StopRaining")})
	r.drain()
	deaf("addEntity", "sound", "takeItemEntity")
	r.eval(t, "if (client.raining !== false) { throw new Error('raining') }")
	r.shared.Load[0].Add(1)
	r.handleBotMessage(Ended{ID: id, Reason: "done"})
	if len(r.bots.deaf) != 0 {
		t.Errorf("kept %v of a bot that is gone", r.bots.deaf)
	}
}

// A client whose emit is not the usual one may want every event.
func TestAnEmitOfItsOwnHearsEveryEvent(t *testing.T) {
	r, id := clientRuntime(t)
	r.eval(t, "const emit = client.emit; client.emit = function (name, ...args) { heard.push(name); return emit.call(this, name, ...args); }")
	for range 2 {
		r.bots.Send(Event{ID: id, Name: "takeItemEntity"})
		r.bots.Send(BlockUpdates{ID: id, Blocks: []int32{1, 2, 3, 0}})
		r.drain()
	}
	r.eval(t, "expect('takeItemEntity', 'blockUpdate', 'takeItemEntity', 'blockUpdate')")
}

func BenchmarkBlockUpdates(b *testing.B) {
	for _, blocks := range []int{1, 16} {
		b.Run(fmt.Sprint(blocks), func(b *testing.B) {
			r, id := clientRuntime(b)
			r.eval(b, "globalThis.count = 0; client.on('blockUpdate', () => { count++; })")
			update := BlockUpdates{ID: id}
			for n := range blocks {
				update.Blocks = append(update.Blocks, int32(n), 64, -3, 0)
			}
			b.ReportAllocs()
			for b.Loop() {
				r.handleBotMessage(update)
			}
		})
	}
}

// While its ticks are held a runtime isn't woken for each, and gets those handed over in one go.
func TestTicksOfAGroupAreOneTurn(t *testing.T) {
	r, id := clientRuntime(t)
	r.eval(t, "globalThis.second = Client.join({ username: 'two', simulated: true });"+
		"client.on('tick', () => { heard.push('one ' + client._ticks); throw new Error('a listener fails'); });"+
		"second.on('tick', () => heard.push('two ' + second._ticks))")
	r.drain()
	woken := func() bool {
		select {
		case <-r.bots.notify:
			return true
		default:
			return false
		}
	}
	// By the bots' start.
	woken()
	tick := func(bot BotID, count uint32) {
		ticks := &atomic.Uint32{}
		ticks.Store(count)
		r.bots.Send(Tick{ID: bot, Ticks: ticks})
	}
	handle := func(want int) {
		t.Helper()
		message, ok := r.bots.TryRecv()
		if !ok {
			t.Fatal("nothing is queued")
		}
		if handled := r.handleBotMessage(message); handled != want {
			t.Errorf("%d messages were handled, want %d", handled, want)
		}
	}
	r.bots.HoldTicks()
	r.bots.HoldTicks()
	tick(id, 1)
	tick(id+1, 3)
	tick(id+7, 1)
	if woken() {
		t.Fatal("woken for a held tick")
	}
	r.bots.HandOverTicks(false)
	if !woken() {
		t.Fatal("not woken for what is handed over")
	}
	r.bots.Send(Event{ID: id, Name: "other", Data: nil})
	handle(3)
	handle(1)
	r.eval(t, "expect('one 1', 'two 3')")
	if woken(); r.bots.Len() != 0 {
		t.Fatalf("%d messages are left", r.bots.Len())
	}
	// Nothing new: no reason to wake it.
	r.bots.HandOverTicks(true)
	if woken() {
		t.Fatal("woken for nothing")
	}
	tick(id, 1)
	if woken() {
		t.Fatal("one hold was left")
	}
	r.bots.HandOverTicks(true)
	if !woken() {
		t.Fatal("not woken at the end")
	}
	tick(id+1, 1)
	if !woken() {
		t.Fatal("not woken for a tick outside of a hold")
	}
	handle(2)
	r.eval(t, "expect('one 2', 'two 4')")
}
