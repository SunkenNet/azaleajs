package bedrock

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type variable struct {
	name  string
	value any
}

// stored sets variables the way a server does, each by its full name.
func stored(root string, list ...variable) packet.Packet {
	pk := &packet.ClientBoundDataStore{}
	for _, v := range list {
		value := protocol.DataStoreValue{}
		switch x := v.value.(type) {
		case string:
			value.ControlType, value.StringValue = protocol.DataStoreControlString, x
		case bool:
			value.ControlType, value.BoolValue = protocol.DataStoreControlBoolean, x
		case int:
			value.ControlType, value.DoubleValue = protocol.DataStoreControlDouble, float64(x)
		case float64:
			value.ControlType, value.DoubleValue = protocol.DataStoreControlDouble, x
		default:
			panic(fmt.Sprintf("%T", x))
		}
		pk.Updates = append(pk.Updates, protocol.DataStoreChangeEntry{ChangeType: protocol.DataStoreChangeTypeChange,
			Change: protocol.DataStoreChange{VariableName: root + v.name, NewValue: value, UpdateCount: 1}})
	}
	return pk
}

// laidOut are the entries of a form, each with its place in the layout.
func laidOut(closeButton bool, entries ...[]variable) []variable {
	out := []variable{{"style_id", "modalForm"}, {"top_close_button_visible", true}, {"layout.length", len(entries)}}
	for i, e := range entries {
		visible := variable{"visible", true}
		for _, v := range e {
			if v.name == "visible" {
				visible = v
				continue
			}
			out = append(out, variable{fmt.Sprintf("layout[%d].%s", i, v.name), v.value})
		}
		out = append(out, variable{fmt.Sprintf("layout[%d].visible", i), visible.value})
	}
	return append(out, variable{"closeButton.button_visible", true}, variable{"closeButton.label", "Close"}, variable{"closeButton.onClick", 0},
		variable{"closeButton.visible", closeButton})
}

func shownScreen(id string, form, instance uint32) packet.Packet {
	return &packet.ClientBoundDataDrivenUIShowScreen{ScreenID: id, FormID: form, DataInstanceID: protocol.Option(instance)}
}

func everyKind() []variable {
	return laidOut(true,
		[]variable{{"header_visible", true}, {"text", "Camp supplies"}},
		[]variable{{"label_visible", true}, {"text.__is_object", true}, {"text", "{\"rawtext\":[{\"translate\":\"test.stock\",\"with\":[\"12\"]}]}\n"}},
		[]variable{{"divider_visible", true}},
		[]variable{{"image_visible", true}, {"image_src", "textures/ui/banner"}, {"image_pack", "test"}, {"image_width", .5}},
		[]variable{{"spacer_visible", true}},
		[]variable{{"button_visible", true}, {"label", "Buy"}, {"onClick", 0}, {"tooltip", "for 3 coins"}},
		[]variable{{"button_visible", true}, {"label.__is_object", true}, {"label", `{"rawtext":[{"text":"Sell"}]}`}, {"onClick", 0}, {"disabled", true}},
		[]variable{{"toggle_visible", true}, {"label", "Gift"}, {"toggled", false}, {"description", "wraps it up"}},
		[]variable{{"slider_visible", true}, {"label", "Amount"}, {"value", 3}, {"minValue", 1}, {"maxValue", 9}, {"step", 2}},
		[]variable{{"items.__is_array", true}, {"items", `[{"value":0.0,"label":"Red"},{"description":"like the sea","value":5.0,"label":"Blue"}]`},
			{"dropdown_visible", true}, {"label", "Colour"}, {"value", 5}},
		[]variable{{"textfield_visible", true}, {"label", "Name"}, {"text", "Alex"}, {"description", "on the label"}},
		[]variable{{"image_visible", true}, {"image_src", "textures/ui/banner.png"}, {"image_pack", "test"}, {"image_width", 20},
			{"image_tooltip", "the shop"}, {"image_onClick", 0}, {"image_clickable", true}})
}

func screenPack() map[string][]byte {
	return map[string][]byte{"texts/en_us.lang": []byte("test.stock=%s in stock\n"), "textures/ui/banner.png": pngBytes(drawn(60, 15, func(x, y int) color.NRGBA {
		if (x/5+y/5)%2 == 0 {
			return color.NRGBA{200, 90, 40, 255}
		}
		return color.NRGBA{240, 200, 120, 255}
	}))}
}

