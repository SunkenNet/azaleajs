package bedrock

import (
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func shapeOf(id uint64, kind uint8, at mgl32.Vec3, c color.RGBA, data protocol.ShapeData) protocol.PrimitiveShape {
	return protocol.PrimitiveShape{NetworkID: id, Type: some(kind), Location: some(at), Colour: some(c), ExtraShapeData: data}
}

func TestEveryShapeIsDrawn(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	white, red, green, blue, yellow := color.RGBA{255, 255, 255, 255}, color.RGBA{255, 60, 60, 255}, color.RGBA{60, 255, 60, 255}, color.RGBA{90, 120, 255, 255}, color.RGBA{255, 230, 60, 255}
	list := []protocol.PrimitiveShape{
		shapeOf(1, protocol.PrimitiveShapeLine, mgl32.Vec3{8, 4, 4}, white, &protocol.LineShape{LineEndLocation: mgl32.Vec3{7, 6, 4}}),
		shapeOf(2, protocol.PrimitiveShapeBox, mgl32.Vec3{5, 4, 4}, red, &protocol.BoxShape{BoxBound: mgl32.Vec3{1, 1.5, 1}}),
		shapeOf(3, protocol.PrimitiveShapeSphere, mgl32.Vec3{3.4, 5, 4}, green, &protocol.SphereShape{Segments: 24}),
		shapeOf(4, protocol.PrimitiveShapeCircle, mgl32.Vec3{1, 5, 4}, blue, &protocol.SphereShape{Segments: 24}),
		shapeOf(5, protocol.PrimitiveShapeArrow, mgl32.Vec3{-1, 4, 4}, yellow, &protocol.ArrowShape{ArrowEndLocation: some(mgl32.Vec3{-1, 6, 4}), ArrowHeadLength: some(float32(.5)), ArrowHeadRadius: some(float32(.25)), Segments: some(byte(6))}),
		shapeOf(6, protocol.PrimitiveShapeCylinder, mgl32.Vec3{-3, 4, 4}, white, &protocol.CylinderShape{RadiusX: mgl32.Vec2{.7, .4}, RadiusZ: mgl32.Vec2{.7, .4}, Height: 1.5, NumSegments: 12}),
		shapeOf(7, protocol.PrimitiveShapePyramid, mgl32.Vec3{-5, 4, 4}, red, &protocol.PyramidShape{Width: 1.4, Height: 1.6}),
		shapeOf(8, protocol.PrimitiveShapeEllipsoid, mgl32.Vec3{-7, 5, 4}, green, &protocol.EllipsoidShape{Radii: mgl32.Vec3{.5, 1, .5}, SegmentsPerAxis: 16}),
		shapeOf(9, protocol.PrimitiveShapeCone, mgl32.Vec3{-9, 4, 4}, blue, &protocol.ConeShape{Radii: mgl32.Vec2{.7, .7}, Height: 1.6, NumSegments: 12}),
		shapeOf(10, protocol.PrimitiveShapeText, mgl32.Vec3{.5, 7, 4}, white, &protocol.TextShape{Text: "§eHello\nsecond line", DepthTest: true}),
	}
	look := lookAt(vec{-.5, 6.2, -5}, vec{-.5, 5.2, 4})
	s.freeCamera, s.hideBody = look, true
	empty := s.shot(960, 540)
	for _, x := range list {
		receive(t, s, &packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{x}})
		one := s.shot(960, 540)
		changed := 0
		for i := range one.Pix {
			changed += boolInt(one.Pix[i] != empty.Pix[i])
		}
		if changed < 150 {
			t.Errorf("a %s changes %d channels", shapeNames[optional(x.Type)], changed)
		}
		receive(t, s, &packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{{NetworkID: x.NetworkID}}})
	}
	if len(s.shapes) != 0 {
		t.Fatal("a shape without a type is removed")
	}
	receive(t, s, &packet.PrimitiveShapes{Shapes: list})
	picture(t, "shapes", s.shot(960, 540))
	state := s.topic(t, "shapes")
	if at(t, state, 9, "text") != "§eHello\nsecond line" || at(t, state, 1, "type") != "box" || at(t, state, 1, "bound", 1) != 1.5 {
		t.Error(state)
	}
}

