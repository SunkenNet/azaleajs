package bedrock

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A form the server shows: a list of buttons, a question with two, or a page of
// inputs. This client keeps it open until it is answered, as a player would.
type form struct {
	ID       uint32        `json:"id"`
	Type     string        `json:"type"`
	Title    string        `json:"title"`
	Content  string        `json:"content,omitempty"`
	Buttons  []formButton  `json:"buttons,omitempty"`
	Elements []formElement `json:"elements,omitempty"`
	Submit   string        `json:"submit,omitempty"`
	Icon     *formImage    `json:"icon,omitempty"`
	Data     string        `json:"data"`
	Problem  string        `json:"problem,omitempty"`
}

type formImage struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

type formButton struct {
	Text  string     `json:"text"`
	Image *formImage `json:"image,omitempty"`
}

type formElement struct {
	Type        string   `json:"type"`
	Text        string   `json:"text,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Tooltip     string   `json:"tooltip,omitempty"`
	Options     []string `json:"options,omitempty"`
	Min         float64  `json:"min,omitempty"`
	Max         float64  `json:"max,omitempty"`
	Step        float64  `json:"step,omitempty"`
	// Value is what the element holds now. It starts as the default.
	Value any `json:"value"`
	// Button is the button's number in a list that also has other things.
	Button *int `json:"button,omitempty"`
}

const (
	maxFormParts   = 2048
	maxFormOptions = 2048
	maxFormText    = 1 << 15
)

// formText reads a field that is a string or a text object.
func (s *session) formText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return clip(s.readText(text), maxFormText)
	}
	if len(raw) > 0 && raw[0] == '{' {
		return clip(s.rawText(string(raw)), maxFormText)
	}
	if string(raw) == "null" {
		return ""
	}
	return clip(strings.Trim(string(raw), `"`), 256)
}

func (s *session) newForm(id uint32, data []byte) *form {
	f := &form{ID: id, Data: clip(string(data), 1<<20)}
	if len(data) > 1<<20 {
		f.Problem = "larger than 1 MiB"
		return f
	}
	var doc struct {
		Type     string
		Title    json.RawMessage
		Content  json.RawMessage
		Buttons  []json.RawMessage
		Elements []json.RawMessage
		Button1  json.RawMessage
		Button2  json.RawMessage
		Submit   json.RawMessage
		Icon     *formImage
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		f.Problem = clip(err.Error(), 256)
		s.problem("form %d: %v", id, err)
		return f
	}
	f.Type, f.Title, f.Icon = clip(doc.Type, 64), s.formText(doc.Title), clipImage(doc.Icon)
	switch doc.Type {
	case "form":
		f.Content = s.formText(doc.Content)
		for _, raw := range doc.Buttons[:min(len(doc.Buttons), maxFormParts)] {
			f.addButton(s.formButton(raw))
		}
		for _, raw := range doc.Elements[:min(len(doc.Elements), maxFormParts)] {
			var kind struct{ Type string }
			_ = json.Unmarshal(raw, &kind)
			if kind.Type == "button" || kind.Type == "" {
				f.addButton(s.formButton(raw))
			} else {
				f.Elements = append(f.Elements, s.formElement(raw))
			}
		}
	case "modal":
		f.Content = s.formText(doc.Content)
		f.addButton(formButton{Text: s.formText(doc.Button1)})
		f.addButton(formButton{Text: s.formText(doc.Button2)})
	case "custom_form":
		var list []json.RawMessage
		if err := json.Unmarshal(doc.Content, &list); err != nil {
			f.Problem = "content is not a list"
		}
		for _, raw := range list[:min(len(list), maxFormParts)] {
			f.Elements = append(f.Elements, s.formElement(raw))
		}
		f.Submit = s.formText(doc.Submit)
	default:
		f.Problem = fmt.Sprintf("unknown type %q", f.Type)
		s.problem("form %d: %s", id, f.Problem)
	}
	return f
}

func clipImage(i *formImage) *formImage {
	if i == nil || i.Data == "" {
		return nil
	}
	return &formImage{clip(i.Type, 32), clip(i.Data, 2048)}
}

func (f *form) addButton(b formButton) {
	n := len(f.Buttons)
	f.Buttons = append(f.Buttons, b)
	f.Elements = append(f.Elements, formElement{Type: "button", Text: b.Text, Button: &n})
}

