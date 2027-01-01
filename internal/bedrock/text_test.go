package bedrock

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestTextsAndTheirTranslations(t *testing.T) {
	s, _ := plainsSession(t, map[string][]byte{"texts/en_us.lang": []byte("\ufeff## a comment\r\ntest.hi=Hi %s, you have %d\r\ntest.turned=%2$s before %1$s\ntest.part=100%% of %1\ntest.inner=the inner one\n")}, nil)
	for _, c := range []struct {
		text   string
		params []string
		want   string
	}{
		{"test.hi", []string{"Ada", "3"}, "Hi Ada, you have 3"},
		{"%test.hi", []string{"%test.inner", "3"}, "Hi the inner one, you have 3"},
		{"test.turned", []string{"a", "b"}, "b before a"},
		{"test.hi", []string{"Ada"}, "Hi Ada, you have "},
		{"say %test.inner.", nil, "say the inner one."},
		{"100% sure", nil, "100% sure"},
		{"%game.key", []string{"Ada"}, "game.key Ada"},
		{"%test.nothing", nil, "%test.nothing"},
		{"%s said %s", []string{"Ada", "yes"}, "Ada said yes"},
	} {
		if got := s.translate(c.text, c.params...); got != c.want {
			t.Errorf("%q with %q: %q, want %q", c.text, c.params, got, c.want)
		}
	}

	receive(t, s, &packet.SetDisplayObjective{DisplaySlot: "sidebar", ObjectiveName: "coins", DisplayName: "Coins"},
		&packet.SetScore{Entries: []protocol.ScoreboardEntry{{EntryID: 1, ObjectiveName: "coins", Score: 12, IdentityType: protocol.ScoreboardIdentityFakePlayer, DisplayName: "bank"}}})
	for text, want := range map[string]string{
		`{"rawtext":[{"text":"a"},{"translate":"test.hi","with":["b","1"]}]}`:                                                                     "aHi b, you have 1",
		` { "rawtext" : [{"translate":"test.hi","with":{"rawtext":[{"translate":"test.inner"},{"score":{"name":"bank","objective":"coins"}}]}}]}`: "Hi the inner one, you have 12",
		`{"rawtext":[{"rawtext":[{"text":"deep"}]},{"selector":"@p"}]}`:                                                                           "deep@p",
		`{"rawtext":`: `{"rawtext":`,
	} {
		if got := s.rawText(text); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}

	// Only a title that comes as an object is read as one.
	object := `{"rawtext":[{"translate":"test.inner"}]}`
	receive(t, s, &packet.SetTitle{ActionType: packet.TitleActionTitleTextObject, Text: object}, &packet.SetTitle{ActionType: packet.TitleActionSetSubtitle, Text: object},
		&packet.SetTitle{ActionType: packet.TitleActionActionbarTextObject, Text: object})
	hud := s.topic(t, "hud")
	if at(t, hud, "title", "text") != "the inner one" || at(t, hud, "title", "subtitle") != object || at(t, hud, "action_bar", "text") != "the inner one" {
		t.Error(at(t, hud, "title"), at(t, hud, "action_bar"))
	}
	for kind, want := range map[byte]string{packet.TextTypeObject: "the inner one", packet.TextTypeSystem: object, packet.TextTypeChat: object} {
		receive(t, s, &packet.Text{TextType: kind, Message: object})
		if got := s.messages[len(s.messages)-1]["message"]; got != want {
			t.Error(kind, got)
		}
	}
}

