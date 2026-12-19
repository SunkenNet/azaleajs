package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/capture"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
)

func raw(id int32, payload []byte) []byte {
	return conn.Packet{ID: id, Payload: payload}.AppendRaw(nil)
}

func intention() []byte {
	var w buf.Writer
	w.VarInt(777)
	w.Text("localhost")
	w.U16(25565)
	w.VarInt(2)
	return raw(0, w.B)
}

func writeCapture(t *testing.T, records ...capture.Record) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.azcap")
	w, err := capture.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if err := w.WriteRecord(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRoundTripAndCoverage(t *testing.T) {
	keepAlive := make([]byte, 8)
	keepAlive[7] = 9
	keepAliveID, _ := packetid.ID(packetid.Play, packetid.Clientbound, "keep_alive")
	path := writeCapture(t,
		capture.Record{Direction: capture.Serverbound, State: capture.Handshake, Data: intention()},
		capture.Record{Direction: capture.Clientbound, State: capture.Play, Data: raw(keepAliveID, keepAlive)},
		capture.Record{Direction: capture.Clientbound, State: capture.Play, Data: raw(keepAliveID, append(keepAlive, 1))},
		capture.Record{Direction: capture.Clientbound, State: capture.Play, Data: raw(1000, nil)},
	)
	r := newReport()
	if err := r.addFile(path); err != nil {
		t.Fatal(err)
	}
	if r.records != 4 || r.failed() != 2 {
		t.Fatalf("%d records, %d failed; want 4 and 2", r.records, r.failed())
	}
	var out bytes.Buffer
	r.writeCoverage(&out, true)
	r.writeFailures(&out, 1)
	text := out.String()
	for _, want := range []string{"handshake      serverbound      1     1", "play clientbound keep_alive: 1 of 2 failed", "leftover data", "unknown id 1000"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
}

func TestHexDiff(t *testing.T) {
	got := hexDiff([]byte{1, 2, 3, 4}, []byte{1, 2, 9, 4, 5})
	if !strings.Contains(got, "first difference at 2") || !strings.Contains(got, "want 0102|0304") || !strings.Contains(got, "got  0102|090405") {
		t.Fatal(got)
	}
	if hexDiff([]byte{1}, []byte{1}) != "" {
		t.Fatal("equal bytes have a diff")
	}
}

// TestCaptures round-trips every packet of the captures under
// $AZALEAJS_CAPTURES, real sessions recorded with cmd/capture; they stay out
// of the repository.
func TestCaptures(t *testing.T) {
	dir := os.Getenv("AZALEAJS_CAPTURES")
	if dir == "" {
		t.Skip("AZALEAJS_CAPTURES is not set")
	}
	files, err := captureFiles([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	r := newReport()
	for _, file := range files {
		if err := r.addFile(file); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	r.writeCoverage(&out, false)
	t.Log("\n" + out.String())
	if r.failed() > 0 {
		out.Reset()
		r.writeFailures(&out, 1)
		t.Fatal(out.String())
	}
}
