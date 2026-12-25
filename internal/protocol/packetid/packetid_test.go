package packetid

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	total := 0
	for s := range stateCount {
		for d := range directionCount {
			for id := range int32(Count(s, d)) {
				name, ok := Name(s, d, id)
				if !ok {
					t.Fatalf("%s %s %d has no name", s, d, id)
				}
				if back, ok := ID(s, d, name); !ok || back != id {
					t.Errorf("%s %s %s: id %d round-trips to %d", s, d, name, id, back)
				}
				if back, ok := ID(s, d, "minecraft:"+name); !ok || back != id {
					t.Errorf("%s %s minecraft:%s does not resolve", s, d, name)
				}
				total++
			}
			if _, ok := Name(s, d, int32(Count(s, d))); ok {
				t.Errorf("%s %s: an id past the end has a name", s, d)
			}
		}
	}
	if total == 0 {
		t.Fatal("no packets")
	}
	if _, ok := Name(Play, Clientbound, -1); ok {
		t.Error("a negative id has a name")
	}
}

func TestKnownIDs(t *testing.T) {
	for _, c := range []struct {
		state State
		dir   Direction
		name  string
		konst int32
		want  int32
	}{
		{Play, Clientbound, "keep_alive", PlayClientboundKeepAlive, 0x2e},
		{Play, Clientbound, "level_chunk_with_light", PlayClientboundLevelChunkWithLight, 0x2f},
		{Login, Clientbound, "setup_compression", LoginClientboundSetupCompression, 3},
		{Play, Serverbound, "keep_alive", PlayServerboundKeepAlive, 0x1c},
		{Handshake, Serverbound, "intention", HandshakeServerboundIntention, 0},
	} {
		got, ok := ID(c.state, c.dir, c.name)
		if !ok || got != c.want || c.konst != c.want {
			t.Errorf("%s %s %s: ID %d, constant %d, want %d", c.state, c.dir, c.name, got, c.konst, c.want)
		}
	}
}

func reportsDir() string {
	if dir := os.Getenv("AZALEAJS_REPORTS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "azaleajs", "reports", "26.4.1", "reports")
}

func TestMatchesReport(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(reportsDir(), "packets.json"))
	if err != nil {
		t.Skipf("no packets report (%v); set AZALEAJS_REPORTS", err)
	}
	var report map[string]map[string]map[string]struct {
		ID int32 `json:"protocol_id"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	for s := range stateCount {
		for d := range directionCount {
			entries := report[s.String()][d.String()]
			if len(entries) != Count(s, d) {
				t.Errorf("%s %s: %d packets, report has %d", s, d, Count(s, d), len(entries))
			}
			for name, e := range entries {
				if got, ok := ID(s, d, name); !ok || got != e.ID {
					t.Errorf("%s %s %s: id %d, report has %d", s, d, name, got, e.ID)
				}
			}
		}
	}
}
