package bedrock

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A uiMaker writes UI files as no person would.
type uiMaker struct{ *rand.Rand }

func (m uiMaker) pick(list ...string) string { return list[m.IntN(len(list))] }

func (m uiMaker) length() any {
	switch m.IntN(12) {
	case 0:
		return m.pick("100%c", "100%cm", "100%sm", "100%x", "100%y", "fill", "default", "50%c + 3px", "100% - 1000000px", "1e9%", "-5px", "px", "#a", "$v", "(1 / 0)")
	case 1:
		return m.NormFloat64() * 1e12
	}
	return m.IntN(200) - 20
}

func (m uiMaker) expression(depth int) string {
	if depth > 4 || m.IntN(3) == 0 {
		return m.pick("#a", "#title_text", "#visible", "$v", "'x'", "''", "1", "0.5", "'%.5s'", "'%09d'", "#form_button_text", "#collection_length", "true", "-3")
	}
	if m.IntN(8) == 0 {
		return "(not " + m.expression(depth+1) + ")"
	}
	return "(" + m.expression(depth+1) + " " + m.pick("+", "-", "*", "/", "=", "<", ">", "and", "or") + " " + m.expression(depth+1) + ")"
}

func (m uiMaker) value() any {
	switch m.IntN(9) {
	case 0:
		return m.IntN(5) - 1
	case 1:
		return m.NormFloat64() * 100
	case 2:
		return m.IntN(2) == 0
	case 3:
		return m.expression(0)
	case 4:
		return []any{m.length(), m.length()}
	case 5:
		return m.pick("#title_text", "$v", "#a", "$container_title", "horizontal", "left", "top_right", "center", "textures/ui/white", "@fz.c1", "fz.c2", "large", "none")
	case 6:
		return map[string]any{"#a": m.value(), "$v": m.expression(2), m.pick("", "x", "#b"): m.value()}
	case 7:
		return []any{}
	}
	return nil
}

func (m uiMaker) bindings() any {
	out := []any{}
	for range m.IntN(4) {
		b := map[string]any{"binding_type": m.pick("view", "global", "collection", "collection_details", "none")}
		for _, key := range []string{"source_property_name", "target_property_name", "binding_name", "binding_name_override", "binding_collection_name", "source_control_name", "resolve_sibling_scope", "binding_condition"} {
			if m.IntN(2) == 0 {
				b[key] = m.pick("#a", "#visible", "#text", "#title_text", "#collection_length", "#size_binding_x", "#anchored_offset_value_y", "form_buttons", "c1", "c2", "once", "visibility_changed", "always", m.expression(0))
			}
		}
		out = append(out, b)
	}
	return out
}