func (s *session) formButton(raw json.RawMessage) formButton {
	var b struct {
		Text  json.RawMessage
		Image *formImage
	}
	_ = json.Unmarshal(raw, &b)
	return formButton{s.formText(b.Text), clipImage(b.Image)}
}

func (s *session) formElement(raw json.RawMessage) formElement {
	var d struct {
		Type        string
		Text        json.RawMessage
		Placeholder json.RawMessage
		Tooltip     json.RawMessage
		Default     json.RawMessage
		Options     []json.RawMessage
		Steps       []json.RawMessage
		Min, Max    float64
		Step        float64
	}
	_ = json.Unmarshal(raw, &d)
	e := formElement{Type: clip(d.Type, 32), Text: s.formText(d.Text), Placeholder: s.formText(d.Placeholder), Tooltip: s.formText(d.Tooltip)}
	number := func() float64 {
		var n float64
		_ = json.Unmarshal(d.Default, &n)
		return n
	}
	switch d.Type {
	case "input":
		text := ""
		_ = json.Unmarshal(d.Default, &text)
		e.Value = clip(text, maxFormText)
	case "toggle":
		on := false
		_ = json.Unmarshal(d.Default, &on)
		e.Value = on
	case "slider":
		e.Min, e.Max, e.Step = d.Min, d.Max, d.Step
		if e.Step <= 0 {
			e.Step = 1
		}
		e.Value = e.Min
		if len(d.Default) > 0 {
			e.Value = max(e.Min, min(e.Max, number()))
		}
	case "dropdown", "step_slider":
		list := d.Options
		if d.Type == "step_slider" {
			list = d.Steps
		}
		for _, o := range list[:min(len(list), maxFormOptions)] {
			e.Options = append(e.Options, s.formText(o))
		}
		e.Value = max(0, min(len(e.Options)-1, int(number())))
	}
	return e
}

// set gives an element a value as a player could choose it.
func (e *formElement) set(v any) error {
	switch e.Type {
	case "input":
		text, ok := v.(string)
		if !ok {
			return fmt.Errorf("%q takes a text", plainText(e.Text))
		}
		e.Value = text
	case "toggle":
		on, ok := v.(bool)
		if !ok {
			return fmt.Errorf("%q takes true or false", plainText(e.Text))
		}
		e.Value = on
	case "slider":
		n, ok := v.(float64)
		if !ok || n < e.Min-1e-9 || n > e.Max+1e-9 {
			return fmt.Errorf("%q takes a number from %s to %s", plainText(e.Text), formatNumber(e.Min), formatNumber(e.Max))
		}
		e.Value = e.Min + math.Round((n-e.Min)/e.Step)*e.Step
	case "dropdown", "step_slider":
		if name, ok := v.(string); ok {
			for i, o := range e.Options {
				if o == name || strings.EqualFold(trimColor(o), strings.TrimSpace(name)) {
					e.Value = i
					return nil
				}
			}
			return fmt.Errorf("%q has no option %q", plainText(e.Text), name)
		}
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) || n < 0 || int(n) >= len(e.Options) {
			return fmt.Errorf("%q takes an option by name, or its number from 0 to %d", plainText(e.Text), len(e.Options)-1)
		}
		e.Value = int(n)
	default:
		return fmt.Errorf("a %s takes no value", e.Type)
	}
	return nil
}

func (e *formElement) input() bool {
	switch e.Type {
	case "input", "toggle", "slider", "dropdown", "step_slider":
		return true
	}
	return false
}

// fill sets elements by their number or by their text.
func (f *form) fill(values map[string]any) error {
	for _, key := range slices.Sorted(maps.Keys(values)) {
		at := -1
		if n, err := strconv.Atoi(key); err == nil && n >= 0 && n < len(f.Elements) {
			at = n
		} else {
			for i, e := range f.Elements {
				if e.input() && strings.EqualFold(trimColor(e.Text), strings.TrimSpace(key)) {
					at = i
					break
				}
			}
		}
		if at < 0 {
			return fmt.Errorf("the form has no input %q", key)
		}
		if err := f.Elements[at].set(values[key]); err != nil {
			return err
		}
	}
	return nil
}

