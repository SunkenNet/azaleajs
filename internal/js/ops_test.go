package js

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"azaleajs/internal/js/jsonv"
)

// A bot's ops reach its Backend with their arguments as JSON: one answered at once, one that takes a few ticks, one
// that fails; and the disconnect is an op too.
func TestOpsReachTheBackend(t *testing.T) {
	engine := newFakeEngine()
	engine.answers["position"] = func(jsonv.Value) (OpResult, error) {
		return Done{Value: jsonv.Obj("x", jsonv.Float(0.5), "y", jsonv.Int(64), "z", jsonv.Float(-2.5))}, nil
	}
	engine.answers["goto"] = func(args jsonv.Value) (OpResult, error) {
		polls := atomic.Int32{}
		return Pending{Poll: func() (bool, jsonv.Value, error) {
			if polls.Add(1) < 3 {
				return false, nil, nil
			}
			return true, jsonv.Obj("reached", jsonv.Get(args, "x")), nil
		}}, nil
	}
	engine.answers["dig"] = func(jsonv.Value) (OpResult, error) {
		return Pending{Poll: func() (bool, jsonv.Value, error) { return true, nil, errors.New("too hard") }}, nil
	}
	engine.answers["explode"] = func(jsonv.Value) (OpResult, error) { return nil, errors.New("no such op") }
	host := startTestHost(t, engine, 1, nil, "")
	result := mustEval(t, host, 0, `
        const rt = await import('azaleajs:runtime');
        const { Client } = await import('azaleajs:client');
        const client = Client.join({ username: 'op_bot', simulated: true });
        while (!client._started) await new Promise((resolve) => setTimeout(resolve, 5));
        const position = rt.op(client._id, 'position');
        const reached = await rt.opAsync(client._id, 'goto', { x: 7, note: 'é"\n' });
        const dug = await rt.opAsync(client._id, 'dig', {}).then(() => 'dug', (error) => error.message);
        let exploded;
        try { rt.op(client._id, 'explode'); } catch (error) { exploded = error.message; }
        client.disconnect();
        return { position, reached, dug, exploded };`)
	jsonEqual(t, result, `{"position":{"x":0.5,"y":64,"z":-2.5},"reached":{"reached":7},"dug":"too hard",`+
		`"exploded":"no such op"}`, "answers")
	var names []string
	for _, call := range engine.recorded() {
		names = append(names, call.Name)
		if call.Name == "goto" && call.Args != `{"x":7,"note":"é\"\n"}` {
			t.Error(call.Args)
		}
	}
	for _, name := range []string{"position", "goto", "dig", "explode", "disconnect"} {
		if !slices.Contains(names, name) {
			t.Error(name, "not sent:", names)
		}
	}
}
