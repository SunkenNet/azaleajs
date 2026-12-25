// Package common holds what every protocol state shares: the Packet
// interface, the decoder and encoder each state wraps, their errors, and the
// wire types azalea keeps in azalea_protocol::common and packets/common.rs.
//
// Packets are ports of azalea-protocol at protocol 777 (Java Edition 26.3), brought to 779 (26.4.1).
// Each packet is a struct with its fields in wire order; ID, Read and Write
// are methods on its pointer. A Reader keeps its first error, so Read reads
// every field and the decoder checks the error once.
package common

import (
	"fmt"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry/data"
)

// Packet is any packet of any state and direction.
type Packet interface {
	ID() int32
	Read(r *buf.Reader)
	Write(w *buf.Writer)
}

// ParseError is a packet whose payload failed to decode.
type ParseError struct {
	State     packetid.State
	Direction packetid.Direction
	ID        int32
	Name      string
	Err       error
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("error reading packet %s (id %d): %v", e.Name, e.ID, e.Err)
}

func (e *ParseError) Unwrap() error { return e.Err }

// UnknownPacketError is an id the state has no packet for.
type UnknownPacketError struct {
	State     packetid.State
	Direction packetid.Direction
	ID        int32
}

func (e *UnknownPacketError) Error() string {
	return fmt.Sprintf("unknown packet id %d in state %s (%s)", e.ID, e.State, e.Direction)
}

// UnavailablePacketError is a vanilla packet this build cannot decode: one
// behind the deps build tag, or one azalea does not define.
type UnavailablePacketError struct {
	State     packetid.State
	Direction packetid.Direction
	ID        int32
	Name      string
}

func (e *UnavailablePacketError) Error() string {
	return fmt.Sprintf("packet %s (id %d) in state %s (%s) is not available in this build", e.Name, e.ID, e.State, e.Direction)
}

// LeftoverDataError is a packet that decoded without using its whole
// payload. azalea reports it in debug builds; release builds drop the bytes.
type LeftoverDataError struct {
	State     packetid.State
	Direction packetid.Direction
	ID        int32
	Name      string
	Data      []byte
}

func (e *LeftoverDataError) Error() string {
	return fmt.Sprintf("leftover data after reading packet %s: %v", e.Name, e.Data)
}

// Decode reads the packet with the given id from payload. table maps ids to
// constructors; a nil entry is a packet that is not available.
func Decode[P Packet](state packetid.State, dir packetid.Direction, table []func() P, id int32, payload []byte) (p P, err error) {
	name, known := packetid.Name(state, dir, id)
	packet, ok := New(table, id)
	if !ok {
		if known {
			return p, &UnavailablePacketError{State: state, Direction: dir, ID: id, Name: name}
		}
		return p, &UnknownPacketError{State: state, Direction: dir, ID: id}
	}
	defer func() {
		if v := recover(); v != nil {
			var zero P
			p, err = zero, &ParseError{State: state, Direction: dir, ID: id, Name: name, Err: fmt.Errorf("panic: %v", v)}
		}
	}()
	r := buf.NewReader(payload)
	packet.Read(r)
	if err := r.Err(); err != nil {
		return p, &ParseError{State: state, Direction: dir, ID: id, Name: name, Err: err}
	}
	if r.Len() != 0 {
		return p, &LeftoverDataError{State: state, Direction: dir, ID: id, Name: name, Data: r.Rest()}
	}
	return packet, nil
}

// Encode is the payload of p, without its id. A value the wire cannot carry,
// such as a string over its limit, is dropped from the output; Marshal
// reports it.
func Encode(p Packet) []byte {
	var w buf.Writer
	p.Write(&w)
	return w.B
}

// Marshal is Encode that reports the first write error.
func Marshal(p Packet) ([]byte, error) {
	var w buf.Writer
	p.Write(&w)
	return w.B, w.Err()
}

// ReadEnum reads a VarInt discriminant of an enum whose variants are 0 to
// count-1. Like azalea's derive, an unknown discriminant reads as the first
// variant.
func ReadEnum[T ~int32](r *buf.Reader, count int) T {
	id := r.VarU32()
	if id >= uint32(count) {
		return 0
	}
	return T(id)
}

// ReadNilable reads an Option of an interface type, where nil is None.
func ReadNilable[T any](r *buf.Reader, read func(*buf.Reader) T) T {
	var zero T
	if !r.Bool() || r.Err() != nil {
		return zero
	}
	return read(r)
}

func WriteNilable[T any](w *buf.Writer, v T, write func(*buf.Writer, T)) {
	if any(v) == nil {
		w.Bool(false)
		return
	}
	w.Bool(true)
	write(w, v)
}

// ReadBlockState reads a block state id; an id past the last state fails.
func ReadBlockState(r *buf.Reader) block.State {
	id := r.VarU32()
	if r.Err() != nil {
		return 0
	}
	s := block.State(id)
	if !s.Valid() {
		r.Failf("unexpected enum variant %d", int32(id))
		return 0
	}
	return s
}

func WriteBlockState(w *buf.Writer, s block.State) { w.VarU32(uint32(s)) }

// The number of legacy formatting codes, colors then decorations then reset.
const chatFormattingCount = 22

// ReadChatFormatting reads a legacy formatting code as azalea's derived enum:
// an unknown discriminant is black.
func ReadChatFormatting(r *buf.Reader) chat.Formatting {
	id := r.VarU32()
	if id >= chatFormattingCount {
		return chat.Black
	}
	return chat.Formatting(id)
}

func WriteChatFormatting(w *buf.Writer, f chat.Formatting) { w.VarU32(uint32(f)) }

// DataHolder is a Holder over a data-driven registry: a reference to an entry
// the server sent, or a value given inline when Direct is set.
type DataHolder[R data.Kind, D any] struct {
	Reference R
	Direct    *D
}

// ReadDataHolder reads a VarInt that is 0 for an inline value and otherwise
// the entry's id plus one.
func ReadDataHolder[R data.Kind, D any](r *buf.Reader, readDirect func(*buf.Reader) D) DataHolder[R, D] {
	id := r.VarU32()
	if r.Err() != nil {
		return DataHolder[R, D]{}
	}
	if id == 0 {
		d := readDirect(r)
		return DataHolder[R, D]{Direct: &d}
	}
	return DataHolder[R, D]{Reference: R(id - 1)}
}

func WriteDataHolder[R data.Kind, D any](w *buf.Writer, h DataHolder[R, D], writeDirect func(*buf.Writer, D)) {
	if h.Direct == nil {
		w.VarU32(uint32(h.Reference) + 1)
		return
	}
	w.VarU32(0)
	writeDirect(w, *h.Direct)
}

// New is an empty packet for id from a decode table, or false when the table
// has no packet for id.
func New[P Packet](table []func() P, id int32) (P, bool) {
	if id < 0 || int(id) >= len(table) || table[id] == nil {
		var zero P
		return zero, false
	}
	return table[id](), true
}
