package render

import (
	"slices"
	"sync"
	"sync/atomic"

	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/world"
)

const (
	entityRange        = 128.0
	resendChunkRadius  = 16
	defaultEyeHeight   = 1.62
	defaultEntityWidth = 0.6
)

// Source is what the renderer reads of the bot engine; *engine.Engine is one.
type Source interface {
	Bots() map[js.BotID]*client.Client
	SetObserver(func(*client.Client, client.Event))
}

type worldUpdate interface{ isWorldUpdate() }

type chunkAdded struct{ pos core.ChunkPos }

type sectionChanged struct{ pos core.ChunkSectionPos }

type worldAdded struct{ world *world.World }

func (chunkAdded) isWorldUpdate()     {}
func (sectionChanged) isWorldUpdate() {}
func (worldAdded) isWorldUpdate()     {}

// Handle connects the renderer to the bots: Rust's RenderPlugin and RenderHandle in one. Make it with NewHandle
// before bots join, then Run it on the main goroutine.
type Handle struct {
	opts   Options
	hud    *HudBoard
	source Source

	followCycle atomic.Uint32
	closed      atomic.Bool
	world       atomic.Pointer[world.World]

	updatesMu sync.Mutex
	updates   []worldUpdate

	followed  string
	seenCycle uint32
}

// NewHandle hooks the renderer into source's events; hud may be nil.
func NewHandle(opts Options, hud *HudBoard, source Source) *Handle {
	if hud == nil {
		hud = NewHudBoard()
	}
	h := &Handle{opts: opts, hud: hud, source: source}
	if source != nil {
		source.SetObserver(h.observe)
	}
	return h
}

// NextBot follows the next bot by name, as Tab does.
func (h *Handle) NextBot() { h.followCycle.Add(1) }

func (h *Handle) push(updates ...worldUpdate) {
	h.updatesMu.Lock()
	h.updates = append(h.updates, updates...)
	h.updatesMu.Unlock()
}

func (h *Handle) takeUpdates() []worldUpdate {
	h.updatesMu.Lock()
	defer h.updatesMu.Unlock()
	out := h.updates
	h.updates = nil
	return out
}

// observe runs on each bot's goroutine: chunks and block changes in the followed world become mesher work.
func (h *Handle) observe(c *client.Client, event client.Event) {
	if h.closed.Load() {
		return
	}
	followed := h.world.Load()
	if followed == nil || c.World() != followed {
		return
	}
	switch ev := event.(type) {
	case client.ReceiveChunkEvent:
		h.push(chunkAdded{ev.Pos})
	case client.PacketEvent:
		switch p := ev.Packet.(type) {
		case *game.ClientboundBlockUpdate:
			h.push(sectionsTouched([]core.BlockPos{p.Pos})...)
		case *game.ClientboundSectionBlocksUpdate:
			positions := make([]core.BlockPos, len(p.States))
			for i, s := range p.States {
				positions[i] = core.BlockPos{
					X: p.SectionPos.X*16 + int32(s.Pos.X),
					Y: p.SectionPos.Y*16 + int32(s.Pos.Y),
					Z: p.SectionPos.Z*16 + int32(s.Pos.Z),
				}
			}
			h.push(sectionsTouched(positions)...)
		}
	}
}

// sectionsTouched is each block's section, plus the neighbour section when the block is on its edge.
func sectionsTouched(positions []core.BlockPos) []worldUpdate {
	seen := map[core.ChunkSectionPos]bool{}
	var out []worldUpdate
	add := func(s core.ChunkSectionPos) {
		if !seen[s] {
			seen[s] = true
			out = append(out, sectionChanged{s})
		}
	}
	for _, pos := range positions {
		spos := pos.ChunkSectionPos()
		add(spos)
		local := [3]int32{pos.X & 15, pos.Y & 15, pos.Z & 15}
		for axis, v := range local {
			var step int32
			switch v {
			case 0:
				step = -1
			case 15:
				step = 1
			default:
				continue
			}
			n := spos
			switch axis {
			case 0:
				n.X += step
			case 1:
				n.Y += step
			default:
				n.Z += step
			}
			add(n)
		}
	}
	return out
}

func botName(c *client.Client) string {
	if name := c.ServerUsername(); name != "" && name != "?" {
		return name
	}
	return c.Username()
}

// snapshot picks the followed bot (Tab cycles through them by name) and reads what the frame draws. A new world
// resets the mesher and re-sends the loaded chunks around the bot.
func (h *Handle) snapshot() Scene {
	if h.source == nil {
		return Scene{}
	}
	byName := map[string]*client.Client{}
	var names []string
	for _, c := range h.source.Bots() {
		if !c.Joined() {
			continue
		}
		name := botName(c)
		if _, dup := byName[name]; dup {
			continue
		}
		byName[name] = c
		names = append(names, name)
	}
	slices.Sort(names)

	cycle := h.followCycle.Load()
	presses := cycle - h.seenCycle
	h.seenCycle = cycle
	if len(names) > 0 {
		current := slices.Index(names, h.followed)
		index := 0
		if current >= 0 {
			index = (current + int(presses)) % len(names)
		}
		h.followed = names[index]
	}
	scene := Scene{Bots: names}
	c, ok := byName[h.followed]
	if !ok {
		return scene
	}
	w := c.World()
	if w == nil {
		return scene
	}
	pos := c.Position()
	if h.world.Load() != w {
		h.world.Store(w)
		updates := []worldUpdate{worldAdded{w}}
		center := pos.ChunkPos()
		for dx := int32(-resendChunkRadius); dx <= resendChunkRadius; dx++ {
			for dz := int32(-resendChunkRadius); dz <= resendChunkRadius; dz++ {
				cpos := core.ChunkPos{X: center.X + dx, Z: center.Z + dz}
				if w.Chunks.Get(cpos) != nil {
					updates = append(updates, chunkAdded{cpos})
				}
			}
		}
		h.push(updates...)
	}

	look := c.Direction()
	bot := &FollowedBot{Name: h.followed, Pos: [3]float64{pos.X, pos.Y, pos.Z}, EyeHeight: defaultEyeHeight, Yaw: look.YRot, Pitch: look.XRot}
	worldName, hasWorld := c.WorldName()
	if hasWorld {
		bot.World = worldName.String()
	}
	c.ViewSelf(func(e *entity.Entity) { bot.EyeHeight = e.Dimensions.EyeHeight })
	bot.Health, bot.HasHealth = c.Health()
	if hunger, ok := c.Hunger(); ok {
		bot.Food, bot.HasFood = hunger.Food, true
	}
	scene.Followed = bot

	self, hasSelf := c.Entity()
	c.Store().Each(func(e *entity.Entity) bool {
		if e.Dead || !hasWorld || e.WorldName != worldName || e.Position.DistanceSquaredTo(pos) > entityRange*entityRange {
			return true
		}
		width, height := e.Dimensions.Width, e.Dimensions.Height
		if width == 0 && height == 0 {
			width, height = defaultEntityWidth, 1.8
		}
		scene.Entities = append(scene.Entities, EntitySnapshot{
			Handle:     e.Handle,
			Kind:       e.Kind,
			Pos:        [3]float64{e.Position.X, e.Position.Y, e.Position.Z},
			Yaw:        e.Look.YRot,
			Pitch:      e.Look.XRot,
			Width:      width,
			Height:     height,
			IsFollowed: hasSelf && e.Handle == self,
		})
		return true
	})
	return scene
}
