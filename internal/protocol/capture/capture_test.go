package capture

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.azcap")
	w, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Record{
		{Serverbound, Handshake, 0, []byte{0x00, 0x01}},
		{Clientbound, Login, 0, []byte{0x03, 0x80, 0x02}},
		{Clientbound, Play, 0, bytes.Repeat([]byte{0x2c}, 70000)},
		{Serverbound, Configuration, 0, []byte{}},
	}
	for _, r := range want {
		if err := w.Write(r.Direction, r.State, r.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(path); err == nil {
		t.Fatal("Create overwrote an existing capture")
	}

	got, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d records, want %d", len(got), len(want))
	}
	var last time.Duration
	for i := range want {
		g := got[i]
		if g.Direction != want[i].Direction || g.State != want[i].State || !bytes.Equal(g.Data, want[i].Data) || g.Time < last {
			t.Fatalf("record %d: %v %v %d bytes at %v", i, g.Direction, g.State, len(g.Data), g.Time)
		}
		last = g.Time
	}
	if p, err := got[1].Packet(); err != nil || p.ID != 3 || !bytes.Equal(p.Payload, []byte{0x80, 0x02}) {
		t.Fatalf("packet: %+v %v", p, err)
	}
}

func TestExactBytes(t *testing.T) {
	var out bytes.Buffer
	w, err := NewWriter(&out)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteRecord(Record{Clientbound, Play, 0x0102, []byte{0x2a, 0xff}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := []byte("AZCAP\x01\x01\x04\x00\x00\x00\x00\x00\x00\x01\x02\x00\x00\x00\x02\x2a\xff")
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("%x\nwant %x", out.Bytes(), want)
	}
	if err := w.WriteRecord(Record{Clientbound, Play, 0x0101, nil}); err == nil {
		t.Fatal("a record earlier than the previous one was accepted")
	}
}

func TestReaderRejectsBadInput(t *testing.T) {
	valid := []byte("AZCAP\x01\x00\x02\x00\x00\x00\x00\x00\x00\x00\x05\x00\x00\x00\x01\x00")
	cases := map[string][]byte{
		"magic":          []byte("NOPE!\x01"),
		"version":        []byte("AZCAP\x02"),
		"direction":      append([]byte("AZCAP\x01\x02"), valid[7:]...),
		"state":          append([]byte("AZCAP\x01\x00\x05"), valid[8:]...),
		"short header":   valid[:10],
		"short data":     valid[:len(valid)-1],
		"length":         []byte("AZCAP\x01\x00\x02\x00\x00\x00\x00\x00\x00\x00\x05\x7f\x00\x00\x00"),
		"time backwards": append(bytes.Clone(valid), []byte("\x00\x02\x00\x00\x00\x00\x00\x00\x00\x04\x00\x00\x00\x00")...),
	}
	for name, data := range cases {
		r, err := NewReader(bytes.NewReader(data))
		if err == nil {
			_, err = r.ReadAll()
		}
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	r, err := NewReader(bytes.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("after the last record: %v", err)
	}
}
