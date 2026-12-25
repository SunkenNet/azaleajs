package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/capture"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
)

type wantRecord struct {
	state  capture.State
	packet conn.Packet
}

type harness struct {
	t      *testing.T
	ctx    context.Context
	proxy  string
	dir    string
	served chan error
	server chan error
}

// startHarness runs the fake server script behind a proxy that accepts one
// session.
func startHarness(t *testing.T, script func(*conn.Conn) error) *harness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	serverLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { serverLn.Close() })
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, ctx: ctx, proxy: proxyLn.Addr().String(), dir: t.TempDir(), served: make(chan error, 1), server: make(chan error, 1)}
	go func() {
		nc, err := serverLn.Accept()
		if err != nil {
			h.server <- err
			return
		}
		c := conn.New(nc)
		defer c.Close()
		h.server <- script(c)
	}()
	go func() {
		cfg := config{target: serverLn.Addr().String(), dir: h.dir, sessions: 1}
		h.served <- serve(ctx, proxyLn, cfg, log.New(io.Discard, "", 0))
	}()
	return h
}

func (h *harness) dial() *conn.Conn {
	h.t.Helper()
	c, err := conn.Dial(h.ctx, h.proxy)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { c.Close() })
	return c
}

func (h *harness) records() []capture.Record {
	h.t.Helper()
	paths, err := filepath.Glob(filepath.Join(h.dir, "*.azcap"))
	if err != nil || len(paths) != 1 {
		h.t.Fatalf("capture files: %v %v", paths, err)
	}
	records, err := capture.ReadFile(paths[0])
	if err != nil {
		h.t.Fatal(err)
	}
	return records
}

func expecting(c *conn.Conn, id int32) func() error {
	return func() error { _, err := expectPacket(c, id); return err }
}

func expectPacket(c *conn.Conn, id int32) (conn.Packet, error) {
	p, err := c.ReadPacket()
	if err != nil {
		return p, fmt.Errorf("waiting for packet %#x: %w", id, err)
	}
	if p.ID != id {
		return p, fmt.Errorf("got packet %#x, want %#x", p.ID, id)
	}
	return p, nil
}

func filler(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = seed + byte(i%7)
	}
	return b
}

func intentionPacket(next int32) conn.Packet {
	var w buf.Writer
	w.VarInt(779)
	w.Text("localhost")
	w.U16(25565)
	w.VarInt(next)
	return conn.Packet{ID: packetid.HandshakeServerboundIntention, Payload: w.B}
}

