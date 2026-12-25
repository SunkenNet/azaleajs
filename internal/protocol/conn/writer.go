package conn

import (
	"bytes"
	"compress/zlib"
	"crypto/cipher"
	"io"
	"sync"

	"azaleajs/internal/buf"
)

// Writer compresses, frames and encrypts packets. It is safe for concurrent
// use: each call writes whole frames.
type Writer struct {
	mu        sync.Mutex
	dst       io.Writer
	threshold int32
	stream    cipher.Stream
	deflater  *zlib.Writer
	body      bytes.Buffer
	out       []byte
	err       error
}

func NewWriter(dst io.Writer) *Writer { return &Writer{dst: dst, threshold: -1} }

// SetCompressionThreshold compresses every packet of at least threshold
// bytes from the next write on. A negative threshold disables compression.
func (w *Writer) SetCompressionThreshold(threshold int32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.threshold = max(threshold, -1)
}

// EnableEncryption encrypts every byte written from now on.
func (w *Writer) EnableEncryption(key, iv [16]byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stream = NewCFB8Encrypter(newBlock(key), iv[:])
}

// WritePacket refuses packets over MaxUncompressedLength, as azalea's
// serialize_packet does.
func (w *Writer) WritePacket(p Packet) error {
	raw := p.AppendRaw(nil)
	if len(raw) > MaxUncompressedLength {
		return &TooBigError{Size: len(raw), Maximum: MaxUncompressedLength}
	}
	return w.WriteBatch(raw)
}

// WriteRaw writes one packet given as VarInt id and payload.
func (w *Writer) WriteRaw(raw []byte) error { return w.WriteBatch(raw) }

// WriteBatch writes the packets with a single write to the stream. A frame
// over MaxFrameLength fails the batch before anything is written. After a
// write error the encryption state no longer matches the peer's, so the
// Writer keeps returning that error.
func (w *Writer) WriteBatch(raws ...[]byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	w.out = w.out[:0]
	for _, raw := range raws {
		body := raw
		if w.threshold >= 0 {
			body = w.compress(raw)
		}
		if len(body) > MaxFrameLength {
			return &FrameTooLargeError{Size: len(body)}
		}
		w.out = buf.AppendVarInt(w.out, int32(len(body)))
		w.out = append(w.out, body...)
	}
	if w.stream != nil {
		w.stream.XORKeyStream(w.out, w.out)
	}
	_, err := w.dst.Write(w.out)
	if cap(w.out) > retainedBuffer {
		w.out = nil
	}
	if w.body.Cap() > retainedBuffer {
		w.body = bytes.Buffer{}
	}
	if err != nil {
		w.err = err
	}
	return err
}

func (w *Writer) compress(raw []byte) []byte {
	w.body.Reset()
	if len(raw) < int(w.threshold) {
		w.body.WriteByte(0)
		w.body.Write(raw)
		return w.body.Bytes()
	}
	w.body.Write(buf.AppendVarInt(nil, int32(len(raw))))
	if w.deflater == nil {
		w.deflater = zlib.NewWriter(&w.body)
	} else {
		w.deflater.Reset(&w.body)
	}
	// Writes into a bytes.Buffer cannot fail.
	_, _ = w.deflater.Write(raw)
	_ = w.deflater.Close()
	return w.body.Bytes()
}