// button finds a button by its number or its text.
func buttonIndex(labels []string, button any) (int, error) {
	switch b := button.(type) {
	case float64:
		if b == math.Trunc(b) && b >= 0 && int(b) < len(labels) {
			return int(b), nil
		}
	case string:
		for i, label := range labels {
			if label == b || strings.EqualFold(trimColor(label), strings.TrimSpace(b)) {
				return i, nil
			}
		}
		if n, err := strconv.Atoi(b); err == nil && n >= 0 && n < len(labels) {
			return n, nil
		}
	}
	clean := make([]string, len(labels))
	for i, l := range labels {
		clean[i] = fmt.Sprintf("%d %q", i, trimColor(l))
	}
	return 0, fmt.Errorf("no button %v, there are: %s", button, strings.Join(clean, ", "))
}

func (f *form) answer(button any, values map[string]any) ([]byte, string, error) {
	switch f.Type {
	case "custom_form":
		if err := f.fill(values); err != nil {
			return nil, "", err
		}
		out := make([]any, len(f.Elements))
		for i, e := range f.Elements {
			if e.input() {
				out[i] = e.Value
			}
		}
		data, err := json.Marshal(out)
		return data, "submitted", err
	case "form", "modal":
		labels := make([]string, len(f.Buttons))
		for i, b := range f.Buttons {
			labels[i] = b.Text
		}
		if yes, ok := button.(bool); ok && f.Type == "modal" {
			button = float64(boolInt(!yes))
		}
		i, err := buttonIndex(labels, button)
		if err != nil {
			return nil, "", err
		}
		if f.Type == "modal" {
			return strconv.AppendBool(nil, i == 0), "pressed " + trimColor(labels[i]), nil
		}
		return strconv.AppendInt(nil, int64(i), 10), "pressed " + trimColor(labels[i]), nil
	}
	return nil, "", fmt.Errorf("a form of type %q cannot be answered", f.Type)
}

// dialogue is what an NPC says, with its buttons.
type dialogue struct {
	unique  int64
	Name    string         `json:"name"`
	Text    string         `json:"text"`
	Scene   string         `json:"scene"`
	Buttons []string       `json:"buttons"`
	Actions []dialogAction `json:"actions"`
	NPC     string         `json:"npc"`
}

type dialogAction struct {
	Name string `json:"name"`
	Text string `json:"text,omitempty"`
	// Mode tells when it runs: button, on_close or on_open.
	Mode string `json:"mode"`
	Type int    `json:"type"`
}

func (s *session) openDialogue(p *packet.NPCDialogue) error {
	if p.ActionType == packet.NPCDialogueActionClose {
		s.screen.dialogue = nil
		s.answered(object{"kind": "npc", "closed_by": "server"})
		return nil
	}
	d := &dialogue{unique: int64(p.EntityUniqueID), Name: s.readText(p.NPCName), Text: clip(s.readText(p.Dialogue), maxFormText), Scene: clip(p.SceneName, 512),
		NPC: formatID(int64(p.EntityUniqueID)), Buttons: []string{}, Actions: []dialogAction{}}
	source := p.ActionJSON
	if strings.TrimSpace(source) == "" {
		// Without buttons of its own a dialogue has those of the entity.
		if a := s.byUnique(d.unique); a != nil {
			source, _ = a.meta[protocol.EntityDataKeyActions].(string)
		}
	}
	var list []struct {
		Name string `json:"button_name"`
		Text string `json:"text"`
		Mode int    `json:"mode"`
		Type int    `json:"type"`
	}
	if source != "" && len(source) < 1<<20 {
		if err := json.Unmarshal([]byte(source), &list); err != nil {
			s.problem("NPC dialogue: %v", err)
		}
	}
	for _, a := range list[:min(len(list), 64)] {
		name := s.readText(a.Name)
		d.Actions = append(d.Actions, dialogAction{name, clip(a.Text, 1024), named([]string{"button", "on_close", "on_open"}, a.Mode), a.Type})
		if a.Mode == 0 {
			d.Buttons = append(d.Buttons, name)
		}
	}
	s.screen.dialogue = d
	s.screen.opened++
	if slices.ContainsFunc(d.Actions, func(a dialogAction) bool { return a.Mode == "on_open" }) {
		return s.npcRequest(d, packet.NPCRequestActionExecuteOpeningCommands, 0)
	}
	return nil
}

func (s *session) npcRequest(d *dialogue, kind byte, action int) error {
	runtime := uint64(d.unique)
	if a := s.byUnique(d.unique); a != nil {
		runtime = a.ID
	}
	return s.send(&packet.NPCRequest{EntityRuntimeID: runtime, RequestType: kind, ActionType: byte(action), SceneName: d.Scene})
}

