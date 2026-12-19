package common_test

import (
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packets/common"
)

func roundTripClientInformation(t *testing.T, data common.ClientInformation) {
	t.Helper()
	w := &buf.Writer{}
	common.WriteClientInformation(w, data)
	r := buf.NewReader(w.B)
	got := common.ReadClientInformation(r)
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if r.Len() != 0 {
		t.Fatalf("%d bytes left over", r.Len())
	}
	if !reflect.DeepEqual(got, data) {
		t.Fatalf("got %+v, want %+v", got, data)
	}
}

func TestClientInformation(t *testing.T) {
	roundTripClientInformation(t, common.DefaultClientInformation())
	roundTripClientInformation(t, common.ClientInformation{
		Language:       "en_gb",
		ViewDistance:   24,
		ChatVisibility: common.ChatVisibilityHidden,
		ModelCustomization: common.ModelCustomization{
			LeftSleeve: true,
			LeftPants:  true,
			Hat:        true,
		},
		MainHand:             entity.ArmLeft,
		TextFilteringEnabled: true,
		AllowsListing:        true,
		ParticleStatus:       common.ParticleStatusDecreased,
	})
}
