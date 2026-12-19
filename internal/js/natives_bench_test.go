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
	engine := newFakeEngine()
	shared := &Shared{Engine: engine, Engines: []Engine{engine}, Game: NoGameData{}, report: NewReport("bench")}
	shared.kv.value = map[string]jsonv.Value{}
	machine, err := newVM(&moduleLoader{})
	if err != nil {
		b.Fatal(err)
	}
	defer machine.close()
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
	for _, call := range []struct{ name, code string }{
		{"op", "__azaleajs.op(1, 'position', '{\"a\":1}')"},
		{"now", "__azaleajs.now()"},
		{"scan", "__azaleajs.scan(1, [8, 4, 4, 2, 0, 0], out)"},
		{"count", "__azaleajs.count('moves', 1)"},
	} {
		b.Run(call.name, func(b *testing.B) {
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
