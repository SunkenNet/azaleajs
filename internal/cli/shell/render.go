package shell

import (
	"bufio"
	"strconv"
	"strings"
	"unicode/utf8"
)

type color uint8

const (
	colorNone color = iota
	colorCyan
	colorLightBlue
	colorGreen
	colorMagenta
	colorYellow
	colorDarkGray
	colorRed
)

var colorSGR = [...]string{"39", "36", "94", "32", "35", "33", "90", "31"}

type modifier uint8

const (
	modBold modifier = 1 << iota
	modUnderlined
	modReversed
)

type style struct {
	fg  color
	add modifier
}

func fg(c color) style {
	return style{fg: c}
}

func (s style) with(m modifier) style {
	s.add |= m
	return s
}

func dim() style {
	return fg(colorDarkGray)
}

type span struct {
	text  string
	style style
}

type row []span

func (r row) String() string {
	var out strings.Builder
	for _, part := range r {
		out.WriteString(part.text)
	}
	return out.String()
}

type rect struct {
	x, y, width, height int
}

func (r rect) right() int {
	return r.x + r.width
}

func (r rect) bottom() int {
	return r.y + r.height
}

type cell struct {
	symbol string
	fg     color
	mods   modifier
}

var blankCell = cell{symbol: " "}

func (c *cell) patch(s style) {
	if s.fg != colorNone {
		c.fg = s.fg
	}
	c.mods |= s.add
}

type buffer struct {
	width, height int
	cells         []cell
}

func newBuffer(width, height int) *buffer {
	cells := make([]cell, width*height)
	for index := range cells {
		cells[index] = blankCell
	}
	return &buffer{width: width, height: height, cells: cells}
}

func (b *buffer) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= b.width || y >= b.height {
		return nil
	}
	return &b.cells[y*b.width+x]
}

func (b *buffer) clip(area rect) rect {
	x0, y0 := max(area.x, 0), max(area.y, 0)
	x1, y1 := min(area.right(), b.width), min(area.bottom(), b.height)
	return rect{x0, y0, max(x1-x0, 0), max(y1-y0, 0)}
}

func (b *buffer) reset(area rect) {
	area = b.clip(area)
	for y := area.y; y < area.bottom(); y++ {
		for x := area.x; x < area.right(); x++ {
			*b.at(x, y) = blankCell
		}
	}
}

func (b *buffer) setSymbol(x, y int, symbol string, s style) {
	if target := b.at(x, y); target != nil {
		target.symbol = symbol
		target.patch(s)
	}
}

// setRow writes the spans from (x, y), as far as limit columns; a character that does not fit whole is left out.
func (b *buffer) setRow(x, y, limit int, spans row) {
	end := min(x+limit, b.width)
	last := (*cell)(nil)
	for _, part := range spans {
		text := part.text
		for len(text) > 0 {
			r, size := utf8.DecodeRuneInString(text)
			raw := text[:size]
			text = text[size:]
			wide := runeWidth(r)
			if wide == 0 {
				if last != nil {
					last.symbol += raw
				}
				continue
			}
			if x+wide > end {
				text = ""
				break
			}
			target := b.at(x, y)
			if target == nil {
				return
			}
			target.symbol = raw
			target.patch(part.style)
			last = target
			for next := x + 1; next < x+wide; next++ {
				if hidden := b.at(next, y); hidden != nil {
					*hidden = blankCell
				}
			}
			x += wide
		}
	}
}

func (b *buffer) paragraph(area rect, rows []row) {
	for index, line := range rows {
		if index >= area.height {
			return
		}
		b.setRow(area.x, area.y+index, area.width, line)
	}
}

func (b *buffer) rightTitle(area rect, y int, title string) {
	width := textWidth(title)
	x := max(area.right()-width, area.x)
	b.setRow(x, y, min(width, area.width), row{{text: title}})
}

// topRule is a block with only its top border, the title at its right end.
func (b *buffer) topRule(area rect, border style, title string) rect {
	if area.height == 0 || area.width == 0 {
		return area
	}
	for x := area.x; x < area.right(); x++ {
		b.setSymbol(x, area.y, "─", border)
	}
	b.rightTitle(area, area.y, title)
	return rect{area.x, area.y + 1, area.width, max(area.height-1, 0)}
}