func (m uiMaker) control(depth int) map[string]any {
	out := map[string]any{"type": m.pick("panel", "stack_panel", "label", "image", "grid", "button", "toggle", "custom", "scroll_view", "input_panel", "factory", "slider", "slider_box", "edit_box", "dropdown", "screen", "scrollbar_box", "collection_panel")}
	keys := []string{"size", "offset", "min_size", "max_size", "anchor_from", "anchor_to", "layer", "alpha", "visible", "enabled", "text", "texture", "color", "font_size", "font_scale_factor", "line_padding", "clips_children",
		"clip_ratio", "clip_direction", "uv", "uv_size", "nineslice_size", "tiled", "tiled_scale", "keep_ratio", "fill", "orientation", "grid_dimensions", "grid_item_template", "grid_rescaling_type", "maximum_grid_items",
		"collection_name", "collection_index", "property_bag", "ignored", "variables", "anims", "$v", "$v|default", "renderer", "hover_text", "default_control", "hover_control", "use_anchored_offset", "propagate_alpha",
		"scroll_content", "scroll_view_port", "scrollbar_box", "scrollbar_track", "slider_box_control", "slider_steps", "text_alignment", "localize", "shadow", "hide_hyphen", "inherit_max_sibling_width", ""}
	for range m.IntN(12) {
		key := keys[m.IntN(len(keys))]
		if out[key] = m.value(); key == "size" || key == "offset" || strings.HasSuffix(key, "_size") {
			out[key] = []any{m.length(), m.length()}
		}
	}
	switch out["type"] {
	case "grid":
		out["grid_item_template"], out["grid_dimensions"] = m.pick("fz.c1", "fz.c2", "fz.c3"), []any{m.IntN(40), m.IntN(40)}
	case "custom":
		out["renderer"] = m.pick("hover_text_renderer", "inventory_item_renderer", "heart_renderer", "gradient_renderer", "progress_bar_renderer", "actor_portrait_renderer", "x")
	case "label":
		out["text"] = m.pick("#title_text", "x", strings.Repeat("long words ", 300), "§k§l§aabc")
	}
	out["bindings"] = m.bindings()
	if m.IntN(4) == 0 {
		out["factory"] = map[string]any{"name": m.pick("buttons", "f", "server_form_factory", "chat_item_factory"), "control_ids": map[string]any{"button": "@fz.c1", "label": "@fz.c2"}, "control_name": "fz.c3"}
	}
	controls := []any{}
	if depth < 5 {
		for i := range m.IntN(4) {
			name := fmt.Sprintf("x%d", i)
			if m.IntN(3) == 0 {
				name += "@" + m.pick("fz.c1", "fz.c2", "c3", "$v", "common.button", "nowhere.x")
			}
			controls = append(controls, map[string]any{name: m.control(depth + 1)})
		}
	}
	out["controls"] = controls
	return out
}

// Screens of a pack that were put together at random never stop the client, and
// take no more than some seconds.
func TestHostileFiles(t *testing.T) {
	first, rounds := fuzzRounds(24)
	game := gameOf(t)
	for seed := first; seed < first+rounds; seed++ {
		m := uiMaker{rand.New(rand.NewPCG(uint64(seed), 11))}
		own := map[string]any{"namespace": "fz"}
		for i := range 4 {
			own[fmt.Sprintf("c%d%s", i, []string{"", "", "@fz.c0", "@c3"}[m.IntN(4)])] = m.control(0)
		}
		insert := func() any {
			return map[string]any{"modifications": []any{map[string]any{"array_name": m.pick("controls", "bindings", "variables"), "operation": m.pick("insert_back", "insert_front", "swap", "replace", "remove", "x"),
				"control_name": m.pick("title", "x"), "value": []any{map[string]any{"mine@fz.c" + fmt.Sprint(m.IntN(4)): m.control(2)}}}}}
		}
		files := map[string][]byte{}
		for name, body := range map[string]any{"ui/_ui_defs.json": map[string]any{"ui_defs": []any{"ui/fz.json"}}, "ui/fz.json": own,
			"ui/server_form.json": map[string]any{"long_form": insert(), "form_button": m.control(3)}, "ui/hud_screen.json": map[string]any{"hud_screen": insert(), "hud_content": insert(), "root_panel": insert()}} {
			files[name], _ = json.Marshal(body)
		}
		var took time.Duration
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("seed %d: %v\n%s", seed, r, debug.Stack())
				}
			}()
			s, _ := joinedSession(t, nil, nil)
			s.usePacks(loadAssetsOver(game, []layer{{name: "server", files: files}}))
			start := time.Now()
			_ = s.receive(&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "title", RemainDuration: 100})
			s.shot(480, 270)
			_ = s.receive(&packet.ModalFormRequest{FormID: 1, FormData: []byte(`{"type":"form","title":"some title","content":"c","buttons":[{"text":"a"},{"text":"b"},{"type":"label","text":"c"}]}`)})
			for range 4 {
				_ = s.step()
				s.shot(960, 540)
				_, _ = s.clickAt(m.Float64()*480, m.Float64()*270, false, false, nil)
				_, _ = s.screenLayout("")
			}
			took = time.Since(start)
		}()
		if took > 12*time.Second {
			t.Errorf("seed %d took %v", seed, took)
		}
	}
}
