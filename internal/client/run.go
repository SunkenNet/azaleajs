package client

import (
	"context"
	"errors"
	"sync"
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

// tickSource is a 20 TPS ticker shared by the clients it drives, so a
// swarm's bots tick together.
type tickSource struct {
	mu       sync.Mutex
	subs     map[*Client]struct{}
	stop     chan struct{}
	stopOnce sync.Once
	ticks    func()
}

func newTickSource(interval time.Duration) *tickSource {
	t := &tickSource{subs: map[*Client]struct{}{}, stop: make(chan struct{})}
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
			t.tick()
		}
	}
}

func (t *tickSource) tick() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ticks != nil {
		t.ticks()
	}
	for c := range t.subs {
		c.pending.Add(1)
		select {
		case c.tickWake <- struct{}{}:
		default:
		}
	}
}

func (t *tickSource) add(c *Client) {
	t.mu.Lock()
	t.subs[c] = struct{}{}
	t.mu.Unlock()
}

func (t *tickSource) remove(c *Client) {
	t.mu.Lock()
	delete(t.subs, c)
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
	go c.run()
	go c.lifecycle(ctx, first)
}

// run is the client's frame loop: a frame for new packets and messages,
// and the client's pending game ticks when the ticker fires.
func (c *Client) run() {
	for {
		select {
		case <-c.finished:
			// One last frame hands the handler the final events.
			c.frame(0)
			close(c.done)
			return
		case <-c.wake:
			c.frame(0)
		case <-c.tickWake:
			n := min(c.pending.Swap(0), maxCatchUpTicks)
			c.frame(int(n))
		}
	}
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
	c.out = newEventQueue[[]byte]()
	go c.writeLoop(cn, c.out)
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
		close(c.finished)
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
}

func (c *Client) currentSession() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

// RunFrame runs one frame (packets, Update, PostUpdate) and then the given
// number of game ticks, on the calling goroutine. It is for manual clients.
func (c *Client) RunFrame(ticks int) { c.frame(ticks) }