func (s *session) press(button string, values map[string]any) (any, error) {
	r := request{Cmd: "answer", Values: values}
	if button != "" {
		r.Button, _ = json.Marshal(button)
	}
	return s.call(r)
}

// written are the variables that the client changed since the last time.
func written(sent *[]packet.Packet) map[string]any {
	out := map[string]any{}
	for _, pk := range *sent {
		if p, ok := pk.(*packet.ServerBoundDataStore); ok {
			out[p.Update.VariableName] = storeValue(p.Update.Value)
		}
	}
	*sent = nil
	return out
}

func TestEveryKindOfADataDrivenForm(t *testing.T) {
	s, sent := plainsSession(t, screenPack(), nil)
	const root = "minecraft.custom_form_data_7."
	receive(t, s, stored(root, append(everyKind(), variable{"title", "Shop"})...), shownScreen("minecraft:custom_form", 3, 7))
	picture(t, "screen-data-driven", s.shot(960, 540))
	stepTicksScreen(s, 50)
	if len(s.problemList) > 0 {
		t.Error(s.problemList)
	}
	view := s.topic(t, "data_screens")
	var kinds []string
	for i := range 12 {
		kinds = append(kinds, at(t, view, 0, "elements", i, "type").(string))
	}
	if want := strings.Fields("header label divider image spacer button button toggle slider dropdown textfield image"); !slices.Equal(kinds, want) {
		t.Error("kinds", kinds)
	}
	if at(t, view, 0, "title") != "Shop" || at(t, view, 0, "variables") != root || at(t, view, 0, "elements", 12, "part") != "closeButton" {
		t.Error(view)
	}
	dialog := s.topic(t, "dialog")
	same := func(what string, got any, want string) {
		t.Helper()
		if text, _ := json.Marshal(got); string(text) != want {
			t.Errorf("%s: %s, want %s", what, text, want)
		}
	}
	same("body", at(t, dialog, "body"), `["Camp supplies","12 in stock"]`)
	same("toggle", at(t, dialog, "inputs", 0), `{"description":"wraps it up","key":"layout[7]","label":"Gift","part":"layout[7]","type":"toggle","value":false,"variable":"`+root+`layout[7].toggled"}`)
	same("slider", at(t, dialog, "inputs", 1), `{"key":"layout[8]","label":"Amount","max":9,"min":1,"part":"layout[8]","step":2,"type":"slider","value":3,"variable":"`+root+`layout[8].value"}`)
	same("dropdown", at(t, dialog, "inputs", 2), `{"items":[{"label":"Red","value":0},{"description":"like the sea","label":"Blue","value":5}],"key":"layout[9]","label":"Colour","options":["Red","Blue"],"part":"layout[9]","selected":"Blue","type":"dropdown","value":5,"variable":"`+root+`layout[9].value"}`)
	same("text field", at(t, dialog, "inputs", 3), `{"description":"on the label","key":"layout[10]","label":"Name","part":"layout[10]","type":"input","value":"Alex","variable":"`+root+`layout[10].text"}`)
	same("button", at(t, dialog, "buttons", 0), `{"action":"`+root+`layout[5].onClick","button":0,"label":"Buy","part":"layout[5]","tooltip":"for 3 coins"}`)
	same("disabled button", at(t, dialog, "buttons", 1), `{"action":"`+root+`layout[6].onClick","button":1,"disabled":true,"label":"Sell","part":"layout[6]"}`)
	same("image button", at(t, dialog, "buttons", 2, "image"), `{"data":"textures/ui/banner.png","found":true,"pack":"test","type":"path","width":1}`)
	same("close button", at(t, dialog, "buttons", 3), `{"action":"`+root+`closeButton.onClick","button":3,"label":"Close","part":"closeButton"}`)
	same("images", at(t, dialog, "images", 0), `{"data":"textures/ui/banner","found":true,"pack":"test","type":"path","width":0.5}`)

	// Inputs by label or by part, a dropdown by what it shows, each written as the client does.
	*sent = nil
	if _, err := s.press("Buy", map[string]any{"Name": "Sam", "layout[7]": true, "Amount": 6.2, "Colour": "red"}); err != nil {
		t.Fatal(err)
	}
	if got, want := written(sent), (map[string]any{root + "layout[10].text": "Sam", root + "layout[7].toggled": true, root + "layout[8].value": 7., root + "layout[9].value": 0., root + "layout[5].onClick": 1.}); !reflect.DeepEqual(got, want) {
		t.Error("written", got)
	}
	if got, err := s.press("", map[string]any{"Colour": 5.}); err != nil || got.(object)["did"] != "set values" || written(sent)[root+"layout[9].value"] != 5. {
		t.Error("only values", got, err)
	}
	if _, err := s.press("the shop", nil); err != nil || written(sent)[root+"layout[11].image_onClick"] != 1. {
		t.Error("an image to press", err)
	}
	for _, c := range []struct {
		button string
		values map[string]any
		want   string
	}{
		{"Buy", map[string]any{"Colour": 1.}, `"Colour" has no item 1, there are: 0 "Red", 5 "Blue"`},
		{"Buy", map[string]any{"Amount": 11.}, `"Amount" takes a number from 1 to 9`},
		{"Buy", map[string]any{"Name": 4.}, `"Name" takes a text`},
		{"Buy", map[string]any{"Gift": true, "Size": 4.}, `no input "Size", there are: layout[7] "Gift", layout[8] "Amount"`},
		{"Steal", map[string]any{"Name": "x"}, `no button Steal, there are: 0 "Buy", 1 "Sell", 2 "the shop", 3 "Close"`},
	} {
		if _, err := s.press(c.button, c.values); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.values, err, c.want)
		}
	}
	if got := written(sent); len(got) > 0 {
		t.Error("something was sent before a mistake was seen", got)
	}

	// What the server changes later shows at once.
	receive(t, s, stored(root, variable{"layout[9].value", 0}, variable{"title", "Shop 2"}))
	if d := s.topic(t, "dialog"); at(t, d, "title") != "Shop 2" || at(t, d, "inputs", 2, "selected") != "Red" {
		t.Error(d)
	}
	if got, err := s.press("Close", nil); err != nil || got.(object)["did"] != "pressed Close" {
		t.Error(got, err)
	}
	if r := lastSent[*packet.ServerBoundDataDrivenScreenClosed](t, sent); r.FormID != 3 || r.CloseReason != packet.DataDrivenScreenCloseReasonClientCanceled {
		t.Error(r)
	}
	if written(sent)[root+"closeButton.onClick"] != 1. || s.topic(t, "dialog") != nil {
		t.Error("the close button counts a click and closes the screen")
	}
}