func TestTextShapes(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	fillBlocks(t, s, [3]int{-8, 4, 6}, [3]int{8, 8, 6}, "minecraft:white_concrete", nil)
	s.receive(&packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "minecraft:pig", Position: vec{-5, 4, 4}, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(.9), protocol.EntityDataKeyHeight: float32(.9)}})
	white := color.RGBA{255, 255, 255, 255}
	text := func(id uint64, at mgl32.Vec3, said string, d protocol.TextShape) protocol.PrimitiveShape {
		d.Text = said
		return shapeOf(id, protocol.PrimitiveShapeText, at, white, &d)
	}
	turned := text(2, mgl32.Vec3{2, 6, 4}, "turned by 40", protocol.TextShape{UseRotation: true, DepthTest: true, ShowBackface: true, ShowBackfaceText: true, BackgroundColour: some(color.RGBA{200, 30, 30, 255})})
	turned.Rotation = some(mgl32.Vec3{0, 220, 0})
	attached := text(5, mgl32.Vec3{0, 1.6, 0}, "on the pig", protocol.TextShape{DepthTest: true})
	attached.AttachedToEntityID = some(int64(5))
	brief := text(6, mgl32.Vec3{-2, 6.5, 4}, "for a second", protocol.TextShape{DepthTest: true})
	brief.TotalTimeLeft = some(float32(1))
	big := text(7, mgl32.Vec3{-2, 5, 4}, "twice as large", protocol.TextShape{DepthTest: true, BackgroundColour: some(color.RGBA{})})
	big.Scale = some(float32(2))
	receive(t, s, &packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{
		text(1, mgl32.Vec3{5, 6, 4}, "§aturns to §lyou", protocol.TextShape{DepthTest: true}), turned,
		text(3, mgl32.Vec3{5, 5, 8}, "behind the wall", protocol.TextShape{DepthTest: true}), text(4, mgl32.Vec3{2, 7.6, 8}, "through the wall", protocol.TextShape{}),
		attached, brief, big}})
	s.hideBody = true
	s.freeCamera = lookAt(vec{0, 6, -2}, vec{0, 6, 4})
	im := s.shot(960, 540)
	picture(t, "shapes-text", im)
	cam := s.viewFor(960, 540, defaults)
	wall := sample(im, vec{7.5, 7.5, 6}, cam)
	if c := sample(im, vec{5, 5, 8}, cam); c[0] < wall[0]-12 {
		t.Error("the depth test hides what is behind the wall", c, wall)
	}
	plate := func(im [3]int, p vec) bool { return im[0] < wall[0]-20 }
	// The plate's rim, between the letters and its edge.
	if c := sample(im, vec{2, 7.6 + .135, 8}, cam); !plate(c, vec{}) {
		t.Error("without a depth test the text shows through the wall", c, wall)
	}
	red := 0
	for y := range 540 {
		for x := range 960 {
			if c := im.RGBAAt(x, y); c.R > 150 && c.G < 60 {
				red++
			}
		}
	}
	if red < 300 {
		t.Error("the background of the turned text", red)
	}
	positions := func() map[string]any {
		out := map[string]any{}
		for _, row := range s.shapesState() {
			out[row["id"].(string)] = row["position"]
		}
		return out
	}
	if p := positions()["5"].(vec); !near(p, vec{-5, 5.6, 4}, 1e-4) {
		t.Error("the text on the pig", p)
	}
	s.actors[5].Position = vec{-3, 4, 4}
	for range 21 {
		s.step()
	}
	after := positions()
	if p := after["5"].(vec); math.Abs(float64(p[0]+3)) > .01 {
		t.Error("it follows the pig", p)
	}
	if _, there := after["6"]; there {
		t.Error("its second is over")
	}
	// An update changes only what it carries.
	receive(t, s, &packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{{NetworkID: 7, Type: some(uint8(protocol.PrimitiveShapeText)), Location: some(mgl32.Vec3{1, 5, 4}), ExtraShapeData: &protocol.LastShape{}}}})
	if x := s.shapes[7]; x.scale != 2 || x.location != (vec{1, 5, 4}) || x.data.(*protocol.TextShape).Text != "twice as large" {
		t.Error("the moved text", x)
	}
}
