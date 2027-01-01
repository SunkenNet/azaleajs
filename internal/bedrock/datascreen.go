package bedrock

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// dataScreen is a screen that the client draws from variables of the server,
// the data store, and that answers by changing some of them.
type dataScreen struct {
	id       string
	form     uint32
	instance *uint32
	since    uint64
}

type storedValue struct {
	value any
	count uint32
}

const (
	maxStored      = 1 << 14
	maxStoredText  = 1 << 20
	maxStoredBytes = 64 << 20
	maxScreens     = 64
	messageBox     = "minecraft:message_box"
)

func storeValue(v protocol.DataStoreValue) any {
	switch v.ControlType {
	case protocol.DataStoreControlDouble:
		return finite(v.DoubleValue)
	case protocol.DataStoreControlBoolean:
		return v.BoolValue
	}
	return clip(v.StringValue, maxStoredText)
}

// setVariable gives false when there is no room for it.
func (x *screenState) setVariable(name string, v storedValue) bool {
	if x.store == nil {
		x.store = map[string]storedValue{}
	}
	size := func(v storedValue) int {
		text, _ := v.value.(string)
		return len(name) + len(text)
	}
	old, known := x.store[name]
	grown := size(v)
	if known {
		grown -= size(old)
	}
	if !known && len(x.store) >= maxStored || x.storeBytes+grown > maxStoredBytes {
		return false
	}
	x.store[name], x.storeBytes = v, x.storeBytes+grown
	return true
}

func (x *screenState) dropVariable(name string) {
	text, _ := x.store[name].value.(string)
	x.storeBytes -= len(name) + len(text)
	delete(x.store, name)
}

func (s *session) updateStore(list []protocol.DataStoreChangeEntry) {
	set := func(name string, v protocol.DataStoreValue, count uint32) {
		if !s.screen.setVariable(clip(name, 1024), storedValue{storeValue(v), count}) {
			s.problem("the data store is full at %d variables and %d MiB", maxStored, maxStoredBytes>>20)
		}
	}
	for _, e := range list {
		switch e.ChangeType {
		case protocol.DataStoreChangeTypeUpdate:
			set(e.Update.VariableName, e.Update.Value, e.Update.UpdateCount)
		case protocol.DataStoreChangeTypeChange:
			set(e.Change.VariableName, e.Change.NewValue, e.Change.UpdateCount)
		case protocol.DataStoreChangeTypeRemoval:
			// Removing a variable removes what is inside it too.
			name := clip(e.Removal.VariableName, 1024)
			for key := range s.screen.store {
				if key == name || strings.HasPrefix(key, name+".") || strings.HasPrefix(key, name+"[") {
					s.screen.dropVariable(key)
				}
			}
		}
	}
}

func (s *session) showScreen(p *packet.ClientBoundDataDrivenUIShowScreen) {
	d := dataScreen{id: clip(p.ScreenID, 256), form: p.FormID, since: s.tick}
	if v, ok := p.DataInstanceID.Value(); ok {
		d.instance = &v
	}
	x := &s.screen
	x.screens = slices.DeleteFunc(x.screens, func(o dataScreen) bool { return o.form == d.form })
	if len(x.screens) < maxScreens {
		x.screens = append(x.screens, d)
		x.opened++
	}
}

