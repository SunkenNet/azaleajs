package client

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"azaleajs/internal/entity"
	"azaleajs/internal/world"
)

// DefaultReconnectDelay is how long a swarm's bot waits before joining
// again after a disconnect.
const DefaultReconnectDelay = 5 * time.Second

// SwarmEvent is an event for a whole swarm.
type SwarmEvent interface{ isSwarmEvent() }

// SwarmInitEvent is the swarm starting, before any bot joined.
type SwarmInitEvent struct{}

// SwarmLoginEvent is every initial bot having connected.
type SwarmLoginEvent struct{}

// SwarmTickEvent is a game tick of the swarm's ticker.
type SwarmTickEvent struct{}

// SwarmDisconnectEvent is a bot disconnecting; Options can add it again.
type SwarmDisconnectEvent struct {
	Account *Account
	Options Options
}

// SwarmChatEvent is a chat message, once however many bots received it.
type SwarmChatEvent struct{ Packet ChatPacket }

func (SwarmInitEvent) isSwarmEvent()       {}
func (SwarmLoginEvent) isSwarmEvent()      {}
func (SwarmTickEvent) isSwarmEvent()       {}
func (SwarmDisconnectEvent) isSwarmEvent() {}
func (SwarmChatEvent) isSwarmEvent()       {}

// SwarmOptions configure a swarm.
type SwarmOptions struct {
	// Address is the server the bots join unless their Options say
	// otherwise.
	Address    string
	ServerHost string
	ServerPort uint16
	Dial       func(ctx context.Context, address string) (net.Conn, error)
	Logger     *slog.Logger
	// Handler gets every bot's events, on that bot's goroutine.
	Handler func(*Client, Event)
	// SwarmHandler gets swarm events, one at a time, on the swarm's own
	// goroutine.
	SwarmHandler func(*Swarm, SwarmEvent)
	// JoinDelay, when set, joins the initial bots one after another with
	// this delay between them; otherwise they join at once.
	JoinDelay time.Duration
	// ReconnectDelay is how long a bot waits to join again after
	// disconnecting; zero is DefaultReconnectDelay, negative never
	// reconnects.
	ReconnectDelay time.Duration
	// Configure, when set, adjusts every bot's Options before it joins.
	Configure func(*Options)
	// ManualTicks leaves the game ticks to Tick instead of a 20 TPS ticker.
	ManualTicks bool
}

type swarmShared struct {
	worlds  *world.Worlds
	store   *entity.Store
	tabList *TabListResource
}

// Swarm is a group of bots that share worlds, entities and a ticker, as
// azalea's Swarm.
type Swarm struct {
	opts   SwarmOptions
	log    *slog.Logger
	ticks  *tickSource
	events *eventQueue[SwarmEvent]

	mu      sync.Mutex
	shared  map[string]*swarmShared
	clients []*Client
	chat    swarmChat
	closed  bool
	done    chan struct{}
}

// NewSwarm creates a swarm with no bots and starts its ticker.
func NewSwarm(opts SwarmOptions) *Swarm {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Swarm{
		opts:   opts,
		log:    opts.Logger,
		ticks:  swarmTickSource(opts),
		events: newEventQueue[SwarmEvent](),
		shared: map[string]*swarmShared{},
		chat:   newSwarmChat(),
		done:   make(chan struct{}),
	}
	go s.runEvents()
	if opts.SwarmHandler != nil {
		s.ticks.mu.Lock()
		s.ticks.ticks = func() { s.events.push(SwarmTickEvent{}) }
		s.ticks.mu.Unlock()
	}
	s.events.push(SwarmInitEvent{})
	return s
}

// StartSwarm creates a swarm and adds a bot for each account, sending
// SwarmLoginEvent once all of them connected or failed to.
func StartSwarm(opts SwarmOptions, accounts []*Account) *Swarm {
	s := NewSwarm(opts)
	go func() {
		if opts.JoinDelay > 0 {
			for _, a := range accounts {
				s.AddAndWait(context.Background(), a, nil)
				time.Sleep(opts.JoinDelay)
			}
		} else {
			var wg sync.WaitGroup
			for _, a := range accounts {
				wg.Go(func() { s.AddAndWait(context.Background(), a, nil) })
			}
			wg.Wait()
		}
		s.events.push(SwarmLoginEvent{})
	}()
	return s
}

func (s *Swarm) runEvents() {
	for {
		batch, ok := s.events.take()
		if !ok {
			return
		}
		if s.opts.SwarmHandler == nil {
			continue
		}
		for _, e := range batch {
			s.opts.SwarmHandler(s, e)
		}
	}
}

func (s *Swarm) sharedFor(address string) *swarmShared {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, ok := s.shared[address]
	if !ok {
		sh = &swarmShared{worlds: world.NewWorlds(), store: entity.NewStore(), tabList: NewTabListResource()}
		s.shared[address] = sh
	}
	return sh
}

// Options are the Options a bot of the swarm joins with; configure, when
// set, adjusts them after the swarm's own Configure.
func (s *Swarm) Options(account *Account, configure func(*Options)) Options {
	reconnect := s.opts.ReconnectDelay
	if reconnect == 0 {
		reconnect = DefaultReconnectDelay
	}
	if reconnect < 0 {
		reconnect = 0
	}
	o := Options{
		Account:        account,
		Address:        s.opts.Address,
		ServerHost:     s.opts.ServerHost,
		ServerPort:     s.opts.ServerPort,
		Dial:           s.opts.Dial,
		Logger:         s.opts.Logger,
		ReconnectDelay: reconnect,
	}
	if s.opts.Configure != nil {
		s.opts.Configure(&o)
	}
	if configure != nil {
		configure(&o)
	}
	return o
}

