package render

import (
	"reflect"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/js/jsonv"
)

func TestSectionsTouchedAddsEdgeNeighbours(t *testing.T) {
	got := sectionsTouched([]core.BlockPos{{X: 5, Y: 70, Z: 5}, {X: 16, Y: 79, Z: 31}, {X: 6, Y: 71, Z: 6}})
	want := []worldUpdate{
		sectionChanged{core.ChunkSectionPos{X: 0, Y: 4, Z: 0}},
		sectionChanged{core.ChunkSectionPos{X: 1, Y: 4, Z: 1}},
		sectionChanged{core.ChunkSectionPos{X: 0, Y: 4, Z: 1}},
		sectionChanged{core.ChunkSectionPos{X: 1, Y: 5, Z: 1}},
		sectionChanged{core.ChunkSectionPos{X: 1, Y: 4, Z: 2}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sectionsTouched = %v, want %v", got, want)
	}

	negative := sectionsTouched([]core.BlockPos{{X: -1, Y: -64, Z: -16}})
	wantNegative := []worldUpdate{
		sectionChanged{core.ChunkSectionPos{X: -1, Y: -4, Z: -1}},
		sectionChanged{core.ChunkSectionPos{X: 0, Y: -4, Z: -1}},
		sectionChanged{core.ChunkSectionPos{X: -1, Y: -5, Z: -1}},
		sectionChanged{core.ChunkSectionPos{X: -1, Y: -4, Z: -2}},
	}
	if !reflect.DeepEqual(negative, wantNegative) {
		t.Fatalf("sectionsTouched(negative) = %v, want %v", negative, wantNegative)
	}
}

func TestHudInfoOfReadsPublishedFields(t *testing.T) {
	value, err := jsonv.Parse(`{"archetype":"survival","step":"wood","health":17.5,"food":12,
		"perception":["tree north", 3],"path":[[1,64,2],[1,"x",2],[3,65]]}`)
	if err != nil {
		t.Fatal(err)
	}
	got := HudInfoOf("bot_0", value)
	want := HudInfo{
		Name:       "bot_0",
		Archetype:  "survival",
		Step:       "wood",
		Health:     17.5,
		Food:       12,
		Perception: []string{"tree north"},
		Path:       [][3]float64{{1, 64, 2}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("HudInfoOf = %+v, want %+v", got, want)
	}
	if got := HudInfoOf("bot_1", jsonv.ParseOrNull("3")); !reflect.DeepEqual(got, HudInfo{Name: "bot_1"}) {
		t.Fatalf("HudInfoOf(non-object) = %+v", got)
	}
}