func (s *session) closeScreens(id protocol.Optional[uint32]) error {
	form, one := id.Value()
	reason := packet.DataDrivenScreenCloseReasonProgrammaticCloseAll
	if one {
		reason = packet.DataDrivenScreenCloseReasonProgrammaticClose
	}
	for _, d := range slices.Clone(s.screen.screens) {
		if one && d.form != form {
			continue
		}
		if err := s.closeScreen(d, reason); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) closeScreen(d dataScreen, reason string) error {
	x := &s.screen
	x.screens = slices.DeleteFunc(x.screens, func(o dataScreen) bool { return o.form == d.form })
	s.answered(object{"kind": "screen", "screen": d.id, "form_id": d.form, "reason": reason})
	return s.send(&packet.ServerBoundDataDrivenScreenClosed{FormID: d.form, CloseReason: reason})
}

// setStored changes a variable from the client's side.
func (s *session) setStored(name string, value any) error {
	old, ok := s.screen.store[name]
	if !ok {
		return fmt.Errorf("the data store has no %q", name)
	}
	v := protocol.DataStoreValue{}
	switch x := value.(type) {
	case float64:
		v.ControlType, v.DoubleValue = protocol.DataStoreControlDouble, x
	case bool:
		v.ControlType, v.BoolValue = protocol.DataStoreControlBoolean, x
	case string:
		v.ControlType, v.StringValue = protocol.DataStoreControlString, x
	default:
		return fmt.Errorf("%q takes a number, a text, true or false", name)
	}
	if !s.screen.setVariable(name, storedValue{storeValue(v), old.count + 1}) {
		return fmt.Errorf("the data store is full")
	}
	return s.send(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: name, Value: v, UpdateCount: old.count + 1}})
}

// root is how the names of a screen's variables start: each screen has its own.
func (d dataScreen) root() string {
	kind := d.id
	if _, after, ok := strings.Cut(d.id, ":"); ok {
		kind = after
	}
	instance := uint32(0)
	if d.instance != nil {
		instance = *d.instance
	}
	return fmt.Sprintf("minecraft.%s_data_%d.", kind, instance)
}

// A part of a screen. One of the layout says what it is by the one variable
// whose name ends in _visible and that is true.
type screenPart struct {
	Part        string       `json:"part"`
	Type        string       `json:"type"`
	Text        string       `json:"text,omitempty"`
	Description string       `json:"description,omitempty"`
	Tooltip     string       `json:"tooltip,omitempty"`
	Visible     bool         `json:"visible"`
	Disabled    bool         `json:"disabled"`
	Value       any          `json:"value,omitempty"`
	Items       []screenItem `json:"items,omitempty"`
	Range       *screenRange `json:"range,omitempty"`
	Image       *screenImage `json:"image,omitempty"`
	// Press is the variable that counts the clicks, Set the one that holds the value.
	Press   string         `json:"press,omitempty"`
	Set     string         `json:"set,omitempty"`
	Problem string         `json:"problem,omitempty"`
	Fields  map[string]any `json:"fields"`
	order   int
}

type screenItem struct {
	Value       float64 `json:"value"`
	Label       string  `json:"label"`
	Description string  `json:"description,omitempty"`
}

type screenRange struct {
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Step float64 `json:"step"`
}

type screenImage struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Pack string `json:"pack"`
	// Width is the share of the form's width.
	Width float64 `json:"width"`
	// Found is false when no pack of the server has it.
	Found   bool `json:"found"`
	picture *image.NRGBA
}

// What a screen shows now.
type screenView struct {
	screen   dataScreen
	title    string
	cross    bool
	across   bool
	parts    []screenPart
	problems []string
}

// The variables that a part of each kind has: s is a text, n a number, b true or
// false.
var partFields = map[string]string{
	"header": "text:s", "label": "text:s", "divider": "", "spacer": "",
	"button":    "label:s onClick:n",
	"toggle":    "label:s toggled:b",
	"slider":    "label:s value:n minValue:n maxValue:n step:n",
	"dropdown":  "label:s value:n items:s",
	"textfield": "label:s text:s",
	"image":     "image_src:s image_pack:s image_width:n",
}

var partName = regexp.MustCompile(`^(layout\[(\d{1,6})\]|closeButton|button(\d{1,3}))\.(.+)$`)

