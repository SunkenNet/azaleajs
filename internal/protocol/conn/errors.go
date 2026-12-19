package conn

import (
	"errors"
	"fmt"
)

// ErrClosed is the peer closing the connection, with or without a partial
// frame left unread. Like azalea's ConnectionClosed it is not a stream error.
var ErrClosed = errors.New("connection closed")

// ErrFrameLengthTooWide is a frame length prefix of more than three bytes.
var ErrFrameLengthTooWide = errors.New("couldn't read VarInt length for packet: the length is wider than 21 bits, the previous packet may have been corrupted")

// StreamError is a stream that can no longer be split into packets: bad
// framing or bad compression. Since patch 0004 it ends the connection, so a
// Reader keeps returning it.
type StreamError struct{ Err error }

func (e *StreamError) Error() string { return "bad stream: " + e.Err.Error() }
func (e *StreamError) Unwrap() error { return e.Err }

// IsStreamError reports whether err is a StreamError, which patch 0004
// counts as bad_stream, as opposed to a closed connection or one bad packet.
func IsStreamError(err error) bool {
	var stream *StreamError
	return errors.As(err, &stream)
}

// PacketIDError is a frame whose packet id could not be read. It affects only
// that packet: the connection carries on.
type PacketIDError struct {
	Raw []byte
	Err error
}

func (e *PacketIDError) Error() string { return "couldn't read packet id: " + e.Err.Error() }
func (e *PacketIDError) Unwrap() error { return e.Err }

// DataLengthError is a compressed frame whose data length could not be read.
type DataLengthError struct{ Err error }

func (e *DataLengthError) Error() string {
	return "couldn't read VarInt length for data: " + e.Err.Error()
}
func (e *DataLengthError) Unwrap() error { return e.Err }

type BelowThresholdError struct{ Size, Threshold uint32 }

func (e *BelowThresholdError) Error() string {
	return fmt.Sprintf("badly compressed packet - size of %d is below server threshold of %d", e.Size, e.Threshold)
}

type AboveMaximumError struct{ Size, Maximum uint32 }

func (e *AboveMaximumError) Error() string {
	return fmt.Sprintf("badly compressed packet - size of %d is larger than protocol maximum of %d", e.Size, e.Maximum)
}

// InflateError is zlib data that does not inflate to the claimed size.
type InflateError struct {
	Size uint32
	Err  error
}

func (e *InflateError) Error() string {
	return fmt.Sprintf("badly compressed packet - couldn't inflate %d bytes: %v", e.Size, e.Err)
}
func (e *InflateError) Unwrap() error { return e.Err }

// TooBigError is a packet over MaxUncompressedLength, refused before writing.
type TooBigError struct{ Size, Maximum int }

func (e *TooBigError) Error() string {
	return fmt.Sprintf("packet too big (is %d bytes, should be less than %d)", e.Size, e.Maximum)
}

// FrameTooLargeError is a frame over MaxFrameLength, refused before writing.
type FrameTooLargeError struct{ Size int }

func (e *FrameTooLargeError) Error() string {
	return fmt.Sprintf("frame of %d bytes is over the maximum of %d", e.Size, MaxFrameLength)
}
