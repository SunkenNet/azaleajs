// Package conn is the transport of the Java Edition protocol, ported from
// azalea-protocol's read.rs, write.rs and connect.rs: it moves raw packets (a
// VarInt id and an undecoded payload) over a byte stream.
//
// A frame is a VarInt length and that many bytes. The length has at most
// three bytes, so a frame is at most MaxFrameLength bytes, vanilla's limit;
// azalea itself sets none. The receive buffer keeps the bytes of unfinished
// frames and of frames not yet returned, so a frame split over many reads or
// many frames in one read both come out whole, and it shrinks back to 64 KiB
// whenever it is drained, as azalea's does.
//
// Once a compression threshold is set every frame starts with a VarInt data
// length: 0 means the rest is the packet uncompressed, anything else is the
// size of the zlib data that follows. Like azalea and vanilla's multiplayer
// decoder, a claimed size below the threshold or above MaxUncompressedLength
// is refused; zlib data that inflates to less than the claimed size is
// refused too. A Writer leaves packets shorter than the threshold
// uncompressed.
//
// Encryption is AES-128 in CFB8 mode, enabled mid-stream on each half with a
// key and an IV of its own.
//
// Errors follow azalea with patch 0004: a StreamError (framing or
// compression) ends the connection and a Reader keeps returning it,
// ErrClosed and other read errors are the connection ending, and a
// PacketIDError concerns one packet only. Patch 0011's receive buffer size
// is ReceiveBuffer, set on the socket before Dial connects.
package conn

import (
	"context"
	"net"
	"sync/atomic"
	"syscall"

	"azaleajs/internal/crypto"
)

// ReceiveBuffer is SO_RCVBUF in bytes for connections Dial opens from now on;
// 0 keeps the system's default.
var ReceiveBuffer atomic.Uint32

// Conn is a connection split into a Reader and a Writer, which may be used
// from different goroutines like azalea's read and write halves.
type Conn struct {
	reader *Reader
	writer *Writer
	nc     net.Conn
}

func New(nc net.Conn) *Conn {
	return &Conn{reader: NewReader(nc), writer: NewWriter(nc), nc: nc}
}

// Dial opens a TCP connection with ReceiveBuffer applied before connecting
// and Nagle's algorithm off.
func Dial(ctx context.Context, address string) (*Conn, error) {
	dialer := net.Dialer{}
	if size := ReceiveBuffer.Load(); size != 0 {
		dialer.ControlContext = func(_ context.Context, _, _ string, rc syscall.RawConn) error {
			return setReceiveBuffer(rc, int(size))
		}
	}
	nc, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if tcp, ok := nc.(*net.TCPConn); ok {
		if err := tcp.SetNoDelay(true); err != nil {
			nc.Close()
			return nil, err
		}
	}
	return New(nc), nil
}

func (c *Conn) Reader() *Reader { return c.reader }

func (c *Conn) Writer() *Writer { return c.writer }

func (c *Conn) NetConn() net.Conn { return c.nc }

func (c *Conn) ReadRaw() ([]byte, error) { return c.reader.ReadRaw() }

func (c *Conn) ReadPacket() (Packet, error) { return c.reader.ReadPacket() }

func (c *Conn) WriteRaw(raw []byte) error { return c.writer.WriteRaw(raw) }

func (c *Conn) WritePacket(p Packet) error { return c.writer.WritePacket(p) }

// SetCompressionThreshold sets both halves; a negative threshold disables
// compression.
func (c *Conn) SetCompressionThreshold(threshold int32) {
	c.reader.SetCompressionThreshold(threshold)
	c.writer.SetCompressionThreshold(threshold)
}

// SetEncryption enables encryption on both halves, each with a key of its
// own. It must be called from the goroutine that reads.
func (c *Conn) SetEncryption(inbound, outbound crypto.StreamKey) {
	c.reader.EnableDecryption(inbound.Key, inbound.IV)
	c.writer.EnableEncryption(outbound.Key, outbound.IV)
}

// Shutdown closes the write side only, like azalea's shutdown.
func (c *Conn) Shutdown() error {
	if closer, ok := c.nc.(interface{ CloseWrite() error }); ok {
		return closer.CloseWrite()
	}
	return c.nc.Close()
}

func (c *Conn) Close() error { return c.nc.Close() }