func TestDisabledAndHiddenControlsAreOutOfReach(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	const root = "minecraft.custom_form_data_9."
	off, hidden := variable{"disabled", true}, variable{"visible", false}
	receive(t, s, stored(root, append(laidOut(false,
		[]variable{{"button_visible", true}, {"label", "Off"}, {"onClick", 0}, off},
		[]variable{{"button_visible", true}, {"label", "Gone"}, {"onClick", 0}, hidden},
		[]variable{{"button_visible", true}, {"label", "Twice"}, {"onClick", 0}, hidden},
		[]variable{{"button_visible", true}, {"label", "Twice"}, {"onClick", 0}, {"disabled", false}},
		[]variable{{"textfield_visible", true}, {"label", "Fixed"}, {"text", "a"}, off},
		[]variable{{"toggle_visible", true}, {"label", "Secret"}, {"toggled", false}, hidden},
		[]variable{{"image_visible", true}, {"image_src", "textures/ui/map"}, {"image_pack", "vanilla"}, {"image_width", 1}, {"image_onClick", 0}, {"image_clickable", false}}),
		variable{"title", "Locked"})...), shownScreen("minecraft:custom_form", 4, 9))
	*sent = nil
	picture(t, "screen-data-disabled", s.shot(640, 360))
	for _, c := range []struct {
		button any
		values map[string]any
		want   string
	}{
		{"Off", nil, `layout[0] "Off" is disabled, so a player cannot use it`}, {0., nil, "is disabled"}, {"layout[0]", nil, "is disabled"},
		{"Gone", nil, `layout[1] "Gone" is not visible, so a player cannot use it`}, {"Close", nil, `closeButton "Close" is not visible`},
		{2., nil, `no button 2, there are: 0 "Off", 1 "Twice"`}, {"textures/ui/map", nil, "no button"},
		{"Twice", map[string]any{"Fixed": "b"}, `layout[4] "Fixed" is disabled`}, {nil, map[string]any{"Secret": true}, `layout[5] "Secret" is not visible`},
	} {
		r := request{Cmd: "answer", Values: c.values}
		r.Button, _ = json.Marshal(c.button)
		if _, err := s.call(r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v %v: %v, want %q", c.button, c.values, err, c.want)
		}
	}
	if got := written(sent); len(got) > 0 {
		t.Error("the server was told of", got)
	}
	// Of two with one label the one that can be pressed is meant.
	if _, err := s.press("Twice", nil); err != nil || written(sent)[root+"layout[3].onClick"] != 1. {
		t.Error(err)
	}
	if d := s.topic(t, "dialog"); at(t, d, "buttons", 0, "disabled") != true || len(at(t, d, "buttons").([]any)) != 2 || len(at(t, d, "inputs").([]any)) != 1 {
		t.Error(d)
	}
	// A script that tests a server can still write what no client would.
	if _, err := s.call(request{Cmd: "setData", Values: map[string]any{root + "layout[0].onClick": 1.}}); err != nil || written(sent)[root+"layout[0].onClick"] != 1. {
		t.Error(err)
	}
}

