package bedrock

import (
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Pitch is a view bias in degrees, fitted like the field of view. FreeFOV
// offsets the field of view of a server-set free camera, which does not
// share the first-person view's.
type tuning struct{ FOV, Side, Front, Sky, Brightness, ParticleSize, Pitch, FreeFOV float64 }

var defaults = tuning{70, .8, .9, 1, 1, 1, 0, 0}

func (p tuning) fov(free bool) float64 {
	if free {
		return p.FOV + p.FreeFOV
	}
	return p.FOV
}

var colorsByBlock = map[string]uint32{
	"stone":               0x808080,
	"grass_block":         0x74ab48,
	"dirt":                0x856047,
	"sand":                0xded3a0,
	"water":               0x3766be,
	"flowing_water":       0x3766be,
	"snow":                0xf6fcff,
	"red_concrete":        0x8e2020,
	"blue_concrete":       0x2c2e8f,
	"yellow_concrete":     0xf0af15,
	"white_concrete":      0xd0d6d7,
	"black_concrete":      0x090b10,
	"lime_concrete":       0x5ea918,
	"gray_concrete":       0x36393d,
	"light_gray_concrete": 0x7d7d73,
	"purple_concrete":     0x64209c,
	"magenta_concrete":    0xa9309f,
	"orange_concrete":     0xe06101,
	"pink_concrete":       0xd5658f,
	"cyan_concrete":       0x157788,
	"light_blue_concrete": 0x2489c7,
	"green_concrete":      0x495b24,
	"brown_concrete":      0x603c20,
	"gold_block":          0xf9d849,
	"diamond_block":       0x61ded7,
	"oak_planks":          0xb28c55,
	"bricks":              0x9c5748,
}

func materialColor(name string) uint32 {
	if c, ok := colorsByBlock[name]; ok {
		return c
	}
	switch {
	case strings.Contains(name, "leaves"):
		return 0x447631
	case strings.Contains(name, "log"):
		return 0x6b5134
	case strings.Contains(name, "grass"), name == "fern", name == "air":
		return 0
	}
	return 0x898582
}

// Models take the same per-axis face light as blocks.
func blockLit(m posedModel, params tuning) posedModel {
	m.quads = slices.Clone(m.quads)
	for i, q := range m.quads {
		if n := q.normal; n != (vec{}) {
			m.quads[i].shade = float32((float64(n[0]*n[0])*params.Side + float64(n[1]*n[1]) + float64(n[2]*n[2])*params.Front) * params.Brightness)
		}
	}
	return m
}

func channel(x float64) byte { return byte(min(255, max(0, x))) }
func (s *session) render(w, h int, params tuning) *image.RGBA {
	im, _ := s.renderFrame(w, h, params)
	return im
}

// Recordings are downscaled with an area filter, so comparisons render k times
// larger and average each k by k block.
func (s *session) renderArea(w, h, k int, params tuning) *image.RGBA {
	if k <= 1 {
		return s.render(w, h, params)
	}
	big := s.render(w*k, h*k, params)
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var sum [3]int
			for dy := range k {
				row := big.Pix[(y*k+dy)*big.Stride+x*k*4:]
				for dx := range k {
					for c := range 3 {
						sum[c] += int(row[dx*4+c])
					}
				}
			}
			i := y*im.Stride + x*4
			for c := range 3 {
				im.Pix[i+c] = byte((sum[c] + k*k/2) / (k * k))
			}
			im.Pix[i+3] = 255
		}
	}
	return im
}

