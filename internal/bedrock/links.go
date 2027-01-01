package bedrock

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Riders sit at an offset from what they ride, and turn with it.

const maxLinks = 1 << 13

func (s *session) addLinks(links []protocol.EntityLink) {
	for _, l := range links[:min(len(links), 1024)] {
		if l.Type == protocol.EntityLinkRemove {
			s.release(l.RiderEntityUniqueID)
			continue
		}
		if s.links == nil {
			s.links = map[int64]protocol.EntityLink{}
		}
		if _, known := s.links[l.RiderEntityUniqueID]; !known && len(s.links) >= maxLinks {
			continue
		}
		s.links[l.RiderEntityUniqueID] = l
		s.link(l)
	}
}

func (s *session) riderOf(unique int64) *actor {
	if unique == s.data.EntityUniqueID && unique != 0 {
		return s.self()
	}
	return s.byUnique(unique)
}

// link applies a link to the ends that are known. Either may still come.
func (s *session) link(l protocol.EntityLink) {
	rider, vehicle := s.riderOf(l.RiderEntityUniqueID), s.riderOf(l.RiddenEntityUniqueID)
	if rider != nil {
		rider.Riding = formatID(l.RiddenEntityUniqueID)
	}
	if vehicle != nil {
		if id := formatID(l.RiderEntityUniqueID); !slices.Contains(vehicle.Riders, id) {
			vehicle.Riders = append(slices.Clip(vehicle.Riders), id)
		}
	}
}

func (s *session) release(rider int64) {
	l, ok := s.links[rider]
	if !ok {
		return
	}
	delete(s.links, rider)
	if a := s.riderOf(rider); a != nil {
		a.Riding, a.Seat = "", nil
	}
	if v := s.riderOf(l.RiddenEntityUniqueID); v != nil {
		id := formatID(rider)
		v.Riders = slices.DeleteFunc(slices.Clone(v.Riders), func(x string) bool { return x == id })
	}
}

func (s *session) unlink(unique int64) {
	s.release(unique)
	for rider, l := range s.links {
		if l.RiddenEntityUniqueID == unique {
			s.release(rider)
		}
	}
}

func (s *session) sitOnBlock(a *actor, data *protocol.PassengerOfBlockData) {
	a.block, a.InBlock = data, nil
	if data != nil {
		at := data.BlockPosition
		a.InBlock = &at
	}
}

func metaVec(m protocol.EntityMetadata, key uint32) (vec, bool) {
	switch v := m[key].(type) {
	case mgl32.Vec3:
		return finiteVec(v), true
	}
	return vec{}, false
}

func metaFloat(m protocol.EntityMetadata, key uint32) float64 {
	f, _ := nbtNumber(m[key])
	return f
}

func turnOffset(offset vec, yaw float32) vec {
	sin, cos := math.Sincos(float64(yaw) * math.Pi / 180)
	x, z := float64(offset[0]), float64(offset[2])
	return vec{float32(x*cos - z*sin), offset[1], float32(x*sin + z*cos)}
}

// seat is where a rider's feet are. The seat of a player counts from its eyes,
// as every position of a player does.
func (s *session) seat(a *actor) (vec, float32, bool) {
	if b := a.block; b != nil {
		p := blockCenter(b.BlockPosition).Sub(vec{0, .5, 0})
		return p.Add(finiteVec(b.Offset)), b.Rotation, true
	}
	l, ok := s.links[a.unique]
	if !ok {
		return vec{}, 0, false
	}
	v := s.riderOf(l.RiddenEntityUniqueID)
	if v == nil || v == a {
		return vec{}, 0, false
	}
	at, yaw := v.shown, v.shownYaw
	if v == s.own {
		at, yaw = s.pos.Sub(vec{0, eyeHeight, 0}), s.yaw
	} else if !v.placed {
		at, yaw = v.Position, v.Yaw
	}
	offset, has := metaVec(a.meta, protocol.EntityDataKeySeatOffset)
	if !has {
		offset = vec{0, v.Height * .75, 0}
	} else if a.Kind == "minecraft:player" {
		offset[1] -= eyeHeight
	}
	return at.Add(turnOffset(offset, yaw)), yaw, true
}