func TestScoresOfPlayersAndEntities(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	joinPlayer(t, s, 7, "Rider", vec{3, 4, 3}, 0, skinOf(markedSkin(0x604020), nil), flagsOf())
	entry := func(id int64, points int32, kind byte, unique int64) protocol.ScoreboardEntry {
		return protocol.ScoreboardEntry{EntryID: id, ObjectiveName: "kills", Score: points, IdentityType: kind, EntityUniqueID: unique}
	}
	receive(t, s, &packet.AddActor{EntityUniqueID: 30, EntityRuntimeID: 30, EntityType: "minecraft:pig", Position: vec{0, 4, 0}},
		&packet.SetScore{Entries: []protocol.ScoreboardEntry{entry(1, 5, protocol.ScoreboardIdentityPlayer, 7), entry(2, 9, protocol.ScoreboardIdentityEntity, 30), entry(3, 1, protocol.ScoreboardIdentityPlayer, 99)}},
		&packet.SetDisplayObjective{DisplaySlot: "sidebar", ObjectiveName: "kills", DisplayName: "Kills", CriteriaName: "dummy", SortOrder: packet.ScoreboardSortOrderDescending})
	names := func() string {
		var list []string
		for _, l := range at(t, s.topic(t, "hud"), "scoreboard", "sidebar", "lines").([]any) {
			list = append(list, at(t, l, "name").(string))
		}
		return strings.Join(list, ",")
	}
	if got := names(); !strings.HasPrefix(got, "minecraft:pig,Rider,") {
		t.Error(got)
	}
	// An entry can be tied to a player afterwards, and untied again.
	unknown := strings.TrimPrefix(names(), "minecraft:pig,Rider,")
	receive(t, s, &packet.SetScoreboardIdentity{ActionType: packet.ScoreboardIdentityActionRegister, Entries: []protocol.ScoreboardIdentityEntry{{EntryID: 3, EntityUniqueID: protocol.Option(int64(7))}}})
	if got := names(); got != "minecraft:pig,Rider,Rider" {
		t.Error(got)
	}
	receive(t, s, &packet.SetScoreboardIdentity{ActionType: packet.ScoreboardIdentityActionClear, Entries: []protocol.ScoreboardIdentityEntry{{EntryID: 3}}})
	if got := names(); got != "minecraft:pig,Rider,"+unknown {
		t.Error(got)
	}
	receive(t, s, &packet.SetScore{Entries: []protocol.ScoreboardEntry{{EntryID: 2, ObjectiveName: "kills", IdentityType: protocol.ScoreboardIdentityRemove}}})
	if got := names(); got != "Rider,"+unknown {
		t.Error(got)
	}
}

func TestSignsBooksAndMaps(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	pos := protocol.BlockPos{2, 4, 2}
	receive(t, s, &packet.BlockActorData{Position: pos, NBTData: map[string]any{"id": "Sign", "x": pos[0], "y": pos[1], "z": pos[2], "FrontText": map[string]any{"Text": "old", "SignTextColor": int32(-1)}}},
		&packet.OpenSign{Position: pos, FrontSide: true})
	if d := s.topic(t, "dialog"); at(t, d, "kind") != "sign" || at(t, d, "inputs", 0, "value") != "old" {
		t.Error(d)
	}
	if _, err := s.press("", map[string]any{"side": "x"}); err == nil || !strings.Contains(err.Error(), "front and back") {
		t.Error(err)
	}
	if _, err := s.press("", map[string]any{"front": "one\ntwo"}); err != nil {
		t.Fatal(err)
	}
	if p := lastSent[*packet.BlockActorData](t, sent); p.Position != pos || at(t, p.NBTData, "FrontText", "Text") != "one\ntwo" || at(t, p.NBTData, "FrontText", "SignTextColor") != -1. || at(t, p.NBTData, "BackText", "Text") != "" {
		t.Error(p)
	}
	if _, err := s.call(request{Cmd: "signUpdate"}); err == nil || s.topic(t, "dialog") != nil {
		t.Error("the sign is closed", err)
	}

	*sent = nil
	if _, err := s.call(request{Cmd: "editBook", Slot: 3, Pages: []string{"first", "second"}, Title: "Log"}); err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, pk := range *sent {
		if p, ok := pk.(*packet.BookEdit); ok {
			steps = append(steps, strings.TrimSpace(strings.Join([]string{[]string{"replace", "add", "delete", "swap", "sign"}[p.ActionType], p.Text, p.Title}, " ")))
		}
	}
	if got := strings.Join(steps, ","); got != "replace first,replace second,sign  Log" {
		t.Error(got)
	}
	if _, err := s.call(request{Cmd: "editBook", Slot: 50}); err == nil {
		t.Error("slot 50")
	}

	// A map comes in parts, and keeps what it had.
	*sent = nil
	if got, err := s.call(request{Cmd: "map", Map: "77"}); err != nil || at(t, got, "known") != false || lastSent[*packet.MapInfoRequest](t, sent).MapID != 77 {
		t.Error(got, err)
	}
	part := func(x, y, w, h int32, c color.RGBA) *packet.ClientBoundMapItemData {
		pixels := make([]color.RGBA, w*h)
		for i := range pixels {
			pixels[i] = c
		}
		return &packet.ClientBoundMapItemData{MapID: 77, Scale: protocol.Option(byte(1)), Width: protocol.Option(w), Height: protocol.Option(h), XOffset: protocol.Option(x), YOffset: protocol.Option(y), Pixels: protocol.Option(pixels)}
	}
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	receive(t, s, part(0, 0, 128, 64, red), part(32, 32, 64, 64, blue), part(100, 100, 64, 64, red))
	file := filepath.Join(t.TempDir(), "map.png")
	got, err := s.call(request{Cmd: "map", Map: "77", Path: file})
	if err != nil || at(t, got, "filled") != .625 || at(t, got, "updates") != 3. || at(t, got, "path") != file {
		t.Error(got, err)
	}
	if text := strings.Join(s.problemList, "\n"); !strings.Contains(text, "a map update of 64x64 at 100,100") {
		t.Error("a part that does not fit is told:", text)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		x, y    int
		r, b, a uint32
	}{{5, 5, 0xffff, 0, 0xffff}, {40, 40, 0, 0xffff, 0xffff}, {40, 90, 0, 0xffff, 0xffff}, {5, 90, 0, 0, 0}} {
		if r, _, b, a := im.At(c.x, c.y).RGBA(); r != c.r || b != c.b || a != c.a {
			t.Errorf("pixel %d,%d is %x %x %x", c.x, c.y, r, b, a)
		}
	}
}

