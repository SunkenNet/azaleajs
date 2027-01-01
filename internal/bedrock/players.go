package bedrock

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Everyone in the player list, with the looks that came with them.
type listedPlayer struct {
	uuid     uuid.UUID
	unique   int64
	name     string
	xuid     string
	platform int32
	color    uint32
	host     bool
	teacher  bool
	look     *playerLook
}

// A player's looks: the skin, the model it is made for, and the cape.
type playerLook struct {
	id       string
	skin     *image.NRGBA
	cape     *image.NRGBA
	geometry *geometry
	slim     bool
	persona  bool
	problem  string
}

const (
	maxPlayers   = 1 << 13
	maxSkinSide  = 1024
	maxSkinBytes = 256 << 20
)

func (l *playerLook) size() int {
	n := 0
	for _, im := range []*image.NRGBA{l.skin, l.cape} {
		if im != nil {
			n += len(im.Pix)
		}
	}
	return n
}

// keepLook puts a look into the list, without its pictures once all of them
// together are too large.
func (s *session) keepLook(l *listedPlayer, look *playerLook) {
	if l.look != nil {
		s.skinBytes -= l.look.size()
	}
	if s.skinBytes+look.size() > maxSkinBytes {
		look = &playerLook{id: look.id, slim: look.slim, problem: "the skins of all players are larger than 256 MiB"}
	}
	s.skinBytes += look.size()
	l.look = look
}

func (s *session) playerList(p *packet.PlayerList) {
	if s.players == nil {
		s.players = map[uuid.UUID]*listedPlayer{}
	}
	for _, e := range p.Entries {
		known := s.players[e.UUID]
		if e.ActionType == protocol.PlayerListActionRemove {
			if known != nil {
				s.skinBytes -= known.look.size()
				delete(s.players, e.UUID)
			}
			continue
		}
		if known == nil && len(s.players) >= maxPlayers {
			continue
		}
		l := &listedPlayer{uuid: e.UUID, unique: e.EntityUniqueID, name: clip(e.Username, 256), xuid: clip(e.XUID, 64), platform: e.BuildPlatform,
			color: uint32(e.PlayerColour.R)<<16 | uint32(e.PlayerColour.G)<<8 | uint32(e.PlayerColour.B), host: e.Host, teacher: e.Teacher}
		if known != nil {
			l.look = known.look
		}
		s.keepLook(l, newPlayerLook(e.Skin))
		s.players[e.UUID] = l
	}
}

func (s *session) changeSkin(p *packet.PlayerSkin) {
	look := newPlayerLook(p.Skin)
	if l := s.players[p.UUID]; l != nil {
		s.keepLook(l, look)
		look = l.look
	}
	for _, a := range s.actors {
		if a.Kind == "minecraft:player" && a.uuid == p.UUID {
			a.player, a.animator = look, nil
		}
	}
	if l := s.players[p.UUID]; l != nil && l.unique == s.data.EntityUniqueID {
		own := s.self()
		own.player, own.animator = look, nil
		hand := handModel(look.texture())
		s.hand = &hand
	}
}

// looks are those of a player entity, from the list unless it changed since.
func (s *session) looks(a *actor) *playerLook {
	if a == s.own {
		if a.player == nil || a.player.id == "own" && a.player.skin != s.skin {
			a.player = &playerLook{id: "own", skin: s.skin}
		}
		return a.player
	}
	if a.player == nil {
		if l := s.players[a.uuid]; l != nil {
			a.player = l.look
		}
	}
	if a.player == nil {
		return &playerLook{id: "default"}
	}
	return a.player
}

func rawImage(w, h uint32, pix []byte) *image.NRGBA {
	if w < 1 || h < 1 || w > maxSkinSide || h > maxSkinSide || int(w*h*4) != len(pix) {
		return nil
	}
	im := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	copy(im.Pix, pix)
	return im
}

