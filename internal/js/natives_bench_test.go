package js

import (
	"fmt"
	"testing"

	"azaleajs/internal/js/jsonv"
)

// benchBackend answers every op with the same position and scans eight values.
type benchBackend struct{}

var benchPosition = jsonv.Obj("x", jsonv.Float(1.5), "y", jsonv.Float(64), "z", jsonv.Float(-3.5))

func (benchBackend) Call(string, jsonv.Value) (OpResult, error) {
	return Done{Value: benchPosition}, nil
}

func (benchBackend) Scan(_ ScanParams, out *[]int32) bool {
	*out = append(*out, 1, 2, 3, 4, 5, 6, 7, 8)
	return true
}

func (benchBackend) Disconnect() {}

// BenchmarkNative is a native's round trip from JavaScript: arguments in, the Go function, the answer back.
func BenchmarkNative(b *testing.B) {
	for _, call := range []struct{ name, code string }{
		{"op", "__azaleajs.op(1, 'position', '{\"a\":1}')"},
		{"now", "__azaleajs.now()"},
		{"scan", "__azaleajs.scan(1, [8, 4, 4, 2, 0, 0], out)"},
		{"count", "__azaleajs.count('moves', 1)"},
	} {
		b.Run(call.name, func(b *testing.B) {
			machine := benchMachine(b)
			b.ReportAllocs()
			source := fmt.Sprintf("(() => { const out = new Int32Array(16); for (let i = 0; i < %d; i++) { %s; } })();",
				b.N, call.code)
			b.ResetTimer()
			if err := machine.evalScript(source); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// benchMachine is an engine with the natives; it stays on the goroutine that asked for it.
func benchMachine(b *testing.B) *vm {
	b.Helper()
	engine := newFakeEngine()
	shared := &Shared{Engine: engine, Engines: []Engine{engine}, Game: NoGameData{}, report: NewReport("bench")}
	shared.kv.value = map[string]jsonv.Value{}
	machine, err := newVM(&moduleLoader{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(machine.close)
	state := &rtState{
		ctls:            map[BotID]Backend{1: benchBackend{}},
		names:           map[BotID]string{},
		cancelled:       map[uint64]bool{},
		quitBeforeStart: map[BotID]bool{},
		replies:         map[uint64]chan<- CallResult{},
		clock:           NewScriptClock(engine.sprint),
	}
	if err := install(machine, state, shared, botMailbox{newMailbox[BotMsg]()}); err != nil {
		b.Fatal(err)
	}
	return machine
}

// BenchmarkScript is what bots do most: read an answer's JSON, look through maps and arrays, and wait on promises.
func BenchmarkScript(b *testing.B) {
	for _, work := range []struct{ name, code string }{
		{"json", "sum += JSON.parse(text).items.length"},
		{"search", "let best = null; for (const item of items) { const d = (item.x - (i & 63)) ** 2 + item.z ** 2; if (best === null || d < best.d) { best = { d, item }; } } sum += best.item.x"},
		{"maps", "const seen = new Map(); for (const item of items) { seen.set(item.name, (seen.get(item.name) ?? 0) + item.count); } sum += seen.size"},
	} {
		b.Run(work.name, func(b *testing.B) {
			machine := benchMachine(b)
			b.ReportAllocs()
			source := fmt.Sprintf(`(() => {
        const items = [];
        for (let i = 0; i < 100; i++) { items.push({ name: 'minecraft:item_' + (i & 15), count: i & 7, x: i, z: 100 - i }); }
        const text = JSON.stringify({ items });
        let sum = 0;
        for (let i = 0; i < %d; i++) { %s; }
        return sum;
      })();`, b.N, work.code)
			b.ResetTimer()
			if err := machine.evalScript(source); err != nil {
				b.Fatal(err)
			}
		})
	}
}
