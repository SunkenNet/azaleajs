package engine

import (
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

// shownChange is something a server may do to one of 30 players, sheep and dropped items.
func shownChange(random *rand.Rand) common.Packet {
	n := random.IntN(30)
	id := core.MinecraftEntityID(1000 + n)
	uuid := simuUUID(uint64(1000 + n))
	kind := []registry.EntityKind{registry.EntityKindPlayer, registry.EntityKindSheep, registry.EntityKindItem}[n%3]
	somewhere := func() core.Vec3 {
		return core.Vec3{X: random.Float64()*60 - 30, Y: 64 + random.Float64()*8, Z: random.Float64()*60 - 30}
	}
	look := core.CompactLookDirection{YRot: int8(random.IntN(256) - 128), XRot: int8(random.IntN(128) - 64)}
	switch random.IntN(9) {
	case 0, 1:
		return &game.ClientboundAddEntity{EntityID: id, UUID: uuid, EntityType: kind, Position: somewhere()}
	case 2:
		return &game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{id}}
	case 3:
		return &game.ClientboundMoveEntityPos{EntityID: id, Delta: game.VecDeltaLinear{Value: core.PositionDelta8{XA: int16(random.IntN(9000)), ZA: -700}}}
	case 4:
		return &game.ClientboundMoveEntityRot{EntityID: id, OnGround: random.IntN(2) == 0, LookDirection: look}
	case 5:
		return &game.ClientboundTeleportEntity{EntityID: id, Change: core.PositionMoveRotation{Pos: somewhere()}}
	case 6:
		return &game.ClientboundSetEntityMotion{EntityID: id, Delta: core.LpVec3FromVec3(somewhere().Scale(0.01))}
	case 7:
		data := entity.MetadataItems{}
		if random.IntN(3) == 0 {
			var name chat.FormattedText = chat.Text("named " + strconv.Itoa(random.IntN(5)))
			data = append(data, entity.DataItem{Index: 2, Value: entity.OptionalFormattedTextValue{Text: &name}})
		}
		switch kind {
		case registry.EntityKindPlayer:
			data = append(data, entity.DataItem{Index: 9, Value: entity.FloatValue(random.IntN(20))})
		case registry.EntityKindSheep:
			data = append(data, entity.DataItem{Index: 16, Value: entity.BooleanValue(random.IntN(2) == 0)},
				entity.DataItem{Index: 18, Value: entity.ByteValue(random.IntN(2) * 16)})
		case registry.EntityKindItem:
			data = append(data, entity.DataItem{Index: 8, Value: entity.ItemStackValue{Stack: item.NewItemStack(registry.ItemKindBread, 1+int32(random.IntN(9)))}})
		}
		return &game.ClientboundSetEntityData{EntityID: id, PackedItems: data}
	default:
		if random.IntN(2) == 0 {
			return &game.ClientboundPlayerInfoRemove{ProfileIds: []core.UUID{uuid}}
		}
		return &game.ClientboundPlayerInfoUpdate{Actions: game.ActionEnumSet{AddPlayer: true},
			Entries: []game.PlayerInfoEntry{{Profile: auth.GameProfile{UUID: uuid, Name: "player_" + strconv.Itoa(random.IntN(99))}}}}
	}
}

