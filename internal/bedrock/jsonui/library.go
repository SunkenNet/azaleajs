// Package jsonui reads the client's UI files as Bedrock does, merges those of
// several packs, builds a screen from them and lays it out. It knows nothing of
// a session: what a screen shows comes from a Model, and who draws it gets a
// list of what is where.
package jsonui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Pack is a resource pack to read files of. Read gives nil for a file that is
// not there. Paths are in lower case.
type Pack interface {
	Name() string
	Read(path string) []byte
}

// Library has the definitions of all packs, merged.
type Library struct {
	spaces   map[string]map[string]*definition
	globals  map[string]any
	flat     map[*definition]*flattened
	problems []string
	// client are the bindings that the lowest pack, the game's own, names.
	client map[string]bool
	// parsed has the expressions of all screens.
	parsed map[string]*expr
	// Count is how many files it was made of.
	Count int
}

type definition struct {
	name, base, space string
	props             map[string]any
	pack              string
}

const (
	defsFile    = "ui/_ui_defs.json"
	globalsFile = "ui/_global_variables.json"
	maxProblems = 128
)

func (l *Library) problem(format string, args ...any) {
	if len(l.problems) < maxProblems {
		l.problems = append(l.problems, clip(fmt.Sprintf(format, args...), 400))
	}
}

// Problems say what in the files is wrong.
func (l *Library) Problems() []string { return l.problems }

// Load reads the UI of packs, the top of the stack first.
func Load(packs []Pack) *Library {
	l := &Library{spaces: map[string]map[string]*definition{}, globals: map[string]any{}, flat: map[*definition]*flattened{}, parsed: map[string]*expr{}, client: map[string]bool{}}
	var files []string
	seen := map[string]bool{}
	for _, p := range slices.Backward(packs) {
		if data := p.Read(defsFile); data != nil {
			var defs struct {
				Files []string `json:"ui_defs"`
			}
			if err := decode(data, &defs); err != nil {
				l.problem("%s: %s: %v", p.Name(), defsFile, err)
			}
			for _, f := range defs.Files {
				if f = strings.ToLower(f); !seen[f] {
					seen[f] = true
					files = append(files, f)
				}
			}
		}
		if data := p.Read(globalsFile); data != nil {
			var vars map[string]any
			if err := decode(data, &vars); err != nil {
				l.problem("%s: %s: %v", p.Name(), globalsFile, err)
			}
			maps.Copy(l.globals, vars)
		}
	}
	for _, f := range files {
		space := ""
		for i, p := range slices.Backward(packs) {
			data := p.Read(f)
			if data == nil {
				continue
			}
			l.Count++
			if i == len(packs)-1 {
				l.bindingsIn(data)
			}
			var file map[string]any
			if err := decode(data, &file); err != nil {
				l.problem("%s: %s: %v", p.Name(), f, err)
				continue
			}
			if own, ok := file["namespace"].(string); ok {
				space = own
			}
			if space == "" {
				l.problem("%s: %s: no namespace", p.Name(), f)
				continue
			}
			l.merge(space, file, p.Name(), f)
		}
	}
	return l
}

// bindingsIn notes every name of a binding in a file.
func (l *Library) bindingsIn(data []byte) {
	for {
		i := bytes.IndexByte(data, '#')
		if i < 0 {
			return
		}
		data = data[i:]
		end := 1
		for end < len(data) && nameByte(data[end]) {
			end++
		}
		if end > 1 {
			l.client[string(data[:end])] = true
		}
		data = data[end:]
	}
}

// decode reads JSON with comments and commas too many, as the game's files have.
func decode(data []byte, v any) error {
	return json.Unmarshal(clean(data), v)
}

func clean(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	out := make([]byte, 0, len(b))
	comma := -1
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == '"':
			at := i
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
			out, comma = append(out, b[at:min(len(b), i+1)]...), -1
			continue
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := bytes.Index(b[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 3
			continue
		case c == ',':
			if comma >= 0 {
				continue
			}
			comma = len(out)
		case c == ']' || c == '}':
			if comma >= 0 {
				out[comma] = ' '
			}
			comma = -1
		case c != ' ' && c != '\t' && c != '\r' && c != '\n':
			comma = -1
		}
		out = append(out, c)
	}
	return out
}

func splitKey(key string) (name, base string) {
	name, base, _ = strings.Cut(key, "@")
	return name, base
}

// merge lays a file of a pack over what the packs below have: a definition of
// the same name gets its properties.
func (l *Library) merge(space string, file map[string]any, pack, path string) {
	defs := l.spaces[space]
	if defs == nil {
		defs = map[string]*definition{}
		l.spaces[space] = defs
	}
	// Definitions first, as paths into them may stand before them.
	keys := slices.SortedFunc(maps.Keys(file), func(a, b string) int {
		if x, y := strings.Count(a, "/"), strings.Count(b, "/"); x != y {
			return x - y
		}
		return strings.Compare(a, b)
	})
	for _, key := range keys {
		body, ok := file[key].(map[string]any)
		if !ok {
			continue
		}
		// Animations stand in the same files and are referred to alike.
		name, base := splitKey(key)
		if strings.Contains(name, "/") {
			l.mergeInto(defs, name, body, pack+": "+path)
			continue
		}
		d := defs[name]
		if d == nil {
			d = &definition{name: name, space: space, props: map[string]any{}}
			defs[name] = d
		}
		if base != "" {
			d.base = base
		}
		d.pack = pack
		l.lay(d.props, body, pack+": "+path+": "+name)
	}
}

