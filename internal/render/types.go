package render

import (
	"sync"

	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// Options is how the renderer runs: Rust's RenderOptions.
type Options struct {
	// AssetsDir is the extracted client assets: the folder assets.Fetch returned (it has minecraft/), or that
	// minecraft/ folder itself.
	AssetsDir string
	// Screenshot, when set, is where the last frame is saved as a PNG before the window closes.
	Screenshot string
	// ExitAfterFrames closes the window after this many frames; 0 means never, or 300 when Screenshot is set.
	ExitAfterFrames uint32
	Width           uint32
	Height          uint32
}

// HudInfo is what the HUD shows for one bot.
type HudInfo struct {
	Name       string
	Archetype  string
	Step       string
	Health     float32
	Food       uint32
	Perception []string
	// Path is the bot's current path, drawn as a line in the world.
	Path [][3]float64
}

// HudBoard is the HUD info of every bot by username: the engine writes it, the window reads the followed bot's.
type HudBoard struct {
	mu   sync.RWMutex
	bots map[string]HudInfo
}

func NewHudBoard() *HudBoard { return &HudBoard{bots: map[string]HudInfo{}} }

func (b *HudBoard) Set(name string, info HudInfo) {
	b.mu.Lock()
	b.bots[name] = info
	b.mu.Unlock()
}

func (b *HudBoard) Get(name string) (HudInfo, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	info, ok := b.bots[name]
	return info, ok
}

// FollowedBot is the bot the window follows, as the last snapshot saw it.
type FollowedBot struct {
	Name  string
	World string
	// Pos is the feet position.
	Pos       [3]float64
	EyeHeight float32
	// Yaw and Pitch are Minecraft's, in degrees.
	Yaw       float32
	Pitch     float32
	Health    float32
	HasHealth bool
	Food      uint32
	HasFood   bool
}

// EntitySnapshot is one entity near the followed bot.
type EntitySnapshot struct {
	Handle     world.Entity
	Kind       registry.EntityKind
	Pos        [3]float64
	Yaw        float32
	Pitch      float32
	Width      float32
	Height     float32
	IsFollowed bool
}

// Scene is what one frame draws besides the meshed world.
type Scene struct {
	// Bots is every local bot's username, sorted.
	Bots     []string
	Followed *FollowedBot
	Entities []EntitySnapshot
}
