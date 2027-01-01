package bedrock

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Some of what a server sends stops a debug build of the client, while the
// released one goes on as if nothing was wrong. This is the list of it, as long
// as it holds.

type assertion struct {
	// Packet brought it, and Subject is the player, entity or control it is about.
	Packet  string `json:"packet"`
	Subject string `json:"subject"`
	Reason  string `json:"reason"`
	Tick    uint64 `json:"tick"`
	key     string
}

const maxAsserts = 256

func (s *session) assert(key, packet, subject, reason string, args ...any) {
	a := assertion{packet, clip(printable(subject), 512), clip(printable(fmt.Sprintf(reason, args...)), 1024), s.tick, key}
	if i := slices.IndexFunc(s.asserts, func(a assertion) bool { return a.key == key }); i >= 0 {
		s.asserts[i] = a
	} else if len(s.asserts) < maxAsserts {
		s.asserts = append(s.asserts, a)
	}
}

// settle takes back what a later packet put right.
func (s *session) settle(key string) {
	s.asserts = slices.DeleteFunc(s.asserts, func(a assertion) bool { return a.key == key })
}

func (s *session) assertList() []assertion { return append([]assertion{}, s.asserts...) }

// checkAbilities looks for abilities that no layer has a value for. The client
// reads them when it shows the player, for one in the pause screen.
func (s *session) checkAbilities(packet string, d protocol.AbilityData, name string) {
	key := "abilities " + formatID(d.EntityUniqueID)
	set := uint32(0)
	for _, l := range d.Layers {
		set |= l.Abilities
	}
	var missing []string
	for i, ability := range abilityNames {
		if set&(1<<i) == 0 {
			missing = append(missing, ability)
		}
	}
	if len(missing) == 0 {
		s.settle(key)
		return
	}
	s.assert(key, packet, "player "+name+" ("+formatID(d.EntityUniqueID)+")", "no value for %s in any of %d ability layers, so reading it fails with a type mismatch", strings.Join(missing, ", "), len(d.Layers))
}

// checkScreen looks for bindings that give a property a value of another type.
func (s *session) checkScreen(o *openScreen) {
	packet := "SetTitle"
	switch o.of.(type) {
	case *form:
		packet = "ModalFormRequest"
	case *window:
		packet = "ContainerOpen"
	case *dialogue:
		packet = "NPCDialogue"
	}
	for _, m := range o.Mismatches() {
		_, name, _ := strings.Cut(m.Control, "/")
		if i := strings.LastIndex(name, "safezone_screen_panel/"); i >= 0 {
			name = name[i+len("safezone_screen_panel/"):]
		}
		s.assert("binding "+o.name+m.Control+m.Property, packet, o.name+": "+name, "%s takes a %s, and the binding %s gives it a %s", m.Property, m.Wants, m.Source, m.Got)
	}
}

// watchScreens opens a screen when the server does, so that what is wrong with
// it is known without a picture.
func (s *session) watchScreens() {
	if s.assets.library() == nil {
		return
	}
	if s.ui.size == [2]float64{} {
		s.ui.size = defaultUISize
	}
	_ = s.guard("a screen", func() error {
		if of, _ := s.frontScreen(); of != s.ui.watched {
			s.ui.watched = of
			if o := s.frontUI(); o != nil {
				o.update(s)
			}
		}
		s.touchHUD()
		return nil
	})
}