func (s *session) renderFrame(w, h int, params tuning) (*image.RGBA, []actorShot) {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	depth := make([]float32, w*h)
	eye, yaw, pitch := s.eye()
	cam := newCamera(eye, yaw, pitch+float32(params.Pitch), w, h, params.fov(s.freeCamera != nil))
	focal, forward, right, up := cam.focal, cam.forward, cam.right, cam.up
	colors := s.blockColors()
	// No terrain ray can hit beyond the highest populated subchunk.
	ceiling := -64
	for _, col := range s.columns {
		for i := len(col) - 1; i >= 0 && i*16-48 > ceiling; i-- {
			if col[i] != nil {
				ceiling = i*16 - 48
				break
			}
		}
	}
	workers := min(12, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			for y := worker; y < h; y += workers {
				base := forward.Add(up.Mul((float32(h-1)/2 - float32(y)) / focal))
				for x := 0; x < w; x++ {
					ray := base.Add(right.Mul((float32(x) - float32(w-1)/2) / focal))
					distance, color, axis := s.cast(eye, ray, colors, 64, ceiling)
					slope := math.Max(0, float64(ray[1]/ray.Len()))
					sky := params.Sky
					// Haze is concentrated near the horizon. A smooth falloff
					// keeps the upper sky from darkening linearly to the zenith.
					haze := 1 / (1 + 12*slope*slope)
					r, g, b := (118+58*haze)*sky, (164+52*haze)*sky, 255*sky
					if color != 0 {
						light := [3]float64{params.Side, 1, params.Front}[axis] * params.Brightness
						light *= s.occlusion(eye.Add(ray.Mul(distance)), ray, axis, colors)
						// Fog fills the last fifth of the view distance.
						fog := math.Max(0, math.Min(1, (float64(distance)/64-.8)/.2))
						r = r*fog + float64(color>>16)*light*(1-fog)
						g = g*fog + float64(color>>8&255)*light*(1-fog)
						b = b*fog + float64(color&255)*light*(1-fog)
					}
					i := y*w + x
					depth[i] = distance
					im.Pix[4*i], im.Pix[4*i+1], im.Pix[4*i+2], im.Pix[4*i+3] = channel(r), channel(g), channel(b), 255
				}
			}
		})
	}
	wg.Wait()
	mask := make([]uint32, w*h)
	ids := sortedActorIDs(s.actors)
	s.drawShadows(im, depth, cam, ids)
	var translucent []ownedModel
	for i, id := range ids {
		a := s.actors[id]
		if a.posed == nil {
			a.drawBounds(im, depth, mask, uint32(i+1), eye, forward, right, up, focal)
			continue
		}
		lit := ownedModel{uint32(i + 1), blockLit(*a.posed, params)}
		drawQuads(im, depth, mask, lit.owner, cam, lit.model)
		translucent = append(translucent, lit)
	}
	s.drawBody(im, depth, mask, cam, params)
	drawBlended(im, depth, mask, cam, translucent)
	for _, a := range s.active {
		for i := range a.seeds {
			p, v := a.point(i, s.tick)
			rel := p.Sub(eye)
			z := rel.Dot(forward)
			if z <= .05 {
				continue
			}
			u := float32(w)/2 + rel.Dot(right)*focal/z
			b := float32(h)/2 - rel.Dot(up)*focal/z
			size := [2]float32{.1, .1}
			for j, f := range a.program.Billboard.Size {
				if f != nil {
					size[j] = float32(f.number(a.scope(v)))
				}
				size[j] *= float32(params.ParticleSize) * focal / z
			}
			col := [4]float64{1, 1, 1, 1}
			for j, f := range a.program.Tint.Color {
				if f != nil {
					col[j] = min(1, max(0, f.number(a.scope(v))))
				}
			}
			for y := max(0, int(b-size[1])); y < min(h, int(b+size[1]+1)); y++ {
				for x := max(0, int(u-size[0])); x < min(w, int(u+size[0]+1)); x++ {
					idx := y*w + x
					if depth[idx] <= z {
						continue
					}
					dx, dy := (float32(x)+.5-u)/size[0], (float32(y)+.5-b)/size[1]
					alpha := col[3] * math.Max(0, math.Min(1, 2-2*float64(dx*dx+dy*dy)))
					for j := range 3 {
						dst := &im.Pix[idx*4+j]
						*dst = channel(float64(*dst)*(1-alpha) + 255*col[j]*alpha)
					}
				}
			}
		}
	}
	if s.freeCamera == nil {
		drawHand(im, mask, s.hand)
	}
	return im, s.actorShots(im, ids, mask, cam)
}