func newPlayerLook(skin protocol.Skin) *playerLook {
	l := &playerLook{id: clip(skin.SkinID, 256), slim: skin.ArmSize == protocol.ArmSizeSlim, persona: skin.PersonaSkin}
	l.skin = rawImage(skin.SkinImageWidth, skin.SkinImageHeight, skin.SkinData)
	l.cape = rawImage(skin.CapeImageWidth, skin.CapeImageHeight, skin.CapeData)
	if l.skin == nil {
		l.problem = fmt.Sprintf("skin of %dx%d pixels", skin.SkinImageWidth, skin.SkinImageHeight)
	}
	var patch struct {
		Geometry map[string]string
	}
	if len(skin.SkinResourcePatch) < 1<<16 {
		_ = decodeJSON(skin.SkinResourcePatch, &patch)
	}
	name := patch.Geometry["default"]
	if strings.Contains(strings.ToLower(name), "slim") {
		l.slim = true
	}
	if len(skin.SkinGeometry) < 8 || len(skin.SkinGeometry) > maxPackFile {
		return l
	}
	a := &assets{geometries: map[string]*geometry{}}
	if err := a.parseGeometry(skin.SkinGeometry); err != nil {
		l.problem = "skin geometry: " + clip(err.Error(), 200)
		return l
	}
	if l.geometry = a.geometries[name]; l.geometry == nil && name != "" && len(a.geometries) > 0 {
		l.problem = fmt.Sprintf("the skin has no geometry %q", clip(name, 128))
	}
	return l
}

func (s *session) playersState() []object {
	list := make([]*listedPlayer, 0, len(s.players))
	for _, p := range s.players {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b *listedPlayer) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.unique, b.unique))
	})
	out := make([]object, len(list))
	for i, p := range list {
		out[i] = object{"uuid": p.uuid.String(), "name": p.name, "unique_id": formatID(p.unique), "xuid": p.xuid, "platform": p.platform,
			"color": hexColor(p.color), "host": p.host, "teacher": p.teacher, "skin": p.look.state()}
	}
	return out
}

func (l *playerLook) state() object {
	out := object{"id": l.id, "slim": l.slim, "persona": l.persona, "cape": l.cape != nil}
	if l.skin != nil {
		out["size"] = []int{l.skin.Rect.Dx(), l.skin.Rect.Dy()}
	}
	if l.geometry != nil {
		out["geometry"] = l.geometry.id
	}
	if l.problem != "" {
		out["problem"] = l.problem
	}
	return out
}

func hexColor(c uint32) string { return fmt.Sprintf("#%06x", c&0xffffff) }

// The model a player wears when the skin brings none: the usual layout of a
// 64 by 64 skin with its second layer, or the top half of it on older skins.
func humanoidFile(slim, tall bool) string {
	type cubeDef struct {
		origin, size [3]float64
		uv           [2]int
		inflate      float64
	}
	arm := 4.0
	if slim {
		arm = 3
	}
	bones := []struct {
		name, parent string
		pivot        [3]float64
		mirror       bool
		cubes        []cubeDef
	}{
		{"root", "", [3]float64{}, false, nil},
		{"waist", "root", [3]float64{0, 12, 0}, false, nil},
		{"body", "waist", [3]float64{0, 24, 0}, false, []cubeDef{{[3]float64{-4, 12, -2}, [3]float64{8, 12, 4}, [2]int{16, 16}, 0}}},
		{"head", "body", [3]float64{0, 24, 0}, false, []cubeDef{{[3]float64{-4, 24, -4}, [3]float64{8, 8, 8}, [2]int{0, 0}, 0}}},
		{"hat", "head", [3]float64{0, 24, 0}, false, []cubeDef{{[3]float64{-4, 24, -4}, [3]float64{8, 8, 8}, [2]int{32, 0}, .5}}},
		{"rightArm", "body", [3]float64{-5, 22, 0}, false, []cubeDef{{[3]float64{-4 - arm, 12, -2}, [3]float64{arm, 12, 4}, [2]int{40, 16}, 0}}},
		{"rightItem", "rightArm", [3]float64{-6, 15, 1}, false, nil},
		{"leftArm", "body", [3]float64{5, 22, 0}, !tall, []cubeDef{{[3]float64{4, 12, -2}, [3]float64{arm, 12, 4}, [2]int{32, 48}, 0}}},
		{"leftItem", "leftArm", [3]float64{6, 15, 1}, false, nil},
		{"rightLeg", "root", [3]float64{-1.9, 12, 0}, false, []cubeDef{{[3]float64{-3.9, 0, -2}, [3]float64{4, 12, 4}, [2]int{0, 16}, 0}}},
		{"leftLeg", "root", [3]float64{1.9, 12, 0}, !tall, []cubeDef{{[3]float64{-.1, 0, -2}, [3]float64{4, 12, 4}, [2]int{16, 48}, 0}}},
		{"cape", "body", [3]float64{0, 24, 3}, false, nil},
	}
	layers := map[string][2]int{"body": {16, 32}, "rightArm": {40, 32}, "leftArm": {48, 48}, "rightLeg": {0, 32}, "leftLeg": {0, 48}}
	height := 64
	if !tall {
		height = 32
	}
	var list []any
	for _, b := range bones {
		var cubes []any
		for _, c := range b.cubes {
			if !tall {
				// Older skins mirror the right limbs.
				switch b.name {
				case "leftArm":
					c.uv = [2]int{40, 16}
				case "leftLeg":
					c.uv = [2]int{0, 16}
				}
			}
			cubes = append(cubes, map[string]any{"origin": c.origin, "size": c.size, "uv": c.uv, "inflate": c.inflate})
			if uv, ok := layers[b.name]; ok && tall {
				cubes = append(cubes, map[string]any{"origin": c.origin, "size": c.size, "uv": uv, "inflate": .25})
			}
		}
		bone := map[string]any{"name": b.name, "pivot": b.pivot, "cubes": cubes, "mirror": b.mirror}
		if b.parent != "" {
			bone["parent"] = b.parent
		}
		list = append(list, bone)
	}
	data, _ := json.Marshal(map[string]any{"format_version": "1.12.0", "minecraft:geometry": []any{map[string]any{
		"description": map[string]any{"identifier": "geometry.humanoid.custom", "texture_width": 64, "texture_height": height}, "bones": list}}})
	return string(data)
}