func checkDirection(t *testing.T, records []capture.Record, d capture.Direction, want []wantRecord) {
	t.Helper()
	var got []capture.Record
	for _, r := range records {
		if r.Direction == d {
			got = append(got, r)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%v: %d records, want %d", d, len(got), len(want))
	}
	for i, w := range want {
		if got[i].State != w.state || !bytes.Equal(got[i].Data, w.packet.AppendRaw(nil)) {
			p, _ := got[i].Packet()
			t.Fatalf("%v record %d: %v packet %#x (%d bytes), want %v packet %#x (%d bytes)",
				d, i, got[i].State, p.ID, len(p.Payload), w.state, w.packet.ID, len(w.packet.Payload))
		}
	}
}

func TestProxyRecordsAFullSession(t *testing.T) {
	const threshold = 64
	intent := intentionPacket(2)
	hello := conn.Packet{ID: 0, Payload: append([]byte{3, 'b', 'o', 't'}, filler(16, 1)...)}
	compression := conn.Packet{ID: packetid.LoginClientboundSetupCompression, Payload: buf.AppendVarInt(nil, threshold)}
	finished := conn.Packet{ID: packetid.LoginClientboundLoginFinished, Payload: filler(200, 2)}
	acknowledged := conn.Packet{ID: packetid.LoginServerboundLoginAcknowledged}
	registry := conn.Packet{ID: 0x07, Payload: filler(5000, 3)}
	finishConfig := conn.Packet{ID: packetid.ConfigurationClientboundFinishConfiguration}
	brand := conn.Packet{ID: 0x02, Payload: []byte("\x0fminecraft:brand\x07vanilla")}
	finishConfigAck := conn.Packet{ID: packetid.ConfigurationServerboundFinishConfiguration}
	chunk := conn.Packet{ID: 0x2c, Payload: filler(100000, 4)}
	small := conn.Packet{ID: 0x10, Payload: []byte{1, 2, 3}}
	startConfig := conn.Packet{ID: packetid.PlayClientboundStartConfiguration}
	move := conn.Packet{ID: 0x1d, Payload: filler(33, 5)}
	configAck := conn.Packet{ID: packetid.PlayServerboundConfigurationAcknowledged}
	tags := conn.Packet{ID: 0x0d, Payload: filler(10, 6)}
	last := conn.Packet{ID: 0x2c, Payload: filler(70, 7)}

	h := startHarness(t, func(c *conn.Conn) error {
		for _, step := range []func() error{
			expecting(c, packetid.HandshakeServerboundIntention),
			expecting(c, 0),
			func() error {
				if err := c.WritePacket(compression); err != nil {
					return err
				}
				return c.WritePacket(finished)
			},
			expecting(c, packetid.LoginServerboundLoginAcknowledged),
			func() error {
				c.SetCompressionThreshold(threshold)
				return c.Writer().WriteBatch(registry.AppendRaw(nil), finishConfig.AppendRaw(nil))
			},
			expecting(c, brand.ID),
			expecting(c, packetid.ConfigurationServerboundFinishConfiguration),
			func() error {
				return c.Writer().WriteBatch(chunk.AppendRaw(nil), small.AppendRaw(nil), startConfig.AppendRaw(nil))
			},
			expecting(c, move.ID),
			expecting(c, packetid.PlayServerboundConfigurationAcknowledged),
			func() error { return c.Writer().WriteBatch(tags.AppendRaw(nil), finishConfig.AppendRaw(nil)) },
			expecting(c, packetid.ConfigurationServerboundFinishConfiguration),
			func() error { return c.WritePacket(last) },
		} {
			if err := step(); err != nil {
				return err
			}
		}
		return nil
	})

	c := h.dial()
	for _, p := range []conn.Packet{intent, hello} {
		if err := c.WritePacket(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := expectPacket(c, packetid.LoginClientboundSetupCompression); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		expecting(c, packetid.LoginClientboundLoginFinished),
		func() error {
			err := c.WritePacket(acknowledged)
			c.SetCompressionThreshold(threshold)
			return err
		},
		expecting(c, registry.ID),
		expecting(c, packetid.ConfigurationClientboundFinishConfiguration),
		func() error { return c.Writer().WriteBatch(brand.AppendRaw(nil), finishConfigAck.AppendRaw(nil)) },
		func() error {
			p, err := expectPacket(c, chunk.ID)
			if err == nil && !bytes.Equal(p.Payload, chunk.Payload) {
				err = errors.New("the chunk arrived changed")
			}
			return err
		},
		expecting(c, small.ID),
		expecting(c, packetid.PlayClientboundStartConfiguration),
		func() error { return c.Writer().WriteBatch(move.AppendRaw(nil), configAck.AppendRaw(nil)) },
		expecting(c, tags.ID),
		expecting(c, packetid.ConfigurationClientboundFinishConfiguration),
		func() error { return c.WritePacket(finishConfigAck) },
		expecting(c, last.ID),
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.ReadPacket(); !errors.Is(err, conn.ErrClosed) {
		t.Fatalf("after the server closed: %v", err)
	}
	c.Close()
	if err := <-h.server; err != nil {
		t.Fatalf("fake server: %v", err)
	}
	if err := <-h.served; err != nil {
		t.Fatalf("proxy: %v", err)
	}

	records := h.records()
	var previous time.Duration
	for i, r := range records {
		if r.Time < previous {
			t.Fatalf("record %d goes back in time", i)
		}
		previous = r.Time
	}
	checkDirection(t, records, capture.Serverbound, []wantRecord{
		{capture.Handshake, intent},
		{capture.Login, hello},
		{capture.Login, acknowledged},
		{capture.Configuration, brand},
		{capture.Configuration, finishConfigAck},
		{capture.Play, move},
		{capture.Play, configAck},
		{capture.Configuration, finishConfigAck},
	})
	checkDirection(t, records, capture.Clientbound, []wantRecord{
		{capture.Login, compression},
		{capture.Login, finished},
		{capture.Configuration, registry},
		{capture.Configuration, finishConfig},
		{capture.Play, chunk},
		{capture.Play, small},
		{capture.Play, startConfig},
		{capture.Configuration, tags},
		{capture.Configuration, finishConfig},
		{capture.Play, last},
	})
}

func TestProxyRecordsStatus(t *testing.T) {
	response := conn.Packet{ID: 0, Payload: []byte("\x0d{\"players\":1}")}
	pong := conn.Packet{ID: 1, Payload: filler(8, 9)}
	h := startHarness(t, func(c *conn.Conn) error {
		if _, err := expectPacket(c, packetid.HandshakeServerboundIntention); err != nil {
			return err
		}
		if _, err := expectPacket(c, 0); err != nil {
			return err
		}
		if err := c.WritePacket(response); err != nil {
			return err
		}
		if _, err := expectPacket(c, 1); err != nil {
			return err
		}
		return c.WritePacket(pong)
	})
	c := h.dial()
	intent := intentionPacket(1)
	request := conn.Packet{ID: 0}
	ping := conn.Packet{ID: 1, Payload: filler(8, 9)}
	if err := c.Writer().WriteBatch(intent.AppendRaw(nil), request.AppendRaw(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := expectPacket(c, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.WritePacket(ping); err != nil {
		t.Fatal(err)
	}
	if _, err := expectPacket(c, 1); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if err := <-h.server; err != nil {
		t.Fatal(err)
	}
	if err := <-h.served; err != nil {
		t.Fatal(err)
	}
	records := h.records()
	checkDirection(t, records, capture.Serverbound, []wantRecord{
		{capture.Handshake, intent}, {capture.Status, request}, {capture.Status, ping},
	})
	checkDirection(t, records, capture.Clientbound, []wantRecord{
		{capture.Status, response}, {capture.Status, pong},
	})
}

func TestProxyStopsAtEncryptionRequest(t *testing.T) {
	encryptionRequest := conn.Packet{ID: packetid.LoginClientboundKey, Payload: filler(40, 8)}
	h := startHarness(t, func(c *conn.Conn) error {
		if _, err := expectPacket(c, packetid.HandshakeServerboundIntention); err != nil {
			return err
		}
		if _, err := expectPacket(c, 0); err != nil {
			return err
		}
		if err := c.WritePacket(encryptionRequest); err != nil {
			return err
		}
		if _, err := c.ReadPacket(); !errors.Is(err, conn.ErrClosed) && !errors.Is(err, net.ErrClosed) && !strings.Contains(err.Error(), "reset") {
			return fmt.Errorf("the proxy did not close the server connection: %v", err)
		}
		return nil
	})
	c := h.dial()
	if err := c.Writer().WriteBatch(intentionPacket(2).AppendRaw(nil), conn.Packet{ID: 0, Payload: []byte{3, 'b', 'o', 't'}}.AppendRaw(nil)); err != nil {
		t.Fatal(err)
	}
	if p, err := c.ReadPacket(); err == nil {
		t.Fatalf("the encryption request was forwarded: %+v", p)
	}
	if err := <-h.server; err != nil {
		t.Fatal(err)
	}
	err := <-h.served
	if !errors.Is(err, errEncryption) || !strings.Contains(err.Error(), "offline-mode") {
		t.Fatalf("proxy: %v", err)
	}
	records := h.records()
	if last := records[len(records)-1]; last.Direction != capture.Clientbound || last.State != capture.Login {
		t.Fatalf("the encryption request was not recorded: %+v", last)
	}
}

func TestProxyEndsQuietlyWhenAPeerResets(t *testing.T) {
	h := startHarness(t, func(c *conn.Conn) error {
		if _, err := expectPacket(c, packetid.HandshakeServerboundIntention); err != nil {
			return err
		}
		if _, err := expectPacket(c, 0); err != nil {
			return err
		}
		return c.NetConn().(*net.TCPConn).SetLinger(0)
	})
	c := h.dial()
	if err := c.Writer().WriteBatch(intentionPacket(2).AppendRaw(nil), conn.Packet{ID: 0, Payload: []byte{3, 'b', 'o', 't'}}.AppendRaw(nil)); err != nil {
		t.Fatal(err)
	}
	if err := <-h.server; err != nil {
		t.Fatal(err)
	}
	if p, err := c.ReadPacket(); err == nil {
		t.Fatalf("got %+v after the server reset", p)
	}
	if err := <-h.served; err != nil {
		t.Fatalf("a reset ended the session with an error: %v", err)
	}
}
