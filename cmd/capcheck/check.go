package main

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"azaleajs/internal/protocol/capture"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/handshake"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/protocol/packets/status"
)

type key struct {
	state     packetid.State
	direction packetid.Direction
	id        int32
}

func (k key) String() string {
	name, ok := packetid.Name(k.state, k.direction, k.id)
	if !ok {
		name = fmt.Sprintf("unknown id %d", k.id)
	}
	return fmt.Sprintf("%s %s %s", k.state, k.direction, name)
}

// failure is one packet that did not decode or did not re-encode to its
// captured bytes.
type failure struct {
	file   string
	index  int
	err    error
	want   []byte
	got    []byte
	packet common.Packet
}

type report struct {
	records  int
	files    int
	seen     map[key]int
	failures map[key][]failure
}

func newReport() *report {
	return &report{seen: map[key]int{}, failures: map[key][]failure{}}
}

func packetState(s capture.State) packetid.State {
	return packetid.State(s)
}

func packetDirection(d capture.Direction) packetid.Direction {
	if d == capture.Clientbound {
		return packetid.Clientbound
	}
	return packetid.Serverbound
}

type decoder = func(int32, []byte) (common.Packet, error)

func adapt[P common.Packet](decode func(int32, []byte) (P, error)) decoder {
	return func(id int32, payload []byte) (common.Packet, error) { return decode(id, payload) }
}

// decoders holds each state's decoders, indexed by packetid.Direction.
var decoders = map[packetid.State][2]decoder{
	packetid.Handshake:     {adapt(handshake.DecodeClientbound), adapt(handshake.DecodeServerbound)},
	packetid.Status:        {adapt(status.DecodeClientbound), adapt(status.DecodeServerbound)},
	packetid.Login:         {adapt(login.DecodeClientbound), adapt(login.DecodeServerbound)},
	packetid.Configuration: {adapt(config.DecodeClientbound), adapt(config.DecodeServerbound)},
	packetid.Play:          {adapt(game.DecodeClientbound), adapt(game.DecodeServerbound)},
}

func decode(state packetid.State, direction packetid.Direction, id int32, payload []byte) (common.Packet, error) {
	ds, ok := decoders[state]
	if !ok {
		return nil, fmt.Errorf("unknown state %v", state)
	}
	return ds[direction](id, payload)
}

// roundTrip decodes rec and re-encodes it; it fails unless the bytes are the
// captured ones.
func roundTrip(rec capture.Record) (key, common.Packet, []byte, error) {
	p, err := conn.DecodePacket(rec.Data)
	if err != nil {
		return key{}, nil, nil, err
	}
	k := key{state: packetState(rec.State), direction: packetDirection(rec.Direction), id: p.ID}
	decoded, err := decode(k.state, k.direction, p.ID, p.Payload)
	if err != nil {
		return k, nil, nil, err
	}
	encoded, err := common.Marshal(decoded)
	if err != nil {
		return k, decoded, encoded, fmt.Errorf("re-encoding: %w", err)
	}
	if !bytes.Equal(encoded, p.Payload) {
		return k, decoded, encoded, errors.New("re-encoded bytes differ")
	}
	return k, decoded, encoded, nil
}

func (r *report) add(file string, index int, rec capture.Record) {
	r.records++
	k, decoded, encoded, err := roundTrip(rec)
	r.seen[k]++
	if err == nil {
		return
	}
	var want []byte
	if p, perr := conn.DecodePacket(rec.Data); perr == nil {
		want = p.Payload
	}
	r.failures[k] = append(r.failures[k], failure{file: file, index: index, err: err, want: want, got: encoded, packet: decoded})
}

func (r *report) addFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	reader, err := capture.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	r.files++
	for index := 0; ; index++ {
		rec, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			// A session the proxy was stopped in the middle of ends inside a
			// record; everything before it still counts.
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return fmt.Errorf("%s: record %d: %w", path, index, err)
		}
		r.add(filepath.Base(path), index, rec)
	}
}

// captureFiles expands directories to the .azcap files under them.
func captureFiles(paths []string) ([]string, error) {
	var files []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, path)
			continue
		}
		err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(p, ".azcap") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}

func (r *report) failed() int {
	n := 0
	for _, fs := range r.failures {
		n += len(fs)
	}
	return n
}

func sortedKeys[V any](m map[key]V) []key {
	keys := make([]key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.state, b.state), cmp.Compare(a.direction, b.direction), cmp.Compare(a.id, b.id))
	})
	return keys
}

func (r *report) writeCoverage(w io.Writer, listMissing bool) {
	fmt.Fprintf(w, "%d records in %d files, %d failed\n\n", r.records, r.files, r.failed())
	fmt.Fprintf(w, "%-14s %-12s %5s %5s\n", "state", "direction", "seen", "total")
	var seenAll, totalAll int
	for s := packetid.Handshake; s <= packetid.Play; s++ {
		for _, d := range []packetid.Direction{packetid.Clientbound, packetid.Serverbound} {
			total := packetid.Count(s, d)
			if total == 0 {
				continue
			}
			seen := 0
			var missing []string
			for id := range int32(total) {
				if r.seen[key{s, d, id}] > 0 {
					seen++
				} else {
					name, _ := packetid.Name(s, d, id)
					missing = append(missing, name)
				}
			}
			seenAll += seen
			totalAll += total
			fmt.Fprintf(w, "%-14s %-12s %5d %5d\n", s, d, seen, total)
			if listMissing && len(missing) > 0 {
				fmt.Fprintf(w, "    never seen: %s\n", strings.Join(missing, ", "))
			}
		}
	}
	fmt.Fprintf(w, "%-14s %-12s %5d %5d\n", "all", "", seenAll, totalAll)
}

func (r *report) writeFailures(w io.Writer, examples int) {
	for _, k := range sortedKeys(r.failures) {
		fs := r.failures[k]
		fmt.Fprintf(w, "\n%s: %d of %d failed\n", k, len(fs), r.seen[k])
		for _, f := range fs[:min(examples, len(fs))] {
			fmt.Fprintf(w, "  %s #%d: %v\n", f.file, f.index, f.err)
			if f.packet != nil {
				fmt.Fprint(w, indent(hexDiff(f.want, f.got), "    "))
			}
		}
	}
}

func indent(s, prefix string) string {
	if s == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return prefix + strings.Join(lines, "\n"+prefix) + "\n"
}

// hexDiff shows where the re-encoded bytes first part from the captured ones,
// with a little context on each side.
func hexDiff(want, got []byte) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}
	if at == len(want) && at == len(got) {
		return ""
	}
	const context = 16
	from := max(0, at-context)
	window := func(b []byte) string {
		to := min(len(b), at+context)
		if from >= to {
			return "(end)"
		}
		return hex.EncodeToString(b[from:at]) + "|" + hex.EncodeToString(b[at:to])
	}
	return fmt.Sprintf("captured %d bytes, re-encoded %d; first difference at %d (from %d):\nwant %s\ngot  %s\n",
		len(want), len(got), at, from, window(want), window(got))
}
