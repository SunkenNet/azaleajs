package bedrock

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const ownID = 900

// joinedSession is a session right after the player joined, without a
// connection. What it would send is collected.
func joinedSession(t testing.TB, files map[string][]byte, setup func(*minecraft.GameData)) (*session, *[]packet.Packet) {
	t.Helper()
	d := minecraft.GameData{EntityRuntimeID: ownID, EntityUniqueID: -ownID, PlayerPosition: vec{.5, 1.62, .5}, ChunkRadius: 4,
		VoxelShapes: protocol.VoxelShapes{NameMap: []protocol.VoxelShapeNameEntry{{Name: "minecraft:empty"}, {Name: "minecraft:unit_cube", ID: 1}}}}
	if setup != nil {
		setup(&d)
	}
	a := loadAssets([]layer{{name: "test", files: files}})
	for _, p := range a.problems {
		t.Error(p)
	}
	s := startSession(d, a, plainSkin)
	sent := &[]packet.Packet{}
	s.sent = func(pk packet.Packet) { *sent = append(*sent, pk) }
	return s, sent
}

func TestEveryServerPacketHasACoverage(t *testing.T) {
	pool := packet.NewServerPool()
	for id, create := range pool {
		pk := create()
		name := packetName(pk)
		c, ok := packetCoverage[id]
		if !ok {
			t.Errorf("%s (%d) has no entry in the coverage table", name, id)
			continue
		}
		if c.how == ignored && c.why == "" {
			t.Errorf("%s is ignored without a reason", name)
		}
		s, _ := joinedSession(t, nil, nil)
		handled, _ := s.dispatch(pk)
		if want := c.how == shown || c.how == answered && c.why != byConnection; handled != want {
			t.Errorf("%s is %s in the table, and handled: %t", name, c.how, handled)
		}
	}
	for id := range packetCoverage {
		if pool[id] == nil {
			t.Errorf("packet %d is in the coverage table and not in the pool", id)
		}
	}
	if rows := coverageTable(); len(rows) != len(pool) {
		t.Errorf("%d rows for %d packets", len(rows), len(pool))
	}
}

func TestPacketStateNamesWhatIsIgnored(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	for _, pk := range []packet.Packet{&packet.Text{Message: "a"}, &packet.Text{Message: "b"}, &packet.LabTable{}, &packet.Unknown{PacketID: 999}} {
		if err := s.receive(pk); err != nil {
			t.Fatal(err)
		}
	}
	got := s.state()["packets"].(object)
	if n := got["received"].(map[string]int); n["Text"] != 2 || n["LabTable"] != 1 || n["unknown:999"] != 1 {
		t.Fatal(n)
	}
	if !slices.Equal(got["ignored"].([]string), []string{"LabTable", "unknown:999"}) {
		t.Fatal(got["ignored"])
	}
}

// hostile fills packets with values that a broken or hostile server may send.
type hostile struct{ *rand.Rand }

func (h hostile) integer() int64 {
	switch h.IntN(12) {
	case 0:
		return math.MinInt64
	case 1:
		return math.MaxInt64
	case 2:
		return -1
	case 3:
		return math.MinInt32
	case 4:
		return math.MaxInt32
	case 5:
		return int64(h.Uint64())
	case 6:
		return ownID
	}
	return h.Int64N(24)
}

func (h hostile) float() float64 {
	return []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, 1, -1, .5, 1e30, -1e30, 3, 90, 1e-30, 20, float64(h.IntN(40)) / 4}[h.IntN(14)]
}

var hostileStrings = []string{"", "a", "%", "%%s %1$s %2$d", "§", "§l§", "{", "{}", "[]", "null", "1e999", "minecraft:player", "minecraft:stone", "minecraft:item", "test:block",
	"q.", "math.sin(", "query.life_time > 1", "v.x = v.x + 1; return v.x;", "minecraft:free", "{\"type\":\"form\"}", "objective", "\x00\xff", "textures/blocks/none",
	`{"rawtext":[{"translate":"a %%s","with":{"rawtext":[{"text":"b"}]}},{"score":{"name":"*","objective":"objective"}},{"selector":"@a"}]}`,
	`{"type":"custom_form","title":"t","content":[{"type":"slider","text":"s","min":5,"max":1,"step":0},{"type":"dropdown","options":[],"default":9},{"type":"input"},{"type":"toggle","default":1},{"type":"label"},{"type":"step_slider","steps":["a"],"defaultIndex":-4}]}`,
	`{"type":"form","title":{"rawtext":[{"text":"x"}]},"content":5,"buttons":[{"text":"a","image":{"type":"path","data":"x"}},null,7],"elements":[{"type":"divider"},{"type":"header","text":"h"}]}`,
	`{"type":"modal","title":"","button1":1}`, `[{"name":"variable.x","value":{"type":"float","value":3}}]`}