// box is a block with all four borders, the title on the bottom one at its right end.
func (b *buffer) box(area rect, border style, bottomTitle string) rect {
	if area.width == 0 || area.height == 0 {
		return rect{area.x, area.y, 0, 0}
	}
	right, bottom := area.right()-1, area.bottom()-1
	for x := area.x; x <= right; x++ {
		b.setSymbol(x, area.y, "─", border)
		b.setSymbol(x, bottom, "─", border)
	}
	for y := area.y; y <= bottom; y++ {
		b.setSymbol(area.x, y, "│", border)
		b.setSymbol(right, y, "│", border)
	}
	b.setSymbol(area.x, area.y, "┌", border)
	b.setSymbol(right, area.y, "┐", border)
	b.setSymbol(area.x, bottom, "└", border)
	b.setSymbol(right, bottom, "┘", border)
	titles := rect{area.x + 1, bottom, max(area.width-2, 0), 1}
	b.rightTitle(titles, bottom, bottomTitle)
	return rect{area.x + 1, area.y + 1, max(area.width-2, 0), max(area.height-2, 0)}
}

type update struct {
	x, y int
	cell cell
}

// diff is what changed from previous to b, as ratatui's Buffer::diff finds it: the cells a wide character hides are
// skipped, and the cells a wide character used to cover are redrawn.
func (b *buffer) diff(previous *buffer) []update {
	var updates []update
	invalidated, toSkip := 0, 0
	for index, current := range b.cells {
		before := previous.cells[index]
		if (current != before || invalidated > 0) && toSkip == 0 {
			updates = append(updates, update{index % b.width, index / b.width, current})
		}
		currentWidth := textWidth(current.symbol)
		toSkip = max(currentWidth-1, 0)
		affected := max(currentWidth, textWidth(before.symbol))
		invalidated = max(max(affected, invalidated)-1, 0)
	}
	return updates
}

// modifierSGR is each modifier with the codes that take it off and put it on, in the order they are written.
var modifierSGR = []struct {
	modifier
	off, on string
}{{modReversed, "\x1b[27m", "\x1b[7m"}, {modBold, "\x1b[22m", "\x1b[1m"}, {modUnderlined, "\x1b[24m", "\x1b[4m"}}

func writeModifierDiff(out *bufio.Writer, from, to modifier) {
	for _, m := range modifierSGR {
		if from&^to&m.modifier != 0 {
			out.WriteString(m.off)
		}
	}
	for _, m := range modifierSGR {
		if to&^from&m.modifier != 0 {
			out.WriteString(m.on)
		}
	}
}

// writeUpdates writes the changed cells as ratatui's crossterm backend does: a move only where the next cell is not
// the one after the last, and the colours and modifiers only where they change.
func writeUpdates(out *bufio.Writer, updates []update) {
	current := cell{}
	lastX, lastY := -2, -2
	for _, change := range updates {
		if !(change.x == lastX+1 && change.y == lastY) {
			moveTo(out, change.x, change.y)
		}
		lastX, lastY = change.x, change.y
		if change.cell.mods != current.mods {
			writeModifierDiff(out, current.mods, change.cell.mods)
			current.mods = change.cell.mods
		}
		if change.cell.fg != current.fg {
			out.WriteString("\x1b[" + colorSGR[change.cell.fg] + ";49m")
			current.fg = change.cell.fg
		}
		out.WriteString(change.cell.symbol)
	}
	out.WriteString("\x1b[39m\x1b[49m\x1b[59m\x1b[0m")
}

func moveTo(out *bufio.Writer, x, y int) {
	out.WriteString("\x1b[" + strconv.Itoa(y+1) + ";" + strconv.Itoa(x+1) + "H")
}

const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
	clearScreen    = "\x1b[2J"
	hideCursor     = "\x1b[?25l"
	showCursor     = "\x1b[?25h"
	pasteOn        = "\x1b[?2004h"
	pasteOff       = "\x1b[?2004l"
)

type frame struct {
	buf              *buffer
	cursorX, cursorY int
	cursorSet        bool
}

func (f *frame) area() rect {
	return rect{0, 0, f.buf.width, f.buf.height}
}

func (f *frame) setCursor(x, y int) {
	f.cursorX, f.cursorY, f.cursorSet = x, y, true
}

// screen draws whole frames, writing only the cells that changed since the last one.
type screen struct {
	out      *bufio.Writer
	previous *buffer
}

func (s *screen) draw(width, height int, render func(*frame)) error {
	if s.previous == nil || s.previous.width != width || s.previous.height != height {
		s.out.WriteString(clearScreen)
		s.previous = newBuffer(width, height)
	}
	current := &frame{buf: newBuffer(width, height)}
	render(current)
	writeUpdates(s.out, current.buf.diff(s.previous))
	if current.cursorSet {
		s.out.WriteString(showCursor)
		moveTo(s.out, current.cursorX, current.cursorY)
	} else {
		s.out.WriteString(hideCursor)
	}
	s.previous = current.buf
	return s.out.Flush()
}