// pressDialogue presses a button. Its number counts all actions.
func (s *session) pressDialogue(button any) (string, error) {
	d := s.screen.dialogue
	at, err := buttonIndex(d.Buttons, button)
	if err != nil {
		return "", err
	}
	seen := 0
	for i, a := range d.Actions {
		if a.Mode != "button" {
			continue
		}
		if seen == at {
			if err := s.npcRequest(d, packet.NPCRequestActionExecuteAction, i); err != nil {
				return "", err
			}
			break
		}
		seen++
	}
	return "pressed " + trimColor(d.Buttons[at]), s.closeDialogue()
}

func (s *session) closeDialogue() error {
	d := s.screen.dialogue
	s.screen.dialogue = nil
	return s.npcRequest(d, packet.NPCRequestActionExecuteClosingCommands, 0)
}

// dataScreen is a screen that the client draws from variables of the server,
// the data store, and that answers by changing some of them.
type dataScreen struct {
	id       string
	form     uint32
	instance *uint32
}

type storedValue struct {
	value any
	count uint32
}

const (
	maxStored  = 1 << 14
	maxScreens = 64
)

func storeValue(v protocol.DataStoreValue) any {
	switch v.ControlType {
	case protocol.DataStoreControlDouble:
		return finite(v.DoubleValue)
	case protocol.DataStoreControlBoolean:
		return v.BoolValue
	}
	return clip(v.StringValue, maxFormText)
}

func (x *screenState) updateStore(list []protocol.DataStoreChangeEntry) {
	if x.store == nil {
		x.store = map[string]storedValue{}
	}
	set := func(name string, v protocol.DataStoreValue, count uint32) {
		name = clip(name, 1024)
		if _, known := x.store[name]; known || len(x.store) < maxStored {
			x.store[name] = storedValue{storeValue(v), count}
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
			for key := range x.store {
				if key == name || strings.HasPrefix(key, name+".") || strings.HasPrefix(key, name+"[") {
					delete(x.store, key)
				}
			}
		}
	}
}

func (s *session) showScreen(p *packet.ClientBoundDataDrivenUIShowScreen) {
	d := dataScreen{id: clip(p.ScreenID, 256), form: p.FormID}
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
	x := &s.screen
	closing := slices.Clone(x.screens)
	for _, d := range closing {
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
	s.screen.store[name] = storedValue{storeValue(v), old.count + 1}
	return s.send(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: name, Value: v, UpdateCount: old.count + 1}})
}

// Parts of a data driven screen by the names of its variables: the list of its
// elements, and the buttons outside of it.
var screenPart = regexp.MustCompile(`^(.*?)((?:layout|elements|buttons)\[(\d+)\]|closeButton|submitButton|button\d+|title|header|body)(?:\.(.+))?$`)

type dataElement struct {
	Part    string         `json:"part"`
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Visible bool           `json:"visible"`
	Fields  map[string]any `json:"fields"`
	// press is the variable that counts the clicks.
	press string
	set   string
	order int
}

// dataElements reads the elements of the screens from the data store. The store
// says nothing of its layout, so the names of its variables have to.
func (s *session) dataElements() (string, []dataElement) {
	parts := map[string]*dataElement{}
	title := ""
	for _, name := range slices.Sorted(maps.Keys(s.screen.store)) {
		m := screenPart.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		value := s.screen.store[name].value
		if m[2] == "title" || m[2] == "header" {
			if text, ok := value.(string); ok && (m[4] == "" || m[4] == "text" || m[4] == "value") {
				title = s.readText(text)
			}
			continue
		}
		e := parts[m[2]]
		if e == nil {
			e = &dataElement{Part: m[2], Visible: true, Fields: map[string]any{}, order: 1 << 20}
			if m[3] != "" {
				e.order, _ = strconv.Atoi(m[3])
			}
			parts[m[2]] = e
		}
		field := m[4]
		e.Fields[field] = value
		lower := strings.ToLower(field)
		switch {
		case strings.HasSuffix(lower, "_visible"):
			if on, ok := value.(bool); ok && on {
				e.Type = strings.TrimSuffix(lower, "_visible")
			}
		case lower == "visible":
			e.Visible, _ = value.(bool)
		case lower == "label" || lower == "text" || lower == "title" || lower == "" && e.Text == "":
			if text, ok := value.(string); ok {
				e.Text = s.readText(text)
			}
		case strings.HasSuffix(lower, "onclick"):
			e.press = name
		case strings.HasSuffix(lower, "value") || lower == "toggled" || lower == "selected" || lower == "selectedindex":
			e.set = name
		}
	}
	list := make([]dataElement, 0, len(parts))
	for _, e := range parts {
		if e.Type == "" {
			switch {
			case e.press != "":
				e.Type = "button"
			case e.set != "":
				e.Type = "input"
			default:
				e.Type = "label"
			}
		}
		list = append(list, *e)
	}
	slices.SortFunc(list, func(a, b dataElement) int {
		if a.order != b.order {
			return a.order - b.order
		}
		return strings.Compare(a.Part, b.Part)
	})
	return title, list
}

