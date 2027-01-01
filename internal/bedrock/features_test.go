package bedrock

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Two asset variants exercise the same checks, so a renderer that only
// works for one set of identifiers fails.
type variantCase struct {
	packs      []string
	kind       string
	geometry   string
	texture    string
	stateAlias string
	idle       string
	growth     string
	recovery   string
	grow       func(*actor)
	recover    func(*actor)
	rest       func(*actor)
}

var variants = []variantCase{
	{
		packs: []string{"probe"}, kind: "azaleajs:probe", geometry: "geometry.azaleajs.signal", texture: "textures/entity/signal",
		stateAlias: "motion", idle: "idle", growth: "raise", recovery: "idle",
		grow:    func(a *actor) { a.Variant = 2; a.Height = 3 },
		recover: func(a *actor) { a.Variant = 0 },
		rest:    func(a *actor) { a.Variant = 0 },
	},
	{
		packs: []string{"lantern"}, kind: "labtest:lantern", geometry: "geometry.labtest.lantern", texture: "textures/entity/lantern",
		stateAlias: "phases", idle: "rest", growth: "growing", recovery: "recovering",
		grow:    func(a *actor) { a.Properties = map[string]any{"labtest:phase": 1.0}; a.Height = 2.5 },
		recover: func(a *actor) { a.Properties = map[string]any{"labtest:phase": 2.0} },
		rest:    func(a *actor) { a.Properties = map[string]any{"labtest:phase": 0.0} },
	},
}

func stepTicks(s *session, n int) {
	for range n {
		s.tick++
		s.stepEffects()
		s.animateActors()
		s.audio.tick()
	}
}

func lookAt(eye, target vec) *cameraPose {
	d := target.Sub(eye)
	return &cameraPose{Position: eye,
		Yaw:   float32(-math.Atan2(float64(d[0]), float64(d[2])) * 180 / math.Pi),
		Pitch: float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)}
}

func near(a, b vec, eps float32) bool { return a.Sub(b).Len() <= eps }

func shotOf(shots []actorShot, id uint64) actorShot {
	for _, s := range shots {
		if s.ID == id {
			return s
		}
	}
	return actorShot{}
}

// A model passes when it is drawn from pack geometry and enough of its bone
// landmarks are visible in pixels that came from its texture.
func checkModel(s *session, id uint64, cam *cameraPose) error {
	s.freeCamera = cam
	im, shots := s.renderFrame(320, 180, defaults)
	shot := shotOf(shots, id)
	if !shot.Model {
		return fmt.Errorf("actor %d drawn as a collision box", id)
	}
	if shot.Pixels < 300 {
		return fmt.Errorf("actor %d covers only %d pixels", id, shot.Pixels)
	}
	visible := 0
	for _, l := range shot.Landmarks {
		if !l.Visible {
			continue
		}
		visible++
		c := im.RGBAAt(int(math.Round(float64(l.X))), int(math.Round(float64(l.Y))))
		if c.R == c.G/4 && c.G == c.B {
			return fmt.Errorf("landmark pixel has the collision box color")
		}
	}
	if visible < 2 {
		return fmt.Errorf("only %d landmarks visible", visible)
	}
	return nil
}

func TestModelBindingsLandmarksAndOcclusion(t *testing.T) {
	for _, v := range variants {
		t.Run(v.kind, func(t *testing.T) {
			s := fixtureSession(t, v.packs...)
			addFloor(s, "white_concrete", -1)
			a := spawnActor(s, 7, v.kind, vec{.5, 0, .5}, 180)
			stepTicks(s, 4)
			m := a.Model
			if m == nil || m.Fallback != "" || len(m.Geometry) != 1 || m.Geometry[0] != v.geometry || m.Textures[0] != v.texture || m.Quads == 0 {
				t.Fatalf("binding %+v", m)
			}
			if a.Width != 1.25 || a.Height != 1.5 {
				t.Fatal("model changed the collision box used for picking")
			}
			target := vec{.5, .8, .5}
			front := lookAt(vec{.5, 1.4, -2.6}, target)
			side := lookAt(vec{3.4, 1.9, -.9}, target)
			for _, cam := range []*cameraPose{front, side} {
				if err := checkModel(s, 7, cam); err != nil {
					t.Fatal(err)
				}
			}
			// A wall between the camera and the actor hides the model.
			s.names = append(s.names, "red_concrete")
			s.palette[999] = uint16(len(s.names) - 1)
			for x := int32(-3); x <= 3; x++ {
				for y := int32(0); y <= 4; y++ {
					s.update(protocol.BlockPos{x, y, -2}, 999)
				}
			}
			s.freeCamera = front
			_, shots := s.renderFrame(320, 180, defaults)
			if shot := shotOf(shots, 7); shot.Pixels != 0 {
				t.Fatalf("visible through terrain: %d pixels", shot.Pixels)
			}
			s.freeCamera = side
			_, shots = s.renderFrame(320, 180, defaults)
			if shot := shotOf(shots, 7); shot.Pixels == 0 {
				t.Fatal("side view should not be occluded")
			}
		})
	}
}

