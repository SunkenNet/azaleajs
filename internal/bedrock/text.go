package bedrock

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Texts come as plain strings, as keys of a language file with parameters, or
// as text objects with both. Packs of the server bring their own language
// files. The game's own keys stay as they are, as this client has no copy.

func (a *assets) parseLanguage(data []byte) {
	for line := range strings.Lines(strings.TrimPrefix(string(data), "\ufeff")) {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "##") {
			continue
		}
		// A comment follows after a tab.
		value, _, _ = strings.Cut(strings.TrimRight(value, "\r\n"), "\t##")
		if len(a.lang) < 1<<17 {
			a.lang[strings.TrimSpace(key)] = strings.TrimRight(value, "\t ")
		}
	}
}

func (s *session) lookup(key string) (string, bool) {
	if s.assets == nil {
		return "", false
	}
	v, ok := s.assets.lang[key]
	return v, ok
}

func (s *session) translate(text string, params ...string) string {
	text = clip(text, 1<<16)
	for i, p := range params[:min(len(params), 64)] {
		if i == 0 {
			params = append([]string(nil), params[:min(len(params), 64)]...)
		}
		params[i] = s.keys(clip(p, 4096))
	}
	if v, ok := s.lookup(text); ok {
		return fill(v, params)
	}
	out, found := s.keysFound(text)
	if len(params) > 0 {
		filled := fill(out, params)
		if filled != out {
			return filled
		}
		if !found {
			// What the game would write is unknown here. The key and its
			// parameters still tell what was said.
			return strings.TrimPrefix(text, "%") + " " + strings.Join(params, " ")
		}
	}
	return out
}

func keyByte(c byte) bool {
	return c == '.' || c == '_' || c == ':' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// keys replaces every %key that a language file has.
func (s *session) keys(text string) string {
	out, _ := s.keysFound(text)
	return out
}

func (s *session) keysFound(text string) (string, bool) {
	if !strings.Contains(text, "%") {
		return text, false
	}
	found := false
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '%' {
			end := i + 1
			for end < len(text) && keyByte(text[end]) {
				end++
			}
			// A full stop after a key is not part of it.
			for try := end; try > i+1; try-- {
				if v, ok := s.lookup(text[i+1 : try]); ok {
					b.WriteString(v)
					i, found = try, true
					break
				}
				if text[try-1] != '.' && text[try-1] != ':' {
					break
				}
			}
			if i < end && i < len(text) && text[i] != '%' {
				continue
			}
			if i >= end {
				continue
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String(), found
}

// fill puts parameters into %s, %d, %1, %1$s and %%s.
func fill(text string, params []string) string {
	var b strings.Builder
	next := 0
	get := func(i int) string {
		if i >= 0 && i < len(params) {
			return params[i]
		}
		return ""
	}
	for i := 0; i < len(text) && b.Len() < 1<<16; i++ {
		if text[i] != '%' || i+1 == len(text) {
			b.WriteByte(text[i])
			continue
		}
		rest := text[i+1:]
		switch {
		case rest[0] == 's' || rest[0] == 'd':
			b.WriteString(get(next))
			next++
			i++
		case rest[0] == '%' && len(rest) > 1 && (rest[1] == 's' || rest[1] == 'd'):
			b.WriteString(get(next))
			next++
			i += 2
		case rest[0] >= '1' && rest[0] <= '9' && int(rest[0]-'0') <= len(params):
			b.WriteString(get(int(rest[0] - '1')))
			i++
			if strings.HasPrefix(rest[1:], "$s") || strings.HasPrefix(rest[1:], "$d") {
				i += 2
			}
		default:
			b.WriteByte('%')
		}
	}
	return b.String()
}

// readText reads a text that may be a text object.
func (s *session) readText(text string) string {
	text = clip(text, 1<<15)
	if strings.HasPrefix(strings.TrimSpace(text), `{"rawtext"`) {
		return s.rawText(text)
	}
	return s.keys(text)
}

type rawTextObject struct {
	RawText []rawTextPart `json:"rawtext"`
}

type rawTextPart struct {
	Text      *string         `json:"text"`
	Translate *string         `json:"translate"`
	With      json.RawMessage `json:"with"`
	RawText   []rawTextPart   `json:"rawtext"`
	Score     *struct {
		Name      string
		Objective string
		Value     json.RawMessage
	}
	Selector *string
}

const maxTextDepth = 8

func (s *session) rawText(text string) string {
	var doc rawTextObject
	if json.Unmarshal([]byte(text), &doc) != nil {
		return clip(text, 8192)
	}
	return clip(s.rawParts(doc.RawText, 0), 8192)
}

func (s *session) rawParts(parts []rawTextPart, depth int) string {
	if depth > maxTextDepth {
		return ""
	}
	var b strings.Builder
	for _, p := range parts[:min(len(parts), 256)] {
		if b.Len() > 1<<15 {
			break
		}
		switch {
		case p.Text != nil:
			b.WriteString(*p.Text)
		case p.Translate != nil:
			var params []string
			var with rawTextObject
			if json.Unmarshal(p.With, &params) != nil && json.Unmarshal(p.With, &with) == nil {
				for _, part := range with.RawText[:min(len(with.RawText), 64)] {
					params = append(params, s.rawParts([]rawTextPart{part}, depth+1))
				}
			}
			b.WriteString(s.translate(*p.Translate, params...))
		case p.Score != nil:
			b.WriteString(s.scoreOf(p.Score.Name, p.Score.Objective, string(p.Score.Value)))
		case p.Selector != nil:
			b.WriteString(*p.Selector)
		case p.RawText != nil:
			b.WriteString(s.rawParts(p.RawText, depth+1))
		}
	}
	return b.String()
}

func (s *session) scoreOf(name, objective, value string) string {
	if value != "" && value != "null" {
		return strings.Trim(value, `"`)
	}
	for id, r := range s.screen.board.scores[objective] {
		if shown := s.scoreName(id, r); shown == name || name == "*" && shown == s.ownName() {
			return strconv.Itoa(int(r.value))
		}
	}
	return ""
}

func (s *session) ownName() string {
	if s.c != nil {
		return s.c.IdentityData().DisplayName
	}
	return s.self().Name
}

func (s *session) commandText(m protocol.CommandOutputMessage) string {
	return strings.TrimSpace(s.translate(m.Message, clipAll(m.Parameters, 64, 1024)...))
}