func (s *session) pressScreen(button any, values map[string]any) (string, error) {
	_, elements := s.dataElements()
	for _, key := range slices.Sorted(maps.Keys(values)) {
		name := key
		for _, e := range elements {
			if e.set != "" && (e.Part == key || strings.EqualFold(trimColor(e.Text), key)) {
				name = e.set
			}
		}
		if err := s.setStored(name, values[key]); err != nil {
			return "", err
		}
	}
	if button == nil {
		if len(values) == 0 {
			return "", fmt.Errorf("give a button, or values by variable")
		}
		return "set values", nil
	}
	var labels []string
	var presses []dataElement
	for _, e := range elements {
		if e.press != "" && e.Visible {
			labels = append(labels, e.Text)
			presses = append(presses, e)
		}
	}
	name, isText := button.(string)
	at := slices.IndexFunc(presses, func(e dataElement) bool { return isText && (e.Part == name || e.press == name) })
	if at < 0 {
		var err error
		if at, err = buttonIndex(labels, button); err != nil {
			return "", err
		}
	}
	e := presses[at]
	clicks, _ := s.screen.store[e.press].value.(float64)
	return "pressed " + e.Part, s.setStored(e.press, clicks+1)
}

// answerDialog presses a button of, or submits, whatever is in front.
func (s *session) answerDialog(button any, values map[string]any) (object, error) {
	x := &s.screen
	f := x.form
	if f == nil {
		f = x.settings
	}
	switch {
	case f != nil:
		data, did, err := f.answer(button, values)
		if err != nil {
			return nil, err
		}
		s.forgetForm(f)
		s.answered(object{"kind": "form", "form_id": f.ID, "did": did, "data": string(data)})
		return object{"kind": "form", "did": did, "form_id": f.ID, "sent": string(data)},
			s.send(&packet.ModalFormResponse{FormID: f.ID, ResponseData: protocol.Option(data)})
	case x.sign != nil:
		side := func(key string) *string {
			if text, ok := values[key].(string); ok {
				return &text
			}
			return nil
		}
		for key := range values {
			if key != "front" && key != "back" {
				return nil, fmt.Errorf("a sign has the sides front and back, not %q", key)
			}
		}
		return object{"kind": "sign", "did": "written"}, s.writeSign(side("front"), side("back"))
	case x.dialogue != nil:
		did, err := s.pressDialogue(button)
		if err != nil {
			return nil, err
		}
		s.answered(object{"kind": "npc", "did": did})
		return object{"kind": "npc", "did": did}, nil
	case len(x.screens) > 0:
		did, err := s.pressScreen(button, values)
		if err != nil {
			return nil, err
		}
		s.answered(object{"kind": "screen", "did": did})
		return object{"kind": "screen", "did": did}, nil
	case s.life.dead:
		return object{"kind": "death", "did": "respawned"}, s.respawn()
	}
	return nil, fmt.Errorf("no dialog is open")
}

func (s *session) forgetForm(f *form) {
	x := &s.screen
	if x.form != f {
		x.settings = nil
		return
	}
	x.form = nil
	if n := len(x.under); n > 0 {
		x.form, x.under = x.under[n-1], x.under[:n-1]
	}
}

