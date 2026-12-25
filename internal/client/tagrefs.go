package client

import (
	"regexp"
	"slices"
	"strings"

	"azaleajs/internal/chat"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packets/config"
)

// tagRefs is what one configuration's registry elements refer to as #tag, and the tags that came with it. Minecraft's own
// client resolves the elements when the configuration ends, and leaves with "Network Protocol Error" when it was not sent
// a tag one of them names. A bot that joined all the same would hide that from whoever tests with it.
type tagRefs struct {
	named map[string]string // tag: the first element that names it
	sent  map[string]bool
}

var tagRef = regexp.MustCompile(`^#[a-z0-9_.-]+:[a-z0-9_./-]+$`)

func (t *tagRefs) element(name string, value nbt.Tag) {
	switch v := value.(type) {
	case nbt.String:
		if tagRef.MatchString(string(v)) {
			if t.named == nil {
				t.named = map[string]string{}
			}
			if _, ok := t.named[string(v[1:])]; !ok {
				t.named[string(v[1:])] = name
			}
		}
	case nbt.List:
		for _, e := range v.Elements {
			t.element(name, e)
		}
	case nbt.Compound:
		for _, e := range v {
			// Where a cat or wolf variant spawns is the server's affair: the client's codec leaves it out.
			if e.Name != "spawn_conditions" {
				t.element(name, e.Value)
			}
		}
	}
}

func (t *tagRefs) tags(p *config.ClientboundUpdateTags) {
	if t.sent == nil {
		t.sent = map[string]bool{}
	}
	for _, registry := range p.Tags {
		for _, tag := range registry.Value {
			t.sent[tag.Name.String()] = true
		}
	}
}

// missing ends the configuration: the client's reason to leave, or nil.
func (t *tagRefs) missing() chat.FormattedText {
	var names []string
	for tag, element := range t.named {
		if !t.sent[tag] {
			names = append(names, "#"+tag+" of "+element)
		}
	}
	*t = tagRefs{}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return chat.Text("Network Protocol Error: the server sent no tag " + strings.Join(names[:min(len(names), 3)], ", "))
}
