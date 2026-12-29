package client

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/world"
)

func quietSwarm() *Swarm {
	return NewSwarm(SwarmOptions{ManualTicks: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

// TestNoFrameIsLost asks for frames from several goroutines at once. Whoever
// finds another one running a frame leaves it to that one, and nothing else
// here would make up for one that is forgotten.
func TestNoFrameIsLost(t *testing.T) {
	s := quietSwarm()
	defer s.Close()
	c := s.AddSimulated(Options{Account: OfflineAccount("bot")})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range 3000 {
				if err := c.WaitUpdates(ctx, 1); err != nil {
					t.Errorf("waiting for a frame: %v", err)
					return
				}
			}
		})
	}
	var ticked atomic.Int32
	wg.Go(func() {
		for range 1000 {
			waited := make(chan struct{})
			c.mu.Lock()
			c.tickWaiters = append(c.tickWaiters, waited)
			c.mu.Unlock()
			s.Tick()
			select {
			case <-waited:
				ticked.Add(1)
			case <-ctx.Done():
				t.Errorf("waiting for a tick: %v after %d", ctx.Err(), ticked.Load())
				return
			}
		}
	})
	wg.Wait()
}

// TestEventsComeOneAtATimeInOrder has frames wanted by goroutines, ticks and
// packets together.
func TestEventsComeOneAtATimeInOrder(t *testing.T) {
	const events = 20_000
	s := quietSwarm()
	defer s.Close()
	var handling atomic.Int32
	last := int32(0)
	all := make(chan struct{})
	c := s.AddSimulated(Options{Account: OfflineAccount("bot"), Handler: func(_ *Client, e Event) {
		if handling.Add(1) != 1 {
			t.Error("two events are handled at once")
		}
		if e, ok := e.(PacketReadErrorEvent); ok {
			if e.ID != last+1 {
				t.Errorf("event %d comes after %d", e.ID, last)
			}
			last = e.ID
			if last == events {
				close(all)
			}
		}
		handling.Add(-1)
	}})
	next := int32(0)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range events / 4 {
				c.mu.Lock()
				next++
				c.emit(PacketReadErrorEvent{ID: next})
				c.mu.Unlock()
				c.signal()
			}
		})
	}
	wg.Go(func() {
		for range 500 {
			s.Tick()
		}
	})
	wg.Wait()
	select {
	case <-all:
	case <-time.After(20 * time.Second):
		t.Fatalf("only %d events were handled", last)
	}
}

// TestTheLastFrameIsTheLast closes bots while everything wants frames of
// them.
func TestTheLastFrameIsTheLast(t *testing.T) {
	for range 200 {
		s := quietSwarm()
		var done atomic.Bool
		c := s.AddSimulated(Options{Account: OfflineAccount("bot"), Handler: func(c *Client, _ Event) {
			if done.Load() {
				t.Error("an event after the client was done")
			}
		}})
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				for range 20 {
					c.withLock(func() { c.emit(InitEvent{}) })
					c.signal()
					s.Tick()
				}
			})
		}
		c.Close()
		select {
		case <-c.Done():
			done.Store(true)
		case <-time.After(10 * time.Second):
			t.Fatal("the client never stopped")
		}
		wg.Wait()
		s.Close()
	}
}

// TestTickGroupsTellOfEveryClientsTick checks that a client's tick is handled
// by the time its group is called for, and that one call is the last.
func TestTickGroupsTellOfEveryClientsTick(t *testing.T) {
	for _, bots := range []int{0, 1, clientsPerTicker, 5*clientsPerTicker + 3} {
		s := quietSwarm()
		var handled atomic.Int64
		name := world.NewWorldName("overworld")
		for i := range bots {
			c := s.AddSimulated(Options{Account: OfflineAccount("bot_" + strconv.Itoa(i)), Handler: func(_ *Client, e Event) {
				if _, ok := e.(TickEvent); ok {
					handled.Add(1)
				}
			}})
			c.withLock(func() { c.worldName = &name })
			// Its first frame, which nothing here is to wait for.
			for c.due() || c.framing.Load() {
				time.Sleep(time.Millisecond)
			}
		}
		for round := range int64(50) {
			var calls, lasts atomic.Int64
			over := make(chan struct{})
			s.TickGroups(func(last bool) {
				calls.Add(1)
				if last {
					lasts.Add(1)
					close(over)
				}
			})
			select {
			case <-over:
			case <-time.After(10 * time.Second):
				t.Fatalf("%d bots: no last call after %d", bots, calls.Load())
			}
			if got, want := handled.Load(), int64(bots)*(round+1); got != want {
				t.Fatalf("%d bots: %d ticks were handled at the last call of round %d, want %d", bots, got, round, want)
			}
			if lasts.Load() != 1 || calls.Load() < int64(bots/clientsPerTicker) {
				t.Fatalf("%d bots: %d calls, %d of them the last", bots, calls.Load(), lasts.Load())
			}
		}
		s.Close()
	}
}
