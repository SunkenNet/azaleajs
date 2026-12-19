package conn

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"testing"

	"azaleajs/internal/buf"
)

func deflate(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func compressedFrame(claim uint32, body []byte) []byte {
	inner := append(buf.AppendVarInt(nil, int32(claim)), body...)
	return append(buf.AppendVarInt(nil, int32(len(inner))), inner...)
}

func splitWireFrame(t *testing.T, wire []byte) (dataLength uint32, rest []byte) {
	t.Helper()
	r := buf.NewReader(wire)
	frame := r.Bytes(r.Length())
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	fr := buf.NewReader(frame)
	dataLength = fr.VarU32()
	if fr.Err() != nil {
		t.Fatal(fr.Err())
	}
	return dataLength, frame[fr.Offset():]
}

func TestCompressionAroundThreshold(t *testing.T) {
	const threshold = 256
	for _, size := range []int{1, 255, 256, 257, 100000} {
		raw := rawOfSize(size, 4)
		wire := encode(t, threshold, raw)
		dataLength, rest := splitWireFrame(t, wire)
		if size < threshold {
			if dataLength != 0 || !bytes.Equal(rest, raw) {
				t.Fatalf("size %d should be sent uncompressed (data length %d)", size, dataLength)
			}
		} else {
			if dataLength != uint32(size) {
				t.Fatalf("size %d: data length %d", size, dataLength)
			}
			zr, err := zlib.NewReader(bytes.NewReader(rest))
			if err != nil {
				t.Fatal(err)
			}
			inflated, err := io.ReadAll(zr)
			if err != nil || !bytes.Equal(inflated, raw) {
				t.Fatalf("size %d: zlib body does not inflate to the packet: %v", size, err)
			}
		}
		r := NewReader(bytes.NewReader(wire))
		r.SetCompressionThreshold(threshold)
		if got := readAll(t, r, 1)[0]; !bytes.Equal(got, raw) {
			t.Fatalf("size %d: read back differs", size)
		}
	}
}

func TestThresholdZeroCompressesEverything(t *testing.T) {
	wire := encode(t, 0, []byte{0x01})
	if dataLength, _ := splitWireFrame(t, wire); dataLength != 1 {
		t.Fatalf("data length %d", dataLength)
	}
	r := NewReader(bytes.NewReader(wire))
	r.SetCompressionThreshold(0)
	if got := readAll(t, r, 1)[0]; !bytes.Equal(got, []byte{0x01}) {
		t.Fatalf("got %v", got)
	}
}

func TestNegativeThresholdDisablesCompression(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	w.SetCompressionThreshold(16)
	w.SetCompressionThreshold(-5)
	if err := w.WriteRaw([]byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), []byte{3, 1, 2, 3}) {
		t.Fatalf("wire %v", out.Bytes())
	}
	r := NewReader(&out)
	r.SetCompressionThreshold(16)
	r.SetCompressionThreshold(-5)
	if _, on := r.CompressionThreshold(); on {
		t.Fatal("compression still on")
	}
}

func TestDataLengthZeroIsUncompressedAtAnySize(t *testing.T) {
	raw := rawOfSize(1000, 6)
	r := NewReader(bytes.NewReader(compressedFrame(0, raw)))
	r.SetCompressionThreshold(256)
	if got := readAll(t, r, 1)[0]; !bytes.Equal(got, raw) {
		t.Fatal("read back differs")
	}
}

func TestMaximumUncompressedLength(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	w.SetCompressionThreshold(256)
	largest := Packet{ID: 1, Payload: make([]byte, MaxUncompressedLength-1)}
	if err := w.WritePacket(largest); err != nil {
		t.Fatal(err)
	}
	var tooBig *TooBigError
	if err := w.WritePacket(Packet{ID: 1, Payload: make([]byte, MaxUncompressedLength)}); !errors.As(err, &tooBig) {
		t.Fatalf("over the maximum: %v", err)
	}
	r := NewReader(&out)
	r.SetCompressionThreshold(256)
	p, err := r.ReadPacket()
	if err != nil || p.ID != 1 || len(p.Payload) != MaxUncompressedLength-1 {
		t.Fatalf("largest packet: %d bytes, %v", len(p.Payload), err)
	}
}

func TestBadClaimedSize(t *testing.T) {
	const threshold = 256
	small := rawOfSize(10, 1)
	medium := rawOfSize(300, 2)
	large := rawOfSize(500, 3)
	cases := []struct {
		name  string
		frame []byte
		check func(error) bool
	}{
		{"below threshold", compressedFrame(10, deflate(t, small)), func(err error) bool {
			var e *BelowThresholdError
			return errors.As(err, &e) && e.Size == 10 && e.Threshold == threshold
		}},
		{"above maximum", compressedFrame(MaxUncompressedLength+1, deflate(t, medium)), func(err error) bool {
			var e *AboveMaximumError
			return errors.As(err, &e) && e.Size == MaxUncompressedLength+1 && e.Maximum == MaxUncompressedLength
		}},
		{"larger than the data", compressedFrame(400, deflate(t, medium)), func(err error) bool {
			var e *InflateError
			return errors.As(err, &e) && errors.Is(err, io.ErrUnexpectedEOF)
		}},
		{"not zlib", compressedFrame(300, []byte("definitely not zlib data")), func(err error) bool {
			var e *InflateError
			return errors.As(err, &e)
		}},
		{"no data length", []byte{0x00}, func(err error) bool {
			var e *DataLengthError
			return errors.As(err, &e)
		}},
	}
	for _, c := range cases {
		r := NewReader(bytes.NewReader(c.frame))
		r.SetCompressionThreshold(threshold)
		_, err := r.ReadRaw()
		if !IsStreamError(err) || !c.check(err) {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, again := r.ReadRaw(); again != err {
			t.Fatalf("%s: the stream error is not kept: %v", c.name, again)
		}
	}

	r := NewReader(bytes.NewReader(compressedFrame(300, deflate(t, large))))
	r.SetCompressionThreshold(threshold)
	got, err := r.ReadRaw()
	if err != nil || !bytes.Equal(got, large[:300]) {
		t.Fatalf("a claimed size below the data's is read up to the claim, as azalea does: %v", err)
	}
}
