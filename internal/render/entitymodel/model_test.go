package entitymodel

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestVertexLayout(t *testing.T) {
	var v Vertex
	if size := unsafe.Sizeof(v); size != 24 {
		t.Fatalf("vertex is %d bytes", size)
	}
	if unsafe.Offsetof(v.Pos) != 0 || unsafe.Offsetof(v.TransformID) != 12 || unsafe.Offsetof(v.UV) != 16 {
		t.Fatalf("offsets %d %d %d", unsafe.Offsetof(v.Pos), unsafe.Offsetof(v.TransformID), unsafe.Offsetof(v.UV))
	}
}

func TestBuiltinZombieHasTheHumanoidParts(t *testing.T) {
	model := Builtin()[ModelZombie]
	if got := len(model.Vertices); got != 7*36 {
		t.Fatalf("zombie has %d vertices", got)
	}
	if got := len(model.DefaultTransforms); got != 8 {
		t.Fatalf("zombie has %d parts", got)
	}
	for _, name := range []string{"head", "body", "right_arm", "left_arm", "right_leg", "left_leg"} {
		if _, ok := model.Root.Children[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	if _, ok := model.Root.Children["head"].Children["hat"]; !ok {
		t.Error("missing hat")
	}
	if _, ok := newHumanoidParts(model); !ok {
		t.Error("zombie is not a humanoid")
	}
}

func TestBuiltinPlayerHasTheOuterLayers(t *testing.T) {
	model := Builtin()[ModelPlayer]
	if got := len(model.Vertices); got != 12*36 {
		t.Fatalf("player has %d vertices", got)
	}
	if got := len(model.DefaultTransforms); got != 13 {
		t.Fatalf("player has %d parts", got)
	}
	children := map[string]string{
		"body": "jacket", "left_arm": "left_sleeve", "right_arm": "right_sleeve",
		"left_leg": "left_pants", "right_leg": "right_pants", "head": "hat",
	}
	for parent, child := range children {
		if _, ok := model.Root.Children[parent].Children[child]; !ok {
			t.Errorf("%s has no %s", parent, child)
		}
	}
}

func TestPartIDsArePreorderByName(t *testing.T) {
	model := Builtin()[ModelZombie]
	want := map[string]int{"body": 1, "head": 2, "left_arm": 4, "left_leg": 5, "right_arm": 6, "right_leg": 7}
	if model.Root.ID != 0 {
		t.Errorf("root is %d", model.Root.ID)
	}
	for name, id := range want {
		if got := model.Root.Children[name].ID; got != id {
			t.Errorf("%s is %d, want %d", name, got, id)
		}
	}
	if got := model.Root.Children["head"].Children["hat"].ID; got != 3 {
		t.Errorf("hat is %d", got)
	}
	for i, v := range model.Vertices {
		if i > 0 && v.TransformID < model.Vertices[i-1].TransformID {
			t.Fatalf("vertex %d goes back to part %d", i, v.TransformID)
		}
	}
}

func TestBakedHeadDownFace(t *testing.T) {
	model := Builtin()[ModelZombie]
	head := model.Root.Children["head"].ID
	var first []Vertex
	for i, v := range model.Vertices {
		if int(v.TransformID) == head {
			first = model.Vertices[i : i+6]
			break
		}
	}
	want := []Vertex{
		{Pos: [3]float32{4, -8, 4}, TransformID: uint32(head), UV: [2]float32{0.25, 0}},
		{Pos: [3]float32{-4, -8, 4}, TransformID: uint32(head), UV: [2]float32{0.125, 0}},
		{Pos: [3]float32{-4, -8, -4}, TransformID: uint32(head), UV: [2]float32{0.125, 0.125}},
		{Pos: [3]float32{4, -8, 4}, TransformID: uint32(head), UV: [2]float32{0.25, 0}},
		{Pos: [3]float32{-4, -8, -4}, TransformID: uint32(head), UV: [2]float32{0.125, 0.125}},
		{Pos: [3]float32{4, -8, -4}, TransformID: uint32(head), UV: [2]float32{0.25, 0.125}},
	}
	for i := range want {
		if first[i] != want[i] {
			t.Errorf("vertex %d = %+v, want %+v", i, first[i], want[i])
		}
	}
}

func TestMirroredCubeSwapsXAndReversesWinding(t *testing.T) {
	model := Builtin()[ModelZombie]
	leftArm := uint32(model.Root.Children["left_arm"].ID)
	for _, v := range model.Vertices {
		if v.TransformID != leftArm {
			continue
		}
		want := Vertex{Pos: [3]float32{-1, -2, -2}, TransformID: leftArm, UV: [2]float32{0.75, 0.3125}}
		if v != want {
			t.Fatalf("first left arm vertex %+v, want %+v", v, want)
		}
		return
	}
	t.Fatal("no left arm vertices")
}

func TestHatGrows(t *testing.T) {
	model := Builtin()[ModelZombie]
	hat := uint32(model.Root.Children["head"].Children["hat"].ID)
	for _, v := range model.Vertices {
		if v.TransformID != hat {
			continue
		}
		for _, c := range v.Pos {
			if c != 4.5 && c != -4.5 && c != -8.5 && c != 0.5 {
				t.Fatalf("hat vertex %v is not on the grown cube", v.Pos)
			}
		}
	}
}

const customModels = `{
  "minecraft:zombie#main": {
    "texture_size": [32, 32],
    "cubes": [],
    "transform": {"pivot": [0, 0, 0], "rotation": [0, 0, 0], "scale": [1, 1, 1]},
    "children": {
      "blob": {
        "cubes": [{"origin": [0, 0, 0], "dimensions": [1, 2, 3], "grow": [0, 0, 0], "mirror": false,
                   "tex_coord": [0, 0], "tex_scale": [1, 1], "visible_faces": [true, true, false, false, false, false]}],
        "transform": {"pivot": [1, 2, 3], "rotation": [0, 0.5, 0], "scale": [1, 1, 1]},
        "children": {}
      }
    }
  },
  "minecraft:cow#main": {
    "texture_size": [64, 32],
    "cubes": [],
    "transform": {"pivot": [0, 0, 0], "rotation": [0, 0, 0], "scale": [1, 1, 1]},
    "children": {}
  }
}`

func TestLoadPrefersEntityModelsJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "entity_models.json"), []byte(customModels), 0o644); err != nil {
		t.Fatal(err)
	}
	models, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("%d models", len(models))
	}
	zombie := models[ModelZombie]
	if len(zombie.Vertices) != 12 || len(zombie.DefaultTransforms) != 2 {
		t.Fatalf("zombie was not replaced: %d vertices, %d parts", len(zombie.Vertices), len(zombie.DefaultTransforms))
	}
	if got := zombie.DefaultTransforms[1]; got.Pivot[2] != 3 || got.Rotation[1] != 0.5 {
		t.Errorf("blob transform %+v", got)
	}
	if _, ok := newHumanoidParts(zombie); ok {
		t.Error("a blob is not a humanoid")
	}
	if len(models[ModelPlayer].Vertices) != 12*36 {
		t.Error("player is not the built-in one")
	}
	if _, ok := models["minecraft:cow#main"]; !ok {
		t.Error("cow missing")
	}
}

