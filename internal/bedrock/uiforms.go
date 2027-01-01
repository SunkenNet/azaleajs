package bedrock

import (
	"fmt"
	"math"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
)

// Forms of the server and what an NPC says, as the client's files lay them out.

// formScreen opens the screen of a form. A question is the client's own popup.
func (s *session) formScreen(f *form) *openScreen {
	if f.Problem != "" {
		return nil
	}
	id := map[string]string{"form": "long_form", "custom_form": "custom_form"}[f.Type]
	return s.openUI("server_form.third_party_server_screen", f, nil, func(m *uiModel) {
		given := map[string]any{"#title_text": f.Title, "#form_text": f.Content, "#submit_text": cmpOr(f.Submit, s.label("gui.submit")), "#submit_button_visible": true,
			"#custom_form_length": formKinds(f), "#form_button_contents": formKinds(f), "#modal_title_text": f.Title, "#modal_label_text": f.Content, "#tts_enabled": false}
		m.globals = given
		if f.Type == "modal" {
			given["#modal_left_button_text"], given["#modal_rightcancel_button_text"] = f.Buttons[0].Text, f.Buttons[1].Text
			m.products = map[string][]jsonui.Product{"popup_dialog_factory": {{Key: "modal", ID: "modal_dialog_popup", Bag: given, Vars: map[string]any{"$two_buttons_visible": true}}}}
			return
		}
		m.products = map[string][]jsonui.Product{"server_form_factory": {{Key: fmt.Sprint(f.ID), ID: id, Bag: given}}}
		m.collections = map[string]func(int, string) (any, bool){
			"form_buttons": func(i int, name string) (any, bool) { return f.buttonBinding(i, name) },
			"custom_form":  func(i int, name string) (any, bool) { return f.inputBinding(i, name) },
		}
		m.within = map[string]func(map[string]int, int, string) (any, bool){"custom_dropdown": f.optionBinding}
	})
}

// label is one of the game's own texts, or its key where no file has it.
func (s *session) label(key string) string {
	if v, ok := s.lookup(key); ok {
		return v
	}
	return key
}

// formKinds are the kinds of a form's parts, for which a factory has controls.
func formKinds(f *form) []any {
	out := make([]any, len(f.Elements))
	for i, e := range f.Elements {
		out[i] = e.Type
	}
	return out
}

func (f *form) buttonBinding(i int, name string) (any, bool) {
	if i >= len(f.Elements) {
		return nil, false
	}
	e := &f.Elements[i]
	switch name {
	case "#form_button_text":
		return e.Text, true
	case "#form_button_texture", "#form_button_texture_file_system":
		if e.Button == nil || f.Buttons[*e.Button].Image == nil {
			return "", true
		}
		im := f.Buttons[*e.Button].Image
		if name == "#form_button_texture_file_system" {
			return "InUserPackage", true
		}
		if im.Type == "url" {
			// This client fetches nothing, so it stays at loading.
			return "loading", true
		}
		return im.Data, true
	}
	return nil, false
}

func (f *form) inputBinding(i int, name string) (any, bool) {
	if i >= len(f.Elements) {
		return nil, false
	}
	e := &f.Elements[i]
	share := func() (float64, float64) {
		switch v := e.Value.(type) {
		case float64:
			if e.Max > e.Min {
				return (v - e.Min) / (e.Max - e.Min), math.Round((e.Max-e.Min)/e.Step) + 1
			}
		case int:
			return float64(v) / math.Max(1, float64(len(e.Options)-1)), float64(len(e.Options))
		}
		return 0, 1
	}
	chosen := ""
	if at, ok := e.Value.(int); ok && at >= 0 && at < len(e.Options) {
		chosen = e.Options[at]
	}
	switch name {
	case "#custom_text":
		return e.Text, true
	case "#custom_tooltip_text":
		return e.Tooltip, true
	case "#default_visibility", "#custom_toggle_enabled", "#custom_slider_enabled", "#custom_input_enabled", "#custom_dropdown_enabled":
		return true, true
	case "#custom_toggle_state":
		on, _ := e.Value.(bool)
		return on, true
	case "#custom_slider_text":
		n, _ := e.Value.(float64)
		return e.Text + ": " + formatNumber(round3(n)), true
	case "#custom_slider_step_text":
		return e.Text + ": " + chosen, true
	case "#custom_slider_value", "#custom_slider_step_value":
		v, _ := share()
		return v, true
	case "#custom_slider_steps":
		_, steps := share()
		return steps, true
	case "#custom_slider_text_value", "#custom_slider_step_text_value":
		return chosen, true
	case "#custom_slider_timeout":
		return 0., true
	case "#dropdown_option_text":
		return chosen, true
	case "#custom_input_text":
		text, _ := e.Value.(string)
		return text, true
	case "#custom_placeholder_text":
		return e.Placeholder, true
	case "#custom_dropdown_length":
		return float64(len(e.Options)), true
	case "#custom_dropdown":
		// Whether its list is open.
		return f.open == i+1, true
	}
	return nil, false
}

// optionBinding is what a dropdown's list shows of an option.
func (f *form) optionBinding(in map[string]int, i int, name string) (any, bool) {
	at, ok := in["custom_form"]
	if !ok || at < 0 || at >= len(f.Elements) || i >= len(f.Elements[at].Options) {
		return nil, false
	}
	switch name {
	case "#custom_radio_text":
		return f.Elements[at].Options[i], true
	case "#custom_radio_toggled":
		return f.Elements[at].Value == i, true
	}
	return nil, false
}

// npcColumns is how many of its buttons fit beside each other, as each takes a
// third of the width.
const npcColumns = 3

func (s *session) npcScreen(d *dialogue) *openScreen {
	return s.openUI("npc_interact.npc_screen", d, nil, func(m *uiModel) {
		rows := (len(d.Buttons) + npcColumns - 1) / npcColumns
		m.globals = map[string]any{"#student_view_visible": true, "#teacher_view_visible": false, "#title_text": d.Name, "#dialogtext": d.Text,
			"#student_button_grid_dimensions": pair(npcColumns, float64(rows))}
		m.collections = map[string]func(int, string) (any, bool){"student_buttons_collection": func(i int, name string) (any, bool) {
			switch name {
			case "#student_button_visible", "#is_command_button":
				return i < len(d.Buttons), true
			case "#is_url_button":
				return false, true
			case "#student_button_text":
				if i < len(d.Buttons) {
					return d.Buttons[i], true
				}
				return "", true
			}
			return nil, false
		}}
	})
}

func (s *session) deathScreen() *openScreen {
	return s.openUI("death.death_screen", &s.life, nil, func(m *uiModel) {
		m.globals = map[string]any{"#buttons_and_deathmessage_visible": true, "#loading_message_visible": false, "#death_reason_text": strings.Join(s.life.deathText, "\n"),
			"#respawn_enabled": true, "#respawn_visible": true, "#main_menu_button_visible": true}
	})
}
