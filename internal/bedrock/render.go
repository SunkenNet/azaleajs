package bedrock

import (
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"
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
	return s.renderView(w, h, params, false)
}

// renderView draws the world, and with the overlay what is on the screen too.
func (s *session) renderView(w, h int, params tuning, overlay bool) (*image.RGBA, []actorShot) {
	if s.assets == nil {
		s.assets = loadAssets(nil)
	}
	cam := s.viewFor(w, h, params)
	sky := s.skyNow(cam.eye, params.Sky)
	light := s.lightingNow(cam.eye)
	f := newFrame(w, h, cam, sky)
	s.drawTerrain(f, light, params)
	ids := sortedActorIDs(s.actors)
	s.drawShadows(f, ids)
	s.drawBlockEntities(f, light, params)
	s.drawActors(f, light, params, ids)
	s.drawBody(f, light, params)
	s.drawCracks(f)
	s.drawParticles(f, light, params)
	s.drawWeather(f)
	s.drawShapes(f)
	f.composite()
	if s.freeCamera == nil {
		s.drawFirstPerson(f, light, params)
	}
	shots := s.actorShots(f.im, ids, f.mask, cam)
	if overlay {
		s.drawOverlay(f.im)
	}
	return f.im, shots
}

func (s *session) screenshot(path string, overlay bool) (object, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	start := time.Now()
	var im *image.RGBA
	var shots []actorShot
	if err := s.guard("drawing a screenshot", func() error {
		im, shots = s.renderView(960, 540, defaults, overlay)
		return nil
	}); err != nil {
		return nil, err
	}
	if im == nil {
		return nil, fmt.Errorf("the picture could not be drawn: %s", s.problemList[len(s.problemList)-1])
	}
	return object{"actors": shots, "millis": time.Since(start).Milliseconds()}, png.Encode(f, im)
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
	var im *image.RGBA
	_ = s.guard("drawing a frame", func() error {
		im, _ = s.renderView(480, 270, defaults, true)
		return nil
	})
	if im == nil {
		im = image.NewRGBA(image.Rect(0, 0, 480, 270))
	}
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

func (s *session) recordStart(r request) (any, error) {
	if s.movie != nil {
		return nil, fmt.Errorf("already recording")
	}
	m, err := startRecording(r.Path, r.FPS)
	if err != nil {
		return nil, err
	}
	s.movie = m
	m.playedBefore = s.audio.played
	s.audio.record, s.audio.capture = r.Audio == nil || *r.Audio, nil
	m.frame(s)
	return object{"path": r.Path, "fps": r.FPS, "audio": s.audio.record}, nil
}

func (s *session) recordStop(request) (any, error) {
	if s.movie == nil {
		return nil, fmt.Errorf("no active recording")
	}
	m := s.movie
	s.movie = nil
	samples, recorded := s.audio.capture, s.audio.record
	s.audio.record, s.audio.capture = false, nil
	out, err := m.stop()
	if err == nil && recorded && s.audio.played > m.playedBefore {
		if err := muxAudio(m.path, samples); err != nil {
			return nil, fmt.Errorf("adding the sound track: %w", err)
		}
		out["audio_seconds"] = round3(float64(len(samples)) / mixRate)
	}
	return out, err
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
