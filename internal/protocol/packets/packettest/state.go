package packettest

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

// Direction is one direction of a state's packet tables.
type Direction[P common.Packet] struct {
	State     packetid.State
	Direction packetid.Direction
	New       func(id int32) (P, bool)
	Decode    func(id int32, payload []byte) (P, error)
	// Unavailable are the Go names of vanilla packets that may have no type
	// in this build.
	Unavailable map[string]bool
	// TakesRest are the Go names of packets whose last field is the rest of
	// the payload.
	TakesRest map[string]bool
}

// CheckTable checks that every vanilla id of the direction has a packet type
// of the same name whose ID is that id, or is listed as unavailable.
func CheckTable[P common.Packet](t *testing.T, d Direction[P]) {
	t.Helper()
	prefix := d.Direction.String()
	prefix = strings.ToUpper(prefix[:1]) + prefix[1:]
	for id := range int32(packetid.Count(d.State, d.Direction)) {
		name, _ := packetid.Name(d.State, d.Direction, id)
		want := prefix + strings.NewReplacer("_", "", "/", "").Replace(name)
		p, ok := d.New(id)
		if !ok {
			if !listed(d.Unavailable, want) {
				t.Errorf("%s %s id %d (%s) has no packet type", d.State, d.Direction, id, name)
			}
			_, err := d.Decode(id, nil)
			var unavailable *common.UnavailablePacketError
			if !errors.As(err, &unavailable) || unavailable.Name != name {
				t.Errorf("decode of unavailable %s: got %v, want an UnavailablePacketError", name, err)
			}
			continue
		}
		got := reflect.TypeOf(p).Elem().Name()
		if !strings.EqualFold(got, want) {
			t.Errorf("%s %s id %d is %s, want %s", d.State, d.Direction, id, got, name)
		}
		if p.ID() != id {
			t.Errorf("%s.ID() = %d, want %d", got, p.ID(), id)
		}
	}
	for _, id := range []int32{-1, int32(packetid.Count(d.State, d.Direction)), 1 << 20} {
		_, err := d.Decode(id, nil)
		var unknown *common.UnknownPacketError
		if !errors.As(err, &unknown) || unknown.ID != id {
			t.Errorf("decode of unknown id %d: got %v, want an UnknownPacketError", id, err)
		}
	}
}

func listed(names map[string]bool, name string) bool {
	for n := range names {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// CheckRoundTrips round-trips every available packet of the direction for
// seeds 0 to MaxVariants, and checks leftover and truncation errors.
func CheckRoundTrips[P common.Packet](t *testing.T, d Direction[P]) {
	for id := range int32(packetid.Count(d.State, d.Direction)) {
		if _, ok := d.New(id); !ok {
			continue
		}
		name, _ := packetid.Name(d.State, d.Direction, id)
		t.Run(name, func(t *testing.T) {
			for seed := range MaxVariants() {
				p, _ := d.New(id)
				fillOrFail(t, p, seed)
				RoundTrip(t, p, d.Decode)
			}
			p, _ := d.New(id)
			fillOrFail(t, p, 0)
			CheckErrors(t, p, d.Decode, d.TakesRest[reflect.TypeOf(p).Elem().Name()])
		})
	}
}

func fillOrFail(t *testing.T, ptr any, seed int) {
	t.Helper()
	defer func() {
		if v := recover(); v != nil {
			t.Fatalf("filling %T: %v", ptr, v)
		}
	}()
	Fill(ptr, seed)
}
