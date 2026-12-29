package engine

import (
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

type discardSink struct{}

func (discardSink) Send(js.BotMsg) {}

const crowdSize = 200

// crowdBot is a simulated bot that sees crowdSize players, all in the tab list, and as many cows.
func crowdBot(b *testing.B) (*Engine, *SimulatedBot) {
	b.Helper()
	e := StartSimulated()
	b.Cleanup(e.Close)
	id := e.NextBotID()
	e.Spawn(id, simSpec("crowd"), discardSink{})
	bot, ok := e.SimulatedBot(id, 10*time.Second)
	if !ok {
		b.Fatal("no simulated bot")
	}
	if err := bot.JoinWorld(8, 8); err != nil {
		b.Fatal(err)
	}
	if err := seeCrowd(bot); err != nil {
		b.Fatal(err)
	}
	return e, bot
}

// seeCrowd shows the bot crowdSize players, all in the tab list, and as many cows.
func seeCrowd(bot *SimulatedBot) error {
	for i := range 2 * crowdSize {
		kind := registry.EntityKindCow
		uuid := simuUUID(uint64(1000 + i))
		if i < crowdSize {
			kind = registry.EntityKindPlayer
			if err := bot.Receive(&game.ClientboundPlayerInfoUpdate{
				Actions: game.ActionEnumSet{AddPlayer: true},
				Entries: []game.PlayerInfoEntry{{Profile: auth.GameProfile{UUID: uuid, Name: "player_" + strconv.Itoa(i)}}},
			}); err != nil {
				return err
			}
		}
		if err := bot.Receive(&game.ClientboundAddEntity{
			EntityID: core.MinecraftEntityID(1000 + i), UUID: uuid, EntityType: kind,
			Position: core.Vec3{X: float64(i%16) + 0.37, Y: 64, Z: float64(i/16%16) + 0.61},
		}); err != nil {
			return err
		}
	}
	last := core.MinecraftEntityID(1000 + 2*crowdSize - 1)
	if !waitUntil(10*time.Second, func() bool { _, ok := bot.Client.EntityByMinecraftID(last); return ok }) {
		return errors.New("the crowd did not arrive")
	}
	return nil
}

// BenchmarkCrowdWorldEntities is the whole crowd told, as to a script runtime that knows nothing of it yet.
func BenchmarkCrowdWorldEntities(b *testing.B) {
	e, bot := crowdBot(b)
	b.ReportAllocs()
	for b.Loop() {
		e.shown.worldEntities(bot.Client, 1, nil)
	}
}

// BenchmarkCrowdEntity is a script looking at one player of the crowd.
func BenchmarkCrowdEntity(b *testing.B) {
	_, bot := crowdBot(b)
	b.ReportAllocs()
	for b.Loop() {
		if EntityJSON(bot.Client, 1000, entityRange) == nil {
			b.Fatal("no entity")
		}
	}
}

// moveOne moves one of the crowd a little, there or back.
func moveOne(b *testing.B, bot *SimulatedBot, index int, back bool) {
	delta := game.VecDeltaLinear{Value: core.PositionDelta8{XA: 400}}
	if back {
		delta.Value.XA = -400
	}
	if err := bot.Receive(&game.ClientboundMoveEntityPos{EntityID: core.MinecraftEntityID(1000 + index), Delta: delta}); err != nil {
		b.Fatal(err)
	}
}

const thinkers = 20

// tickCount counts the bot ticks a host's runtimes have handled.
type tickCount struct{ atomic.Uint64 }

func (c *tickCount) Enabled() bool                      { return true }
func (c *tickCount) Register(func() int) js.RuntimeDiag { return c }
func (c *tickCount) Busy(time.Duration)                 {}
func (c *tickCount) Handled(kind string, _ time.Duration) {
	if kind == "tick" {
		c.Add(1)
	}
}

// BenchmarkCrowdTick is one game tick of thinkers bots among the crowd, on one script runtime: a quarter of the crowd
// moves (each bot hears of it), and a fifth of the bots look round, as a Brain's bots do every 250 ms. The engine is in
// lockstep, so a tick runs as soon as its packets are in, and the next one's come once the scripts are done with it.
func BenchmarkCrowdTick(b *testing.B) {
	e := StartSimulated()
	b.Cleanup(e.Close)
	handled := &tickCount{}
	host, err := js.StartHost(e, js.HostConfig{Threads: 1, Cwd: b.TempDir(), Game: HostGameData{}, Diag: handled,
		Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(host.Stop)
	if err := host.SetSprint(true); err != nil {
		b.Fatal(err)
	}
	ids, _ := jsonv.AsArray(evalJS(b, host, `
		const { Client } = await import('azaleajs:client');
		const { Player } = await import('azaleajs:player');
		globalThis.seen = 0;
		const friends = new Set();
		return Array.from({ length: `+strconv.Itoa(thinkers)+` }, (_, index) => {
		  const player = new Player({ name: 'thinker_' + index });
		  const client = player.client = Client.join({ username: player.name, simulated: true });
		  friends.add(player.name);
		  client.once('spawn', () => {
		    player.onFirstSpawn(client);
		    client.on('tick', () => {
		      if (client.ticksConnected() % 5 === index % 5) {
		        seen += player.senses.perceive(friends).seen.length;
		      }
		    });
		  });
		  return client._id;
		});`))
	bots := make([]*SimulatedBot, len(ids))
	var joining sync.WaitGroup
	for i, value := range ids {
		joining.Go(func() {
			id, _ := jsonv.AsU64(value)
			bot, ok := e.SimulatedBot(js.BotID(id), 10*time.Second)
			if !ok {
				b.Error("no simulated bot")
				return
			}
			if err := errors.Join(bot.JoinWorld(int32(i%5)*2+4, int32(i/5)*2+4), seeCrowd(bot)); err != nil {
				b.Error(err)
			}
			bots[i] = bot
		})
	}
	joining.Wait()
	if b.Failed() {
		return
	}
	tick := func(n int) {
		before := handled.Load()
		for _, bot := range bots {
			for j := range crowdSize / 2 {
				moveOne(b, bot, (n+4*j)%(2*crowdSize), n/(2*crowdSize)%2 == 1)
			}
			data := binary.BigEndian.AppendUint64(nil, uint64(n+1))
			if err := bot.Receive(markerPayload(TickChannel, append(data, 0))); err != nil {
				b.Fatal(err)
			}
			if n%64 == 0 {
				bot.TakeSent()
			}
		}
		for handled.Load() < before+thinkers {
			runtime.Gosched()
		}
	}
	warmup := 40
	for n := range warmup {
		tick(n)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := range b.N {
		tick(warmup + n)
	}
	b.StopTimer()
	if seen, _ := jsonv.AsF64(evalJS(b, host, "return seen;")); seen == 0 {
		b.Fatal("nobody saw anybody")
	}
}

// BenchmarkCrowdMovement is one movement packet of a crowd, from the inbox until it is counted. They come 32 at a
// time, each read as the connection reads them.
func BenchmarkCrowdMovement(b *testing.B) {
	e, bot := crowdBot(b)
	time.Sleep(200 * time.Millisecond)
	const batch = 32
	counted := e.stats.Packets.Load()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i += batch {
		for j := range batch {
			moveOne(b, bot, (i/batch+j)%crowdSize, i/batch/crowdSize%2 == 1)
		}
		counted += batch
		for e.stats.Packets.Load() < counted {
			runtime.Gosched()
		}
	}
}
