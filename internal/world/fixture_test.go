package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type bitStorageFixture struct {
	Magic   []int32 `json:"magic"`
	Vectors []struct {
		Bits   int      `json:"bits"`
		Size   int      `json:"size"`
		Values []uint64 `json:"values"`
		Raw    []string `json:"raw"`
	} `json:"vectors"`
}

type chunkFixture struct {
	Version       string `json:"version"`
	Protocol      int    `json:"protocol"`
	StateCount    int    `json:"stateCount"`
	BiomeCount    int    `json:"biomeCount"`
	MinY          int32  `json:"minY"`
	Height        uint32 `json:"height"`
	PayloadLength int    `json:"payloadLength"`
	BufferLength  int    `json:"bufferLength"`
	Sections      []struct {
		Start      int      `json:"start"`
		End        int      `json:"end"`
		StatesBits int      `json:"statesBits"`
		BiomesBits int      `json:"biomesBits"`
		StatesHash string   `json:"statesHash"`
		NonAir     int      `json:"nonAir"`
		Biomes     []uint32 `json:"biomes"`
	} `json:"sections"`
	Heightmaps    map[string][]int32 `json:"heightmaps"`
	BlockEntities []struct {
		PackedXZ uint8  `json:"packedXZ"`
		Y        int16  `json:"y"`
		Type     int32  `json:"type"`
		Name     string `json:"name"`
		HasTag   bool   `json:"hasTag"`
	} `json:"blockEntities"`
	Probes []struct {
		X     int32  `json:"x"`
		Y     int32  `json:"y"`
		Z     int32  `json:"z"`
		State uint32 `json:"state"`
		Name  string `json:"name"`
	} `json:"probes"`
}

func readJSON(t testing.TB, name string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func readChunkFixture(t testing.TB) (chunkFixture, []byte) {
	t.Helper()
	var fx chunkFixture
	readJSON(t, "chunk_26.4.1.json", &fx)
	payload, err := os.ReadFile(filepath.Join("testdata", "chunk_26.4.1.bin"))
	if err != nil {
		t.Fatal(err)
	}
	return fx, payload
}