// Add joins the server with another bot, in the background.
func (s *Swarm) Add(account *Account, configure func(*Options)) *Client {
	return s.add(s.Options(account, configure), context.Background(), nil)
}

// AddWithOptions joins with another bot using the given options, as made
// by Options; the swarm still sets its shared state and ticker.
func (s *Swarm) AddWithOptions(opts Options) *Client {
	return s.add(opts, context.Background(), nil)
}

// AddAndWait joins with another bot and waits until it logged in or failed
// to connect.
func (s *Swarm) AddAndWait(ctx context.Context, account *Account, configure func(*Options)) (*Client, error) {
	result := make(chan error, 1)
	c := s.add(s.Options(account, configure), ctx, result)
	if c == nil {
		return nil, ErrClosed
	}
	select {
	case err := <-result:
		return c, err
	case <-ctx.Done():
		return c, ctx.Err()
	}
}

// share gives a bot's options the swarm's shared state and ticker.
func (s *Swarm) share(opts *Options) {
	sh := s.sharedFor(opts.Address)
	opts.Worlds = sh.worlds
	opts.Store = sh.store
	opts.TabList = sh.tabList
	opts.ticks = s.ticks
}

// track counts a bot among the swarm's until it stops; false once the swarm
// closed.
func (s *Swarm) track(c *Client) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.clients = append(s.clients, c)
	go func() {
		<-c.done
		s.mu.Lock()
		s.clients = slices.DeleteFunc(s.clients, func(o *Client) bool { return o == c })
		s.chat.forget(c)
		s.mu.Unlock()
	}()
	return true
}

func (s *Swarm) add(opts Options, ctx context.Context, result chan<- error) *Client {
	s.share(&opts)
	userHandler := opts.Handler
	if userHandler == nil {
		userHandler = s.opts.Handler
	}
	joinOpts := opts
	opts.Handler = func(c *Client, e Event) {
		switch e := e.(type) {
		case ChatEvent:
			if s.receiveChat(c, e.Packet) {
				s.events.push(SwarmChatEvent{Packet: e.Packet})
			}
		case DisconnectEvent:
			s.events.push(SwarmDisconnectEvent{Account: c.account, Options: joinOpts})
		}
		if userHandler != nil {
			userHandler(c, e)
		}
	}
	c := newClient(opts)
	if !s.track(c) {
		return nil
	}
	c.launch(ctx, result)
	return c
}

func (s *Swarm) receiveChat(c *Client, p ChatPacket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chat.receive(c, p)
}

// Clients are the swarm's bots that haven't stopped.
func (s *Swarm) Clients() []*Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Client(nil), s.clients...)
}

// Worlds is the worlds the bots joining address share.
func (s *Swarm) Worlds(address string) *world.Worlds { return s.sharedFor(address).worlds }

// Store is the entities the bots joining address share.
func (s *Swarm) Store(address string) *entity.Store { return s.sharedFor(address).store }

// Close stops every bot and the swarm, as azalea's Swarm::exit.
func (s *Swarm) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	clients := append([]*Client(nil), s.clients...)
	s.mu.Unlock()
	for _, c := range clients {
		c.Close()
	}
	for _, c := range clients {
		<-c.done
	}
	s.ticks.close()
	s.events.close()
	close(s.done)
}

// Done is closed once the swarm closed.
func (s *Swarm) Done() <-chan struct{} { return s.done }

// swarmChat is azalea's GlobalChatState and ClientChatState: a message
// that several bots receive is a swarm event once.
type swarmChat struct {
	queue    []ChatPacket
	minIndex int
	index    map[*Client]int
}

func newSwarmChat() swarmChat { return swarmChat{index: map[*Client]int{}} }

// receive is chat_listener followed by update_min_index_and_shrink_queue,
// reporting a new message.
func (s *swarmChat) receive(c *Client, p ChatPacket) bool {
	clientIndex, ok := s.index[c]
	if !ok {
		clientIndex = s.minIndex
	}
	found := false
	for i := clientIndex - s.minIndex; i < len(s.queue); i++ {
		if s.queue[i].Equal(p) {
			clientIndex = i + s.minIndex + 1
			found = true
			break
		}
	}
	if !found {
		s.queue = append(s.queue, p)
		clientIndex = len(s.queue) + s.minIndex
	}
	s.index[c] = clientIndex
	if !found {
		s.shrink()
	}
	return !found
}

// shrink is update_min_index_and_shrink_queue. Its minimum starts from the
// current one and only goes down, so, as in azalea, the queue never
// actually shrinks.
func (s *swarmChat) shrink() {
	next := s.minIndex
	for _, i := range s.index {
		if i < next {
			next = i
		}
	}
	if s.minIndex > next {
		return
	}
	s.queue = s.queue[next-s.minIndex:]
	s.minIndex = next
}

func (s *swarmChat) forget(c *Client) { delete(s.index, c) }

// eventQueue is an unbounded queue drained by one goroutine, so a slow
// handler or socket never blocks the bots.
type eventQueue[T any] struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []T
	closed bool
}

func newEventQueue[T any]() *eventQueue[T] {
	q := &eventQueue[T]{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *eventQueue[T]) push(v T) {
	q.mu.Lock()
	if !q.closed {
		q.items = append(q.items, v)
		q.cond.Signal()
	}
	q.mu.Unlock()
}

func (q *eventQueue[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

func (q *eventQueue[T]) take() ([]T, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && !q.closed {
		q.cond.Wait()
	}
	if len(q.items) == 0 {
		return nil, false
	}
	out := q.items
	q.items = nil
	return out, true
}
