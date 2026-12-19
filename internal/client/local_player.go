package client

import (
	"maps"
	"sync"

	"azaleajs/internal/auth"
	"azaleajs/internal/block"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

// Experience is the client's experience bar.
type Experience struct {
	Progress float32
	Level    uint32
	Total    uint32
}

// PlayerInfo is a tab list entry.
type PlayerInfo struct {
	Profile  auth.GameProfile
	UUID     core.UUID
	GameMode core.GameMode
	Latency  int32
	// DisplayName is nil when the server gave none.
	DisplayName chat.FormattedText
}

// TabListResource is patch 0010's tab list shared by a swarm's clients,
// updated in place as each entry is added, updated or removed.
type TabListResource struct {
	mu      sync.RWMutex
	entries map[core.UUID]PlayerInfo
}

func NewTabListResource() *TabListResource {
	return &TabListResource{entries: map[core.UUID]PlayerInfo{}}
}

func (t *TabListResource) insert(info PlayerInfo) {
	t.mu.Lock()
	t.entries[info.UUID] = info
	t.mu.Unlock()
}

func (t *TabListResource) remove(id core.UUID) {
	t.mu.Lock()
	delete(t.entries, id)
	t.mu.Unlock()
}

// Snapshot is a copy of the entries.
func (t *TabListResource) Snapshot() map[core.UUID]PlayerInfo {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return maps.Clone(t.entries)
}

// WorldHolder is azalea's WorldHolder: the world the client is in, shared
// with the other clients in it, and the client's own view of its chunks
// and entity updates.
type WorldHolder struct {
	Shared  *world.World
	Partial *world.PartialWorld
	// owned is set when Shared came from the swarm's Worlds and must be
	// released there.
	owned bool
}

// predictedState is azalea's ServerVerifiedState.
type predictedState struct {
	seq       uint32
	state     block.State
	playerPos core.Vec3
}

// BlockStatePredictionHandler is azalea's: it numbers the client's block
// changes and puts back the server's states once the server acknowledges
// them.
type BlockStatePredictionHandler struct {
	seq    uint32
	server map[core.BlockPos]*predictedState
}

// StartPredicting is the sequence number for the next block change.
func (h *BlockStatePredictionHandler) StartPredicting() uint32 {
	h.seq++
	return h.seq
}

// Seq is the last sequence number handed out.
func (h *BlockStatePredictionHandler) Seq() uint32 { return h.seq }

func (h *BlockStatePredictionHandler) retainKnownServerState(pos core.BlockPos, old block.State, playerPos core.Vec3) {
	if h.server == nil {
		h.server = map[core.BlockPos]*predictedState{}
	}
	if s, ok := h.server[pos]; ok {
		s.seq = h.seq
		return
	}
	h.server[pos] = &predictedState{seq: h.seq, state: old, playerPos: playerPos}
}

func (h *BlockStatePredictionHandler) updateKnownServerState(pos core.BlockPos, state block.State) bool {
	if s, ok := h.server[pos]; ok {
		s.state = state
		return true
	}
	return false
}

func (h *BlockStatePredictionHandler) endPredictionUpTo(seq uint32, w *world.World) {
	for pos, s := range h.server {
		if s.seq > seq {
			continue
		}
		delete(h.server, pos)
		current, _ := w.GetBlockState(pos)
		if current != s.state {
			w.SetBlockState(pos, s.state)
		}
	}
}
