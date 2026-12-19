package mesh

import (
	"slices"
	"strings"

	"azaleajs/internal/assets"
)

type AnimatedFrame struct {
	Name          string
	Sprite        PlacedSprite
	Width, Height uint32
	Pixels        []byte
}

type animationState struct {
	name         string
	texture      assets.TextureEntry
	sprite       PlacedSprite
	currentFrame uint32
	ticksElapsed uint32
	frameTime    uint32
	dirty        bool
}

type AnimationManager struct {
	states []animationState
}

// The vanilla .mcmeta nests its fields under "animation", which the asset loader does not read, so every frame lasts
// one tick and the frames are the image's grid in reading order.
const animationFrameTime = 1

func framesLen(tex assets.TextureEntry) uint32 {
	fw, fh := tex.Size()
	if fw == 0 || fh == 0 {
		return 0
	}
	bounds := tex.Data.Bounds()
	return uint32(bounds.Dx()) / fw * (uint32(bounds.Dy()) / fh)
}

func frameOrigin(tex assets.TextureEntry, frame uint32) (uint32, uint32) {
	fw, fh := tex.Size()
	cols := uint32(tex.Data.Bounds().Dx()) / fw
	return frame % cols * fw, frame / cols * fh
}

func NewAnimationManager(textures map[string]assets.TextureEntry, atlas Atlas) *AnimationManager {
	m := &AnimationManager{}
	for name, tex := range textures {
		if tex.Animation == nil || tex.Data == nil {
			continue
		}
		sprite, ok := atlas.Sprites[name]
		if !ok {
			continue
		}
		m.states = append(m.states, animationState{name: name, texture: tex, sprite: sprite,
			frameTime: animationFrameTime, dirty: true})
	}
	slices.SortFunc(m.states, func(a, b animationState) int { return strings.Compare(a.name, b.name) })
	return m
}

func (a *BlockAssets) NewAnimationManager() *AnimationManager {
	return NewAnimationManager(a.Models.BlockTextures, a.Atlas)
}

func (m *AnimationManager) Tick() {
	for i := range m.states {
		state := &m.states[i]
		state.ticksElapsed++
		if state.ticksElapsed < state.frameTime {
			continue
		}
		frames := framesLen(state.texture)
		if frames == 0 {
			continue
		}
		state.currentFrame = (state.currentFrame + 1) % frames
		state.frameTime = animationFrameTime
		state.ticksElapsed = 0
		state.dirty = true
	}
}

func (m *AnimationManager) TakeDirty() []AnimatedFrame {
	var out []AnimatedFrame
	for i := range m.states {
		state := &m.states[i]
		if !state.dirty {
			continue
		}
		state.dirty = false
		fw, fh := state.texture.Size()
		if framesLen(state.texture) == 0 {
			continue
		}
		fx, fy := frameOrigin(state.texture, state.currentFrame)
		out = append(out, AnimatedFrame{Name: state.name, Sprite: state.sprite, Width: fw, Height: fh,
			Pixels: framePixels(state.texture.Data, fx, fy, fw, fh)})
	}
	return out
}
