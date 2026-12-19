package packettest

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packets/common"
)

// CheckCaptured decodes each file that pattern matches, a VarInt packet id
// and its payload as a vanilla server sent or accepted them, and requires
// re-encoding to give the same bytes.
func CheckCaptured[P common.Packet](t *testing.T, d Direction[P], pattern string) {
	t.Helper()
	paths, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no captured packets match %s", pattern)
	}
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".bin"), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			r := buf.NewReader(data)
			id := r.VarInt()
			if err := r.Err(); err != nil {
				t.Fatal(err)
			}
			payload := data[r.Offset():]
			p, err := d.Decode(id, payload)
			if err != nil {
				t.Fatal(err)
			}
			got, err := common.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, payload) {
				at := 0
				for at < min(len(got), len(payload)) && got[at] == payload[at] {
					at++
				}
				t.Fatalf("re-encoded %d bytes, captured %d; first difference at %d\n got  % x\n want % x",
					len(got), len(payload), at, got[at:min(len(got), at+24)], payload[at:min(len(payload), at+24)])
			}
		})
	}
}
