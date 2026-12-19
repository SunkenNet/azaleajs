package client_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
)

// The real-server tests join a local offline-mode vanilla server named by
// AZALEAJS_CLIENT_E2E_ADDR; the bot "e2ebot" must be an operator there.
func e2eAddress(t *testing.T) string {
	addr := os.Getenv("AZALEAJS_CLIENT_E2E_ADDR")
	if addr == "" {
		t.Skip("AZALEAJS_CLIENT_E2E_ADDR is not set")
	}
	return addr
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestServerSingleBot(t *testing.T) {
	addr := e2eAddress(t)
	events := newEventLog()
	start := time.Now()
	c, err := client.Join(context.Background(), client.Options{
		Account: client.OfflineAccount("e2ebot"),
		Address: addr,
		Handler: events.handle,
		Logger:  simtest.QuietLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	awaitEventWithin[client.LoginEvent](t, events, 30*time.Second)
	awaitEventWithin[client.ReceiveChunkEvent](t, events, 30*time.Second)
	awaitEventWithin[client.SpawnEvent](t, events, 60*time.Second)
	t.Logf("spawned %v after connecting, at %v", time.Since(start), c.Position())

	// An earlier run may have left the bot facing a wall: clear a lane south.
	c.Chat("/fill ~-2 ~ ~-2 ~2 ~3 ~8 minecraft:air")
	c.Chat("/fill ~-2 ~-1 ~-2 ~2 ~-1 ~8 minecraft:stone")
	if err := c.WaitTicks(ctx, 10); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "standing on the ground", 20*time.Second, func() bool { return c.Physics().OnGround })
	before := c.Position()
	c.SetDirection(0, 0)
	c.Walk(physics.WalkForward)
	if err := c.WaitTicks(ctx, 20); err != nil {
		t.Fatal(err)
	}
	c.Walk(physics.WalkNone)
	if err := c.WaitTicks(ctx, 10); err != nil {
		t.Fatal(err)
	}
	after := c.Position()
	moved := after.Sub(before)
	t.Logf("walked from %v to %v", before, after)
	if moved.X*moved.X+moved.Z*moved.Z < 1 {
		t.Fatalf("the bot barely moved: %v", moved)
	}

	message := fmt.Sprintf("hello from go e2e %d", time.Now().UnixNano()%100000)
	c.Chat(message)
	events.awaitWithin(t, "the chat echo", 10*time.Second, func(e client.Event) bool {
		ce, ok := e.(client.ChatEvent)
		return ok && strings.Contains(ce.Packet.Content(), message)
	})

	if h := c.OpenInventory(); h == nil {
		t.Fatal("couldn't open the inventory")
	} else if m, ok := h.Menu(); !ok || len(m.Slots) != 46 {
		t.Fatalf("inventory menu %v %v", m, ok)
	}
	stoneCount := func() int32 {
		m, _ := c.InventoryMenu()
		var n int32
		for _, s := range m.Slots {
			if s.Kind == registry.ItemKindStone {
				n += s.Count
			}
		}
		return n
	}
	stonesBefore := stoneCount()
	c.Chat("/give e2ebot minecraft:stone 3")
	waitFor(t, "the given stone", 10*time.Second, func() bool { return stoneCount() == stonesBefore+3 })

	feet := c.Position().BlockPos()
	target := core.BlockPos{X: feet.X + 2, Y: feet.Y, Z: feet.Z}
	c.Chat(fmt.Sprintf("/setblock %d %d %d minecraft:dirt", target.X, target.Y, target.Z))
	dirt := block.Default(registry.BlockKindDirt)
	waitFor(t, "the dirt block", 10*time.Second, func() bool {
		s, _ := c.World().GetBlockState(target)
		return s == dirt
	})
	c.LookAt(target.Center())
	mineStart := time.Now()
	if err := c.Mine(ctx, target); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the dirt to be broken", 10*time.Second, func() bool {
		s, _ := c.World().GetBlockState(target)
		return physics.BaseCollisionShape(s).IsEmpty()
	})
	t.Logf("mined dirt in %v", time.Since(mineStart))

	c.Close()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the client didn't stop")
	}
	events.awaitWithin(t, "the disconnect event", 5*time.Second, func(e client.Event) bool {
		_, ok := e.(client.DisconnectEvent)
		return ok
	})
}

func TestServerSwarmOf20(t *testing.T) {
	addr := e2eAddress(t)
	const bots = 20
	var mu sync.Mutex
	spawned := map[string]time.Duration{}
	start := time.Now()
	accounts := make([]*client.Account, bots)
	for i := range accounts {
		accounts[i] = client.OfflineAccount(fmt.Sprintf("e2eswarm%d", i))
	}
	s := client.StartSwarm(client.SwarmOptions{
		Address:        addr,
		Logger:         simtest.QuietLogger(),
		ReconnectDelay: -1,
		Handler: func(c *client.Client, e client.Event) {
			if _, ok := e.(client.SpawnEvent); ok {
				mu.Lock()
				spawned[c.Username()] = time.Since(start)
				mu.Unlock()
			}
		},
	}, accounts)
	defer s.Close()
	waitFor(t, "every bot to spawn", 90*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(spawned) == bots
	})
	var slowest time.Duration
	for _, d := range spawned {
		slowest = max(slowest, d)
	}
	t.Logf("%d bots spawned, the last after %v", bots, slowest)

	clients := s.Clients()
	if len(clients) != bots {
		t.Fatalf("%d clients", len(clients))
	}
	w := clients[0].World()
	for _, c := range clients[1:] {
		if c.World() != w {
			t.Fatal("bots in the same dimension don't share a world")
		}
	}
	waitFor(t, "the first bot to see the others", 30*time.Second, func() bool {
		for _, c := range clients[1:] {
			id, ok := c.MinecraftID()
			if !ok {
				return false
			}
			if _, ok := clients[0].EntityByMinecraftID(id); !ok {
				return false
			}
		}
		return true
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := clients[0].WaitTicks(ctx, 20); err != nil {
		t.Fatal(err)
	}
	inventories := 0
	for _, c := range clients {
		c.ViewInventory(func(*inventory.Inventory) { inventories++ })
	}
	if inventories != bots {
		t.Fatalf("%d of %d bots have inventories", inventories, bots)
	}
	closeStart := time.Now()
	s.Close()
	t.Logf("the swarm closed in %v", time.Since(closeStart))
}

func awaitEventWithin[E client.Event](t *testing.T, l *eventLog, timeout time.Duration) E {
	t.Helper()
	var zero E
	return l.awaitWithin(t, fmt.Sprintf("event %T", zero), timeout, func(e client.Event) bool {
		_, ok := e.(E)
		return ok
	}).(E)
}
