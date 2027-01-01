package bedrock

import (
	"fmt"
	"strconv"

	"azaleajs/internal/bedrock/jsonui"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What the client gives to the files of its HUD. Numbers that no document names
// are measured from a picture of the client.
const (
	// The darkness behind the sidebar, its title and the chat.
	sidebarDark = .48
	titleDark   = .6
	chatDark    = .7
	plainDark   = .6
	// How long a message stays, in seconds.
	chatSeconds   = 10
	popupSeconds  = 1.
	popupDark     = .6
	actionBarDark = .6
	titleAlpha    = .6
	// The offset of the item's name from the hotbar, and with the row of armour.
	itemNameUp     = -3.5
	itemNameHigher = -13.5
)

func (s *session) fillHUD(m *uiModel) {
	x := &s.screen
	own := s.self()
	mode := s.data.PlayerGameMode
	spectator := mode == packet.GameTypeSpectator
	survival := mode == packet.GameTypeSurvival || mode == packet.GameTypeAdventure
	hotbar := !x.hides(packet.HudElementHotBar) && !spectator
	bar := survival && !x.hides(packet.HudElementProgressBar)
	locator := len(x.waypoints)+len(x.locations) > 0
	left, most := s.air()
	_, riding := s.links[own.unique]
	level := int(own.Attribute["minecraft:player.level"])
	sidebar := x.board.slots[packet.ScoreboardSlotSidebar]
	var lines []scoreLine
	title := ""
	if sidebar != nil {
		lines, title = s.scoreLines(sidebar, sidebarLines), sidebar.display
	}
	bosses := x.sortedBosses()
	armour := survival && !x.hides(packet.HudElementArmour) && s.armorValue() > 0
	nameUp := itemNameUp
	if armour {
		nameUp = itemNameHigher
	}
	position := fmt.Sprintf("Position: %d, %d, %d", floor(s.pos[0]), floor(s.pos[1]-eyeHeight), floor(s.pos[2]))
	m.globals = map[string]any{
		"#hud_visible": true, "#hud_alpha": 1., "#hud_propagate_alpha": true, "#hud_visible_centered": true, "#hud_visible_centered_gui_elements": true,
		"#hud_visible_centered_touch": false, "#hud_visible_not_centered": false, "#hotbar_visible_not_centered": false, "#hotbar_visible_not_centered_resizable": false,
		"#reset_modal_visible": false, "#close_without_saving_modal_visible": false, "#is_spectator_mode": spectator, "#on_new_death_screen": false,
		"#hotbar_visible": hotbar, "#hotbar_grid_dimensions": pair(9, 1),
		"#hotbar_with_xp_bar": bar && !locator, "#hotbar_with_locator_bar": locator, "#hotbar_no_xp_bar": !bar && !locator,
		"#show_survival_ui": survival && !x.hides(packet.HudElementHealth), "#is_armor_visible": armour,
		// What is drawn of these bars is what is not clipped.
		"#exp_progress": 1 - max(0, min(1, float64(own.Attribute["minecraft:player.experience"]))), "#level_number": strconv.Itoa(level), "#level_number_visible": bar && level > 0,
		"#creative_horse_hearts": false, "#survival_horse_hearts": false, "#horse_hearts_touch": false,
		"#is_not_riding_bubbles": survival && left < most && !riding, "#is_riding_bubbles": survival && left < most && riding,
		"#item_name_text_offset": pair(0, nameUp), "#item_text": x.itemText.text, "#jukebox_text": x.jukebox.text, "#tip_text": x.tip.text, "#interact_visible": false,
		"#hud_title_text_string": x.title.title, "#hud_subtitle_text_string": x.title.subtitle,
		"#scoreboard_sidebar_visible": sidebar != nil, "#objective_sidebar_name": title, "#scoreboard_sidebar_size": float64(len(lines)),
		"#objective_background_opacity": sidebarDark, "#scoreboard_objective_background_opacity": titleDark,
		"#boss_grid_dimension": pair(1, float64(len(bosses))), "#boss_hud_padding": false, "#boss_hud_touch_padding": false,
		"#player_position_visible": s.ruleOn("showcoordinates"), "#player_position_text": position, "#hud_text_background_alpha": plainDark,
		"#number_of_days_played_visible": false, "#number_of_days_played_text": "", "#paper_doll_visible": false, "#editor_chat_visible": true, "#editor_chat_layout_active": false,
		"#editor_chat_offset": pair(0, 0), "#status_effects_visible": !x.hides(packet.HudElementStatusEffects), "#emote_tips_visible": false, "#left_helper_count": 0.,
		"#right_helper_count": 0., "#gamertag": "", "#hint_drag_visible": false, "#hint_deselect_visible": false, "#hint_saved_visible": false, "#layout_customization_hint_offset_y": 0.,
		"#exp_bar_and_text_offset_y": 0., "#exp_bar_size_x": 0., "#exp_bar_size_y": 0., "#auto_save_icon_visible": false,
	}
	m.collections = map[string]func(int, string) (any, bool){
		"scoreboard_players": func(i int, name string) (any, bool) {
			if i < len(lines) && name == "#player_name_sidebar" {
				return lines[i].Name, true
			}
			return nil, false
		},
		"scoreboard_scores": func(i int, name string) (any, bool) {
			if i < len(lines) && name == "#player_score_sidebar" {
				return strconv.Itoa(int(lines[i].Score)), true
			}
			return nil, false
		},
		"boss_bars": func(i int, name string) (any, bool) {
			if i >= len(bosses) {
				return nil, false
			}
			b := x.bosses[bosses[i]]
			switch name {
			case "#bar_visible":
				return true, true
			case "#bossName":
				return b.title, true
			case "#progress_percentage":
				return 1 - float64(b.health), true
			case "#bar_color":
				c := rgb8(bossPaints[min(int(b.color), len(bossPaints)-1)])
				return []any{float64(c[0]) / 255, float64(c[1]) / 255, float64(c[2]) / 255}, true
			}
			return nil, false
		},
		"chat_text_grid": func(i int, name string) (any, bool) {
			for _, message := range s.messages {
				if n, _ := message["sequence"].(uint64); int(n) == i && name == "#chat_text" {
					return chatLine(message), true
				}
			}
			return "", name == "#chat_text"
		},
		"hotbar_items": s.slotReader(0, 0),
	}
	m.products = s.hudProducts()
}

func chatLine(message object) string {
	text, _ := message["message"].(string)
	if source, _ := message["source"].(string); source != "" {
		return "<" + source + "> " + text
	}
	return text
}

// hudProducts are the texts that come and go. Each has a key of its own, so that
// a new one starts from the beginning.
func (s *session) hudProducts() map[string][]jsonui.Product {
	x := &s.screen
	out := map[string][]jsonui.Product{}
	ago := func(since uint64) float64 { return float64(since) * tickSeconds }
	if t := &x.title; t.shown && int64(s.tick-t.since) <= int64(t.in)+int64(t.stay)+int64(t.out) {
		out["hud_title_text_factory"] = []jsonui.Product{{Key: fmt.Sprint(t.since, t.title), ID: "hud_title_text", Since: ago(t.since), Vars: map[string]any{
			"$title_fade_in_time": float64(t.in) / 20, "$title_stay_time": float64(t.stay) / 20, "$title_fade_out_time": float64(t.out) / 20, "$title_shadow": false,
			"$title_alpha": titleAlpha, "$subtitle_initially_visible": t.subtitle != "", "$subtitle_fade_in_time": float64(t.in) / 20,
		}}}
	}
	if t := &x.title; t.barShown && t.actionBar != "" && s.tick-t.barSince <= actionTicks {
		out["hud_actionbar_text_factory"] = []jsonui.Product{{Key: fmt.Sprint(t.barSince, t.actionBar), ID: "hud_actionbar_text", Since: ago(t.barSince),
			Vars: map[string]any{"$actionbar_text": t.actionBar, "$actionbar_text_background_alpha": actionBarDark}}}
	}
	popup := func(t *timedText, id string, localize bool) {
		if t.alive(s.tick, popupTicks) && t.text != "" {
			out["item_text_factory"] = append(out["item_text_factory"], jsonui.Product{Key: fmt.Sprint(id, t.since), ID: id, Since: ago(t.since), Vars: map[string]any{
				"$show_text_background": true, "$show_survival_padding": true, "$show_interact_padding": true, "$item_text_background_alpha": popupDark, "$localize": localize,
				"$wait_duration": popupSeconds, "$destroy_id": id}})
		}
	}
	if !x.hides(packet.HudElementItemText) {
		popup(&x.itemText, "item_text", false)
	}
	popup(&x.jukebox, "jukebox_text", false)
	if x.tip.alive(s.tick, tipTicks) && x.tip.text != "" {
		out["hud_tip_text_factory"] = []jsonui.Product{{Key: fmt.Sprint(x.tip.since), Since: ago(x.tip.since)}}
	}
	for _, message := range s.messages {
		since, _ := message["tick"].(uint64)
		n, _ := message["sequence"].(uint64)
		if s.tick-since <= (chatSeconds+2)*20 {
			out["chat_item_factory"] = append(out["chat_item_factory"], jsonui.Product{Key: strconv.FormatUint(n, 10), ID: "chat_item", Since: ago(since), Index: map[string]int{"chat_text_grid": int(n)},
				Vars: map[string]any{"$chat_background_opacity": chatDark, "$chat_item_lifetime": float64(chatSeconds), "$chat_font_type": "default", "$chat_font_scale_factor": 1., "$chat_line_spacing": 1.}})
		}
	}
	return out
}

// How long a toast takes to slide in, in seconds.
const toastSlide = .3

// drawPopups draws the toast of the server over everything else. More of them
// wait for their turn.
func (s *session) drawPopups(p *painter) {
	if len(s.screen.toasts) == 0 {
		s.ui.toasts = nil
		return
	}
	if s.ui.toasts == nil {
		s.ui.toasts = s.openUI("toast_screen.toast_screen", nil, nil, s.fillToasts)
	}
	if s.ui.toasts != nil {
		s.ui.toasts.update(s)
		p.draw(s.ui.toasts.Screen)
	}
}

func (s *session) fillToasts(m *uiModel) {
	toasts := s.screen.toasts
	if len(toasts) == 0 {
		return
	}
	t := toasts[0]
	m.globals = map[string]any{"#toast_title": t.title, "#toast_subtitle": t.message, "#toast_subtitle_visible": t.message != "", "#toast_font_type": "default",
		"#is_achievement": false, "#button_visible": false, "#text_padding_visible": false, "#button_text": ""}
	vars := map[string]any{"$popup_size": []any{"100% - 50px", 32.}, "$popup_distance_from": pair(0, 0), "$popup_distance_to": pair(0, 32), "$transition_time": toastSlide, "$hide_xbox_live_icon": true}
	if t.message != "" {
		// A title alone is moved to the middle.
		vars["$toast_label_offset"] = pair(0, 0)
	}
	m.products = map[string][]jsonui.Product{"toast_factory": {{Key: fmt.Sprint(t.since, t.title), ID: "popup", Since: float64(t.since) * tickSeconds, Vars: vars}}}
}