func TestFallbackBoxFailsModelCheck(t *testing.T) {
	s := fixtureSession(t)
	addFloor(s, "white_concrete", -1)
	a := spawnActor(s, 7, "azaleajs:probe", vec{.5, 0, .5}, 180)
	stepTicks(s, 2)
	if a.posed != nil || a.Model == nil || !strings.Contains(a.Model.Fallback, "no client entity") {
		t.Fatalf("expected fallback, got %+v", a.Model)
	}
	if err := checkModel(s, 7, lookAt(vec{.5, 1.4, -2.6}, vec{.5, .8, .5})); err == nil {
		t.Fatal("a fallback box passed the model test")
	}
	// Missing geometry is a diagnosed fallback too, not a crash.
	broken := fixtureSession(t, "probe")
	delete(broken.assets.geometries, "geometry.azaleajs.signal")
	b := spawnActor(broken, 8, "azaleajs:probe", vec{}, 0)
	stepTicks(broken, 1)
	if b.posed != nil || b.Model.Fallback == "" || len(b.Model.Problems) == 0 {
		t.Fatalf("expected diagnosed fallback %+v", b.Model)
	}
}

func TestBoneHierarchyTransforms(t *testing.T) {
	s := fixtureSession(t, "probe")
	g := s.assets.geometries["geometry.azaleajs.signal"]
	at := func(yaw float64, edit func([]boneTransform)) map[string]vec {
		pose := identityPose(g)
		if edit != nil {
			edit(pose)
		}
		return g.pose(entityMatrix(vec{10, 64, -5}, yaw, 1), pose, 0, nil, nil, .4).landmarks
	}
	rest := at(0, nil)
	if !near(rest["head"], vec{10, 64 + 28./16, -5}, 1e-4) || !near(rest["mast"], vec{10 + 7./16, 64 + 41./16, -5}, 1e-4) {
		t.Fatal("rest landmarks", rest["head"], rest["mast"])
	}
	// A quarter turn of the actor moves its left side from +X to +Z.
	if turned := at(90, nil); !near(turned["mast"], vec{10, 64 + 41./16, -5 + 7./16}, 1e-4) {
		t.Fatal("yaw", turned["mast"])
	}
	chassis := g.index["chassis"]
	rotated := at(0, func(p []boneTransform) { p[chassis].rotation = mgl64.Vec3{0, -90, 0} })
	if !near(rotated["mast"], vec{10, 64 + 41./16, -5 + 7./16}, 1e-4) || !near(rotated["head"], rest["head"], 1e-4) {
		t.Fatal("parented rotation", rotated["mast"], rotated["head"])
	}
	scaled := at(0, func(p []boneTransform) { p[chassis].scale = mgl64.Vec3{2, 2, 2} })
	if !near(scaled["head"], vec{10, 64 + 43./16, -5}, 1e-4) || !near(scaled["leftfoot"], rest["leftfoot"], 1e-4) {
		t.Fatal("scale about pivot", scaled["head"])
	}
	moved := at(0, func(p []boneTransform) { p[chassis].position = mgl64.Vec3{0, 8, 0} })
	if !near(moved["mast"], rest["mast"].Add(vec{0, .5, 0}), 1e-4) {
		t.Fatal("position offset", moved["mast"])
	}
}

