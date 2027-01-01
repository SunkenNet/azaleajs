package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// plainsSession is a player on a small meadow.
func plainsSession(t testing.TB, files map[string][]byte, setup func(*minecraft.GameData)) (*session, *[]packet.Packet) {
	t.Helper()
	s, sent := joinedSession(t, files, setup)
	land(s, 2)
	fillBlocks(t, s, [3]int{-20, 3, -20}, [3]int{20, 3, 20}, "minecraft:grass_block", nil)
	s.pos = vec{.5, 4 + eyeHeight, .5}
	stepTicks(s, 1)
	*sent = nil
	return s, sent
}

func (s *session) shot(w, h int) *image.RGBA {
	im, _ := s.renderView(w, h, defaults, true)
	return im
}

func receive(t testing.TB, s *session, list ...packet.Packet) {
	t.Helper()
	for _, pk := range list {
		if err := s.receive(pk); err != nil {
			t.Fatal(err)
		}
	}
}

// at reads a value of a state by its path.
func at(t testing.TB, v any, path ...any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range path {
		switch x := out.(type) {
		case map[string]any:
			key, _ := p.(string)
			out = x[key]
		case []any:
			i, _ := p.(int)
			if i >= len(x) {
				t.Fatalf("%v of %v has %d entries", p, path, len(x))
			}
			out = x[i]
		default:
			t.Fatalf("%v: no %v in %v", path, p, x)
		}
	}
	return out
}