func (h hostile) text() string {
	if h.IntN(40) == 0 {
		b := make([]byte, 3000)
		for i := range b {
			b[i] = byte(h.IntN(256))
		}
		return string(b)
	}
	return hostileStrings[h.IntN(len(hostileStrings))]
}

func (h hostile) tree(depth int) any {
	switch h.IntN(9) {
	case 0, 1, 2:
		out := map[string]any{}
		if depth < 4 {
			keys := []string{"id", "components", "minecraft:geometry", "minecraft:material_instances", "materials", "*", "texture", "properties", "enum", "name", "permutations",
				"condition", "Text", "FrontText", "Items", "Item", "Name", "Count", "tag", "Patterns", "Pattern", "type", "value", "minecraft:transformation", "RX", "SX", "boxes", "size", "origin",
				"minecraft:collision_box", "minecraft:selection_box", "minecraft:light_emission", "emission", "item_properties", "minecraft:icon", "idlist", "ItemRotation", "rawtext", "pages", "display"}
			for range h.IntN(6) {
				out[keys[h.IntN(len(keys))]] = h.tree(depth + 1)
			}
		}
		return out
	case 3:
		out := []any{}
		for range h.IntN(4) * boolInt(depth < 4) {
			out = append(out, h.tree(depth+1))
		}
		return out
	case 4:
		return h.text()
	case 5:
		return int32(h.integer())
	case 6:
		return uint8(h.integer())
	case 7:
		return float32(h.float())
	}
	return h.integer()
}

func (h hostile) fill(v reflect.Value, depth int) {
	if !v.CanSet() {
		v = reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(h.IntN(2) == 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(h.integer())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(h.integer()))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(h.float())
	case reflect.String:
		v.SetString(h.text())
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			b := []byte(h.text())
			for range h.IntN(3) * h.IntN(20) {
				b = append(b, byte(h.IntN(256)))
			}
			v.SetBytes(b)
			return
		}
		n := h.IntN(4) * boolInt(depth < 8)
		v.Set(reflect.MakeSlice(v.Type(), n, n))
		for i := range n {
			h.fill(v.Index(i), depth+1)
		}
	case reflect.Array:
		for i := range v.Len() {
			h.fill(v.Index(i), depth+1)
		}
	case reflect.Map:
		if h.IntN(4) == 0 {
			return
		}
		if m, ok := v.Addr().Interface().(*map[string]any); ok {
			for *m == nil {
				*m, _ = h.tree(0).(map[string]any)
			}
			return
		}
		v.Set(reflect.MakeMap(v.Type()))
		for range h.IntN(4) {
			key, item := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			h.fill(key, depth+1)
			h.fill(item, depth+1)
			if key.Comparable() {
				v.SetMapIndex(key, item)
			}
		}
	case reflect.Pointer:
		if h.IntN(5) > 0 && depth < 8 {
			v.Set(reflect.New(v.Type().Elem()))
			h.fill(v.Elem(), depth+1)
		}
	case reflect.Interface:
		if v.NumMethod() == 0 {
			v.Set(reflect.ValueOf(h.tree(1)))
			return
		}
		if list := implementations(v.Type()); len(list) > 0 && h.IntN(6) > 0 {
			x := reflect.New(list[h.IntN(len(list))].Elem())
			h.fill(x.Elem(), depth+1)
			v.Set(x)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			h.fill(v.Field(i), depth+1)
		}
	}
}

// implementations are the types that a packet may hold behind an interface.
func implementations(t reflect.Type) []reflect.Type {
	var out []reflect.Type
	for _, x := range []any{&protocol.NormalTransactionData{}, &protocol.MismatchTransactionData{}, &protocol.UseItemTransactionData{}, &protocol.UseItemOnEntityTransactionData{}, &protocol.ReleaseItemTransactionData{},
		&protocol.ShapelessRecipe{}, &protocol.ShapedRecipe{}, &protocol.MultiRecipe{}, &protocol.SmithingTransformRecipe{}, &protocol.SmithingTrimRecipe{},
		&protocol.DefaultItemDescriptor{}, &protocol.MoLangItemDescriptor{}, &protocol.ItemTagItemDescriptor{}, &protocol.InvalidItemDescriptor{},
		&protocol.LastShape{}, &protocol.LineShape{}, &protocol.TextShape{}, &protocol.BoxShape{}, &protocol.SphereShape{}, &protocol.ArrowShape{}, &protocol.CylinderShape{}, &protocol.PyramidShape{}, &protocol.EllipsoidShape{}, &protocol.ConeShape{}} {
		if typ := reflect.TypeOf(x); typ.Implements(t) {
			out = append(out, typ)
		}
	}
	return out
}

