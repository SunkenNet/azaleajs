package client

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
)

// TickInterval is the length of a game tick.
const TickInterval = 50 * time.Millisecond

// maxCatchUpTicks caps the ticks one frame runs after the client fell
// behind, as azalea's tick loop does.
const maxCatchUpTicks = 10

// ErrClosed is returned for a client that was closed.
var ErrClosed = errors.New("client closed")

// ErrNotInGame is returned for what needs the client in the play state.
var ErrNotInGame = errors.New("client not in game")

// clientsPerTicker is how many clients one goroutine ticks.
const clientsPerTicker = 8

// tickSource is a 20 TPS ticker shared by the clients it drives, so a
// swarm's bots tick together.
type tickSource struct {
	mu       sync.Mutex
	clients  []*Client // replaced, never changed
	stop     chan struct{}
	stopOnce sync.Once
	ticks    func()
}

func newTickSource(interval time.Duration) *tickSource {
	t := &tickSource{stop: make(chan struct{})}
	go t.run(interval)
	return t
}

func (t *tickSource) run(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-ticker.C:
			t.tick(func(bool) {})
		}
	}
}

// tick gives every client a game tick, on a few goroutines for all of them:
// waking one for each costs more than most ticks do. Each takes a group of
// clients at a time, runs their frames, which wait for nobody, calls ticked,
// and writes what they send. A server that is slow to read from one client
// holds up others for no longer than until the next tick, whose goroutines
// pass that client by.
//
// One call of ticked, and there is at least that, has last set: every client
// has had its tick by then.
func (t *tickSource) tick(ticked func(last bool)) {
	t.mu.Lock()
	clients, ticks := t.clients, t.ticks
	t.mu.Unlock()
	if ticks != nil {
		ticks()
	}
	for _, c := range clients {
		c.pending.Add(1)
	}
	tickers := min((len(clients)+clientsPerTicker-1)/clientsPerTicker, runtime.GOMAXPROCS(0))
	if tickers == 0 {
		ticked(true)
		return
	}
	next, running := new(atomic.Int64), new(atomic.Int64)
	running.Store(int64(tickers))
	for range tickers {
		go func() {
			var group [clientsPerTicker]*outbox
			for more := true; more; {
				sent := group[:0]
				for len(sent) < clientsPerTicker {
					i := next.Add(1) - 1
					if more = i < int64(len(clients)); !more {
						break
					}
					sent = append(sent, clients[i].runTicks())
				}
				ticked(!more && running.Add(-1) == 0)
				for _, out := range sent {
					out.flush()
				}
			}
		}()
	}
}

func (t *tickSource) add(c *Client) {
	t.mu.Lock()
	t.clients = append(slices.Clip(t.clients), c)
	t.mu.Unlock()
}

func (t *tickSource) remove(c *Client) {
	t.mu.Lock()
	t.clients = slices.DeleteFunc(slices.Clone(t.clients), func(o *Client) bool { return o == c })
	t.mu.Unlock()
}

func (t *tickSource) close() { t.stopOnce.Do(func() { close(t.stop) }) }

// Start creates a client and joins the server in the background, as
// azalea's StartJoinServerEvent does. Connection failures are reported as
// ConnectionFailedEvent.
func Start(opts Options) *Client {
	c := newClient(opts)
	c.launch(context.Background(), nil)
	return c
}

// Join creates a client and waits until it has logged in (it is then in
// the configuration state), or the connection failed.
func Join(ctx context.Context, opts Options) (*Client, error) {
	c := newClient(opts)
	result := make(chan error, 1)
	c.launch(ctx, result)
	select {
	case err := <-result:
		if err != nil {
			c.Close()
			<-c.done
			return nil, err
		}
		return c, nil
	case <-ctx.Done():
		c.Close()
		<-c.done
		return nil, ctx.Err()
	}
}

func (c *Client) launch(ctx context.Context, first chan<- error) {
	if c.ticks == nil {
		c.ticks = newTickSource(TickInterval)
		c.ownTicks = true
	}
	c.ticks.add(c)
	go c.lifecycle(ctx, first)
}

// A client's frames run one at a time, on whichever goroutine has something
// for them: the one that reads its packets, the one that ticks it, or one
// started by signal. A goroutine that finds another running a frame leaves
// its part to that one, which looks for more after every frame.

// signal asks for a frame.
func (c *Client) signal() {
	if !c.wanted.Swap(true) && !c.framing.Load() && !c.manual {
		go c.pump()
	}
}

func (c *Client) due() bool { return c.wanted.Load() || c.pending.Load() > 0 }

// pump runs frames for as long as there is something for them. It never
// waits for the server.
func (c *Client) pump() {
	for c.due() {
		out, ran := c.tryFrame()
		if !ran {
			return
		}
		out.flushLater()
	}
}

// runTicks runs the game ticks that are due, and gives what is left to do for
// it: writing what they send, which may take as long as the server is slow.
func (c *Client) runTicks() *outbox {
	if c.pending.Load() == 0 {
		return nil
	}
	out, ran := c.tryFrame()
	if !ran {
		return nil
	}
	if c.due() {
		go c.pump()
	}
	return out
}