// Show the server collision volume as a diagnostic box. The same depth
// buffer handles terrain occlusion and particles passing behind the actor.
func (a *actor) drawBounds(im *image.RGBA, depth []float32, mask []uint32, owner uint32, eye, forward, right, up vec, focal float32) {
	if a.Width <= 0 || a.Height <= 0 {
		return
	}
	half := a.Width / 2
	lo := a.Position.Sub(eye).Sub(vec{half, 0, half})
	hi := lo.Add(vec{a.Width, a.Height, a.Width})
	w, h := im.Rect.Dx(), im.Rect.Dy()
	left, top, endX, endY := w, h, 0, 0
	// Bound the work by projecting all eight corners. For boxes crossing the
	// near plane the projection is unbounded, so use the screen as the limit.
	for i := range 8 {
		corner := lo
		for k := range 3 {
			if i&(1<<k) != 0 {
				corner[k] = hi[k]
			}
		}
		z := corner.Dot(forward)
		if z <= .01 {
			if lo.Add(hi).Dot(forward) < -2*(a.Width+a.Height) {
				return
			}
			left, top, endX, endY = 0, 0, w, h
			break
		}
		x := int(float32(w)/2 + corner.Dot(right)*focal/z)
		y := int(float32(h)/2 - corner.Dot(up)*focal/z)
		left, top = min(left, x), min(top, y)
		endX, endY = max(endX, x+1), max(endY, y+1)
	}
	for y := max(0, top); y < min(h, endY); y++ {
		base := forward.Add(up.Mul((float32(h-1)/2 - float32(y)) / focal))
		for x := max(0, left); x < min(w, endX); x++ {
			ray := base.Add(right.Mul((float32(x) - float32(w-1)/2) / focal))
			idx := y*w + x
			near, far, face := float32(0), depth[idx], 0
			for k, d := range ray {
				if d == 0 {
					if lo[k] > 0 || hi[k] < 0 {
						far = 0
						break
					}
					continue
				}
				start, end := lo[k]/d, hi[k]/d
				if start > end {
					start, end = end, start
				}
				if start > near {
					near, face = start, k
				}
				far = min(far, end)
			}
			if near <= .01 || near >= far {
				continue
			}
			depth[idx] = near
			mask[idx] = owner
			c := [3]byte{164, 255, 210}[face]
			pixel := im.Pix[4*idx:]
			pixel[0], pixel[1], pixel[2] = c/4, c, c
			if a.Kind == "minecraft:player" {
				pixel[0], pixel[1], pixel[2] = c, c-c/4, c/4
			}
		}
	}
}

// 3D DDA. The non-normalised ray makes t a camera-space depth for billboards.
func (s *session) cast(origin, ray vec, colors []uint32, limit float32, ceiling int) (float32, uint32, int) {
	var cell, step [3]int
	var next, delta vec
	for i, d := range ray {
		cell[i] = floor(origin[i])
		if d == 0 {
			next[i] = 1e6
			continue
		}
		if d > 0 {
			step[i] = 1
			delta[i] = 1 / d
			next[i] = (float32(cell[i]+1) - origin[i]) / d
		} else {
			step[i] = -1
			delta[i] = -1 / d
			next[i] = (float32(cell[i]) - origin[i]) / d
		}
	}
	// Most consecutive voxel steps use the same column. Only hash on a boundary.
	pos := protocol.ChunkPos{int32(cell[0] >> 4), int32(cell[2] >> 4)}
	col := s.columns[pos]
	for {
		axis := 0
		if next[1] < next[axis] {
			axis = 1
		}
		if next[2] < next[axis] {
			axis = 2
		}
		t := next[axis]
		if t > limit {
			return 64, 0, 0
		}
		cell[axis] += step[axis]
		next[axis] += delta[axis]
		x, y, z := cell[0], cell[1], cell[2]
		if (y >= ceiling && step[1] >= 0) || (y < -64 && step[1] <= 0) {
			return 64, 0, 0
		}
		if y < -64 || y >= ceiling {
			continue
		}
		if key := (protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}); key != pos {
			pos = key
			col = s.columns[pos]
		}
		if col == nil {
			continue
		}
		if sub := col[(y+64)>>4]; sub != nil {
			if c := colors[sub[(x&15)<<8|(z&15)<<4|y&15]]; c != 0 {
				return t, c, axis
			}
		}
	}
}
func (s *session) screenshot(path string) (object, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	im, shots := s.renderFrame(960, 540, defaults)
	return object{"actors": shots}, png.Encode(f, im)
}