// A runtime that is told only what changed knows the same entities as one told the whole world every tick.
func TestAWorldToldInChangesIsTheWholeWorld(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	host := startJSHost(t, e, "shown")
	if err := host.SetSprint(true); err != nil {
		t.Fatal(err)
	}
	// Two bots of the runtime, so that what one of them no longer sees may still be there for the other, and one of
	// another, whose packets this runtime never hears of.
	var bots [3]*SimulatedBot
	for i := range 2 {
		bots[i] = jsSimBot(t, e, host, `
			const { Client } = await import('azaleajs:client');
			const client = Client.join({ username: 'shown_`+strconv.Itoa(i)+`', simulated: true });
			(globalThis.clients ??= []).push(client);
			return client._id;`, 0, 0)
	}
	bots[2], _ = joinSim(t, e, "shown_elsewhere", 0, 0)
	evalJS(t, host, `
		const { Entity } = await import('azaleajs:client');
		const text = ({ data, ...entity }) => JSON.stringify(entity);
		globalThis.checks = 0;
		globalThis.wrong = [];
		globalThis.told = { whole: 0, news: 0, moved: 0, gone: 0 };
		globalThis.around = { inRange: 0, passedOver: 0, missing: 0 };
		const [client] = clients;
		const op = client._op.bind(client);
		client._op = (name, args) => {
		  const answer = op(name, args);
		  if (name === 'worldEntities' && args) {
		    told.whole += answer.moved ? 0 : 1;
		    told.news += answer.entities.length;
		    told.moved += (answer.moved?.length ?? 0) / 10;
		    told.gone += answer.gone?.length ?? 0;
		  }
		  return answer;
		};
		client.on('tick', () => {
		  const known = client.entities().map(text).sort();
		  // The bots themselves all have the id 0 in a simulation.
		  const whole = op('worldEntities').entities.filter(({ id }) => id !== 0).map((json) => {
		    const entity = new Entity(json.id);
		    entity.update(json);
		    return text(entity);
		  }).sort();
		  if (JSON.stringify(known) !== JSON.stringify(whole)) {
		    wrong.push({ check: checks, known: known.filter((one) => !whole.includes(one)), whole: whole.filter((one) => !known.includes(one)) });
		  }
		  const here = client.position();
		  for (const range of [4, 16, 40]) {
		    const near = client._entitiesAround(here.x, here.z, range);
		    const within = (list) => list.filter(({ position }) => Math.hypot(position.x - here.x, position.y - here.y, position.z - here.z) <= range);
		    const wanted = within(client.entities());
		    const given = within(near);
		    around.inRange += wanted.length;
		    around.passedOver += client.entities().length - near.length;
		    if (given.length !== wanted.length || given.some((entity, index) => entity !== wanted[index])) {
		      around.missing++;
		    }
		  }
		  checks++;
		});
		return true;`)
	checks := func() float64 {
		count, _ := jsonv.AsF64(evalJS(t, host, "return checks;"))
		return count
	}
	// Once every bot has had a marker, the engine ticks by them alone.
	for _, bot := range bots {
		sendMarker(t, bot, 1, 0)
	}
	waitFor(t, "lockstep", 5*time.Second, func() bool { return e.EngineSprint().Lockstepped() == uint64(len(bots)) })
	time.Sleep(200 * time.Millisecond)
	ticks := checks()
	// tick is one game tick in which each bot is sent its changes.
	tick := func(changes [3][]common.Packet) {
		t.Helper()
		ticks++
		for i, bot := range bots {
			for _, change := range changes[i] {
				if err := bot.Receive(change); err != nil {
					t.Fatal(err)
				}
			}
			sendMarker(t, bot, int64(ticks), 0)
			bot.TakeSent()
		}
		waitFor(t, "the tick's check", 10*time.Second, func() bool { return checks() >= ticks })
	}
	random := rand.New(rand.NewPCG(1, 2))
	const rounds = 300
	for range rounds {
		var changes [3][]common.Packet
		for i := range changes {
			for range random.IntN(20) {
				changes[i] = append(changes[i], shownChange(random))
			}
		}
		tick(changes)
	}
	// One that leaves and comes back within a tick is another entity, however alike the two look.
	const id = 2000
	arrive := &game.ClientboundAddEntity{EntityID: id, UUID: simuUUID(id), EntityType: registry.EntityKindSheep, Position: core.Vec3{X: 3, Y: 64, Z: 3}}
	named := func(name string) common.Packet {
		var text chat.FormattedText = chat.Text(name)
		return &game.ClientboundSetEntityData{EntityID: id,
			PackedItems: entity.MetadataItems{{Index: 2, Value: entity.OptionalFormattedTextValue{Text: &text}}}}
	}
	leave := &game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{id}}
	tick([3][]common.Packet{2: {arrive, named("first")}})
	tick([3][]common.Packet{2: {leave, arrive, named("second")}})
	if wrong, _ := jsonv.AsArray(evalJS(t, host, "return wrong;")); len(wrong) > 0 {
		t.Fatalf("%d checks failed, the first: %s", len(wrong), jsonv.Marshal(wrong[0]))
	}
	around := evalJS(t, host, "return around;")
	if missing, _ := jsonv.AsF64(jsonv.Get(around, "missing")); missing != 0 {
		t.Errorf("entities in range are missing near the bot: %s", jsonv.Marshal(around))
	}
	for _, key := range []string{"inRange", "passedOver"} {
		if count, _ := jsonv.AsF64(jsonv.Get(around, key)); count < rounds {
			t.Errorf("too few entities %s to tell by: %s", key, jsonv.Marshal(around))
		}
	}
	told := evalJS(t, host, "return told;")
	t.Logf("told %s", jsonv.Marshal(told))
	if whole, _ := jsonv.AsF64(jsonv.Get(told, "whole")); whole != 1 {
		t.Errorf("the whole world is told once: %s", jsonv.Marshal(told))
	}
	for _, kind := range []string{"news", "moved", "gone"} {
		if count, _ := jsonv.AsF64(jsonv.Get(told, kind)); count < rounds/10 {
			t.Errorf("too few %s to tell by: %s", kind, jsonv.Marshal(told))
		}
	}
}