// closeDialog closes what is in front as Escape does. A busy player cannot see
// a form at all, which the server is told instead.
func (s *session) closeDialog(busy bool) (object, error) {
	x := &s.screen
	f := x.form
	if f == nil {
		f = x.settings
	}
	switch {
	case f != nil:
		reason, name := uint8(packet.ModalFormCancelReasonUserClosed), "user_closed"
		if busy {
			reason, name = packet.ModalFormCancelReasonUserBusy, "user_busy"
		}
		s.forgetForm(f)
		s.answered(object{"kind": "form", "form_id": f.ID, "did": name})
		return object{"kind": "form", "did": name, "form_id": f.ID}, s.send(&packet.ModalFormResponse{FormID: f.ID, CancelReason: protocol.Option(reason)})
	case x.dialogue != nil:
		s.answered(object{"kind": "npc", "did": "closed"})
		return object{"kind": "npc", "did": "closed"}, s.closeDialogue()
	case x.sign != nil:
		x.sign = nil
		return object{"kind": "sign", "did": "closed"}, nil
	case len(x.screens) > 0:
		d := x.screens[len(x.screens)-1]
		reason := packet.DataDrivenScreenCloseReasonClientCanceled
		if busy {
			reason = packet.DataDrivenScreenCloseReasonUserBusy
		}
		return object{"kind": "screen", "did": reason, "form_id": d.form}, s.closeScreen(d, reason)
	}
	return nil, nil
}

func (s *session) screensState() []object {
	out := []object{}
	title, elements := s.dataElements()
	for _, d := range s.screen.screens {
		row := object{"screen": d.id, "form_id": d.form, "title": title, "elements": elements}
		if d.instance != nil {
			row["data_instance"] = *d.instance
		}
		out = append(out, row)
	}
	return out
}

// dialogView is what is in front in the words of the Java tools: a title, a
// body, inputs by key and buttons by number.
func (s *session) dialogView() any {
	x := &s.screen
	f := x.form
	if f == nil {
		f = x.settings
	}
	switch {
	case f != nil:
		inputs, body := []object{}, []string{}
		if f.Content != "" {
			body = append(body, f.Content)
		}
		for i, e := range f.Elements {
			if e.input() {
				row := object{"key": strconv.Itoa(i), "type": e.Type, "label": e.Text, "value": e.Value}
				if len(e.Options) > 0 {
					row["options"] = e.Options
				}
				if e.Type == "slider" {
					row["min"], row["max"], row["step"] = e.Min, e.Max, e.Step
				}
				if e.Placeholder != "" {
					row["placeholder"] = e.Placeholder
				}
				inputs = append(inputs, row)
			} else if e.Type != "button" {
				body = append(body, e.Text)
			}
		}
		buttons := []object{}
		for i, b := range f.Buttons {
			buttons = append(buttons, object{"button": i, "label": b.Text, "image": b.Image})
		}
		if f.Type == "custom_form" {
			buttons = append(buttons, object{"button": 0, "label": cmpOr(f.Submit, "Submit"), "action": "submit"})
		}
		return object{"kind": "form", "type": f.Type, "form_id": f.ID, "settings": f == x.settings, "title": f.Title, "body": body, "inputs": inputs, "buttons": buttons}
	case x.sign != nil:
		front, back, _ := signTexts(s.blockEntity(x.sign.position))
		return object{"kind": "sign", "title": "Edit sign", "position": x.sign.position, "front": x.sign.front, "body": []string{},
			"inputs":  []object{{"key": "front", "type": "input", "label": "front", "value": front.Text}, {"key": "back", "type": "input", "label": "back", "value": back.Text}},
			"buttons": []object{{"button": 0, "label": "Done", "action": "write"}}}
	case x.dialogue != nil:
		buttons := []object{}
		for i, b := range x.dialogue.Buttons {
			buttons = append(buttons, object{"button": i, "label": b})
		}
		return object{"kind": "npc", "title": x.dialogue.Name, "body": []string{x.dialogue.Text}, "scene": x.dialogue.Scene, "inputs": []object{}, "buttons": buttons}
	case len(x.screens) > 0:
		d := x.screens[len(x.screens)-1]
		title, elements := s.dataElements()
		body, inputs, buttons := []string{}, []object{}, []object{}
		for _, e := range elements {
			switch {
			case !e.Visible:
			case e.press != "":
				buttons = append(buttons, object{"button": len(buttons), "label": e.Text, "part": e.Part, "action": e.press})
			case e.set != "":
				inputs = append(inputs, object{"key": e.Part, "type": e.Type, "label": e.Text, "value": x.store[e.set].value, "variable": e.set})
			default:
				body = append(body, e.Text)
			}
		}
		return object{"kind": "screen", "screen": d.id, "form_id": d.form, "title": title, "body": body, "inputs": inputs, "buttons": buttons}
	case s.life.dead:
		return object{"kind": "death", "title": "You died", "body": append([]string{}, s.life.deathText...), "inputs": []object{},
			"buttons": []object{{"button": 0, "label": "Respawn", "action": "respawn"}}}
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
