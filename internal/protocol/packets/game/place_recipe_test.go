package game_test

import (
	"bytes"
	"testing"

	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
)

func TestPlaceRecipeSendsTheDisplayID(t *testing.T) {
	got, err := common.Marshal(&game.ServerboundPlaceRecipe{ContainerID: 1, Recipe: 300, ShiftDown: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{1, 0xac, 0x02, 1}; !bytes.Equal(got, want) {
		t.Fatalf("wrote % x, want % x", got, want)
	}
}
