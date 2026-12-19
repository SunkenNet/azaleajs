// Package capture reads and writes packet captures, the sessions cmd/capture
// records between a client and a server for replay in tests and tools.
//
// A capture file is a header followed by records, every integer big-endian:
//
//	header: "AZCAP" (5 bytes), version u8 = 1
//	record: direction u8, state u8, time u64, length u32, data [length]byte
//
// direction is 0 for serverbound (client to server) and 1 for clientbound.
// state is the protocol state the receiving side decodes the packet in: 0
// handshake, 1 status, 2 login, 3 configuration, 4 play. time is nanoseconds
// on a monotonic clock since the session began; it never decreases from one
// record to the next. data is the packet as it was framed, after decryption
// and decompression: its VarInt id then its payload, at most
// conn.MaxUncompressedLength bytes. The file ends after the last whole record.
package capture

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"azaleajs/internal/protocol/conn"
)

const (
	Magic   = "AZCAP"
	Version = 1

	recordHeader = 1 + 1 + 8 + 4
)

type Direction uint8

const (
	Serverbound Direction = iota
	Clientbound
)

func (d Direction) String() string {
	if names := [...]string{"serverbound", "clientbound"}; int(d) < len(names) {
		return names[d]
	}
	return fmt.Sprintf("direction(%d)", uint8(d))
}

type State uint8

const (
	Handshake State = iota
	Status
	Login
	Configuration
	Play
)

// String is the state's name in the server's packets.json report.
func (s State) String() string {
	if names := [...]string{"handshake", "status", "login", "configuration", "play"}; int(s) < len(names) {
		return names[s]
	}
	return fmt.Sprintf("state(%d)", uint8(s))
}

type Record struct {
	Direction Direction
	State     State
	Time      time.Duration
	Data      []byte
}

// Packet splits Data into id and payload.
func (r Record) Packet() (conn.Packet, error) { return conn.DecodePacket(r.Data) }

// Writer appends records; it is safe for concurrent use.
type Writer struct {
	mu     sync.Mutex
	out    *bufio.Writer
	closer io.Closer
	start  time.Time
	last   time.Duration
	err    error
}

// NewWriter writes the header and starts the session clock.
func NewWriter(w io.Writer) (*Writer, error) {
	out := bufio.NewWriterSize(w, 64*1024)
	out.WriteString(Magic)
	if err := out.WriteByte(Version); err != nil {
		return nil, err
	}
	return &Writer{out: out, start: time.Now()}, nil
}

// Create makes a new capture file, failing if path exists.
func Create(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	w, err := NewWriter(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	w.closer = f
	return w, nil
}

// Write records data, stamped with the time since the session began.
func (w *Writer) Write(direction Direction, state State, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.write(Record{Direction: direction, State: state, Time: time.Since(w.start), Data: data})
}

// WriteRecord records r with its own time, which must not be earlier than
// the previous record's.
func (w *Writer) WriteRecord(r Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r.Time < w.last {
		return fmt.Errorf("record time %v is before the previous record's %v", r.Time, w.last)
	}
	return w.write(r)
}

func (w *Writer) write(r Record) error {
	if w.err != nil {
		return w.err
	}
	if r.Direction > Clientbound || r.State > Play {
		return fmt.Errorf("invalid record: %v in %v", r.Direction, r.State)
	}
	if len(r.Data) > conn.MaxUncompressedLength {
		return fmt.Errorf("record of %d bytes is over the maximum of %d", len(r.Data), conn.MaxUncompressedLength)
	}
	w.last = max(w.last, r.Time)
	var head [recordHeader]byte
	head[0] = byte(r.Direction)
	head[1] = byte(r.State)
	binary.BigEndian.PutUint64(head[2:], uint64(w.last))
	binary.BigEndian.PutUint32(head[10:], uint32(len(r.Data)))
	w.out.Write(head[:])
	if _, err := w.out.Write(r.Data); err != nil {
		w.err = err
	}
	return w.err
}

func (w *Writer) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	w.err = w.out.Flush()
	return w.err
}

// Close flushes and closes the file Create opened.
func (w *Writer) Close() error {
	err := w.Flush()
	if w.closer != nil {
		err = errors.Join(err, w.closer.Close())
	}
	return err
}

type Reader struct {
	in   *bufio.Reader
	last time.Duration
}

// NewReader checks the header.
func NewReader(r io.Reader) (*Reader, error) {
	in := bufio.NewReaderSize(r, 64*1024)
	var head [len(Magic) + 1]byte
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return nil, fmt.Errorf("capture header: %w", err)
	}
	if string(head[:len(Magic)]) != Magic {
		return nil, errors.New("not a capture file")
	}
	if head[len(Magic)] != Version {
		return nil, fmt.Errorf("capture version %d, this reader knows %d", head[len(Magic)], Version)
	}
	return &Reader{in: in}, nil
}

// Next returns the next record, or io.EOF after the last one.
func (r *Reader) Next() (Record, error) {
	var head [recordHeader]byte
	if _, err := io.ReadFull(r.in, head[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return Record{}, fmt.Errorf("capture ends inside a record header: %w", err)
		}
		return Record{}, err
	}
	rec := Record{
		Direction: Direction(head[0]),
		State:     State(head[1]),
		Time:      time.Duration(binary.BigEndian.Uint64(head[2:])),
	}
	length := binary.BigEndian.Uint32(head[10:])
	switch {
	case rec.Direction > Clientbound:
		return Record{}, fmt.Errorf("invalid direction %d", head[0])
	case rec.State > Play:
		return Record{}, fmt.Errorf("invalid state %d", head[1])
	case rec.Time < r.last:
		return Record{}, fmt.Errorf("record time %v is before the previous record's %v", rec.Time, r.last)
	case length > conn.MaxUncompressedLength:
		return Record{}, fmt.Errorf("record of %d bytes is over the maximum of %d", length, conn.MaxUncompressedLength)
	}
	rec.Data = make([]byte, length)
	if _, err := io.ReadFull(r.in, rec.Data); err != nil {
		return Record{}, fmt.Errorf("capture ends inside a record: %w", io.ErrUnexpectedEOF)
	}
	r.last = rec.Time
	return rec, nil
}

// ReadAll returns every record left.
func (r *Reader) ReadAll() ([]Record, error) {
	var records []Record
	for {
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			return records, nil
		}
		if err != nil {
			return records, err
		}
		records = append(records, rec)
	}
}

// ReadFile reads a whole capture file.
func ReadFile(path string) ([]Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := NewReader(f)
	if err != nil {
		return nil, err
	}
	return r.ReadAll()
}