func builtGeometry(file, id string) *geometry {
	a := &assets{geometries: map[string]*geometry{}}
	if err := a.parseGeometry([]byte(file)); err != nil {
		panic(err)
	}
	return a.geometries[id]
}

var (
	humanoid     = builtGeometry(humanoidFile(false, true), "geometry.humanoid.custom")
	humanoidSlim = builtGeometry(humanoidFile(true, true), "geometry.humanoid.custom")
	humanoidOld  = builtGeometry(humanoidFile(false, false), "geometry.humanoid.custom")
	capeModel    = builtGeometry(`{"format_version": "1.12.0", "minecraft:geometry": [{
		"description": {"identifier": "geometry.cape", "texture_width": 64, "texture_height": 32},
		"bones": [{"name": "cape", "pivot": [0, 24, 2], "cubes": [{"origin": [-5, 8, 1], "size": [10, 16, 1], "uv": [0, 0]}]}]}]}`, "geometry.cape")
)

// model is the geometry a skin is drawn with.
func (l *playerLook) model() *geometry {
	if l.geometry != nil {
		return l.geometry
	}
	if l.skin != nil && l.skin.Rect.Dy()*2 == l.skin.Rect.Dx() {
		return humanoidOld
	}
	if l.slim {
		return humanoidSlim
	}
	return humanoid
}

// texture is the skin, or a plain figure for one that did not come.
func (l *playerLook) texture() *image.NRGBA {
	if l.skin != nil {
		return l.skin
	}
	return plainSkin
}

// A skin of this project's own for players whose skin is missing.
var plainSkin = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	fill := func(x0, y0, x1, y1 int, c uint32) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				o := im.PixOffset(x, y)
				im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = byte(c>>16), byte(c>>8), byte(c), 255
			}
		}
	}
	fill(0, 0, 32, 16, 0xd9a877)
	fill(8, 0, 16, 8, 0x5b4636)
	fill(0, 8, 32, 10, 0x5b4636)
	fill(9, 11, 11, 13, 0x26324a)
	fill(13, 11, 15, 13, 0x26324a)
	fill(16, 16, 40, 32, 0x3f7f86)
	fill(40, 16, 56, 32, 0xd9a877)
	fill(40, 16, 56, 24, 0x3f7f86)
	fill(0, 16, 16, 32, 0x3b4668)
	fill(32, 48, 48, 64, 0xd9a877)
	fill(32, 48, 48, 56, 0x3f7f86)
	fill(16, 48, 32, 64, 0x3b4668)
	return im
}()