func (s *session) readScreen(d dataScreen) screenView {
	v := screenView{screen: d}
	root := d.root()
	own, parts := map[string]any{}, map[string]*screenPart{}
	for name, stored := range s.screen.store {
		rest, ok := strings.CutPrefix(name, root)
		if !ok {
			continue
		}
		m := partName.FindStringSubmatch(rest)
		if m == nil {
			own[rest] = stored.value
			continue
		}
		e := parts[m[1]]
		if e == nil {
			e = &screenPart{Part: m[1], Fields: map[string]any{}, order: 1 << 30}
			if n := m[2] + m[3]; n != "" {
				e.order, _ = strconv.Atoi(n)
			}
			parts[m[1]] = e
		}
		e.Fields[m[4]] = stored.value
	}
	if len(own)+len(parts) == 0 {
		v.problems = append(v.problems, "the data store has no variable that starts with "+root+", so the screen is empty")
		return v
	}
	v.title = s.said(own, "title")
	v.cross, _ = own["top_close_button_visible"].(bool)
	v.across, _ = own["is_horizontal"].(bool)
	if _, ok := own["body"]; ok {
		v.parts = append(v.parts, screenPart{Part: "body", Type: "label", Text: s.said(own, "body"), Visible: true, Fields: map[string]any{"text": own["body"]}, order: -1})
	}
	// The layout is as long as the server says, whatever else is in the store.
	length, listed := own["layout.length"].(float64)
	for i := range int(max(0, min(maxFormParts, length))) {
		if name := fmt.Sprintf("layout[%d]", i); parts[name] == nil {
			parts[name] = &screenPart{Part: name, Fields: map[string]any{}, order: i}
		}
	}
	for _, e := range parts {
		s.readPart(e, root)
		if strings.HasPrefix(e.Part, "layout[") && listed && float64(e.order) >= length {
			e.Visible, e.Problem = false, fmt.Sprintf("%s is behind layout.length, which is %s", e.Part, formatNumber(length))
		}
		v.parts = append(v.parts, *e)
	}
	slices.SortFunc(v.parts, func(a, b screenPart) int {
		if a.order != b.order {
			return a.order - b.order
		}
		return strings.Compare(a.Part, b.Part)
	})
	if !listed && strings.HasSuffix(d.id, ":custom_form") {
		v.problems = append(v.problems, "layout.length is not there")
	}
	for _, e := range v.parts {
		if e.Problem != "" {
			v.problems = append(v.problems, e.Problem)
		}
	}
	return v
}

// said reads a text of a screen: raw text where the server marks it as an object.
func (s *session) said(fields map[string]any, name string) string {
	text, _ := fields[name].(string)
	if object, _ := fields[name+".__is_object"].(bool); object {
		return s.rawText(text)
	}
	return s.keys(clip(text, maxFormText))
}