func TestLocatorBar(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	s.yaw = 0
	empty := s.shot(640, 360)
	id, other := uuid.New(), uuid.New()
	place := func(at vec) protocol.Optional[protocol.WaypointWorldPosition] {
		return protocol.Option(protocol.WaypointWorldPosition{Position: at})
	}
	receive(t, s, &packet.LocatorBar{Waypoints: []protocol.LocatorBarWaypoint{
		{GroupHandle: id, Action: protocol.WaypointActionAdd, Waypoint: protocol.Waypoint{WorldPosition: place(vec{0, 5, 40}), Colour: protocol.Option(int32(0xff2020)), Visible: protocol.Option(true)}},
		{GroupHandle: other, Action: protocol.WaypointActionAdd, Waypoint: protocol.Waypoint{WorldPosition: place(vec{0, 5, -40}), Colour: protocol.Option(int32(0x20ff20))}}}},
		&packet.PlayerLocation{Type: packet.PlayerLocationTypeCoordinates, EntityUniqueID: 9, Position: vec{20, 5, 40}})
	bar := at(t, s.topic(t, "hud"), "locator_bar")
	if at(t, bar, "waypoints", id.String(), "color") != "#ff2020" || at(t, bar, "waypoints", id.String(), "position", 2) != 40. || at(t, bar, "players", "9", 0) != 20. {
		t.Error(bar)
	}
	shown := s.shot(640, 360)
	picture(t, "locator-bar", shown)
	red, green := 0, 0
	for y := range 360 {
		for x := range 640 {
			if c := shown.RGBAAt(x, y); c != empty.RGBAAt(x, y) {
				red += boolInt(c.R > 240 && c.G < 60)
				green += boolInt(c.G > 240 && c.R < 60)
			}
		}
	}
	if red < 40 || green > 0 {
		t.Error("what is ahead is on the bar, what is behind is not:", red, green)
	}
	// An update changes only what it carries.
	receive(t, s, &packet.LocatorBar{Waypoints: []protocol.LocatorBarWaypoint{{GroupHandle: id, Action: protocol.WaypointActionUpdate, Waypoint: protocol.Waypoint{Visible: protocol.Option(false)}},
		{GroupHandle: other, Action: protocol.WaypointActionRemove}}}, &packet.PlayerLocation{Type: packet.PlayerLocationTypeHide, EntityUniqueID: 9})
	bar = at(t, s.topic(t, "hud"), "locator_bar")
	if at(t, bar, "waypoints", id.String(), "visible") != false || at(t, bar, "waypoints", id.String(), "position", 2) != 40. || at(t, bar, "waypoints", other.String()) != nil || at(t, bar, "players", "9") != nil {
		t.Error(bar)
	}
}