func TestLoadWithoutEntityModelsJSON(t *testing.T) {
	models, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[ModelZombie] == nil || models[ModelPlayer] == nil {
		t.Fatalf("models %v", models)
	}
}

func TestLoadRejectsInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "entity_models.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("no error")
	}
}

func TestBuildVertexBuffer(t *testing.T) {
	buffer := BuildVertexBuffer(Builtin())
	if got := buffer.Models[ModelPlayer]; got != (Range{Offset: 0, Count: 432}) {
		t.Errorf("player %+v", got)
	}
	if got := buffer.Models[ModelZombie]; got != (Range{Offset: 432, Count: 252}) {
		t.Errorf("zombie %+v", got)
	}
	if buffer.Box != (Range{Offset: 684, Count: 36}) {
		t.Errorf("box %+v", buffer.Box)
	}
	if len(buffer.Vertices) != 720 {
		t.Fatalf("%d vertices", len(buffer.Vertices))
	}
	box := buffer.Vertices[buffer.Box.Offset:]
	for face := range 6 {
		for _, v := range box[face*6 : face*6+6] {
			if v.TransformID != 0 || v.UV != [2]float32{(float32(face) + 0.5) / 6, 0.5} {
				t.Fatalf("face %d vertex %+v", face, v)
			}
		}
	}
	if box[6].Pos != [3]float32{-0.5, 1, -0.5} || box[35].Pos != [3]float32{0.5, 0, 0.5} {
		t.Errorf("box corners %v %v", box[6].Pos, box[35].Pos)
	}
}