// mergeInto changes a control inside of a definition, by its path.
func (l *Library) mergeInto(defs map[string]*definition, path string, body map[string]any, where string) {
	parts := strings.Split(path, "/")
	d := defs[parts[0]]
	if d == nil {
		l.problem("%s: %s: there is no %s", where, path, parts[0])
		return
	}
	props := d.props
	for _, part := range parts[1:] {
		list, _ := props["controls"].([]any)
		at, key := findControl(list, part)
		if at < 0 {
			l.problem("%s: %s: there is no control %s", where, path, part)
			return
		}
		child, _ := list[at].(map[string]any)[key].(map[string]any)
		if child == nil {
			child = map[string]any{}
			list[at].(map[string]any)[key] = child
		}
		props = child
	}
	l.lay(props, body, where+": "+path)
}

func findControl(list []any, name string) (int, string) {
	for i, item := range list {
		if m, ok := item.(map[string]any); ok {
			for key := range m {
				if n, _ := splitKey(key); n == name {
					return i, key
				}
			}
		}
	}
	return -1, ""
}

func (l *Library) lay(props, body map[string]any, where string) {
	for _, key := range slices.Sorted(maps.Keys(body)) {
		if key != "modifications" {
			props[key] = body[key]
		}
	}
	list, _ := body["modifications"].([]any)
	if one, ok := body["modifications"].(map[string]any); ok {
		list = []any{one}
	}
	for _, m := range list {
		if change, ok := m.(map[string]any); ok {
			if err := modify(props, change); err != nil {
				l.problem("%s: %v", where, err)
			}
		}
	}
}

func asList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	}
	return []any{v}
}

// modify does one entry of modifications to a list, mostly to controls or
// bindings.
func modify(props, change map[string]any) error {
	operation, _ := change["operation"].(string)
	array, _ := change["array_name"].(string)
	control, _ := change["control_name"].(string)
	if array == "" {
		array = "controls"
	}
	list := slices.Clone(asList(props[array]))
	value := asList(change["value"])
	// An entry is meant by its name as a control, or by some of its properties.
	find := func(name string, where any) int {
		if name != "" {
			at, _ := findControl(list, name)
			return at
		}
		like, _ := where.(map[string]any)
		if len(like) == 0 {
			return -1
		}
		return slices.IndexFunc(list, func(item any) bool {
			m, _ := item.(map[string]any)
			for k, v := range like {
				if fmt.Sprint(m[k]) != fmt.Sprint(v) {
					return false
				}
			}
			return m != nil
		})
	}
	at := find(control, change["where"])
	missing := fmt.Errorf("%s: %s has no %s", operation, array, describe(control, change["where"]))
	second := func() int {
		name, _ := change["target_control"].(string)
		if name == "" {
			if n, ok := change["target"].(string); ok {
				name = n
			}
		}
		return find(name, change["target"])
	}
	// moved takes the entry out that a move is about.
	moved := func() ([]any, error) {
		i := at
		if len(value) > 0 {
			if m, ok := value[0].(map[string]any); ok {
				for key := range m {
					name, _ := splitKey(key)
					i, _ = findControl(list, name)
				}
			}
		} else if change["target"] != nil || change["target_control"] != nil {
			i = second()
		}
		if i < 0 {
			return nil, missing
		}
		item := list[i]
		list = slices.Delete(list, i, i+1)
		return []any{item}, nil
	}
	switch operation {
	case "insert_back":
		list = append(list, value...)
	case "insert_front":
		list = append(slices.Clone(value), list...)
	case "insert_after", "insert_before":
		if at < 0 {
			return missing
		}
		if operation == "insert_after" {
			at++
		}
		list = slices.Insert(list, at, value...)
	case "move_back", "move_front":
		item, err := moved()
		if err != nil {
			return err
		}
		if operation == "move_back" {
			list = append(list, item...)
		} else {
			list = append(item, list...)
		}
	case "move_after", "move_before":
		if at < 0 {
			return missing
		}
		item, err := moved()
		if err != nil {
			return err
		}
		if at = find(control, change["where"]); at < 0 {
			return missing
		}
		if operation == "move_after" {
			at++
		}
		list = slices.Insert(list, at, item...)
	case "swap":
		other := second()
		if at < 0 || other < 0 {
			return missing
		}
		list[at], list[other] = list[other], list[at]
	case "replace":
		if at < 0 {
			return missing
		}
		list = slices.Replace(list, at, at+1, value...)
	case "remove":
		if at < 0 {
			return missing
		}
		list = slices.Delete(list, at, at+1)
	default:
		return fmt.Errorf("the operation %q is unknown", operation)
	}
	props[array] = list
	return nil
}

func describe(control string, where any) string {
	if control != "" {
		return control
	}
	return fmt.Sprint(where)
}

func (l *Library) find(space, ref string) *definition {
	if ns, name, ok := cutSpace(ref); ok {
		space, ref = ns, name
	}
	return l.spaces[space][ref]
}

// cutSpace splits a reference at its last dot, as a namespace may have a colon.
func cutSpace(ref string) (space, name string, ok bool) {
	if i := strings.LastIndexByte(ref, '.'); i >= 0 {
		return ref[:i], ref[i+1:], true
	}
	return "", ref, false
}

// Has tells whether there is a definition, by its full name.
func (l *Library) Has(ref string) bool { return l.find("", ref) != nil }
