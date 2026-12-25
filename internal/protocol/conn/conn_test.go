package conn

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"azaleajs/internal/crypto"
)

var testKey = [16]byte{0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe, 1, 2, 3, 4, 5, 6, 7, 8}

func TestEncryptionMidStream(t *testing.T) {
	first := []byte{0x03, 0x00}
	rest := [][]byte{rawOfSize(40, 1), rawOfSize(3000, 2), {0x05}}

	var wire bytes.Buffer
	w := NewWriter(&wire)
	if err := w.WriteRaw(first); err != nil {
		t.Fatal(err)
	}
	w.EnableEncryption(testKey, testKey)
	w.SetCompressionThreshold(256)
	for _, raw := range rest {
		if err := w.WriteRaw(raw); err != nil {
			t.Fatal(err)
		}
	}

	plainFirst := encode(t, -1, first)
	plainRest := encode(t, 256, rest...)
	if !bytes.Equal(wire.Bytes()[:len(plainFirst)], plainFirst) {
		t.Fatal("the frame before the key is not plaintext")
	}
	enc, _ := newCiphers(testKey)
	want := make([]byte, len(plainRest))
	enc.XORKeyStream(want, plainRest)
	if !bytes.Equal(wire.Bytes()[len(plainFirst):], want) {
		t.Fatal("the frames after the key are not AES-128-CFB8 of their plaintext")
	}

	sources := map[string]func() io.Reader{
		"all buffered before the key": func() io.Reader { return bytes.NewReader(wire.Bytes()) },
		"one byte at a time":          func() io.Reader { return iotest.OneByteReader(bytes.NewReader(wire.Bytes())) },
	}
	for name, src := range sources {
		r := NewReader(src())
		got := readAll(t, r, 1)[0]
		if !bytes.Equal(got, first) {
			t.Fatalf("%s: first packet differs", name)
		}
		r.EnableDecryption(testKey, testKey)
		r.SetCompressionThreshold(256)
		for i, raw := range readAll(t, r, len(rest)) {
			if !bytes.Equal(raw, rest[i]) {
				t.Fatalf("%s: encrypted packet %d differs", name, i)
			}
		}
	}
}

func loopbackPair(t *testing.T) (client, server *Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			close(accepted)
			return
		}
		accepted <- nc
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err = Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	nc, ok := <-accepted
	if !ok {
		t.Fatal("accept failed")
	}
	server = New(nc)
	t.Cleanup(func() {
		client.Close()
		server.Close()
	})
	return client, server
}

func concurrentPayload(writer, seq int) []byte {
	payload := make([]byte, 8+(writer*977+seq*131)%3000)
	binary.BigEndian.PutUint32(payload, uint32(writer))
	binary.BigEndian.PutUint32(payload[4:], uint32(seq))
	for i := 8; i < len(payload); i++ {
		payload[i] = byte(writer + seq + i)
	}
	return payload
}

func TestConcurrentReadAndWrite(t *testing.T) {
	const writers, perWriter = 4, 300
	client, server := loopbackPair(t)
	for _, c := range []*Conn{client, server} {
		c.SetCompressionThreshold(256)
		c.SetEncryption(crypto.StreamKey{Key: testKey, IV: testKey}, crypto.StreamKey{Key: testKey, IV: testKey})
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2*writers+2)
	for _, c := range []*Conn{client, server} {
		for writer := range writers {
			wg.Go(func() {
				for seq := range perWriter {
					if err := c.WritePacket(Packet{ID: int32(writer), Payload: concurrentPayload(writer, seq)}); err != nil {
						errs <- err
						return
					}
				}
			})
		}
		wg.Go(func() {
			next := make([]int, writers)
			for range writers * perWriter {
				p, err := c.ReadPacket()
				if err != nil {
					errs <- err
					return
				}
				writer := int(p.ID)
				if writer >= writers || !bytes.Equal(p.Payload, concurrentPayload(writer, next[writer])) {
					errs <- fmt.Errorf("writer %d packet %d arrived wrong", writer, next[writer])
					return
				}
				next[writer]++
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestShutdownEndsThePeersReads(t *testing.T) {
	client, server := loopbackPair(t)
	if err := client.WritePacket(Packet{ID: 9, Payload: []byte("bye")}); err != nil {
		t.Fatal(err)
	}
	if err := client.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if p, err := server.ReadPacket(); err != nil || p.ID != 9 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := server.ReadPacket(); !errors.Is(err, ErrClosed) || IsStreamError(err) {
		t.Fatalf("after shutdown: %v", err)
	}
}
