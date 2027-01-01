package bedrock

import (
	"bufio"
	"compress/gzip"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// A calibration trace contains the received terrain and actual camera poses.
// Each view is independent, so edits to the world between poses are preserved.
type actorBounds struct {
	Position      vec
	Width, Height float32
	Player        bool
}

type savedQuad struct {
	Corners [4]vec
	UV      [4][2]float32
	Texture int
	Shade   float32
	Cutout  bool
	Normal  vec
	Blend   bool
}

type savedTexture struct {
	Width, Height int
	Pix           []byte
}

type savedModel struct {
	Quads     []savedQuad
	Textures  []savedTexture
	Landmarks map[string]vec
}

func saveModel(p *posedModel) savedModel {
	m := savedModel{Landmarks: p.landmarks}
	for _, q := range p.quads {
		m.Quads = append(m.Quads, savedQuad{q.corners, q.uv, q.texture, q.shade, q.cutout, q.normal, q.blend})
	}
	for _, t := range p.textures {
		m.Textures = append(m.Textures, savedTexture{t.Rect.Dx(), t.Rect.Dy(), t.Pix})
	}
	return m
}

func (m savedModel) posed() *posedModel {
	p := &posedModel{landmarks: m.Landmarks}
	for _, q := range m.Quads {
		p.quads = append(p.quads, quad{corners: q.Corners, uv: q.UV, texture: q.Texture, shade: q.Shade, cutout: q.Cutout, normal: q.Normal, blend: q.Blend})
	}
	for _, t := range m.Textures {
		p.textures = append(p.textures, &image.NRGBA{Pix: t.Pix, Stride: 4 * t.Width, Rect: image.Rect(0, 0, t.Width, t.Height)})
	}
	return p
}

type view struct {
	Models     map[uint64]savedModel
	Actors     map[uint64]actorBounds
	Position   vec
	Yaw, Pitch float32
	Names      []string
	Sections   map[[3]int32]*section
}

func (s *session) saveView(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	eye, yaw, pitch := s.eye()
	v := view{Position: eye, Yaw: yaw, Pitch: pitch, Names: s.names, Sections: make(map[[3]int32]*section), Actors: make(map[uint64]actorBounds), Models: map[uint64]savedModel{}}
	for id, a := range s.actors {
		v.Actors[id] = actorBounds{a.Position, a.Width, a.Height, a.Kind == "minecraft:player"}
		if a.posed != nil {
			v.Models[id] = saveModel(a.posed)
		}
	}
	for pos, col := range s.columns {
		for i, sub := range col.sub {
			if sub != nil {
				v.Sections[traceKey([3]int32{pos[0], int32(i), pos[1]})] = sub
			}
		}
	}
	f, err := os.Create(filepath.Join(dir, fmt.Sprintf("view-%03d.gz", s.views)))
	if err != nil {
		return err
	}
	defer f.Close()
	w, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	if err = gob.NewEncoder(w).Encode(v); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	s.views++
	return nil
}

func readGob(path string, read func(*gob.Decoder) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer r.Close()
	return read(gob.NewDecoder(r))
}

func loadView(path string) (*session, error) {
	var v view
	if err := readGob(path, func(dec *gob.Decoder) error { return dec.Decode(&v) }); err != nil {
		return nil, err
	}
	s := &session{pos: v.Position, yaw: v.Yaw, pitch: v.Pitch, terrain: newTerrain(false), actors: map[uint64]*actor{}, assets: loadAssets(nil)}
	s.names = v.Names
	for id, b := range v.Actors {
		a := &actor{ID: id, Position: b.Position, Width: b.Width, Height: b.Height}
		if b.Player {
			a.Kind = "minecraft:player"
		}
		if m, ok := v.Models[id]; ok {
			a.posed = m.posed()
			a.animator = newAnimator(&clientEntity{}, s.assets, id)
		}
		s.actors[id] = a
	}
	for key, sub := range v.Sections {
		s.setSection(key, sub)
	}
	return s, nil
}

func replay(dir string) error {
	const width, height = 160, 90
	paths, err := filepath.Glob(filepath.Join(dir, "view-*.gz"))
	if err != nil {
		return err
	}
	var views []*session
	var angles [][2]float32
	for _, path := range paths {
		s, err := loadView(path)
		if err != nil {
			return err
		}
		views = append(views, s)
		angles = append(angles, [2]float32{s.yaw, s.pitch})
	}
	if len(views) == 0 {
		return fmt.Errorf("no camera traces in %s", dir)
	}
	if err := json.NewEncoder(os.Stdout).Encode(object{"params": defaults, "views": angles, "size": []int{width, height}}); err != nil {
		return err
	}
	dec := json.NewDecoder(os.Stdin)
	pixels := make([]byte, width*height*3)
	for {
		p := defaults
		if err = dec.Decode(&p); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		for _, s := range views {
			im := s.renderArea(width, height, areaSamples, p)
			for i := range width * height {
				copy(pixels[i*3:i*3+3], im.Pix[i*4:i*4+3])
			}
			if _, err = os.Stdout.Write(pixels); err != nil {
				return err
			}
		}
	}
}

func loadTuning(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var report struct{ History []struct{ Params tuning } }
	if err = json.Unmarshal(b, &report); err != nil {
		return err
	}
	if len(report.History) == 0 {
		return fmt.Errorf("missing calibration history")
	}
	p := report.History[len(report.History)-1].Params
	if p.FOV < 1 || p.FOV > 150 || p.Brightness <= 0 || p.Side <= 0 || p.Front <= 0 || p.Sky <= 0 || p.ParticleSize <= 0 || math.Abs(p.Pitch) > 10 || math.Abs(p.FreeFOV) > 40 || p.FOV+p.FreeFOV < 1 {
		return fmt.Errorf("invalid calibration")
	}
	defaults = p
	return nil
}

// A movie trace logs every client tick: camera, actor network state, emitted
// particles and changed terrain sections. Replaying it with the same packs
// re-runs the animation clocks, so animated frames match live rendering.
type actorInput struct {
	ID, Unique                 uint64
	Kind                       string
	Position                   vec
	Yaw, Pitch, Width, Height  float32
	Variant, MarkVariant, Skin int32
	Flags                      int64
	Health                     float32
	HasHealth                  bool
	Properties                 map[string]any
	Scale                      float32
	HurtUntil                  uint64
}

type emitInput struct {
	Name   string
	Origin vec
	Tick   uint64
	// Variables, and the actor that the effect is attached to.
	Variables []byte
	Bound     bool
	Actor     uint64
	Offset    vec
}

type movieFrame struct {
	Tick     uint64
	Detached bool
	Camera   cameraPose
	Player   cameraPose
	Body     bool
	Actors   []actorInput
	Names    []string
	Sections map[[3]int32]*section
	Cleared  [][3]int32
	Emits    []emitInput
	// Self is the player's own runtime id, and Day the time if the server told one.
	Self          uint64
	Dimension     int32
	Day           int32
	DayKnown      bool
	Rain, Thunder float32
}

type movieTrace struct {
	file   *os.File
	zip    *gzip.Writer
	enc    *gob.Encoder
	names  int
	emits  []emitInput
	frames int
	path   string
}

func startMovie(path string, s *session) (*movieTrace, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	w, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	// Every terrain starts with air at index 0, so only later names are logged.
	m := &movieTrace{file: f, zip: w, enc: gob.NewEncoder(w), path: path, names: 1}
	s.dirty = map[[3]int32]bool{}
	for pos, col := range s.columns {
		for i := range col.sub {
			s.dirty[[3]int32{pos[0], int32(i), pos[1]}] = true
		}
	}
	return m, nil
}

func (m *movieTrace) record(s *session) {
	eye, yaw, pitch := s.eye()
	frame := movieFrame{Tick: s.tick, Detached: s.freeCamera != nil, Camera: cameraPose{Position: eye, Yaw: yaw, Pitch: pitch}, Player: cameraPose{Position: s.pos, Yaw: s.yaw, Pitch: s.pitch}, Body: !s.hideBody, Names: s.names[m.names:], Sections: map[[3]int32]*section{}, Emits: m.emits,
		Self: s.data.EntityRuntimeID, Dimension: s.data.Dimension, Day: s.sky.time, DayKnown: s.sky.known, Rain: s.sky.rain, Thunder: s.sky.thunder}
	if s.freeCamera != nil {
		frame.Camera.Roll = s.freeCamera.Roll
	}
	m.names = len(s.names)
	m.emits = nil
	for key := range s.dirty {
		col := s.columns[protocol.ChunkPos{key[0], key[2]}]
		if col != nil && col.sub[key[1]] != nil {
			frame.Sections[traceKey(key)] = col.sub[key[1]]
		} else {
			frame.Cleared = append(frame.Cleared, traceKey(key))
		}
	}
	clear(s.dirty)
	for _, id := range sortedActorIDs(s.actors) {
		a := s.actors[id]
		in := actorInput{ID: a.ID, Unique: uint64(a.unique), Kind: a.Kind, Position: a.Position, Yaw: a.Yaw, Pitch: a.Pitch,
			Width: a.Width, Height: a.Height, Variant: a.Variant, MarkVariant: a.MarkVariant, Skin: a.Skin, Flags: a.flags, Properties: a.Properties, Scale: a.Scale, HurtUntil: a.hurtUntil}
		if a.Health != nil {
			in.Health, in.HasHealth = *a.Health, true
		}
		frame.Actors = append(frame.Actors, in)
	}
	if err := m.enc.Encode(frame); err != nil {
		log.Printf("movie trace: %v", err)
	}
	m.frames++
}

func (m *movieTrace) stop(s *session) (object, error) {
	s.dirty = nil
	err := m.zip.Close()
	if cerr := m.file.Close(); err == nil {
		err = cerr
	}
	return object{"path": m.path, "frames": m.frames}, err
}

// Apply one logged tick to a replay session and advance it exactly as step does.
func (s *session) applyFrame(f movieFrame) {
	s.tick = f.Tick
	s.names = append(s.names, f.Names...)
	s.data.EntityRuntimeID, s.data.Dimension = f.Self, f.Dimension
	s.sky.time, s.sky.known, s.sky.rain, s.sky.thunder = f.Day, f.DayKnown, f.Rain, f.Thunder
	for key, sub := range f.Sections {
		s.setSection(key, sub)
	}
	for _, key := range f.Cleared {
		s.setSection(key, nil)
	}
	for _, e := range f.Emits {
		vars, _ := readVariables(e.Variables)
		s.emitWith(e.Name, e.Origin, func(em *emitter) {
			maps.Copy(em.vars, vars)
			em.start, em.bound, em.actor, em.offset = e.Tick, e.Bound, e.Actor, e.Offset
		})
	}
	s.pos, s.yaw, s.pitch = f.Camera.Position, f.Camera.Yaw, f.Camera.Pitch
	s.freeCamera = nil
	s.hideBody = false
	if f.Detached {
		camera := f.Camera
		s.freeCamera = &camera
		// Traces from before the player pose was logged cannot place the body.
		if !f.Body {
			s.hideBody = true
		} else {
			s.pos, s.yaw, s.pitch = f.Player.Position, f.Player.Yaw, f.Player.Pitch
		}
	}
	seen := map[uint64]bool{}
	for _, in := range f.Actors {
		seen[in.ID] = true
		a := s.actors[in.ID]
		if a == nil || a.unique != int64(in.Unique) {
			a = &actor{ID: in.ID, unique: int64(in.Unique)}
			s.actors[in.ID] = a
		}
		a.Kind, a.Position, a.Yaw, a.Pitch, a.Width, a.Height = in.Kind, in.Position, in.Yaw, in.Pitch, in.Width, in.Height
		a.Variant, a.MarkVariant, a.Skin, a.flags, a.Properties, a.Scale = in.Variant, in.MarkVariant, in.Skin, in.Flags, in.Properties, in.Scale
		a.hurtUntil = in.HurtUntil
		a.Health = nil
		if in.HasHealth {
			health := in.Health
			a.Health = &health
		}
	}
	for id := range s.actors {
		if !seen[id] {
			delete(s.actors, id)
		}
	}
	s.stepEffects()
	s.animateActors()
	s.audio.tick()
}

// Traces count sections from height -64, as they did before columns could be
// deeper.
const traceBottom = (-64 - worldBottom) / 16

func traceKey(key [3]int32) [3]int32 { return [3]int32{key[0], key[1] - traceBottom, key[2]} }

// A section key of a trace is chunk X, section index, chunk Z.
func (t *terrain) setSection(key [3]int32, sub *section) {
	pos := protocol.ChunkPos{key[0], key[2]}
	i := key[1] + traceBottom
	if i < 0 || i >= worldSections {
		return
	}
	if t.columns[pos] == nil {
		t.columns[pos] = new(column)
	}
	t.columns[pos].sub[i] = sub
	t.version++
}

func layersFromDirs(dirs []string) ([]layer, error) {
	var layers []layer
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		l, err := readDirLayer(dir)
		if err != nil {
			return nil, err
		}
		layers = append(layers, l)
	}
	return layers, nil
}

