package js

import "sync"

// mailbox is an unbounded queue a goroutine waits on: senders never block, as crossbeam's unbounded channels did not.
type mailbox[T any] struct {
	mu     sync.Mutex
	items  []T
	head   int
	notify chan struct{}
}

func newMailbox[T any]() *mailbox[T] {
	return &mailbox[T]{notify: make(chan struct{}, 1)}
}

func (m *mailbox[T]) Send(item T) {
	m.mu.Lock()
	m.items = append(m.items, item)
	m.mu.Unlock()
	select {
	case m.notify <- struct{}{}:
	default:
	}
}

func (m *mailbox[T]) TryRecv() (T, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.head == len(m.items) {
		var none T
		return none, false
	}
	return m.takeLocked(), true
}

func (m *mailbox[T]) takeLocked() T {
	var zero T
	item := m.items[m.head]
	m.items[m.head] = zero
	m.head++
	if m.head == len(m.items) {
		m.items = m.items[:0]
		m.head = 0
	}
	return item
}

func (m *mailbox[T]) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items) - m.head
}

// botMailbox is a runtime's queue of its bots' messages, the sink the engine sends them to.
type botMailbox struct {
	mailbox[BotMsg]
	// All under the mailbox's lock. deaf is the events a bot's scripts have no listener for; holds counts who holds
	// the ticks back, and held says that one was since the runtime was last woken.
	deaf  map[BotID]map[string]struct{}
	holds int
	held  bool
}

func newBotMailbox() *botMailbox {
	return &botMailbox{mailbox: mailbox[BotMsg]{notify: make(chan struct{}, 1)}, deaf: map[BotID]map[string]struct{}{}}
}

// Send queues a message. One that nobody listens for doesn't wake the runtime, which passes over it at its next turn;
// it can't be left out here, as an earlier message may be about to add a listener.
func (b *botMailbox) Send(message BotMsg) {
	if b.queue(message) {
		b.wake()
	}
}

func (b *botMailbox) wake() {
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

// queue says whether the runtime has to be woken for the message.
func (b *botMailbox) queue(message BotMsg) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch message := message.(type) {
	case BlockUpdates:
		if b.join(message) {
			return false
		}
	case Tick:
		if b.holds > 0 {
			b.items = append(b.items, message)
			b.held = true
			return false
		}
	}
	b.items = append(b.items, message)
	return !b.unheardLocked(message)
}

func (b *botMailbox) HoldTicks() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.holds++
}

func (b *botMailbox) HandOverTicks(last bool) {
	b.mu.Lock()
	held := b.held && b.head < len(b.items)
	b.held = false
	if last {
		b.holds--
	}
	b.mu.Unlock()
	if held {
		b.wake()
	}
}

// nextTick takes the next message if that is a Tick.
func (b *botMailbox) nextTick() (Tick, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.head == len(b.items) {
		return Tick{}, false
	}
	tick, ok := b.items[b.head].(Tick)
	if ok {
		b.takeLocked()
	}
	return tick, ok
}

// join adds the blocks to the message queued last when that is the same bot's.
func (b *botMailbox) join(update BlockUpdates) bool {
	if b.head == len(b.items) {
		return false
	}
	last, ok := b.items[len(b.items)-1].(BlockUpdates)
	if !ok || last.ID != update.ID {
		return false
	}
	last.Blocks = append(last.Blocks, update.Blocks...)
	b.items[len(b.items)-1] = last
	return true
}

func (b *botMailbox) unheardLocked(message BotMsg) bool {
	name := ""
	switch message := message.(type) {
	case Event:
		name = message.Name
	case PositionedSound:
		name = "sound"
	default:
		return false
	}
	_, deaf := b.deaf[message.Bot()][name]
	return deaf
}

// unheard says whether the bot's scripts have no listener for the message.
func (b *botMailbox) unheard(message BotMsg) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unheardLocked(message)
}

// listens tells whether the bot's scripts have a listener for an event; they do until told otherwise.
func (b *botMailbox) listens(bot BotID, name string, listening bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case listening:
		delete(b.deaf[bot], name)
	case b.deaf[bot] == nil:
		b.deaf[bot] = map[string]struct{}{name: {}}
	default:
		b.deaf[bot][name] = struct{}{}
	}
}

func (b *botMailbox) forget(bot BotID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.deaf, bot)
}
