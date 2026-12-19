package engine

import (
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

func TestABotLetGoBeforeItStartedIsDisconnectedWhenItDoes(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	host := startJSHost(t, e, "early-quit")
	// Join and let go in one call: the runtime cannot have handled the bot's start in between.
	result := evalJS(t, host, `
		const { Client } = await import('azaleajs:client');
		const client = Client.join({ username: 'early_quit', simulated: true });
		client.disconnect();
		return { id: client._id, ended: client._ended };
	`)
	if ended, _ := jsonv.AsBool(jsonv.Get(result, "ended")); !ended {
		t.Fatalf("not ended: %s", jsonv.Marshal(result))
	}
	id, ok := jsonv.AsU64(jsonv.Get(result, "id"))
	if !ok {
		t.Fatalf("no bot id: %s", jsonv.Marshal(result))
	}
	if _, ok := e.SimulatedBot(js.BotID(id), 10*time.Second); !ok {
		t.Fatal("the simulated bot")
	}
	stats := e.EngineStats()
	quitting := uint64(id)
	// A fast engine can get through both the quitting mark and the disconnect between two polls, so either counts.
	until := time.Now().Add(10 * time.Second)
	for {
		if stats.Disconnects.Load() > 0 {
			if lost := stats.Lost.Load(); lost != 0 {
				t.Fatalf("the bot was let go, not lost: lost = %d", lost)
			}
			break
		}
		if stats.Quitting.Contains(quitting) {
			break
		}
		if !time.Now().Before(until) {
			t.Fatal("the connection was not closed when its client started")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