func dominant(c [3]int) string {
	r, g, b := c[0], c[1], c[2]
	switch {
	case r > 120 && g > 120 && b > 120:
		return "white"
	case r < 60 && g < 60 && b < 60:
		return "black"
	case r > g+60 && r > b+60:
		return "red"
	case g > r+60 && g > b:
		return "green"
	case b > r+60 && b > g+60:
		return "blue"
	case r > b+80 && g > b+80:
		return "yellow"
	}
	return fmt.Sprint(c)
}

func sample(im *image.RGBA, p vec, cam camera) [3]int {
	x, y := cam.screen(cam.view(p))
	c := im.RGBAAt(int(math.Round(float64(x))), int(math.Round(float64(y))))
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

// The lantern's base cube paints each box UV face a different color.
func TestBoxUVOrientationMirrorAndCutout(t *testing.T) {
	s := fixtureSession(t, "lantern")
	a := spawnActor(s, 3, "labtest:lantern", vec{.5, 0, .5}, 180)
	a.Properties = map[string]any{"labtest:phase": 0.0}
	stepTicks(s, 1)
	// Facing north: its front (north) faces -Z, its right side (east) +X.
	views := []struct {
		eye    vec
		target vec
		want   string
	}{
		{vec{.5, .1, -1.5}, vec{.5, .1, .5 - 6./16}, "blue"},
		{vec{2.5, .1, .5}, vec{.5 + 6./16, .1, .5}, "red"},
		{vec{-1.5, .1, .5}, vec{.5 - 6./16, .1, .5}, "green"},
		{vec{.5, .1, 2.5}, vec{.5, .1, .5 + 6./16}, "yellow"},
		{vec{.5, 1, -1}, vec{.5 + 4./16, 3. / 16, .5 - 4./16}, "white"},
	}
	for _, v := range views {
		s.freeCamera = lookAt(v.eye, v.target)
		eye, yaw, pitch := s.eye()
		cam := newCamera(eye, yaw, pitch, 320, 180, defaults.FOV)
		im := s.render(320, 180, defaults)
		if got := dominant(sample(im, v.target, cam)); got != v.want {
			t.Errorf("face seen from %v is %s, want %s", v.eye, got, v.want)
		}
	}
	g := s.assets.geometries["geometry.labtest.lantern"]
	left, right := g.bones[g.index["fin_left"]].cubes[0], g.bones[g.index["fin_right"]].cubes[0]
	if *right.faces[faceEast] != (faceUV{left.faces[faceWest].u + left.faces[faceWest].w, left.faces[faceWest].v, -left.faces[faceWest].w, left.faces[faceWest].h}) {
		t.Fatal("mirror did not swap and flip the side faces", right.faces[faceEast], left.faces[faceWest])
	}
	cut := 0
	for _, q := range a.posed.quads {
		if q.cutout {
			cut++
		}
	}
	if cut != len(a.posed.quads) {
		t.Fatal("entity_alphatest should cut out every quad")
	}
	// The shade's north face (UV origin 12,40) has a transparent hole at its centre.
	var north *quad
	for i, q := range a.posed.quads {
		if q.uv[0] == [2]float32{12, 40} && q.uv[2] == [2]float32{22, 44} {
			north = &a.posed.quads[i]
		}
	}
	if north == nil {
		t.Fatal("shade north face not found")
	}
	at := func(u, v float32) vec {
		top := north.corners[0].Add(north.corners[1].Sub(north.corners[0]).Mul(u))
		bottom := north.corners[3].Add(north.corners[2].Sub(north.corners[3]).Mul(u))
		return top.Add(bottom.Sub(top).Mul(v))
	}
	normal := north.corners[3].Sub(north.corners[0]).Cross(north.corners[1].Sub(north.corners[0])).Normalize()
	hole, edge := at(.5, .5), at(.15, .5)
	s.freeCamera = lookAt(hole.Add(normal.Mul(1.2)), hole)
	eye, yaw, pitch := s.eye()
	cam := newCamera(eye, yaw, pitch, 320, 180, defaults.FOV)
	im := s.render(320, 180, defaults)
	if dominant(sample(im, edge, cam)) != "blue" || dominant(sample(im, hole, cam)) == "blue" {
		t.Fatal("alpha cutout", sample(im, edge, cam), sample(im, hole, cam))
	}
}

func TestTextureAliasesOverrideAndPrecedence(t *testing.T) {
	base := fixtureSession(t, "lantern")
	over := fixtureSession(t, "lantern-override", "lantern")
	for _, s := range []*session{base, over} {
		a := spawnActor(s, 1, "labtest:lantern", vec{}, 0)
		a.Properties = map[string]any{"labtest:phase": 0.0}
		stepTicks(s, 1)
	}
	pa, pb := base.actors[1].posed, over.actors[1].posed
	if len(pa.quads) != len(pb.quads) {
		t.Fatal("override changed geometry")
	}
	for i := range pa.quads {
		if pa.quads[i].corners != pb.quads[i].corners || pa.quads[i].uv != pb.quads[i].uv {
			t.Fatal("override changed geometry")
		}
	}
	ta, tb := pa.textures[0], pb.textures[0]
	o := ta.PixOffset(1+12, 12+1)
	if ta.Pix[o+3] == 0 || tb.Pix[o] != 255-ta.Pix[o] || tb.Pix[o+3] != ta.Pix[o+3] {
		t.Fatal("higher pack did not win", ta.Pix[o:o+4], tb.Pix[o:o+4])
	}
	if base.assets.origin["textures/entity/lantern.png"] != "lantern" || over.assets.origin["textures/entity/lantern.png"] != "lantern-override" {
		t.Fatal("origin", over.assets.origin["textures/entity/lantern.png"])
	}
	// Reversing the stack restores the base texture.
	reversed := fixtureSession(t, "lantern", "lantern-override")
	if reversed.assets.origin["textures/entity/lantern.png"] != "lantern" {
		t.Fatal("stack order ignored")
	}
	// Render controller arrays pick the texture alias from MoLang.
	probe := fixtureSession(t, "probe")
	p := spawnActor(probe, 2, "azaleajs:probe", vec{}, 0)
	stepTicks(probe, 1)
	p.Variant = 3
	stepTicks(probe, 1)
	if p.Model.Textures[0] != "textures/entity/signal_alt" {
		t.Fatal(p.Model.Textures)
	}
	if _, err := probe.assets.texture("textures/entity/missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatal("missing texture", err)
	}
}

func TestPackLayersFromZip(t *testing.T) {
	l, err := readDirLayer(filepath.Join("..", "..", "bedrock", "fixtures", "lantern"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	l2 := writeZip(t, &buf, "nested/", l.files)
	z, err := readZipLayer("zipped", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(z.files) != l2 {
		t.Fatal(err, len(z.files), l2)
	}
	a := loadAssets([]layer{z})
	if a.entities["labtest:lantern"] == nil || a.geometries["geometry.labtest.lantern"] == nil {
		t.Fatal("zip with a top folder")
	}
}

func writeZip(t *testing.T, w *bytes.Buffer, prefix string, files map[string][]byte) int {
	z := zip.NewWriter(w)
	for name, data := range files {
		f, err := z.Create(prefix + name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return len(files)
}

// The server's scale component resizes the drawn model about the feet without
// touching geometry, and query.scale reports it.
func TestServerScaleResizesModel(t *testing.T) {
	s := fixtureSession(t, "probe")
	plain := spawnActor(s, 1, "azaleajs:probe", vec{0, 64, 0}, 180)
	big := spawnActor(s, 2, "azaleajs:probe", vec{10, 64, 0}, 180)
	big.Scale = 2
	stepTicks(s, 1)
	for bone, p := range plain.posed.landmarks {
		q := big.posed.landmarks[bone]
		want := vec{10 + 2*p[0], 64 + 2*(p[1]-64), 2 * p[2]}
		if q.Sub(want).Len() > 1e-3 {
			t.Fatalf("%s at %v, want %v", bone, q, want)
		}
	}
	if len(plain.posed.landmarks) == 0 {
		t.Fatal("no landmarks")
	}
	host := actorHost{a: s.actorView(big)}
	if got := host.query("scale", nil).n; got != 2 {
		t.Fatalf("query.scale = %v", got)
	}
	big.metadata(protocol.EntityMetadata{protocol.EntityDataKeyScale: float32(0)})
	stepTicks(s, 1)
	for bone, q := range big.posed.landmarks {
		if q.Sub(vec{10, 64, 0}).Len() > 1e-3 {
			t.Fatalf("%s of an entity of no size at %v", bone, q)
		}
	}
}
