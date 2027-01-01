package bedrock

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The overlay shows what the server puts on the screen, plainly and with this
// project's own font: enough to see that it is there and what it says.

const (
	inkColor   = 0xffffff
	plateColor = 0x000000
	panelColor = 0x2f3137
	panelEdge  = 0x6c7078
	fieldColor = 0x1b1c20
	focusColor = 0x3c8527
)

func (s *session) drawOverlay(im *image.RGBA) {
	c := newCanvas(im, s.assets, s.tick)
	x := &s.screen
	// The fade lies over the world and under what the player reads.
	if color, alpha := s.fadeNow(); alpha > 0 {
		c.rect(0, 0, c.w+1, c.h+1, uint32(color[0])<<16|uint32(color[1])<<8|uint32(color[2]), alpha)
	}
	if s.freeCamera == nil && !x.hides(packet.HudElementCrosshair) {
		c.rect(c.w/2-4, c.h/2, 9, 1, inkColor, .7)
		c.rect(c.w/2, c.h/2-4, 1, 4, inkColor, .7)
		c.rect(c.w/2, c.h/2+1, 1, 4, inkColor, .7)
	}
	s.drawBars(c)
	s.drawLocator(c)
	s.drawBosses(c)
	s.drawSidebar(c)
	s.drawChat(c)
	s.drawTitles(c)
	s.drawToasts(c)
	s.drawScreens(c)
}

// Hearts, food and the hotbar, as plain bars with their numbers.
func (s *session) drawBars(c *canvas) {
	x := &s.screen
	if s.data.PlayerGameMode == packet.GameTypeSpectator {
		return
	}
	mid, bottom := c.w/2, c.h
	if !x.hides(packet.HudElementHotBar) {
		for i := range 9 {
			at := mid - 90 + i*20
			c.rect(at, bottom-21, 19, 19, plateColor, .45)
			if i == s.held {
				c.frame(at-1, bottom-22, 21, 21, inkColor, 1)
			}
			if slots := s.slots(0); i < len(slots) && slots[i].Stack.Count > 0 {
				s.drawItem(c, slots[i].Stack, at+1, bottom-20, 17)
			}
		}
	}
	survival := s.data.PlayerGameMode == packet.GameTypeSurvival || s.data.PlayerGameMode == packet.GameTypeAdventure
	bar := func(x0, y int, share float64, color uint32, label string) {
		c.rect(x0, y, 80, 6, plateColor, .5)
		c.rect(x0, y, int(math.Round(80*max(0, min(1, share)))), 6, color, 1)
		c.text(label, x0+40, y-1, 1, inkColor, 1, .5, true)
	}
	if survival && !x.hides(packet.HudElementHealth) {
		most := 20.0
		if m := s.self().MaxHealth; m != nil && *m > 0 {
			most = float64(*m)
		}
		bar(mid-91, bottom-38, float64(s.health)/most, 0xc8302b, strconv.Itoa(int(math.Ceil(float64(s.health)))))
	}
	if survival && !x.hides(packet.HudElementHunger) {
		bar(mid+11, bottom-38, float64(s.food)/20, 0xb07a3c, strconv.Itoa(int(math.Ceil(float64(s.food)))))
	}
	if survival && !x.hides(packet.HudElementProgressBar) {
		own := s.self()
		c.rect(mid-91, bottom-28, 182, 3, plateColor, .5)
		c.rect(mid-91, bottom-28, int(182*max(0, min(1, own.Attribute["minecraft:player.experience"]))), 3, 0x7ecb20, 1)
		if level := int(own.Attribute["minecraft:player.level"]); level > 0 {
			c.text(strconv.Itoa(level), mid, bottom-37, 1, 0x80ff20, 1, .5, true)
		}
	}
	if !x.hides(packet.HudElementStatusEffects) {
		for i, e := range s.self().activeEffects(s.tick) {
			label := strings.ReplaceAll(e.Name, "_", " ")
			if e.Amplifier > 0 {
				label += " " + strconv.Itoa(int(e.Amplifier)+1)
			}
			if e.Ticks >= 0 {
				label += " " + strconv.Itoa(int(e.Ticks/20)) + "s"
			}
			c.text(label, 4, 4+i*lineHeight, 1, 0xd8d8ff, .95, 0, true)
		}
	}
	if !x.hides(packet.HudElementItemText) && x.itemText.alive(s.tick, popupTicks) {
		c.text(x.itemText.text, mid, bottom-62, 1, inkColor, 1, .5, true)
	}
}