func (s *session) readPart(e *screenPart, root string) {
	complain := func(format string, args ...any) {
		if e.Problem == "" {
			e.Problem = e.Part + " " + fmt.Sprintf(format, args...)
		}
	}
	var kinds []string
	for name, value := range e.Fields {
		if kind, ok := strings.CutSuffix(name, "_visible"); ok && value == true {
			kinds = append(kinds, kind)
		}
	}
	slices.Sort(kinds)
	switch {
	case len(kinds) > 0:
		e.Type = clip(kinds[0], 64)
	case strings.HasPrefix(e.Part, "button"):
		// The buttons of a message box say so by their name alone.
		e.Type = "button"
	default:
		complain("says by no variable that ends in _visible what it is")
		return
	}
	if len(kinds) > 1 {
		complain("is a %s at once", strings.Join(kinds[:min(len(kinds), 4)], " and a "))
	}
	fields, known := partFields[e.Type]
	if !known {
		complain("is a %s, which this client does not know", e.Type)
	}
	for _, f := range strings.Fields(fields) {
		name, want, _ := strings.Cut(f, ":")
		switch value := e.Fields[name].(type) {
		case nil:
			complain("is a %s without %s", e.Type, name)
		case string:
			if want != "s" {
				complain("is a %s whose %s is a text", e.Type, name)
			}
		case float64:
			if want != "n" {
				complain("is a %s whose %s is the number %s", e.Type, name, formatNumber(value))
			}
		case bool:
			if want != "b" {
				complain("is a %s whose %s is %t", e.Type, name, value)
			}
		}
	}
	visible, said := e.Fields["visible"].(bool)
	if !said {
		complain("is a %s without visible", e.Type)
	}
	e.Visible = visible || !said
	e.Disabled, _ = e.Fields["disabled"].(bool)
	number := func(name string) float64 { n, _ := e.Fields[name].(float64); return n }
	e.Text, e.Description, e.Tooltip = s.said(e.Fields, "label"), s.said(e.Fields, "description"), s.said(e.Fields, "tooltip")
	variable := func(name string) string {
		if _, ok := e.Fields[name]; !ok {
			return ""
		}
		return root + e.Part + "." + name
	}
	switch e.Type {
	case "header", "label":
		e.Text = s.said(e.Fields, "text")
	case "button":
		e.Press = variable("onClick")
	case "toggle":
		e.Set, e.Value = variable("toggled"), e.Fields["toggled"]
	case "textfield":
		e.Set, e.Value = variable("text"), e.Fields["text"]
	case "slider":
		e.Set, e.Value = variable("value"), e.Fields["value"]
		e.Range = &screenRange{number("minValue"), number("maxValue"), number("step")}
		if e.Range.Step <= 0 {
			complain("is a slider whose step is not above 0")
			e.Range.Step = 1
		}
	case "dropdown":
		e.Set, e.Value = variable("value"), e.Fields["value"]
		var err error
		if e.Items, err = s.readItems(e.Fields); err != nil {
			complain("is a dropdown whose items %v", err)
		}
	case "image":
		src, _ := e.Fields["image_src"].(string)
		pack, _ := e.Fields["image_pack"].(string)
		e.Image = &screenImage{Type: "path", Data: clip(src, 1024), Pack: clip(pack, 256), Width: number("image_width")}
		if e.Image.Width <= 0 || e.Image.Width > 1 {
			e.Image.Width = 1
		}
		if err := s.findPicture(e.Image); err != nil {
			complain("%v", err)
		}
		e.Tooltip = s.said(e.Fields, "image_tooltip")
		if clickable, _ := e.Fields["image_clickable"].(bool); clickable {
			e.Press = variable("image_onClick")
		}
	}
}

// findPicture takes a picture from the packs. The name of the pack is only
// compared, as the packs are one here.
func (s *session) findPicture(i *screenImage) error {
	if s.assets == nil {
		return errors.New("is an image, and there are no packs")
	}
	im, err := s.assets.texture(i.Data)
	if err == nil {
		i.picture, i.Found = im, true
	}
	switch {
	case i.Pack == "vanilla" && err != nil:
		return fmt.Errorf("is an image of the game's own, %s, which this client does not have", i.Data)
	case err != nil:
		return err
	case i.Pack != "vanilla" && !s.assets.packs[strings.ToLower(i.Pack)]:
		return fmt.Errorf("is an image of the pack %q, which the server did not send", i.Pack)
	}
	return nil
}

func (s *session) readItems(fields map[string]any) ([]screenItem, error) {
	if array, _ := fields["items.__is_array"].(bool); !array {
		return nil, errors.New("are a text, as items.__is_array is not true")
	}
	text, _ := fields["items"].(string)
	var list []struct {
		Value              *float64
		Label, Description json.RawMessage
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, fmt.Errorf("are not a list: %s", clip(err.Error(), 200))
	}
	items := make([]screenItem, 0, min(len(list), maxFormOptions))
	for _, o := range list[:min(len(list), maxFormOptions)] {
		if o.Value == nil {
			return items, errors.New("have one without a value")
		}
		items = append(items, screenItem{finite(*o.Value), s.formText(o.Label), s.formText(o.Description)})
	}
	return items, nil
}

