package conn

import (
	"bytes"
	"compress/zlib"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync/atomic"

	"azaleajs/internal/buf"
)

const (
	// MaxFrameLength is the longest frame a three-byte VarInt prefix can
	// describe, vanilla's Varint21FrameDecoder limit.
	MaxFrameLength = 1<<21 - 1

	// MaxUncompressedLength is the largest data length a compressed frame may
	// claim, and the largest packet a Writer sends.
	MaxUncompressedLength = 8_388_608

	maxLengthBytes = 3
	readChunk      = 8192
	retainedBuffer = 64 * 1024
)

// Reader splits a byte stream into packets: it decrypts, frames and
// decompresses. Only one goroutine may use a Reader, except for
// SetCompressionThreshold, which any goroutine may call.
type Reader struct {
	src       io.Reader
	buf       []byte
	off       int
	threshold atomic.Int32
	stream    cipher.Stream
	inflater  io.ReadCloser
	deflated  bytes.Reader
	pending   error
	err       error
}

func NewReader(src io.Reader) *Reader {
	r := &Reader{src: src}
	r.threshold.Store(-1)
	return r
}

// SetCompressionThreshold applies to every frame not yet split, including
// those already buffered. A negative threshold disables compression.
func (r *Reader) SetCompressionThreshold(threshold int32) {
	r.threshold.Store(max(threshold, -1))
}

// CompressionThreshold is the threshold, and false when compression is off.
func (r *Reader) CompressionThreshold() (int32, bool) {
	t := r.threshold.Load()
	return t, t >= 0
}

// EnableDecryption decrypts every byte not yet split into a frame.
func (r *Reader) EnableDecryption(key, iv [16]byte) {
	r.stream = NewCFB8Decrypter(newBlock(key), iv[:])
	// The peer encrypts everything after the frame that preceded the key, so
	// bytes already buffered past it are ciphertext too. azalea decrypts only
	// what it reads afterwards, which is the same as long as the peer waits.
	rest := r.buf[r.off:]
	r.stream.XORKeyStream(rest, rest)
}

// Ready reports whether ReadRaw has its next packet, or an error, without
// reading from the connection.
func (r *Reader) Ready() bool {
	length, n, err := frameLength(r.buf[r.off:])
	return r.err != nil || r.pending != nil || err != nil || n > 0 && length <= r.Buffered()-n
}

// Buffered is the number of received bytes not yet returned as a packet.
func (r *Reader) Buffered() int { return len(r.buf) - r.off }

// ReadRaw returns the next packet: its VarInt id and payload, decompressed,
// in a slice of its own that the caller may keep.
// After a StreamError, ErrClosed or another read error it returns that error
// again.
func (r *Reader) ReadRaw() ([]byte, error) {
	if r.err != nil {
		return nil, r.err
	}
	for {
		frame, ok, err := r.split()
		if err != nil {
			r.err = &StreamError{Err: err}
			return nil, r.err
		}
		if ok {
			raw, err := r.decompress(frame)
			if err != nil {
				r.err = &StreamError{Err: err}
				return nil, r.err
			}
			return raw, nil
		}
		if err := r.fill(); err != nil {
			r.err = err
			return nil, err
		}
	}
}

// ReadPacket is ReadRaw split into id and payload. A PacketIDError concerns
// only that packet: the next call reads the next one.
func (r *Reader) ReadPacket() (Packet, error) {
	raw, err := r.ReadRaw()
	if err != nil {
		return Packet{}, err
	}
	return DecodePacket(raw)
}

func (r *Reader) split() ([]byte, bool, error) {
	data := r.buf[r.off:]
	length, n, err := frameLength(data)
	if err != nil || n == 0 || length > len(data)-n {
		return nil, false, err
	}
	frame := data[n : n+length]
	r.off += n + length
	if r.off == len(r.buf) {
		r.off = 0
		r.buf = r.buf[:0]
		// Like azalea, keep up to 64 KiB so one large packet does not pin its
		// buffer for the rest of the connection.
		if cap(r.buf) > retainedBuffer {
			r.buf = make([]byte, 0, retainedBuffer)
		}
	}
	return frame, true, nil
}

func frameLength(b []byte) (length, n int, err error) {
	for i := range maxLengthBytes {
		if i == len(b) {
			return 0, 0, nil
		}
		length |= int(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return length, i + 1, nil
		}
	}
	return 0, 0, ErrFrameLengthTooWide
}

func (r *Reader) fill() error {
	if r.pending != nil {
		err := r.pending
		r.pending = nil
		return r.readError(err)
	}
	if r.off > 0 {
		n := copy(r.buf, r.buf[r.off:])
		r.buf = r.buf[:n]
		r.off = 0
	}
	r.buf = slices.Grow(r.buf, readChunk)
	start := len(r.buf)
	n, err := r.src.Read(r.buf[start:cap(r.buf)])
	r.buf = r.buf[:start+n]
	if r.stream != nil {
		fresh := r.buf[start:]
		r.stream.XORKeyStream(fresh, fresh)
	}
	if err == nil {
		return nil
	}
	if n > 0 {
		r.pending = err
		return nil
	}
	return r.readError(err)
}

func (r *Reader) readError(err error) error {
	if !errors.Is(err, io.EOF) {
		return err
	}
	if partial := r.Buffered(); partial > 0 {
		return fmt.Errorf("%w with %d bytes of an unfinished frame", ErrClosed, partial)
	}
	return ErrClosed
}

func (r *Reader) decompress(frame []byte) ([]byte, error) {
	threshold := r.threshold.Load()
	if threshold < 0 {
		return bytes.Clone(frame), nil
	}
	br := buf.NewReader(frame)
	size := br.VarU32()
	if err := br.Err(); err != nil {
		return nil, &DataLengthError{Err: err}
	}
	rest := frame[br.Offset():]
	if size == 0 {
		return bytes.Clone(rest), nil
	}
	if size < uint32(threshold) {
		return nil, &BelowThresholdError{Size: size, Threshold: uint32(threshold)}
	}
	if size > MaxUncompressedLength {
		return nil, &AboveMaximumError{Size: size, Maximum: MaxUncompressedLength}
	}
	out := make([]byte, size)
	if err := r.inflate(rest, out); err != nil {
		return nil, &InflateError{Size: size, Err: err}
	}
	return out, nil
}

// inflate fills out exactly. Like azalea's read_exact it ignores whatever the
// zlib stream holds beyond the claimed size.
func (r *Reader) inflate(deflated, out []byte) error {
	r.deflated.Reset(deflated)
	if r.inflater == nil {
		inflater, err := zlib.NewReader(&r.deflated)
		if err != nil {
			return err
		}
		r.inflater = inflater
	} else if err := r.inflater.(zlib.Resetter).Reset(&r.deflated, nil); err != nil {
		return err
	}
	_, err := io.ReadFull(r.inflater, out)
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return err
}
