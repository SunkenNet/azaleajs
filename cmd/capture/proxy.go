package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/capture"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
)

var errEncryption = errors.New("the server sent its key (login key): capture only works with offline-mode servers")

type session struct {
	client    *conn.Conn
	server    *conn.Conn
	out       *capture.Writer
	mu        sync.Mutex
	states    [2]capture.State
	threshold atomic.Int32
	closeOnce sync.Once
}

// runSession forwards packets between the client on clientNC and target,
// recording each before it is forwarded, until both sides have closed.
func runSession(ctx context.Context, clientNC net.Conn, target string, out *capture.Writer) error {
	server, err := conn.Dial(ctx, target)
	if err != nil {
		clientNC.Close()
		return fmt.Errorf("connecting to %s: %w", target, err)
	}
	s := &session{client: conn.New(clientNC), server: server, out: out}
	s.threshold.Store(-1)
	defer s.close()
	stop := context.AfterFunc(ctx, s.close)
	defer stop()

	errs := make(chan error, 2)
	go func() { errs <- s.pump(capture.Serverbound) }()
	go func() { errs <- s.pump(capture.Clientbound) }()
	first := <-errs
	if first != nil {
		s.close()
	}
	return errors.Join(first, <-errs)
}

func (s *session) close() {
	s.closeOnce.Do(func() {
		s.client.Close()
		s.server.Close()
	})
}

func (s *session) state(d capture.Direction) capture.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[d]
}

func (s *session) setState(d capture.Direction, state capture.State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states[d] = state
}

func (s *session) pump(d capture.Direction) error {
	from, to := s.client, s.server
	if d == capture.Clientbound {
		from, to = s.server, s.client
	}
	for {
		raw, err := from.ReadRaw()
		switch {
		case errors.Is(err, conn.ErrClosed):
			// Pass the half-close on and let the other direction finish.
			to.Shutdown()
			return nil
		case errors.Is(err, net.ErrClosed):
			return nil
		case peerGone(err):
			s.close()
			return nil
		case err != nil:
			return fmt.Errorf("reading %v: %w", d, err)
		}
		state := s.state(d)
		if err := s.out.Write(d, state, raw); err != nil {
			return fmt.Errorf("writing the capture: %w", err)
		}
		afterForward := func() {}
		if p, err := conn.DecodePacket(raw); err == nil {
			if afterForward, err = s.follow(d, state, p); err != nil {
				return err
			}
		}
		if err := to.WriteRaw(raw); err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			if peerGone(err) {
				s.close()
				return nil
			}
			return fmt.Errorf("forwarding %v %v packet: %w", d, state, err)
		}
		afterForward()
	}
}

// peerGone reports a peer that reset or dropped its connection, which is how
// a killed client or a server that gave up on one ends a session.
func peerGone(err error) bool {
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	// Windows reports a reset as WSAECONNRESET (10054), which syscall.ECONNRESET does not match there.
	var errno syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &errno) && errno == 10054
}

// follow tracks the state each direction is decoded in from the packets that
// change it, and returns what must happen once the packet is forwarded.
func (s *session) follow(d capture.Direction, state capture.State, p conn.Packet) (func(), error) {
	nothing := func() {}
	switch {
	case d == capture.Serverbound && state == capture.Handshake && p.ID == packetid.HandshakeServerboundIntention:
		next, err := intention(p.Payload)
		if err != nil {
			return nothing, err
		}
		s.setState(capture.Serverbound, next)
		s.setState(capture.Clientbound, next)
	case d == capture.Clientbound && state == capture.Login && p.ID == packetid.LoginClientboundKey:
		return nothing, errEncryption
	case d == capture.Clientbound && state == capture.Login && p.ID == packetid.LoginClientboundSetupCompression:
		r := buf.NewReader(p.Payload)
		threshold := r.VarInt()
		if err := r.Err(); err != nil {
			return nothing, fmt.Errorf("setup compression packet: %w", err)
		}
		s.threshold.Store(threshold)
	case d == capture.Serverbound && state == capture.Login && p.ID == packetid.LoginServerboundLoginAcknowledged:
		s.setState(d, capture.Configuration)
		threshold := s.threshold.Load()
		if threshold < 0 {
			return nothing, nil
		}
		// Everything after this packet is compressed, both ways: the server
		// sends nothing more before it has it. Only the frame carrying it to
		// the server stays uncompressed.
		s.client.SetCompressionThreshold(threshold)
		s.server.Reader().SetCompressionThreshold(threshold)
		return func() { s.server.Writer().SetCompressionThreshold(threshold) }, nil
	case d == capture.Clientbound && state == capture.Login && p.ID == packetid.LoginClientboundLoginFinished,
		d == capture.Clientbound && state == capture.Play && p.ID == packetid.PlayClientboundStartConfiguration,
		d == capture.Serverbound && state == capture.Play && p.ID == packetid.PlayServerboundConfigurationAcknowledged:
		s.setState(d, capture.Configuration)
	case d == capture.Clientbound && state == capture.Configuration && p.ID == packetid.ConfigurationClientboundFinishConfiguration,
		d == capture.Serverbound && state == capture.Configuration && p.ID == packetid.ConfigurationServerboundFinishConfiguration:
		s.setState(d, capture.Play)
	}
	return nothing, nil
}

func intention(payload []byte) (capture.State, error) {
	r := buf.NewReader(payload)
	r.VarInt()
	r.LimitedText(255)
	r.U16()
	next := r.VarInt()
	if err := r.Err(); err != nil {
		return 0, fmt.Errorf("intention packet: %w", err)
	}
	switch next {
	case 1:
		return capture.Status, nil
	case 2, 3:
		return capture.Login, nil
	}
	return 0, fmt.Errorf("intention packet: unknown next state %d", next)
}