// element is an input in the words of a form.
func (e *screenPart) element() formElement {
	f := formElement{Type: e.Type, Text: e.Text, Value: e.Value}
	switch e.Type {
	case "slider":
		f.Min, f.Max, f.Step = e.Range.Min, e.Range.Max, e.Range.Step
	case "textfield":
		f.Type = "input"
	case "dropdown":
		f.Value = slices.IndexFunc(e.Items, func(o screenItem) bool { return e.Value == any(o.Value) })
		for _, o := range e.Items {
			f.Options = append(f.Options, o.Label)
		}
	}
	return f
}

// take checks a value as the client's own widget would, and gives what the
// variable becomes.
func (e *screenPart) take(value any) (any, error) {
	f := e.element()
	f.Text = e.name()
	if e.Type != "dropdown" {
		err := f.set(value)
		return f.Value, err
	}
	var all []string
	for _, o := range e.Items {
		name, ok := value.(string)
		if value == any(o.Value) || ok && (o.Label == name || strings.EqualFold(trimColor(o.Label), strings.TrimSpace(name))) {
			return o.Value, nil
		}
		if len(all) < 32 {
			all = append(all, fmt.Sprintf("%s %q", formatNumber(o.Value), trimColor(o.Label)))
		}
	}
	return nil, fmt.Errorf("%q has no item %v, there are: %s", plainText(f.Text), value, strings.Join(all, ", "))
}

// name is what a player would call a part: its label, or what a picture shows.
func (e *screenPart) name() string {
	if e.Image != nil {
		return cmp.Or(e.Tooltip, e.Image.Data)
	}
	return cmp.Or(e.Text, e.Part)
}

func (e *screenPart) is(name string) bool {
	return name != "" && (e.Part == name || e.Press == name || e.Set == name || strings.EqualFold(trimColor(e.name()), strings.TrimSpace(name)))
}

// reach finds the part that a player means by a name, and refuses one that a
// client does not let anyone use.
func (v *screenView) reach(name, what string, usable func(*screenPart) bool) (*screenPart, error) {
	var found *screenPart
	rank := func(e *screenPart) int { return boolInt(e.Visible)*2 + boolInt(!e.Disabled) }
	var all []string
	for i := range v.parts {
		e := &v.parts[i]
		if !usable(e) {
			continue
		}
		if e.is(name) && (found == nil || rank(e) > rank(found)) {
			found = e
		}
		if e.Visible && len(all) < 32 {
			all = append(all, fmt.Sprintf("%s %q", e.Part, trimColor(e.name())))
		}
	}
	if found == nil {
		return nil, fmt.Errorf("the screen has no %s %q, there are: %s", what, name, strings.Join(all, ", "))
	}
	return found, found.reachable()
}

func (e *screenPart) reachable() error {
	switch {
	case !e.Visible:
		return fmt.Errorf("%s %q is not visible, so a player cannot use it", e.Part, trimColor(e.name()))
	case e.Disabled:
		return fmt.Errorf("%s %q is disabled, so a player cannot use it", e.Part, trimColor(e.name()))
	}
	return nil
}