type recording struct {
	cmd         *exec.Cmd
	input       io.WriteCloser
	timer       *time.Ticker
	path        string
	start       time.Time
	fps, frames int
	err         error
	// Sounds played before the recording started; a sound track is added only
	// when one plays while recording.
	playedBefore int
}

func startRecording(path string, fps int) (*recording, error) {
	if fps < 1 || fps > 60 {
		return nil, fmt.Errorf("expected 1..60 fps")
	}
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", "480x270", "-r", fmt.Sprint(fps), "-i", "pipe:0", "-an", "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", path)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return &recording{cmd: cmd, input: in, path: path, fps: fps, start: time.Now(), timer: time.NewTicker(time.Second / time.Duration(fps))}, nil
}
func (m *recording) frame(s *session) {
	if m.err != nil {
		return
	}
	im := s.render(480, 270, defaults)
	_, m.err = m.input.Write(im.Pix)
	if m.err == nil {
		m.frames++
	}
}
func (m *recording) stop() (object, error) {
	m.timer.Stop()
	dropped := max(0, int(time.Since(m.start).Seconds()*float64(m.fps))-m.frames)
	m.input.Close()
	if err := m.cmd.Wait(); err != nil {
		return nil, err
	}
	return object{"path": m.path, "frames": m.frames, "dropped": dropped}, m.err
}

func (s *session) actorShots(im *image.RGBA, ids []uint64, mask []uint32, cam camera) []actorShot {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	shots := make([]actorShot, len(ids))
	for i, id := range ids {
		a := s.actors[id]
		shots[i] = actorShot{ID: id, Kind: a.Kind, Model: a.posed != nil, Bounds: []int{w, h, -1, -1}}
	}
	for idx, owner := range mask {
		if owner == 0 {
			continue
		}
		shot := &shots[owner-1]
		shot.Pixels++
		x, y := idx%w, idx/w
		b := shot.Bounds
		b[0], b[1], b[2], b[3] = min(b[0], x), min(b[1], y), max(b[2], x), max(b[3], y)
	}
	for i, id := range ids {
		shot := &shots[i]
		if shot.Pixels == 0 {
			shot.Bounds = nil
		}
		a := s.actors[id]
		if a.posed == nil {
			continue
		}
		shot.Landmarks = map[string]landmarkShot{}
		for name, p := range a.posed.landmarks {
			v := cam.view(p)
			if v[2] <= nearPlane {
				continue
			}
			x, y := cam.screen(v)
			l := landmarkShot{X: x, Y: y}
			px, py := int(math.Round(float64(x))), int(math.Round(float64(y)))
			if px >= 0 && py >= 0 && px < w && py < h {
				idx := py*w + px
				l.Visible = mask[idx] == uint32(i+1)
				c := im.Pix[4*idx:]
				l.Color = [3]int{int(c[0]), int(c[1]), int(c[2])}
			}
			shot.Landmarks[name] = l
		}
	}
	return shots
}