// BEDROCK_FUZZ is how many rounds to play, and after a comma the first one.
func fuzzRounds(usual int) (first, rounds int) {
	many, from, _ := strings.Cut(os.Getenv("BEDROCK_FUZZ"), ",")
	if many == "" {
		return 0, usual
	}
	rounds, _ = strconv.Atoi(many)
	first, _ = strconv.Atoi(from)
	return first, rounds
}

// Any server packet with any content leaves the client able to go on: to
// take a tick, to tell its state and to draw a frame.
// gameOf is a game's pack for random rounds: a small one, or the copy that the
// user has.
func gameOf(t testing.TB) *vanillaPack {
	t.Helper()
	files := ownPlayer()
	for name, data := range smallUI() {
		files[name] = []byte(data)
	}
	path := os.Getenv("AZALEAJS_BEDROCK_ASSETS")
	if path == "" {
		return gameFiles(t, files)
	}
	v, err := openVanilla(path)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestHostilePackets(t *testing.T) {
	first, rounds := fuzzRounds(40)
	pool := packet.NewServerPool()
	var ids []uint32
	for id, c := range packetCoverage {
		if c.how != ignored {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	game := gameOf(t)
	for seed := first; seed < first+rounds; seed++ {
		h := hostile{rand.New(rand.NewPCG(uint64(seed), 7))}
		s, _ := joinedSession(t, nil, func(d *minecraft.GameData) {
			d.UseBlockNetworkIDHashes = seed%2 == 0
			d.CustomBlocks = []protocol.BlockEntry{{Name: "test:block", Properties: map[string]any{"components": h.tree(0), "properties": []any{h.tree(1)}, "permutations": []any{h.tree(1)}}}}
			d.Items = []protocol.ItemEntry{{Name: "minecraft:stone", RuntimeID: 1}, {Name: "test:block", RuntimeID: 2, ComponentBased: true, Data: map[string]any{"components": h.tree(0)}}}
		})
		if seed%3 != 0 {
			s.usePacks(loadAssetsOver(game, nil))
		}
		addFloor(s, "stone", 0)
		var last packet.Packet
		what := ""
		try := func(name string, f func()) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("seed %d, %s after %T: %v\n%s", seed, name, last, r, debug.Stack())
				}
			}()
			what = name
			start := time.Now()
			f()
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("seed %d, %s after %T took %v", seed, name, last, took)
			}
		}
		for range 12 {
			id := ids[h.IntN(len(ids))]
			pk := pool[id]()
			h.fill(reflect.ValueOf(pk).Elem(), 0)
			last = pk
			try("receive", func() { _ = s.receive(pk) })
			try("step", func() { _ = s.step() })
			if t.Failed() {
				t.Fatalf("%s %s", what, fmt.Sprintf("%.2000s", fmt.Sprintf("%+v", pk)))
			}
		}
		try("state", func() {
			if _, err := encode(s.state()); err != nil {
				t.Errorf("seed %d: %v", seed, err)
			}
		})
		for name := range topicStates {
			try("topic "+name, func() {
				out, err := s.call(request{Cmd: "bedrockState", Topics: []string{name}})
				if err == nil {
					_, err = encode(out)
				}
				if err != nil {
					t.Errorf("seed %d, %s: %v", seed, name, err)
				}
			})
		}
		try("render", func() { s.renderView(64, 36, defaults, true) })
		if seed%3 != 0 {
			try("screen", func() { s.renderView(960, 540, defaults, true) })
			for range 6 {
				x, y, text := h.Float64()*480, h.Float64()*270, "x"
				try("click", func() {
					_, _ = s.clickAt(x, y, h.IntN(2) == 0, h.IntN(2) == 0, &text)
					_, _ = s.scrollAt(x, y, h.Float64()*100-50)
					_ = s.step()
				})
			}
			try("layout", func() {
				if out, err := s.screenLayout(""); err == nil {
					if _, err = encode(out); err != nil {
						t.Errorf("seed %d: %v", seed, err)
					}
				}
			})
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}