// Render a movie trace for scoring: a JSON header, then for each parameter
// line on stdin every frame as raw RGB in tick order.
// Terrain views are compared at the size of an area-filtered recording.
const areaSamples = 4

func replayMovie(path string, vanilla *vanillaPack, packs []string, width, height int) error {
	if width < 16 || height < 16 || width > 1920 || height > 1080 {
		return fmt.Errorf("unsupported size %dx%d", width, height)
	}
	layers, err := layersFromDirs(packs)
	if err != nil {
		return err
	}
	frames, err := readMovie(path)
	if err != nil {
		return err
	}
	// Camera cuts and actor counts let the scorer find shot boundaries
	// without looking at pixels.
	ticks := make([]uint64, len(frames))
	cameras := make([][5]float64, len(frames))
	actors := make([]int, len(frames))
	for i, f := range frames {
		ticks[i] = f.Tick
		c := f.Camera
		cameras[i] = [5]float64{round3(float64(c.Position[0])), round3(float64(c.Position[1])), round3(float64(c.Position[2])), round3(float64(c.Yaw)), round3(float64(c.Pitch))}
		for _, a := range f.Actors {
			if a.Kind != "minecraft:player" {
				actors[i]++
			}
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(object{"params": defaults, "ticks": ticks, "cameras": cameras, "actors": actors, "size": []int{width, height}}); err != nil {
		return err
	}
	dec := json.NewDecoder(os.Stdin)
	pixels := make([]byte, width*height*3)
	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	for {
		p := defaults
		if err = dec.Decode(&p); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		s := newReplaySessionOver(vanilla, layers)
		for _, f := range frames {
			s.applyFrame(f)
			im := s.renderArea(width, height, areaSamples, p)
			for i := range width * height {
				copy(pixels[i*3:i*3+3], im.Pix[i*4:i*4+3])
			}
			if _, err = out.Write(pixels); err != nil {
				return err
			}
		}
		if err = out.Flush(); err != nil {
			return err
		}
	}
}

func newReplaySession(layers []layer) *session { return newReplaySessionOver(nil, layers) }

func newReplaySessionOver(vanilla *vanillaPack, layers []layer) *session {
	s := &session{terrain: newTerrain(false), actors: map[uint64]*actor{}, propertyDefs: map[string][]propertyDef{}}
	s.usePacks(loadAssetsOver(vanilla, layers))
	return s
}

func readMovie(path string) ([]movieFrame, error) {
	var frames []movieFrame
	err := readGob(path, func(dec *gob.Decoder) error {
		for {
			var frame movieFrame
			if err := dec.Decode(&frame); err == io.EOF || err == io.ErrUnexpectedEOF && len(frames) > 0 {
				return nil
			} else if err != nil {
				return err
			}
			frames = append(frames, frame)
		}
	})
	return frames, err
}