func (s *session) pressScreen(button any, values map[string]any) (string, error) {
	if button == nil && len(values) == 0 {
		return "", errors.New("give a button, or values by the label or the part of an input")
	}
	d := s.screen.screens[len(s.screen.screens)-1]
	v := s.readScreen(d)
	// Everything is checked before the first change goes out.
	type change struct {
		part  *screenPart
		value any
	}
	var changes []change
	for _, key := range slices.Sorted(maps.Keys(values)) {
		e, err := v.reach(key, "input", func(e *screenPart) bool { return e.Set != "" })
		if err != nil {
			return "", err
		}
		value, err := e.take(values[key])
		if err != nil {
			return "", err
		}
		changes = append(changes, change{e, value})
	}
	slices.SortStableFunc(changes, func(a, b change) int { return a.part.order - b.part.order })
	var pressed *screenPart
	if button != nil {
		var err error
		if pressed, err = v.button(button); err != nil {
			return "", err
		}
	}
	for _, c := range changes {
		if err := s.setStored(c.part.Set, c.value); err != nil {
			return "", err
		}
	}
	if pressed == nil {
		return "set values", nil
	}
	clicks, _ := s.screen.store[pressed.Press].value.(float64)
	if err := s.setStored(pressed.Press, clicks+1); err != nil {
		return "", err
	}
	did := "pressed " + trimColor(pressed.name())
	if pressed.Part == "closeButton" || d.id == messageBox {
		return did, s.closeScreen(d, packet.DataDrivenScreenCloseReasonClientCanceled)
	}
	return did, nil
}

// buttons are what a player sees to press, in the order of their numbers.
func (v *screenView) buttons() []*screenPart {
	var list []*screenPart
	for i := range v.parts {
		if e := &v.parts[i]; e.Press != "" && e.Visible {
			list = append(list, e)
		}
	}
	return list
}

func (v *screenView) button(button any) (*screenPart, error) {
	name, isText := button.(string)
	if isText {
		e, err := v.reach(name, "button", func(e *screenPart) bool { return e.Press != "" })
		if e != nil {
			return e, err
		}
	}
	list := v.buttons()
	labels := make([]string, len(list))
	for i, e := range list {
		labels[i] = e.name()
	}
	at, err := buttonIndex(labels, button)
	if err != nil {
		return nil, err
	}
	return list[at], list[at].reachable()
}

// checkScreens says what of the open screens cannot be read, once the server
// had a second to send their variables.
func (s *session) checkScreens() {
	if s.tick%20 != 0 {
		return
	}
	for _, d := range s.screen.screens {
		if s.tick-d.since < 20 {
			continue
		}
		for _, p := range s.readScreen(d).problems {
			s.problem("%s, form %d: %s", d.id, d.form, p)
		}
	}
}

func (s *session) screensState() []object {
	out := []object{}
	for _, d := range s.screen.screens {
		v := s.readScreen(d)
		row := object{"screen": d.id, "form_id": d.form, "title": v.title, "elements": append([]screenPart{}, v.parts...), "top_close_button": v.cross,
			"variables": d.root(), "problems": append([]string{}, v.problems...)}
		if d.instance != nil {
			row["data_instance"] = *d.instance
		}
		out = append(out, row)
	}
	return out
}

// dialog is the screen in the words of the Java tools.
func (v screenView) dialog() object {
	body, inputs, buttons, images := []string{}, []object{}, []object{}, []*screenImage{}
	for i := range v.parts {
		e := &v.parts[i]
		if !e.Visible {
			continue
		}
		if e.Image != nil {
			images = append(images, e.Image)
		}
		row := object{"label": e.Text, "part": e.Part}
		for name, text := range map[string]string{"description": e.Description, "tooltip": e.Tooltip} {
			if text != "" {
				row[name] = text
			}
		}
		if e.Disabled {
			row["disabled"] = true
		}
		switch {
		case e.Press != "":
			row["button"], row["action"] = len(buttons), e.Press
			if e.Image != nil {
				row["image"], row["label"] = e.Image, e.name()
			}
			buttons = append(buttons, row)
		case e.Set != "":
			f := e.element()
			row["key"], row["type"], row["value"], row["variable"] = e.Part, f.Type, e.Value, e.Set
			switch e.Type {
			case "slider":
				row["min"], row["max"], row["step"] = f.Min, f.Max, f.Step
			case "dropdown":
				row["options"], row["items"] = append([]string{}, f.Options...), append([]screenItem{}, e.Items...)
				if at := f.Value.(int); at >= 0 {
					row["selected"] = f.Options[at]
				}
			}
			inputs = append(inputs, row)
		case e.Type == "header" || e.Type == "label":
			body = append(body, e.Text)
		}
	}
	return object{"kind": "screen", "screen": v.screen.id, "form_id": v.screen.form, "title": v.title, "body": body, "images": images, "inputs": inputs, "buttons": buttons}
}

