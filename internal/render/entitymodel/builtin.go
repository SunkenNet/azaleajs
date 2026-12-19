package entitymodel

import "github.com/go-gl/mathgl/mgl32"

const (
	ModelPlayer = "minecraft:player#main"
	ModelZombie = "minecraft:zombie#main"
)

func builtinLayers() map[string]layerDefinition {
	return map[string]layerDefinition{
		ModelZombie: humanoidLayer(),
		ModelPlayer: playerLayer(),
	}
}

func cube(texU, texV float32, origin, size [3]float32, grow float32, mirror bool) cubeDefinition {
	return cubeDefinition{
		Origin:       origin,
		Dimensions:   size,
		Grow:         [3]float32{grow, grow, grow},
		Mirror:       mirror,
		TexCoord:     [2]float32{texU, texV},
		TexScale:     [2]float32{1, 1},
		VisibleFaces: [6]bool{true, true, true, true, true, true},
	}
}

func part(pivot [3]float32, cubes ...cubeDefinition) partDefinition {
	return partDefinition{
		Cubes:     cubes,
		Transform: Transform{Pivot: pivot, Scale: mgl32.Vec3{1, 1, 1}},
		Children:  map[string]partDefinition{},
	}
}

func withChild(parent partDefinition, name string, child partDefinition) partDefinition {
	parent.Children[name] = child
	return parent
}

// vanilla HumanoidModel.createMesh(CubeDeformation.NONE, 0) as a 64x64 layer.
func humanoidLayer() layerDefinition {
	root := part([3]float32{})
	root.Children["head"] = withChild(
		part([3]float32{}, cube(0, 0, [3]float32{-4, -8, -4}, [3]float32{8, 8, 8}, 0, false)),
		"hat",
		part([3]float32{}, cube(32, 0, [3]float32{-4, -8, -4}, [3]float32{8, 8, 8}, 0.5, false)),
	)
	root.Children["body"] = part([3]float32{}, cube(16, 16, [3]float32{-4, 0, -2}, [3]float32{8, 12, 4}, 0, false))
	root.Children["right_arm"] = part([3]float32{-5, 2, 0}, cube(40, 16, [3]float32{-3, -2, -2}, [3]float32{4, 12, 4}, 0, false))
	root.Children["left_arm"] = part([3]float32{5, 2, 0}, cube(40, 16, [3]float32{-1, -2, -2}, [3]float32{4, 12, 4}, 0, true))
	root.Children["right_leg"] = part([3]float32{-1.9, 12, 0}, cube(0, 16, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, 0, false))
	root.Children["left_leg"] = part([3]float32{1.9, 12, 0}, cube(0, 16, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, 0, true))
	return layerDefinition{TextureSize: [2]int32{64, 64}, partDefinition: root}
}

// vanilla PlayerModel.createMesh(CubeDeformation.NONE, slim = false): the
// humanoid with the 64x64 skin's separate left limbs and the outer layers.
func playerLayer() layerDefinition {
	layer := humanoidLayer()
	root := layer.partDefinition
	const outer = 0.25

	root.Children["left_arm"] = withChild(
		part([3]float32{5, 2, 0}, cube(32, 48, [3]float32{-1, -2, -2}, [3]float32{4, 12, 4}, 0, false)),
		"left_sleeve",
		part([3]float32{}, cube(48, 48, [3]float32{-1, -2, -2}, [3]float32{4, 12, 4}, outer, false)),
	)
	root.Children["right_arm"] = withChild(
		part([3]float32{-5, 2, 0}, cube(40, 16, [3]float32{-3, -2, -2}, [3]float32{4, 12, 4}, 0, false)),
		"right_sleeve",
		part([3]float32{}, cube(40, 32, [3]float32{-3, -2, -2}, [3]float32{4, 12, 4}, outer, false)),
	)
	root.Children["left_leg"] = withChild(
		part([3]float32{1.9, 12, 0}, cube(16, 48, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, 0, false)),
		"left_pants",
		part([3]float32{}, cube(0, 48, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, outer, false)),
	)
	root.Children["right_leg"] = withChild(
		part([3]float32{-1.9, 12, 0}, cube(0, 16, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, 0, false)),
		"right_pants",
		part([3]float32{}, cube(0, 32, [3]float32{-2, 0, -2}, [3]float32{4, 12, 4}, outer, false)),
	)
	root.Children["body"].Children["jacket"] = part([3]float32{}, cube(16, 32, [3]float32{-4, 0, -2}, [3]float32{8, 12, 4}, outer, false))
	return layer
}
