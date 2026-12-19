package assets

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

type Axis uint8

const (
	AxisX Axis = iota
	AxisY
	AxisZ
)

func (a *Axis) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err != nil {
		return err
	}
	switch name {
	case "x":
		*a = AxisX
	case "y":
		*a = AxisY
	case "z":
		*a = AxisZ
	default:
		return fmt.Errorf("unknown variant `%s`, expected one of `x`, `y`, `z`", name)
	}
	return nil
}

type Rotation struct {
	Origin  [3]float32
	Axis    *Axis
	Angle   *float32
	X       *float32
	Y       *float32
	Z       *float32
	Rescale bool
}

type Face struct {
	UV        *[4]float32
	Texture   string
	Cullface  *string
	Rotation  int32
	TintIndex int32
}

type Faces struct {
	Down  *Face
	Up    *Face
	North *Face
	South *Face
	West  *Face
	East  *Face
}

type Cube struct {
	From          [3]float32
	To            [3]float32
	Rotation      *Rotation
	Shade         bool
	LightEmission int32
	Faces         Faces
}

type RawBlockModel struct {
	AmbientOcclusion *bool
	Parent           *string
	Textures         map[string]string
	Elements         []Cube
}

type BlockModel struct {
	AmbientOcclusion bool
	Textures         map[string]string
	Elements         []Cube
}

func missingField(name string) error {
	return fmt.Errorf("missing field `%s`", name)
}

// serde_json reads an f32 as an f64 and then narrows it; parsing straight to float32 could round differently.
func narrow(values []float64, out []float32) {
	for i, value := range values {
		out[i] = float32(value)
	}
}

func narrowPointer(value *float64) *float32 {
	if value == nil {
		return nil
	}
	narrowed := float32(*value)
	return &narrowed
}

func (r *Rotation) UnmarshalJSON(data []byte) error {
	var raw struct {
		Origin  *[3]float64 `json:"origin"`
		Axis    *Axis       `json:"axis"`
		Angle   *float64    `json:"angle"`
		X       *float64    `json:"x"`
		Y       *float64    `json:"y"`
		Z       *float64    `json:"z"`
		Rescale bool        `json:"rescale"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Origin == nil {
		return missingField("origin")
	}
	*r = Rotation{Axis: raw.Axis, Angle: narrowPointer(raw.Angle), X: narrowPointer(raw.X), Y: narrowPointer(raw.Y),
		Z: narrowPointer(raw.Z), Rescale: raw.Rescale}
	narrow(raw.Origin[:], r.Origin[:])
	return nil
}

func (f *Face) UnmarshalJSON(data []byte) error {
	var raw struct {
		UV        *[4]float64 `json:"uv"`
		Texture   *string     `json:"texture"`
		Cullface  *string     `json:"cullface"`
		Rotation  int32       `json:"rotation"`
		TintIndex *int32      `json:"tintindex"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Texture == nil {
		return missingField("texture")
	}
	*f = Face{Texture: *raw.Texture, Cullface: raw.Cullface, Rotation: raw.Rotation, TintIndex: -1}
	if raw.TintIndex != nil {
		f.TintIndex = *raw.TintIndex
	}
	if raw.UV != nil {
		var uv [4]float32
		narrow(raw.UV[:], uv[:])
		f.UV = &uv
	}
	return nil
}

func (c *Cube) UnmarshalJSON(data []byte) error {
	var raw struct {
		From          *[3]float64 `json:"from"`
		To            *[3]float64 `json:"to"`
		Rotation      *Rotation   `json:"rotation"`
		Shade         *bool       `json:"shade"`
		LightEmission int32       `json:"light_emission"`
		Faces         *struct {
			Down  *Face `json:"down"`
			Up    *Face `json:"up"`
			North *Face `json:"north"`
			South *Face `json:"south"`
			West  *Face `json:"west"`
			East  *Face `json:"east"`
		} `json:"faces"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch {
	case raw.From == nil:
		return missingField("from")
	case raw.To == nil:
		return missingField("to")
	case raw.Faces == nil:
		return missingField("faces")
	}
	*c = Cube{Rotation: raw.Rotation, Shade: true, LightEmission: raw.LightEmission, Faces: Faces(*raw.Faces)}
	if raw.Shade != nil {
		c.Shade = *raw.Shade
	}
	narrow(raw.From[:], c.From[:])
	narrow(raw.To[:], c.To[:])
	return nil
}

type textureValue string

func (t *textureValue) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		*t = textureValue(name)
		return nil
	}
	var object struct {
		Sprite           *string `json:"sprite"`
		ForceTranslucent bool    `json:"force_translucent"`
	}
	if err := json.Unmarshal(data, &object); err != nil || object.Sprite == nil {
		return errors.New("data did not match any variant of untagged enum TextureValue")
	}
	*t = textureValue(*object.Sprite)
	return nil
}

func ParseRawBlockModel(data []byte) (RawBlockModel, error) {
	var raw struct {
		AmbientOcclusion *bool                   `json:"ambientocclusion"`
		Parent           *string                 `json:"parent"`
		Textures         map[string]textureValue `json:"textures"`
		Elements         []Cube                  `json:"elements"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return RawBlockModel{}, err
	}
	textures := make(map[string]string, len(raw.Textures))
	for key, value := range raw.Textures {
		textures[key] = string(value)
	}
	return RawBlockModel{AmbientOcclusion: raw.AmbientOcclusion, Parent: raw.Parent, Textures: textures,
		Elements: raw.Elements}, nil
}

func ResolveBlockModel(raw RawBlockModel, all map[string]RawBlockModel) BlockModel {
	textures := map[string]string{}
	elements := raw.Elements
	ambient := true
	if raw.AmbientOcclusion != nil {
		ambient = *raw.AmbientOcclusion
	}
	if raw.Parent != nil {
		name := strings.TrimPrefix(*raw.Parent, "minecraft:")
		if parentRaw, ok := all[name]; ok {
			parent := ResolveBlockModel(parentRaw, all)
			maps.Copy(textures, parent.Textures)
			if len(elements) == 0 {
				elements = parent.Elements
			}
			if raw.AmbientOcclusion == nil {
				ambient = parent.AmbientOcclusion
			}
		}
	}
	maps.Copy(textures, raw.Textures)
	return BlockModel{AmbientOcclusion: ambient, Textures: textures, Elements: elements}
}

func (m *BlockModel) ResolveTexture(name string) (string, bool) {
	key := strings.TrimPrefix(name, "minecraft:")
	reference, isReference := strings.CutPrefix(key, "#")
	if !isReference {
		return key, true
	}
	mapped, ok := m.Textures[reference]
	if !ok {
		return "", false
	}
	return m.ResolveTexture(mapped)
}
