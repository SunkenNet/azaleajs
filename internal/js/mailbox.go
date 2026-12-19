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
	var zero T
	if m.head == len(m.items) {
		return zero, false
	}
	item := m.items[m.head]
	m.items[m.head] = zero
	m.head++
	if m.head == len(m.items) {
		m.items = m.items[:0]
		m.head = 0
	}
	return item, true
}

func (m *mailbox[T]) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items) - m.head
}

// botMailbox is a runtime's queue of its bots' messages, the sink the engine sends them to.
type botMailbox struct {
	*mailbox[BotMsg]
}

func (b botMailbox) Send(message BotMsg) {
	b.mailbox.Send(message)
}
