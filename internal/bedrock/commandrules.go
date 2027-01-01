package bedrock

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The client puts the server's commands into a parser that decides by the next
// word alone how a command goes on. A debug build stops at a list that it cannot
// tell apart. The rules are from its messages, and the lists of dedicated
// servers keep them.

// ownLists are the names of lists that the client fills itself, each value with
// its namespace too. A list of the server with such a name is added to its own.
var ownLists = map[string]bool{"biome": true, "block": true, "entitytype": true, "item": true}

// What a parameter may begin with.
const (
	startWord = 1 << iota
	startNumber
	startRelative
	startSelector
	startStar
	startJSON
	startStates
	startOperator
	startComparison
	startRange
	startAnything = 1<<iota - 1
)

var argStarts = map[uint32]int{
	protocol.CommandArgTypeInt: startNumber, protocol.CommandArgTypeFloat: startNumber, protocol.CommandArgTypeRValue: startNumber | startRelative,
	protocol.CommandArgTypeWildcardInt: startNumber | startStar, protocol.CommandArgTypeOperator: startOperator, protocol.CommandArgTypeCompareOperator: startComparison,
	protocol.CommandArgTypeTarget: startWord | startSelector, protocol.CommandArgTypeWildcardTarget: startWord | startSelector | startStar,
	protocol.CommandArgTypeFilepath: startWord, protocol.CommandArgTypeIntegerRange: startNumber | startRange, protocol.CommandArgTypeString: startWord,
	protocol.CommandArgTypeBlockPosition: startNumber | startRelative, protocol.CommandArgTypePosition: startNumber | startRelative,
	protocol.CommandArgTypeJSON: startJSON, protocol.CommandArgTypeBlockStates: startStates,
	protocol.CommandArgTypeMessage: startAnything, protocol.CommandArgTypeMessageRoot: startAnything, protocol.CommandArgTypeRawText: startAnything,
}

const (
	argIndex = 1<<20 - 1

	maxCommandFaults = 16
	maxCommandSteps  = 1 << 18
)

type commandRules struct {
	p      *packet.AvailableCommands
	starts map[uint32]map[string]bool
	steps  int
	faults []string
}

func (c *commandRules) fault(format string, args ...any) {
	if f := fmt.Sprintf(format, args...); len(c.faults) < maxCommandFaults && !slices.Contains(c.faults, f) {
		c.faults = append(c.faults, f)
	}
}

func (c *commandRules) words(kind uint32) map[string]bool {
	i := int(kind & argIndex)
	if kind&protocol.CommandArgEnum == 0 || kind&protocol.CommandArgSoftEnum != 0 || i >= len(c.p.Enums) {
		return nil
	}
	if out, ok := c.starts[kind]; ok {
		return out
	}
	out := map[string]bool{}
	for _, v := range c.p.Enums[i].ValueIndices {
		if int64(v) < int64(len(c.p.EnumValues)) {
			out[c.p.EnumValues[v]] = true
		}
	}
	c.starts[kind] = out
	return out
}

func (c *commandRules) kinds(kind uint32) int {
	switch {
	case kind&protocol.CommandArgSoftEnum != 0:
		return startWord
	case kind&^(protocol.CommandArgValid|argIndex) != 0:
		return 0
	}
	return argStarts[kind&^protocol.CommandArgValid]
}

// shared is something that both may begin with.
func (c *commandRules) shared(a, b uint32) (string, bool) {
	x, y := c.kinds(a), c.kinds(b)
	if x&y != 0 {
		return "the same kind of word", true
	}
	p, q := c.words(a), c.words(b)
	if len(p) > len(q) {
		p, q, x, y = q, p, y, x
	}
	for _, w := range sortedKeys(q) {
		if c.steps++; p[w] || x&startWord != 0 {
			return w, true
		}
	}
	if y&startWord != 0 && len(p) > 0 {
		return sortedKeys(p)[0], true
	}
	return "", false
}

func (c *commandRules) overloads(name string, all [][]protocol.CommandParameter, at int) {
	ways, order := map[uint32][][]protocol.CommandParameter{}, []uint32(nil)
	mayEnd := false
	for _, o := range all {
		if c.steps++; at >= len(o) || o[at].Optional {
			mayEnd = true
		}
		if at < len(o) {
			if ways[o[at].Type] == nil {
				order = append(order, o[at].Type)
			}
			ways[o[at].Type] = append(ways[o[at].Type], o)
		}
	}
	for i, a := range order {
		for _, b := range order[i+1:] {
			if c.steps > maxCommandSteps {
				return
			}
			if w, ok := c.shared(a, b); ok {
				c.fault("/%s: %s and %s stand at one place and both may begin with %s", name, ways[a][0][at].Name, ways[b][0][at].Name, w)
			}
		}
		if t := a &^ protocol.CommandArgValid; mayEnd && (t == protocol.CommandArgTypeMessage || t == protocol.CommandArgTypeMessageRoot) {
			c.fault("/%s: the message %s is optional, and may be empty besides", name, ways[a][0][at].Name)
		}
		c.overloads(name, ways[a], at+1)
	}
}

// commandFaults are the places where a debug build stops.
func commandFaults(p *packet.AvailableCommands) []string {
	c := &commandRules{p: p, starts: map[uint32]map[string]bool{}}
	seen := map[string]bool{"help": true, "?": true}
	for _, one := range p.Commands[:min(len(p.Commands), maxCommands)] {
		if seen[one.Name] {
			c.fault("/%s is there already. The client has /help and /? of its own", one.Name)
		}
		seen[one.Name] = true
	}
	for i, e := range p.Enums[:min(len(p.Enums), maxCommands)] {
		words := c.words(protocol.CommandArgEnum | protocol.CommandArgValid | uint32(i))
		if len(words) < len(e.ValueIndices) {
			c.fault("the list %s has a value twice", e.Type)
		}
		if ownLists[strings.ToLower(e.Type)] && len(words) > 0 && !slices.ContainsFunc(sortedKeys(words), func(w string) bool { return strings.HasPrefix(w, "minecraft:") }) {
			c.fault("the list %s has the name of one that the client fills itself, and other values", e.Type)
		}
	}
	for _, one := range p.Commands[:min(len(p.Commands), maxCommands)] {
		all := make([][]protocol.CommandParameter, 0, len(one.Overloads))
		for _, o := range one.Overloads {
			all = append(all, o.Parameters)
		}
		c.overloads(one.Name, all, 0)
	}
	return c.faults
}

// checkCommands says what of the list of commands a debug build stops at.
func (s *session) checkCommands(p *packet.AvailableCommands) {
	faults := commandFaults(p)
	for i := range maxCommandFaults {
		key := fmt.Sprintf("commands %d", i)
		if i >= len(faults) {
			s.settle(key)
			continue
		}
		s.assert(key, "AvailableCommands", "the list of commands", "%s", faults[i])
	}
}

// checkShapes looks for the shapes that every block is given by name.
func (s *session) checkShapes(packet string) {
	for _, name := range []string{"minecraft:empty", "minecraft:unit_cube"} {
		if _, ok := s.registry.shapes[name]; !ok {
			s.assert("shapes", packet, "the shapes of blocks", "%s is not among %d shapes, so no block finds its own", name, s.registry.voxels)
			return
		}
	}
	s.settle("shapes")
}