func TestMessageBoxAndScreensBesideEachOther(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	box := []variable{{"title", "Leave?"}, {"style_id", "modalForm"}, {"body", "Your camp stays."}, {"is_horizontal", false}, {"is_vertical", true},
		{"button1.label", "Yes"}, {"button1.tooltip", "back to town"}, {"button1.onClick", 0}, {"button1.visible", true}, {"button2.label", "No"}, {"button2.onClick", 0}, {"button2.visible", true},
		{"button3.label", ""}, {"button3.onClick", 0}, {"button3.visible", false}}
	receive(t, s, stored("minecraft.custom_form_data_1.", append(laidOut(false, []variable{{"label_visible", true}, {"text", "under"}}), variable{"title", "First"})...),
		shownScreen("minecraft:custom_form", 1, 1), stored("minecraft.message_box_data_12.", box...), shownScreen("minecraft:message_box", 2, 12))
	picture(t, "screen-message-box", s.shot(640, 360))
	stepTicksScreen(s, 50)
	if len(s.problemList) > 0 {
		t.Error(s.problemList)
	}
	screens, d := s.topic(t, "data_screens"), s.topic(t, "dialog")
	if at(t, screens, 0, "title") != "First" || at(t, screens, 1, "title") != "Leave?" || len(at(t, screens, 0, "elements").([]any)) != 2 {
		t.Error("each screen has its own variables", screens)
	}
	if at(t, d, "body", 0) != "Your camp stays." || at(t, d, "buttons", 0, "label") != "Yes" || len(at(t, d, "buttons").([]any)) != 2 {
		t.Error(d)
	}
	*sent = nil
	if _, err := s.press("No", nil); err != nil {
		t.Fatal(err)
	}
	if r := lastSent[*packet.ServerBoundDataDrivenScreenClosed](t, sent); r.FormID != 2 || r.CloseReason != packet.DataDrivenScreenCloseReasonClientCanceled {
		t.Error("a button of a message box closes it", r)
	}
	if got := written(sent); len(got) != 1 || got["minecraft.message_box_data_12.button2.onClick"] != 1. {
		t.Error(got)
	}
	if d := s.topic(t, "dialog"); at(t, d, "title") != "First" {
		t.Error("the screen below is in front again", d)
	}
	receive(t, s, &packet.ClientBoundDataDrivenUICloseScreen{FormID: protocol.Option(uint32(1))})
	if r := lastSent[*packet.ServerBoundDataDrivenScreenClosed](t, sent); r.FormID != 1 || r.CloseReason != packet.DataDrivenScreenCloseReasonProgrammaticClose {
		t.Error(r)
	}
	for _, root := range []string{"minecraft.custom_form_data_1", "minecraft.message_box_data_12"} {
		receive(t, s, &packet.ClientBoundDataStore{Updates: []protocol.DataStoreChangeEntry{{ChangeType: protocol.DataStoreChangeTypeRemoval, Removal: protocol.DataStoreRemoval{VariableName: root}}}})
	}
	if n := len(s.screen.store); n != 0 || s.screen.storeBytes != 0 {
		t.Error("the store still has", n, s.screen.storeBytes)
	}
}