// drawItem draws an item's icon, or the first letters of its name where no pack
// has a picture of it.
func (s *session) drawItem(c *canvas, stack itemStack, x, y, size int) {
	if im := s.itemIcon(stack); im != nil {
		c.picture(im, 0, 0, 1, 1, x, y, size, size, inkColor, 1)
	} else {
		name := shortName(s.itemName(stack.NetworkID))
		if _, after, ok := strings.Cut(name, ":"); ok {
			name = after
		}
		c.rect(x+1, y+1, size-2, size-2, nameColor(name), .9)
		c.text(strings.ToUpper(name[:min(2, len(name))]), x+size/2, y+size/2-4, 1, inkColor, 1, .5, true)
	}
	if stack.Count > 1 {
		c.text(strconv.Itoa(int(stack.Count)), x+size, y+size-7, 1, inkColor, 1, 1, true)
	}
}

// nameColor gives a name a colour of its own.
func nameColor(name string) uint32 {
	h := uint32(2166136261)
	for i := range len(name) {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return (h&0x7f7f7f + 0x404040) & 0xffffff
}

func (s *session) drawLocator(c *canvas) {
	x := &s.screen
	if len(x.waypoints) == 0 && len(x.locations) == 0 {
		return
	}
	y, mid := c.h-26, c.w/2
	shown := false
	dot := func(at vec, color uint32) {
		if !shown {
			c.rect(mid-91, y+1, 182, 2, 0x9a9a9a, .8)
			shown = true
		}
		yaw, _ := aimAt(s.pos, at)
		turn := wrapDegrees(float64(yaw - s.yaw))
		if math.Abs(turn) <= 60 {
			c.rect(mid+int(turn/60*88)-2, y-1, 5, 5, color, 1)
		}
	}
	ids := make([]string, 0, len(x.waypoints))
	byID := map[string]*waypoint{}
	for id, w := range x.waypoints {
		ids, byID[id.String()] = append(ids, id.String()), w
	}
	slices.Sort(ids)
	for _, id := range ids {
		w := byID[id]
		if !w.Visible {
			continue
		}
		if w.entity != nil {
			if a := s.riderOf(*w.entity); a != nil && a != s.own {
				dot(s.feetOf(a), w.color)
				continue
			}
		}
		if w.Position != nil && w.Dim == s.data.Dimension {
			dot(*w.Position, w.color)
		}
	}
	for unique, at := range x.locations {
		dot(at, nameColor(formatID(unique)))
	}
}

func (s *session) drawBosses(c *canvas) {
	y := 4
	for _, id := range s.screen.sortedBosses() {
		b := s.screen.bosses[id]
		if y > c.h/3 {
			return
		}
		y += c.text(b.title, c.w/2, y, 1, inkColor, 1, .5, true)
		color := bossPaints[min(int(b.color), len(bossPaints)-1)]
		c.rect(c.w/2-91, y, 182, 5, plateColor, .6)
		c.rect(c.w/2-91, y, 182, 5, color, .25)
		c.rect(c.w/2-91, y, int(math.Round(182*float64(b.health))), 5, color, 1)
		for i := 1; i < bossNotches[min(int(b.overlay), len(bossNotches)-1)]; i++ {
			c.rect(c.w/2-91+182*i/bossNotches[min(int(b.overlay), len(bossNotches)-1)], y, 1, 5, plateColor, .8)
		}
		y += 9
	}
}

func (s *session) drawSidebar(c *canvas) {
	o := s.screen.board.slots[packet.ScoreboardSlotSidebar]
	if o == nil {
		return
	}
	lines := s.scoreLines(o, sidebarLines)
	width := c.width(o.display)
	for _, l := range lines {
		width = max(width, c.width(l.Name)+8+c.width(strconv.Itoa(int(l.Score))))
	}
	width = min(width+6, c.w/2)
	height := (len(lines) + 1) * lineHeight
	x, y := c.w-width-2, max(2, (c.h-height)/2)
	c.rect(x, y, width, height, plateColor, .35)
	c.rect(x, y, width, lineHeight, plateColor, .25)
	c.text(o.display, x+width/2, y+1, 1, inkColor, 1, .5, false)
	for i, l := range lines {
		row := y + (i+1)*lineHeight + 1
		c.text(l.Name, x+3, row, 1, inkColor, 1, 0, false)
		c.text(strconv.Itoa(int(l.Score)), x+width-2, row, 1, 0xff5555, 1, 1, false)
	}
}

const chatTicks = 200

func (s *session) drawChat(c *canvas) {
	y := c.h - 50
	width := c.w*2/5 + 20
	for _, m := range slices.Backward(s.messages) {
		since, _ := m["tick"].(uint64)
		if s.tick-since > chatTicks || y < c.h/2 {
			return
		}
		text, _ := m["message"].(string)
		if source, _ := m["source"].(string); source != "" {
			text = "<" + source + "> " + text
		}
		alpha := min(1, float64(chatTicks-(s.tick-since))/20)
		lines := c.a.wrap(styledLines(text), width)
		for _, line := range slices.Backward(lines) {
			if y -= lineHeight; y < c.h/2 {
				return
			}
			c.rect(2, y-1, width+4, lineHeight, plateColor, .4*alpha)
			c.line(line, 4, y, 1, inkColor, alpha, true)
		}
	}
}

func (s *session) drawTitles(c *canvas) {
	x := &s.screen
	t := &x.title
	if alpha := t.alpha(s.tick); alpha > 0 {
		size := 4
		for size > 1 && c.width(t.title)*size > c.w-8 {
			size--
		}
		c.text(t.title, c.w/2, c.h/2-12-4*size, size, inkColor, alpha, .5, true)
		size = 2
		if c.width(t.subtitle)*size > c.w-8 {
			size = 1
		}
		c.text(t.subtitle, c.w/2, c.h/2+6, size, inkColor, alpha, .5, true)
	}
	y := c.h - 58
	show := func(text string, since, ticks uint64) {
		lines := len(styledLines(text))
		y -= lines * lineHeight
		c.text(text, c.w/2, y, 1, inkColor, min(1, float64(ticks-(s.tick-since))/10), .5, true)
	}
	if t.barShown && s.tick-t.barSince < actionTicks && t.actionBar != "" {
		show(t.actionBar, t.barSince, actionTicks)
	}
	for _, p := range []*timedText{&x.popup, &x.jukebox, &x.tip} {
		if p.alive(s.tick, popupTicks) && p.text != "" {
			show(p.text, p.since, popupTicks)
		}
	}
}

func (s *session) drawToasts(c *canvas) {
	toasts := s.screen.toasts
	for i, t := range toasts[:min(len(toasts), 3)] {
		w := min(c.w-8, max(120, max(c.width(t.title), c.width(t.message))+16))
		// Below the boss bars, which the game lets them cover.
		x, y := (c.w-w)/2, 4+i*30+min(c.h/3, 19*len(s.screen.bosses))
		c.rect(x, y, w, 27, panelColor, .95)
		c.frame(x, y, w, 27, panelEdge, 1)
		c.text(t.title, x+8, y+4, 1, 0xffff55, 1, 0, false)
		c.text(t.message, x+8, y+15, 1, inkColor, 1, 0, false)
	}
}

func (c *canvas) panel(title string, w, h int) (x, y int) {
	c.rect(0, 0, c.w+1, c.h+1, plateColor, .45)
	x, y = (c.w-w)/2, (c.h-h)/2
	c.rect(x, y, w, h, panelColor, .97)
	c.frame(x, y, w, h, panelEdge, 1)
	c.rect(x+1, y+1, w-2, 13, 0x45484f, 1)
	c.text(title, x+w/2, y+4, 1, inkColor, 1, .5, false)
	return x, y
}

func (c *canvas) button(label string, x, y, w int, color uint32) int {
	lines := c.a.wrap(styledLines(label), w-8)
	lines = lines[:min(len(lines), 2)]
	h := len(lines)*lineHeight + 4
	c.rect(x, y, w, h, color, 1)
	c.frame(x, y, w, h, 0x8d9199, 1)
	for i, line := range lines {
		c.line(line, x+(w-c.a.lineWidth(line))/2, y+3+i*lineHeight, 1, inkColor, 1, false)
	}
	return h
}

func (s *session) drawScreens(c *canvas) {
	x := &s.screen
	switch {
	case s.life.dead && x.form == nil:
		c.rect(0, 0, c.w+1, c.h+1, 0x5a0000, .55)
		c.text("You died", c.w/2, c.h/3, 2, inkColor, 1, .5, true)
		c.text(strings.Join(s.life.deathText, "\n"), c.w/2, c.h/3+24, 1, inkColor, 1, .5, true)
		c.button("Respawn", c.w/2-60, c.h*2/3, 120, 0x555a63)
	case x.form != nil:
		s.drawForm(c, x.form)
	case x.settings != nil:
		s.drawForm(c, x.settings)
	case x.sign != nil:
		front, back, _ := signTexts(s.blockEntity(x.sign.position))
		text := front.Text
		if !x.sign.front {
			text = back.Text
		}
		px, py := c.panel("Edit sign", 160, 70)
		c.text(text, px+80, py+20, 1, inkColor, 1, .5, false)
	case x.dialogue != nil:
		d := x.dialogue
		w, h := min(c.w-20, 260), min(c.h-20, 60+len(d.Buttons)*17+40)
		px, py := c.panel(d.Name, w, h)
		y := py + 18 + c.paragraph(d.Text, px+8, py+18, w-16, 6, inkColor, 1) + 6
		for _, b := range d.Buttons {
			if y+14 > py+h {
				break
			}
			y += c.button(b, px+8, y, w-16, 0x555a63) + 3
		}
	case s.window != nil:
		s.drawWindow(c)
	case len(x.screens) > 0:
		s.drawDataScreen(c)
	}
}

func (s *session) drawForm(c *canvas, f *form) {
	w, h := min(c.w-20, 250), c.h-24
	if f.Type == "modal" {
		h = min(h, 110)
	}
	px, py := c.panel(f.Title, w, h)
	y, bottom := py+18, py+h-4
	if f.Content != "" {
		y += c.paragraph(f.Content, px+8, y, w-16, max(1, (bottom-y)/lineHeight/2), inkColor, 1) + 3
	}
	if f.Problem != "" {
		c.paragraph(f.Problem, px+8, y, w-16, 3, 0xff6060, 1)
		return
	}
	if f.Type == "custom_form" {
		bottom -= 18
	}
	for i, e := range f.Elements {
		if y+12 > bottom {
			c.text("... "+strconv.Itoa(len(f.Elements)-i)+" more", px+w/2, bottom-8, 1, 0xb0b0b0, 1, .5, false)
			break
		}
		y += s.drawElement(c, &f.Elements[i], f, e.Type, px+8, y, w-16) + 3
	}
	if f.Type == "custom_form" {
		c.button(cmpOr(f.Submit, "Submit"), px+8, py+h-18, w-16, focusColor)
	}
}

func (s *session) drawElement(c *canvas, e *formElement, f *form, kind string, x, y, w int) int {
	switch kind {
	case "button":
		b := f.Buttons[*e.Button]
		if b.Image != nil && b.Image.Type == "path" && s.assets != nil {
			if im, err := s.assets.texture(b.Image.Data); err == nil {
				c.picture(im, 0, 0, 1, 1, x, y, 14, 14, inkColor, 1)
				return max(14, c.button(b.Text, x+17, y, w-17, 0x555a63))
			}
		}
		return c.button(b.Text, x, y, w, 0x555a63)
	case "divider":
		c.rect(x, y+2, w, 1, panelEdge, 1)
		return 5
	case "header":
		return c.paragraph(e.Text, x, y, w, 2, 0xffffa0, 1)
	case "toggle":
		on, _ := e.Value.(bool)
		c.rect(x, y, 20, 9, [2]uint32{0x6b6f78, focusColor}[boolInt(on)], 1)
		c.rect(x+1+10*boolInt(on), y+1, 8, 7, 0xe8e8e8, 1)
		return max(10, c.paragraph(e.Text, x+25, y+1, w-25, 2, inkColor, 1))
	case "input":
		used := c.paragraph(e.Text, x, y, w, 2, inkColor, 1)
		c.rect(x, y+used, w, 13, fieldColor, 1)
		c.frame(x, y+used, w, 13, panelEdge, 1)
		text, _ := e.Value.(string)
		color := uint32(inkColor)
		if text == "" {
			text, color = e.Placeholder, 0x8a8d94
		}
		c.paragraph(text, x+4, y+used+3, w-8, 1, color, 1)
		return used + 13
	case "slider":
		n, _ := e.Value.(float64)
		used := c.paragraph(e.Text+": "+formatNumber(round3(n)), x, y, w, 1, inkColor, 1)
		c.rect(x, y+used+3, w, 3, fieldColor, 1)
		share := 0.0
		if e.Max > e.Min {
			share = max(0, min(1, (n-e.Min)/(e.Max-e.Min)))
		}
		c.rect(x, y+used+3, int(share*float64(w)), 3, focusColor, 1)
		c.rect(x+int(share*float64(w-5)), y+used, 5, 9, 0xe8e8e8, 1)
		return used + 10
	case "dropdown", "step_slider":
		used := c.paragraph(e.Text, x, y, w, 1, inkColor, 1)
		c.rect(x, y+used, w, 13, 0x45484f, 1)
		c.frame(x, y+used, w, 13, panelEdge, 1)
		at, _ := e.Value.(int)
		if at >= 0 && at < len(e.Options) {
			c.paragraph(e.Options[at], x+4, y+used+3, w-20, 1, inkColor, 1)
		}
		for i := range 4 {
			c.rect(x+w-12+i, y+used+5+i, 8-2*i, 1, inkColor, 1)
		}
		return used + 13
	}
	return c.paragraph(e.Text, x, y, w, 8, inkColor, 1)
}

func (s *session) drawWindow(c *canvas) {
	w := s.window
	slots := s.slots(w.id)
	rows := max(1, min(6, (len(slots)+8)/9))
	title := w.title
	if title == "" {
		title = strings.ReplaceAll(windowKind(w.kind), "_", " ")
	}
	px, py := c.panel(title, 9*19+13, rows*19+4*19+30)
	cell := func(x, y int, stack itemStack) {
		c.rect(x, y, 18, 18, fieldColor, 1)
		if stack.Count > 0 {
			s.drawItem(c, stack, x+1, y+1, 16)
		}
	}
	for i := range min(len(slots), 54) {
		cell(px+7+i%9*19, py+17+i/9*19, slots[i].Stack)
	}
	for i, it := range s.slots(0) {
		y := py + 17 + rows*19 + 6
		if i < 9 {
			y += 3*19 + 4
		} else {
			y += (i/9 - 1) * 19
		}
		cell(px+7+i%9*19, y, it.Stack)
	}
}

func (s *session) drawDataScreen(c *canvas) {
	title, elements := s.dataElements()
	if title == "" {
		title = s.screen.screens[len(s.screen.screens)-1].id
	}
	w, h := min(c.w-20, 250), c.h-24
	px, py := c.panel(title, w, h)
	y := py + 18
	for _, e := range elements {
		if !e.Visible || e.Part == "closeButton" {
			continue
		}
		if y+14 > py+h {
			return
		}
		switch {
		case e.press != "":
			y += c.button(e.Text, px+8, y, w-16, 0x555a63) + 3
		case e.set != "":
			kind := "input"
			value := s.screen.store[e.set].value
			element := formElement{Text: e.Text, Value: value}
			switch v := value.(type) {
			case bool:
				kind = "toggle"
			case float64:
				kind = "slider"
				element.Max = max(1, v)
				for field, n := range e.Fields {
					if f, ok := n.(float64); ok && strings.HasPrefix(strings.ToLower(field), "max") {
						element.Max = f
					} else if ok && strings.HasPrefix(strings.ToLower(field), "min") {
						element.Min = f
					}
				}
			}
			y += s.drawElement(c, &element, nil, kind, px+8, y, w-16) + 3
		default:
			y += c.paragraph(e.Text, px+8, y, w-16, 6, inkColor, 1) + 3
		}
	}
}