func TestHudTitlesBossBarsScoreboardAndToasts(t *testing.T) {
	s, _ := plainsSession(t, map[string][]byte{"texts/en_us.lang": []byte("test.welcome=Welcome, %s!\ntest.score=Score of %1$s\t# comment\n")}, nil)
	board := func(slot, name, title string, order int32) packet.Packet {
		return &packet.SetDisplayObjective{DisplaySlot: slot, ObjectiveName: name, DisplayName: title, CriteriaName: "dummy", SortOrder: order}
	}
	receive(t, s,
		&packet.SetTitle{ActionType: packet.TitleActionSetDurations, FadeInDuration: 10, RemainDuration: 40, FadeOutDuration: 20},
		&packet.SetTitle{ActionType: packet.TitleActionSetSubtitle, Text: "§7and a smaller line"},
		&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "§6Round §lone"},
		&packet.SetTitle{ActionType: packet.TitleActionSetActionBar, Text: "§aaction bar"},
		&packet.BossEvent{BossEntityUniqueID: 50, EventType: packet.BossEventShow, BossBarTitle: "Dragon", HealthPercentage: .7, Colour: packet.BossEventColourPurple, Overlay: 2},
		&packet.BossEvent{BossEntityUniqueID: 51, EventType: packet.BossEventShow, BossBarTitle: "Second", HealthPercentage: 1, Colour: packet.BossEventColourRed},
		&packet.BossEvent{BossEntityUniqueID: 51, EventType: packet.BossEventHealthPercentage, HealthPercentage: .25},
		board("sidebar", "coins", "§eCoins", packet.ScoreboardSortOrderDescending), board("list", "coins", "Coins", 0),
		&packet.SetScore{Entries: []protocol.ScoreboardEntry{
			{EntryID: 1, ObjectiveName: "coins", Score: 12, IdentityType: protocol.ScoreboardIdentityFakePlayer, DisplayName: "§bFirst line"},
			{EntryID: 2, ObjectiveName: "coins", Score: 30, IdentityType: protocol.ScoreboardIdentityPlayer, EntityUniqueID: 4},
			{EntryID: 3, ObjectiveName: "coins", Score: 7, IdentityType: protocol.ScoreboardIdentityFakePlayer, DisplayName: "Gone"}}},
		&packet.SetScore{Entries: []protocol.ScoreboardEntry{{EntryID: 3, ObjectiveName: "coins", IdentityType: protocol.ScoreboardIdentityRemove}}},
		&packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionAdd, UUID: uuid.New(), EntityUniqueID: 4, Username: "Alice"}}},
		&packet.ToastRequest{Title: "Achievement", Message: "You opened a door"},
		&packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: "%test.welcome", Parameters: []string{"Bob"}},
		&packet.Text{TextType: packet.TextTypeChat, SourceName: "Alice", Message: "hello §cred"},
		&packet.Text{TextType: packet.TextTypeObject, Message: `{"rawtext":[{"translate":"test.score","with":["Bob"]},{"text":": "},{"score":{"name":"Alice","objective":"coins"}}]}`},
		&packet.Text{TextType: packet.TextTypeTip, Message: "a tip"},
		&packet.UpdateAttributes{EntityRuntimeID: ownID, Attributes: []protocol.Attribute{{AttributeValue: protocol.AttributeValue{Name: "minecraft:health", Value: 13, Max: 20}},
			{AttributeValue: protocol.AttributeValue{Name: "minecraft:player.hunger", Value: 8, Max: 20}}, {AttributeValue: protocol.AttributeValue{Name: "minecraft:player.level", Value: 5, Max: 100}},
			{AttributeValue: protocol.AttributeValue{Name: "minecraft:player.experience", Value: .4, Max: 1}}}},
		&packet.MobEffect{EntityRuntimeID: ownID, Operation: packet.MobEffectAdd, EffectType: packet.EffectSpeed, Amplifier: 1, Duration: 600},
		&packet.SetHud{Elements: []int32{packet.HudElementCrosshair}, Visibility: packet.HudVisibilityHide},
	)
	stepTicks(s, 15)
	s.stepScreen()
	picture(t, "screen-hud", s.shot(960, 540))
	hud := s.state()["hud"]
	for _, c := range []struct {
		want any
		path []any
	}{
		{"§6Round §lone", []any{"title", "text"}}, {"§7and a smaller line", []any{"title", "subtitle"}}, {40., []any{"title", "stay"}}, {true, []any{"title", "visible"}},
		{"§aaction bar", []any{"action_bar", "text"}}, {true, []any{"action_bar", "visible"}}, {"a tip", []any{"tip", "text"}},
		{"Dragon", []any{"boss_bars", 0, "title"}}, {"purple", []any{"boss_bars", 0, "color"}}, {"notched_10", []any{"boss_bars", 0, "overlay"}}, {.25, []any{"boss_bars", 1, "progress"}},
		{"§eCoins", []any{"scoreboard", "sidebar", "title"}}, {"Alice", []any{"scoreboard", "sidebar", "lines", 0, "name"}}, {30., []any{"scoreboard", "sidebar", "lines", 0, "score"}},
		{"§bFirst line", []any{"scoreboard", "sidebar", "lines", 1, "name"}}, {"coins", []any{"scoreboard", "list", "objective"}},
		{"Achievement", []any{"toasts", 0, "title"}}, {13., []any{"health"}}, {8., []any{"food"}}, {5., []any{"experience", "level"}},
		{"speed", []any{"effects", 0, "name"}}, {"crosshair", []any{"hidden", 0}},
	} {
		if got := at(t, hud, c.path...); got != c.want {
			t.Errorf("%v is %v, want %v", c.path, got, c.want)
		}
	}
	if n := len(at(t, hud, "scoreboard", "sidebar", "lines").([]any)); n != 2 {
		t.Error("the third entry is gone", n)
	}
	var said []string
	for _, m := range s.messages {
		said = append(said, m["message"].(string))
	}
	if got := strings.Join(said, "|"); got != "Welcome, Bob!|hello §cred|Score of Bob: 30" {
		t.Error(got)
	}
	// Everything ends with its time.
	stepTicks(s, 75)
	hud = s.state()["hud"]
	if at(t, hud, "title", "visible") != false || at(t, hud, "action_bar", "visible") != false {
		t.Error("the title is over")
	}
	receive(t, s, &packet.BossEvent{BossEntityUniqueID: 50, EventType: packet.BossEventHide}, &packet.RemoveObjective{ObjectiveName: "coins"},
		&packet.SetHud{Elements: []int32{packet.HudElementCrosshair}, Visibility: packet.HudVisibilityReset})
	hud = s.state()["hud"]
	if len(at(t, hud, "boss_bars").([]any)) != 1 || len(at(t, hud, "scoreboard").(map[string]any)) != 0 || len(at(t, hud, "hidden").([]any)) != 0 {
		t.Error("what the server took away", hud)
	}
}

func lastSent[T packet.Packet](t testing.TB, sent *[]packet.Packet) T {
	t.Helper()
	for i := len(*sent) - 1; i >= 0; i-- {
		if pk, ok := (*sent)[i].(T); ok {
			return pk
		}
	}
	var none T
	t.Fatalf("no %T among %d packets", none, len(*sent))
	return none
}

func TestFormsAreShownAndAnswered(t *testing.T) {
	icon := pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return opaque(uint32(x*16)<<16 | uint32(y*16)<<8 | 128) }))
	s, sent := plainsSession(t, map[string][]byte{"textures/ui/icon.png": icon}, nil)
	receive(t, s, &packet.ModalFormRequest{FormID: 7, FormData: []byte(`{"type":"form","title":"Travel","content":"Where do you want to go? This text is long enough that it needs a second line in the panel.",
		"elements":[{"type":"header","text":"Near"},{"type":"button","text":"§2Village","image":{"type":"path","data":"textures/ui/icon"}},{"type":"divider"},{"type":"label","text":"Far away"},{"type":"button","text":"Nether"},{"type":"button","text":"End"}]}`)})
	picture(t, "screen-form-buttons", s.shot(960, 540))
	f := s.state()["form"]
	if at(t, f, "type") != "form" || at(t, f, "title") != "Travel" || at(t, f, "buttons", 0, "text") != "§2Village" || at(t, f, "buttons", 0, "image", "data") != "textures/ui/icon" {
		t.Error(f)
	}
	dialog, _ := s.call(request{Cmd: "bedrockState", Topics: []string{"dialog"}})
	if at(t, dialog, "dialog", "kind") != "form" || at(t, dialog, "dialog", "buttons", 2, "label") != "End" || at(t, dialog, "dialog", "body", 1) != "Near" {
		t.Error(dialog)
	}
	if _, err := s.call(request{Cmd: "answer", Button: json.RawMessage(`"Moon"`)}); err == nil || !strings.Contains(err.Error(), `1 "Nether"`) {
		t.Error("an unknown button names those there are:", err)
	}
	got, err := s.call(request{Cmd: "answer", Button: json.RawMessage(`"village"`)})
	if err != nil || at(t, got, "sent") != "0" {
		t.Fatal(got, err)
	}
	if r := lastSent[*packet.ModalFormResponse](t, sent); r.FormID != 7 || string(optional(r.ResponseData)) != "0" {
		t.Error(r)
	}

	receive(t, s, &packet.ModalFormRequest{FormID: 8, FormData: []byte(`{"type":"custom_form","title":"Settings","content":[{"type":"label","text":"Choose well"},{"type":"input","text":"Name","placeholder":"your name","default":""},
		{"type":"toggle","text":"Music","default":true},{"type":"slider","text":"Volume","min":0,"max":10,"step":2,"default":4},{"type":"dropdown","text":"Team","options":["Red","Blue"],"default":1},
		{"type":"step_slider","text":"Size","steps":["small","large"],"default":0}],"submit":"Save"}`)})
	picture(t, "screen-form-custom", s.shot(960, 540))
	if _, err := s.call(request{Cmd: "answer", Values: map[string]any{"Volume": 11.}}); err == nil || !strings.Contains(err.Error(), "from 0 to 10") {
		t.Error("a value out of range:", err)
	}
	if _, err = s.call(request{Cmd: "answer", Values: map[string]any{"Name": "Steve", "2": false, "volume": 7., "Team": "red"}}); err != nil {
		t.Fatal(err)
	}
	if r := lastSent[*packet.ModalFormResponse](t, sent); string(optional(r.ResponseData)) != `[null,"Steve",false,8,0,0]` {
		t.Error(string(optional(r.ResponseData)))
	}

	// A form over a form: closing the one in front shows the other again.
	modal := func(id uint32) packet.Packet {
		return &packet.ModalFormRequest{FormID: id, FormData: []byte(fmt.Sprintf(`{"type":"modal","title":"Question %d","content":"Are you sure?","button1":"Yes","button2":"No"}`, id))}
	}
	receive(t, s, modal(9), modal(10))
	picture(t, "screen-form-modal", s.shot(960, 540))
	if at(t, s.state(), "form", "id") != 10. || at(t, s.state(), "hud", "forms_open") != 2. {
		t.Error("the newer form is in front")
	}
	if _, err := s.call(request{Cmd: "answer", Button: json.RawMessage(`"no"`)}); err != nil {
		t.Fatal(err)
	}
	if r := lastSent[*packet.ModalFormResponse](t, sent); r.FormID != 10 || string(optional(r.ResponseData)) != "false" {
		t.Error(r)
	}
	if at(t, s.state(), "form", "id") != 9. {
		t.Error("the older form is back")
	}
	s.call(request{Cmd: "closeDialog", Busy: true})
	if r := lastSent[*packet.ModalFormResponse](t, sent); r.FormID != 9 || optional(r.CancelReason) != packet.ModalFormCancelReasonUserBusy {
		t.Error("busy", r)
	}
	receive(t, s, modal(11), &packet.ClientBoundCloseForm{})
	if s.screen.form != nil {
		t.Error("the server closed the form")
	}
	receive(t, s, &packet.ServerSettingsResponse{FormID: 20, FormData: []byte(`{"type":"custom_form","title":"Server","icon":{"type":"path","data":"textures/ui/icon"},"content":[{"type":"toggle","text":"On"}]}`)})
	if at(t, s.topic(t, "settings_form"), "title") != "Server" || at(t, s.topic(t, "dialog"), "settings") != true {
		t.Error("the settings form")
	}
}

func optional[T any](v protocol.Optional[T]) T {
	x, _ := v.Value()
	return x
}

func (s *session) topic(t testing.TB, name string) any {
	t.Helper()
	out, err := s.call(request{Cmd: "bedrockState", Topics: []string{name}})
	if err != nil {
		t.Fatal(err)
	}
	return out.(object)[name]
}

func TestNPCDialogue(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	s.receive(&packet.AddActor{EntityUniqueID: 33, EntityRuntimeID: 34, EntityType: "minecraft:npc", Position: vec{2, 4, 3}})
	receive(t, s, &packet.NPCDialogue{EntityUniqueID: 33, ActionType: packet.NPCDialogueActionOpen, Dialogue: "Good day! Would you like to buy something?", SceneName: "shop", NPCName: "Merchant",
		ActionJSON: `[{"button_name":"Hello","data":[],"mode":2,"text":"/open","type":1},{"button_name":"Buy","data":[{"cmd_line":"buy","cmd_ver":1}],"mode":0,"text":"/buy","type":1},{"button_name":"Leave","mode":0,"text":"","type":1}]`})
	picture(t, "screen-npc-dialogue", s.shot(960, 540))
	npc := s.topic(t, "npc")
	if at(t, npc, "name") != "Merchant" || at(t, npc, "buttons", 1) != "Leave" || at(t, npc, "scene") != "shop" {
		t.Error(npc)
	}
	if _, err := s.call(request{Cmd: "answer", Button: json.RawMessage(`0`)}); err != nil {
		t.Fatal(err)
	}
	var requests []*packet.NPCRequest
	for _, pk := range *sent {
		if r, ok := pk.(*packet.NPCRequest); ok {
			requests = append(requests, r)
		}
	}
	if len(requests) != 3 || requests[0].RequestType != packet.NPCRequestActionExecuteOpeningCommands || requests[1].RequestType != packet.NPCRequestActionExecuteAction ||
		requests[1].ActionType != 1 || requests[1].EntityRuntimeID != 34 || requests[2].RequestType != packet.NPCRequestActionExecuteClosingCommands {
		t.Error("the opening commands, the button and the closing commands", requests)
	}
	if s.screen.dialogue != nil {
		t.Error("still open")
	}
}

func TestDataDrivenScreens(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	value := func(v any) protocol.DataStoreValue {
		switch x := v.(type) {
		case string:
			return protocol.DataStoreValue{ControlType: protocol.DataStoreControlString, StringValue: x}
		case bool:
			return protocol.DataStoreValue{ControlType: protocol.DataStoreControlBoolean, BoolValue: x}
		}
		return protocol.DataStoreValue{ControlType: protocol.DataStoreControlDouble, DoubleValue: v.(float64)}
	}
	set := func(name string, v any) protocol.DataStoreChangeEntry {
		return protocol.DataStoreChangeEntry{ChangeType: protocol.DataStoreChangeTypeUpdate, Update: protocol.DataStoreUpdate{VariableName: name, Value: value(v), UpdateCount: 1}}
	}
	receive(t, s, &packet.ClientBoundDataStore{Updates: []protocol.DataStoreChangeEntry{
		set("custom_form_data.title", "Shop"), set("custom_form_data.layout[0].label_visible", true), set("custom_form_data.layout[0].text", "Welcome"),
		set("custom_form_data.layout[1].toggle_visible", true), set("custom_form_data.layout[1].label", "Gift"), set("custom_form_data.layout[1].toggled", false),
		set("custom_form_data.layout[2].button_visible", true), set("custom_form_data.layout[2].label", "Buy"), set("custom_form_data.layout[2].onClick", 0.),
		set("custom_form_data.closeButton.label", "Close"), set("custom_form_data.closeButton.onClick", 0.)}},
		&packet.ClientBoundDataDrivenUIShowScreen{ScreenID: "minecraft:custom_form", FormID: 3, DataInstanceID: protocol.Option(uint32(1))})
	picture(t, "screen-data-driven", s.shot(960, 540))
	screens := s.topic(t, "data_screens")
	if at(t, screens, 0, "screen") != "minecraft:custom_form" || at(t, screens, 0, "title") != "Shop" || at(t, screens, 0, "elements", 2, "text") != "Buy" {
		t.Error(screens)
	}
	if got := s.state()["screens"].([]string); got[len(got)-1] != "minecraft:custom_form" {
		t.Error(got)
	}
	if _, err := s.call(request{Cmd: "answer", Values: map[string]any{"Gift": true}, Button: json.RawMessage(`"Buy"`)}); err != nil {
		t.Fatal(err)
	}
	var updates []protocol.DataStoreUpdate
	for _, pk := range *sent {
		if p, ok := pk.(*packet.ServerBoundDataStore); ok {
			updates = append(updates, p.Update)
		}
	}
	if len(updates) != 2 || updates[0].VariableName != "custom_form_data.layout[1].toggled" || !updates[0].Value.BoolValue ||
		updates[1].VariableName != "custom_form_data.layout[2].onClick" || updates[1].Value.DoubleValue != 1 {
		t.Error(updates)
	}
	receive(t, s, &packet.ClientBoundDataDrivenUICloseScreen{FormID: protocol.Option(uint32(3))})
	if r := lastSent[*packet.ServerBoundDataDrivenScreenClosed](t, sent); r.FormID != 3 || r.CloseReason != packet.DataDrivenScreenCloseReasonProgrammaticClose {
		t.Error(r)
	}
	receive(t, s, &packet.ClientBoundDataStore{Updates: []protocol.DataStoreChangeEntry{{ChangeType: protocol.DataStoreChangeTypeRemoval, Removal: protocol.DataStoreRemoval{VariableName: "custom_form_data"}}}})
	if n := len(s.screen.store); n != 0 {
		t.Error("the store still has", n)
	}
}

func TestInputLocksStopThePlayer(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	for range 10 {
		s.step()
	}
	walk := func() float32 {
		from := s.pos
		s.call(request{Cmd: "input", Move: &struct{ Forward, Strafe float32 }{1, 0}})
		for range 10 {
			s.step()
		}
		return s.pos.Sub(from).Len()
	}
	if d := walk(); d < 1 {
		t.Fatal("the player does not walk", d)
	}
	receive(t, s, &packet.UpdateClientInputLocks{Locks: packet.ClientInputLockMovement | packet.ClientInputLockCamera})
	if d := walk(); d > .01 {
		t.Error("a locked player walked", d)
	}
	yaw := s.yaw
	s.call(request{Cmd: "input", Look: &struct{ Yaw, Pitch float32 }{yaw + 90, 0}})
	if s.yaw != yaw {
		t.Error("a locked camera turned")
	}
	if got := at(t, s.state(), "hud", "input_locks", 0); got != "camera" {
		t.Error(got)
	}
	receive(t, s, &packet.UpdateClientInputLocks{})
	if d := walk(); d < 1 {
		t.Error("free again", d)
	}
}