func TestScreensSayWhatCannotBeRead(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	receive(t, s, stored("minecraft.custom_form_data_5.", append(laidOut(false,
		[]variable{{"label", "No kind"}, {"onClick", 0}},
		[]variable{{"multi_button_row_visible", true}},
		[]variable{{"dropdown_visible", true}, {"label", "Loose"}, {"value", 0}, {"items", `[{"value":0,"label":"a"}]`}},
		[]variable{{"slider_visible", true}, {"label", "Short"}, {"value", 1}, {"minValue", 0}, {"maxValue", 2}},
		[]variable{{"image_visible", true}, {"image_src", "textures/items/apple"}, {"image_pack", "vanilla"}, {"image_width", 1}},
		[]variable{{"toggle_visible", true}, {"label", "Text"}, {"toggled", "yes"}}),
		variable{"layout[6].label_visible", true}, variable{"layout[6].text", "late"}, variable{"layout[6].visible", true})...),
		shownScreen("minecraft:custom_form", 1, 5), shownScreen("minecraft:custom_form", 2, 6))
	s.shot(320, 180)
	stepTicksScreen(s, 50)
	got := strings.Join(s.problemList, "\n")
	for _, want := range []string{
		"form 1: layout[0] says by no variable that ends in _visible what it is",
		"form 1: layout[1] is a multi_button_row, which this client does not know",
		"form 1: layout[2] is a dropdown whose items are a text, as items.__is_array is not true",
		"form 1: layout[3] is a slider without step",
		"form 1: layout[4] is an image of the game's own, textures/items/apple, which this client does not have",
		"form 1: layout[5] is a toggle whose toggled is a text",
		"form 1: layout[6] is behind layout.length, which is 6",
		"form 2: the data store has no variable that starts with minecraft.custom_form_data_6., so the screen is empty",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no word of %q in\n%s", want, got)
		}
	}
}

// stepTicksScreen lets only the time of the screens go on.
func stepTicksScreen(s *session, n int) {
	for range n {
		s.tick++
		s.stepScreen()
	}
}

func TestHostileScreens(t *testing.T) {
	first, rounds := fuzzRounds(200)
	fields := strings.Fields(`header_visible label_visible divider_visible button_visible toggle_visible slider_visible dropdown_visible textfield_visible image_visible other_visible
		visible disabled label label.__is_object text text.__is_object onClick toggled value minValue maxValue step items items.__is_array description image_src image_width image_onClick image_clickable`)
	own := strings.Fields("title title.__is_object layout.length body is_horizontal top_close_button_visible style_id")
	s, sent := plainsSession(t, screenPack(), nil)
	for seed := first; seed < first+rounds; seed++ {
		h := hostile{rand.New(rand.NewPCG(uint64(seed), 11))}
		value := func() any {
			switch h.IntN(5) {
			case 0:
				return h.text()
			case 1:
				return h.float()
			case 2:
				return []string{`[{"value":1,"label":"a"},{"value":1e308,"label":{"rawtext":[{"text":"b"}]}}]`, `[{"label":"x"}]`, `[null,5]`, "textures/ui/banner"}[h.IntN(4)]
			}
			return h.IntN(3) > 0
		}
		id, root := "minecraft:custom_form", "minecraft.custom_form_data_3."
		if h.IntN(3) == 0 {
			id, root = messageBox, "minecraft.message_box_data_3."
		}
		var list []variable
		for range h.IntN(60) {
			part := []string{"layout[0]", "layout[1]", "layout[2]", "layout[999999]", "closeButton", "button1", "button2"}[h.IntN(7)]
			name := part + "." + fields[h.IntN(len(fields))]
			if h.IntN(6) == 0 {
				name = own[h.IntN(len(own))]
			}
			list = append(list, variable{name, value()})
		}
		receive(t, s, &packet.ClientBoundDataStore{Updates: []protocol.DataStoreChangeEntry{{ChangeType: protocol.DataStoreChangeTypeRemoval, Removal: protocol.DataStoreRemoval{VariableName: strings.TrimSuffix(root, ".")}}}},
			stored(root, list...), shownScreen(id, 1, 3))
		stepTicksScreen(s, 1)
		for _, topic := range []string{"data_screens", "dialog", "data_store"} {
			if _, err := encode(s.topic(t, topic)); err != nil {
				t.Fatalf("seed %d, %s: %v", seed, topic, err)
			}
		}
		if seed%8 == 0 {
			s.renderView(320, 180, defaults, true)
		}
		for range 6 {
			r := request{Cmd: "answer", Values: map[string]any{[]string{"", "layout[0]", "layout[1]", "x"}[h.IntN(4)]: value()}}
			r.Button, _ = json.Marshal([]any{nil, 0, 1, "layout[1]", "", -1, "closeButton"}[h.IntN(7)])
			_, _ = s.call(r)
		}
		*sent = nil
	}
}
