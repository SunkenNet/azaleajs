package conn

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/iotest"

	"azaleajs/internal/buf"
)

type chunkReader struct {
	data []byte
	rng  *rand.Rand
	max  int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), len(c.data), 1+c.rng.IntN(c.max))
	copy(p, c.data[:n])
	c.data = c.data[n:]
	return n, nil
}

func rawOfSize(n int, seed byte) []byte {
	raw := make([]byte, n)
	for i := range raw {
		raw[i] = byte(i*31) + seed
	}
	return raw
}

func encode(t *testing.T, threshold int32, raws ...[]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := NewWriter(&out)
	w.SetCompressionThreshold(threshold)
	if err := w.WriteBatch(raws...); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func readAll(t *testing.T, r *Reader, n int) [][]byte {
	t.Helper()
	var got [][]byte
	for range n {
		raw, err := r.ReadRaw()
		if err != nil {
			t.Fatalf("packet %d: %v", len(got), err)
		}
		got = append(got, raw)
	}
	return got
}

func TestFrameLengthAtVarIntBoundaries(t *testing.T) {
	cases := []struct{ size, prefix int }{
		{1, 1}, {127, 1}, {128, 2}, {16383, 2}, {16384, 3}, {MaxFrameLength, 3},
	}
	for _, c := range cases {
		raw := rawOfSize(c.size, 5)
		wire := encode(t, -1, raw)
		if len(wire) != c.prefix+c.size || buf.VarIntSize(int32(c.size)) != c.prefix {
			t.Fatalf("size %d: %d bytes on the wire", c.size, len(wire))
		}
		r := NewReader(&chunkReader{data: wire, rng: rand.New(rand.NewPCG(uint64(c.size), 1)), max: 9000})
		got := readAll(t, r, 1)[0]
		if !bytes.Equal(got, raw) {
			t.Fatalf("size %d: read back differs", c.size)
		}
		if r.Buffered() != 0 {
			t.Fatalf("size %d: %d bytes left buffered", c.size, r.Buffered())
		}
		if _, err := r.ReadRaw(); !errors.Is(err, ErrClosed) {
			t.Fatalf("size %d: after the last frame: %v", c.size, err)
		}
	}
}

func TestZeroLengthFrameIsOneBadPacket(t *testing.T) {
	r := NewReader(bytes.NewReader([]byte{0x00, 0x02, 0x07, 0x09}))
	raw, err := r.ReadRaw()
	if err != nil || len(raw) != 0 {
		t.Fatalf("empty frame: %v %v", raw, err)
	}
	r = NewReader(bytes.NewReader([]byte{0x00, 0x02, 0x07, 0x09}))
	_, err = r.ReadPacket()
	var idErr *PacketIDError
	if !errors.As(err, &idErr) || IsStreamError(err) {
		t.Fatalf("empty frame: %v", err)
	}
	p, err := r.ReadPacket()
	if err != nil || p.ID != 7 || !bytes.Equal(p.Payload, []byte{9}) {
		t.Fatalf("after the empty frame: %+v %v", p, err)
	}
}

func TestOversizeFrame(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	var tooLarge *FrameTooLargeError
	if err := w.WriteRaw(make([]byte, MaxFrameLength+1)); !errors.As(err, &tooLarge) || tooLarge.Size != MaxFrameLength+1 {
		t.Fatalf("write: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("an oversize frame wrote %d bytes", out.Len())
	}
	if err := w.WriteRaw([]byte{1}); err != nil {
		t.Fatalf("the writer is unusable after refusing a frame: %v", err)
	}

	r := NewReader(bytes.NewReader([]byte{0x80, 0x80, 0x80, 0x01, 0x00}))
	_, err := r.ReadRaw()
	if !IsStreamError(err) || !errors.Is(err, ErrFrameLengthTooWide) {
		t.Fatalf("read: %v", err)
	}
	if _, again := r.ReadRaw(); again != err {
		t.Fatalf("a stream error is not kept: %v", again)
	}
}

func TestPartialReads(t *testing.T) {
	raws := [][]byte{{0x01}, rawOfSize(300, 1), {}, rawOfSize(20000, 2), {0x7f, 0x00}}
	wire := encode(t, -1, raws...)
	readers := map[string]io.Reader{
		"one byte":   iotest.OneByteReader(bytes.NewReader(wire)),
		"half":       iotest.HalfReader(bytes.NewReader(wire)),
		"data + EOF": iotest.DataErrReader(bytes.NewReader(wire)),
		"random":     &chunkReader{data: wire, rng: rand.New(rand.NewPCG(3, 4)), max: 700},
		"whole":      bytes.NewReader(wire),
	}
	for name, src := range readers {
		r := NewReader(src)
		got := readAll(t, r, len(raws))
		for i := range raws {
			if !bytes.Equal(got[i], raws[i]) {
				t.Fatalf("%s: packet %d differs", name, i)
			}
		}
		if _, err := r.ReadRaw(); !errors.Is(err, ErrClosed) || IsStreamError(err) {
			t.Fatalf("%s: at the end: %v", name, err)
		}
	}
}

func TestTruncatedStream(t *testing.T) {
	cases := map[string][]byte{
		"frame":          {0x0a, 1, 2, 3, 4, 5},
		"length":         {0x80},
		"after a packet": {0x01, 0x05, 0x83},
	}
	for name, wire := range cases {
		r := NewReader(iotest.DataErrReader(bytes.NewReader(wire)))
		var err error
		for err == nil {
			_, err = r.ReadRaw()
		}
		if !errors.Is(err, ErrClosed) || IsStreamError(err) || !strings.Contains(err.Error(), "unfinished frame") {
			t.Fatalf("%s: %v", name, err)
		}
		if _, again := r.ReadRaw(); again != err {
			t.Fatalf("%s: the error is not kept: %v", name, again)
		}
	}
}

func TestReadErrorIsNotStreamError(t *testing.T) {
	boom := errors.New("boom")
	_, err := NewReader(iotest.ErrReader(boom)).ReadRaw()
	if !errors.Is(err, boom) || IsStreamError(err) || errors.Is(err, ErrClosed) {
		t.Fatalf("read error: %v", err)
	}
}

func TestReceiveBufferShrinksWhenDrained(t *testing.T) {
	raws := [][]byte{rawOfSize(300000, 3), {0x02, 0x03}}
	r := NewReader(bytes.NewReader(encode(t, -1, raws...)))
	readAll(t, r, 1)
	if r.Buffered() == 0 {
		t.Fatal("the second frame should still be buffered")
	}
	readAll(t, r, 1)
	if r.Buffered() != 0 || cap(r.buf) > retainedBuffer {
		t.Fatalf("drained buffer: %d buffered, capacity %d", r.Buffered(), cap(r.buf))
	}
}

func TestPacketRoundTrip(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	packets := []Packet{{ID: 0}, {ID: 0x7f, Payload: []byte{1}}, {ID: 0x80, Payload: rawOfSize(500, 9)}, {ID: 2097151, Payload: []byte{}}}
	for _, p := range packets {
		if err := w.WritePacket(p); err != nil {
			t.Fatal(err)
		}
	}
	r := NewReader(&out)
	for _, want := range packets {
		got, err := r.ReadPacket()
		if err != nil || got.ID != want.ID || !bytes.Equal(got.Payload, want.Payload) {
			t.Fatalf("%+v: got %+v %v", want.ID, got.ID, err)
		}
	}
}

// TestReadyNeedsNoRead reads a stream in pieces: whenever the reader says it
// is ready, the next packet must come without another read, and otherwise
// with one.
func TestReadyNeedsNoRead(t *testing.T) {
	raws := [][]byte{rawOfSize(1, 1), rawOfSize(300, 2), rawOfSize(5, 3), rawOfSize(20_000, 4), rawOfSize(2, 5)}
	reads := 0
	src := &chunkReader{data: encode(t, 64, raws...), rng: rand.New(rand.NewPCG(1, 2)), max: 700}
	r := NewReader(readFunc(func(p []byte) (int, error) {
		reads++
		return src.Read(p)
	}))
	r.SetCompressionThreshold(64)
	for i := range len(raws) + 1 {
		ready, before := r.Ready(), reads
		raw, err := r.ReadRaw()
		if ready != (reads == before) {
			t.Errorf("packet %d: ready %v, but it took %d reads", i, ready, reads-before)
		}
		if i < len(raws) && (err != nil || !bytes.Equal(raw, raws[i])) {
			t.Fatalf("packet %d: %v", i, err)
		}
	}
	if !r.Ready() {
		t.Error("a reader that ended has its error ready")
	}
}

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }
