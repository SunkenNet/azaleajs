package client

import (
	"log/slog"
	"sync"
	"time"

	"azaleajs/internal/protocol/conn"
)

// outbox holds the packets of a connection until they are written. While one
// goroutine writes, which takes as long as the server is slow, the others
// leave theirs here for it: a slow socket never blocks the bots.
type outbox struct {
	cn  *conn.Conn
	log *slog.Logger

	mu      sync.Mutex
	packets [][]byte
	writing bool
	closed  bool // no more packets come
	ended   bool // none are written any more
}

func (o *outbox) push(packet []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.closed {
		o.packets = append(o.packets, packet)
	}
}

// close makes the flush that writes the last packet close the connection.
func (o *outbox) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
}

// flush writes the packets, unless another goroutine is at it.
func (o *outbox) flush() {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.writing || o.ended {
		return
	}
	o.writing = true
	for len(o.packets) > 0 {
		batch := o.packets
		o.packets = nil
		o.mu.Unlock()
		err := o.cn.Writer().WriteBatch(batch...)
		o.mu.Lock()
		if err != nil {
			o.log.Debug("write failed", "err", err)
			o.cn.Close()
			o.packets, o.closed, o.ended = nil, true, true
		}
	}
	o.writing = false
	if o.closed && !o.ended {
		o.ended = true
		o.cn.Shutdown()
		// The server closes its side once it sees ours closed; this is
		// for one that doesn't.
		time.AfterFunc(2*time.Second, func() { o.cn.Close() })
	}
}

// flushLater has another goroutine flush, for one that must not wait for the
// server.
func (o *outbox) flushLater() {
	if o == nil {
		return
	}
	o.mu.Lock()
	needed := !o.writing && !o.ended && (len(o.packets) > 0 || o.closed)
	o.mu.Unlock()
	if needed {
		go o.flush()
	}
}

// flushLater writes what was sent outside of a frame.
func (c *Client) flushLater() { locked(c, func() *outbox { return c.out }).flushLater() }