// tryFrame runs one frame with the game ticks that are due, unless another
// goroutine is running one. The caller has to look for more afterwards.
func (c *Client) tryFrame() (out *outbox, ran bool) {
	if !c.framing.CompareAndSwap(false, true) {
		return nil, false
	}
	defer c.framing.Store(false)
	c.wanted.Store(false)
	ticks := min(c.pending.Swap(0), maxCatchUpTicks)
	if c.over {
		return nil, true
	}
	// The last frame hands the handler the final events.
	last := c.finished.Load()
	out = c.frame(int(ticks))
	if last {
		c.over = true
		close(c.done)
	}
	return out, true
}

// lifecycle connects, waits for the session to end and, with a
// ReconnectDelay, joins again (azalea's AutoReconnectPlugin).
func (c *Client) lifecycle(ctx context.Context, first chan<- error) {
	defer c.stop()
	for {
		err := c.connect(ctx)
		if first != nil {
			first <- err
			first = nil
		}
		ctx = context.Background()
		if err != nil {
			c.mu.Lock()
			var de *DisconnectError
			if !c.closed && !errors.As(err, &de) {
				c.log.Error("connection failed", "err", err)
				c.emit(ConnectionFailedEvent{Err: err})
			}
			c.mu.Unlock()
			c.signal()
		} else {
			c.mu.Lock()
			ended := c.ended
			c.mu.Unlock()
			if ended != nil {
				<-ended
			}
		}
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		delay := c.opts.ReconnectDelay
		if closed || delay <= 0 {
			return
		}
		select {
		case <-time.After(delay):
		case <-c.closing():
			return
		}
	}
}

func (c *Client) closing() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closedCh == nil {
		c.closedCh = make(chan struct{})
		if c.closed {
			close(c.closedCh)
		}
	}
	return c.closedCh
}

// connect runs one join: dial, handshake, login. The session then belongs
// to the frame loop until closeConn ends it.
func (c *Client) connect(parent context.Context) error {
	ctx, cancel := context.WithCancel(context.Background())
	stopParent := context.AfterFunc(parent, cancel)
	defer stopParent()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		return ErrClosed
	}
	c.session++
	c.cancel = cancel
	c.dead = false
	c.disconnectedNow = false
	c.connecting = true
	c.ended = make(chan struct{})
	c.state = packetid.Handshake
	c.mu.Unlock()
	c.drainInbox()

	cn, err := c.login(ctx)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.connecting = false
	if err == nil && ctx.Err() != nil {
		cn.Close()
		err = ctx.Err()
	}
	if err != nil {
		cancel()
		c.cancel = nil
		if c.ended != nil {
			close(c.ended)
			c.ended = nil
		}
		return err
	}
	c.conn = cn
	c.out = &outbox{cn: cn, log: c.log}
	go c.readLoop(cn, c.session)
	c.actions = append(c.actions, c.sendBrandAndInformation)
	c.signal()
	return nil
}

func (c *Client) stop() {
	c.stopOnce.Do(func() {
		c.ticks.remove(c)
		if c.ownTicks {
			c.ticks.close()
		}
		c.finished.Store(true)
		c.signal()
	})
}

// Close disconnects the client, if it is connected, and stops it for good;
// unlike Disconnect it never reconnects. Done is closed once it stopped.
func (c *Client) Close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		if c.closedCh != nil {
			close(c.closedCh)
		}
	}
	if c.conn != nil || c.connecting {
		c.requestDisconnect(nil)
	}
	c.mu.Unlock()
	c.signal()
}

// Disconnect leaves the server, as azalea's Client::disconnect. A pending
// connection is cancelled (patch 0008). With a ReconnectDelay the client
// joins again later.
func (c *Client) Disconnect() {
	c.mu.Lock()
	c.requestDisconnect(nil)
	c.mu.Unlock()
	c.signal()
}

func (c *Client) requestDisconnect(reason chat.FormattedText) {
	if c.connecting {
		if c.cancel != nil {
			c.cancel()
		}
		return
	}
	c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: reason})
}

// NewManual creates a client with no connection and no goroutines, in the
// given state, for simulations and tests: packets are injected with
// InjectPacket and frames run with RunFrame.
func NewManual(opts Options, state packetid.State) *Client {
	c := newClient(opts)
	c.manual = true
	c.session = 1
	c.state = state
	if state == packetid.Configuration {
		c.inConfig = true
	}
	if state == packetid.Play {
		c.insertJoined()
	}
	return c
}

// InjectPacket queues a clientbound packet for the next frame, as though
// the server sent it.
func (c *Client) InjectPacket(p conn.Packet) {
	c.pushInbox(inboxItem{packet: p, session: c.currentSession()})
	c.signal()
}

func (c *Client) currentSession() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

// RunFrame runs one frame (packets, Update, PostUpdate) and then the given
// number of game ticks, on the calling goroutine. It is for manual clients.
func (c *Client) RunFrame(ticks int) { c.frame(ticks) }