func (s *session) drawDataScreen(c *canvas) {
	v := s.readScreen(s.screen.screens[len(s.screen.screens)-1])
	var rows [][]*screenPart
	var last *screenPart
	for i := range v.parts {
		e := &v.parts[i]
		switch {
		case !e.Visible:
		case e.Part == "closeButton":
			last = e
		case v.across && e.Type == "button" && len(rows) > 0 && rows[len(rows)-1][0].Type == "button":
			rows[len(rows)-1] = append(rows[len(rows)-1], e)
		default:
			rows = append(rows, []*screenPart{e})
		}
	}
	draw := func(c *canvas) int {
		w, h := min(c.w-20, panelWidth), c.h-24
		if v.screen.id == messageBox {
			h = min(h, 120)
		}
		px, py := c.panel(v.title, w, h)
		if v.cross {
			c.text("x", px+w-8, py+4, 1, inkColor, 1, .5, false)
		}
		x, y, bottom := px+8, py+18, py+h-4
		w -= 16
		if len(v.parts) == 0 {
			return y + c.paragraph(strings.Join(v.problems, "\n"), x, y, w, 6, 0xff6060, 1)
		}
		if last != nil {
			bottom -= 18
			s.drawPart(c, last, x, bottom+4, w, 1)
		}
		shrink := imageScale(rows, w, h/2)
		end := c.stack(len(rows), x, y, w, bottom, func(c *canvas, i, y int) int {
			tall, n := 0, len(rows[i])
			for k, e := range rows[i] {
				tall = max(tall, s.drawPart(c, e, x+k*(w+4)/n, y, (w+4)/n-4, shrink))
			}
			return tall
		})
		return end - bottom + c.h
	}
	draw(c.roomFor(draw))
}

// imageScale makes the pictures of a form smaller, all alike, when they would
// push everything else out of a screen that does not scroll here.
func imageScale(rows [][]*screenPart, w, room int) float64 {
	tall := 0.
	for _, row := range rows {
		if e := row[0]; e.Image != nil && e.Image.Found {
			tall += e.Image.Width * float64(w) * e.Image.shape()
		}
	}
	return min(1, float64(room)/max(1, tall))
}

func (i *screenImage) shape() float64 {
	return float64(i.picture.Rect.Dy()) / float64(max(1, i.picture.Rect.Dx()))
}

func (s *session) drawPart(c *canvas, e *screenPart, x, y, w int, shrink float64) int {
	used := 0
	switch e.Type {
	case "button":
		used = c.button(e.Text, x, y, w, 0x555a63)
	case "spacer":
		used = 8
	case "image":
		if !e.Image.Found {
			c.frame(x, y, w, 14, panelEdge, 1)
			c.paragraph(e.Image.Data, x+4, y+3, w-8, 1, 0x8a8d94, 1)
			used = 14
			break
		}
		wide := max(1, e.Image.Width*float64(w)*shrink)
		used = max(1, int(wide*e.Image.shape()))
		c.picture(e.Image.picture, 0, 0, 1, 1, x+(w-int(wide))/2, y, int(wide), used, inkColor, 1)
	default:
		if _, known := partFields[e.Type]; !known {
			used = c.paragraph("["+e.Type+"]", x, y, w, 1, 0x8a8d94, 1)
			break
		}
		f := e.element()
		used = s.drawElement(c, &f, nil, f.Type, x, y, w)
	}
	if e.Description != "" {
		used += 1 + c.paragraph(e.Description, x, y+used+1, w, 2, 0xb0b0b0, 1)
	}
	if e.Disabled {
		c.rect(x, y, w, used, panelColor, .6)
	}
	return used
}
