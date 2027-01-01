package bedrock

import (
	"fmt"
	"log"
	"runtime/debug"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Each topic handles its own packets and reports whether a packet was one of them.
var topics = []func(*session, packet.Packet) (bool, error){
	(*session).receiveSession,
	(*session).receiveWorld,
	(*session).receiveRegistry,
	(*session).receiveActors,
	(*session).receiveCamera,
	(*session).receiveSky,
	(*session).receiveEffects,
	(*session).receiveSound,
	(*session).receiveScreen,
	(*session).receiveInventory,
}

func (s *session) receive(pk packet.Packet) error {
	// The tap has already counted what the connection handles.
	if s.tap == nil || !connectionPackets[pk.ID()] {
		if s.packets == nil {
			s.packets = map[string]int{}
		}
		if name := packetName(pk); s.packets[name] > 0 || len(s.packets) < 1024 {
			s.packets[name]++
		}
	}
	_, err := s.dispatch(pk)
	return err
}

func (s *session) dispatch(pk packet.Packet) (bool, error) {
	for _, topic := range topics {
		if handled, err := topic(s, pk); handled || err != nil {
			return handled, err
		}
	}
	return false, nil
}

// guard keeps one hostile packet or one bad frame from ending the player: the
// state names what failed, and the log has the stack.
func (s *session) guard(what string, f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.problem("%s: %v", what, r)
			log.Printf("%s: %v\n%s", what, r, debug.Stack())
		}
	}()
	return f()
}

const maxProblems = 256

// A problem is something the server or a pack sent that this client could not
// show. Each is told once.
func (s *session) problem(format string, args ...any) {
	text := printable(clip(fmt.Sprintf(format, args...), 400))
	if s.problems == nil {
		s.problems = map[string]bool{}
	}
	if s.problems[text] || len(s.problems) >= maxProblems {
		return
	}
	s.problems[text] = true
	s.problemList = append(s.problemList, text)
	log.Print(text)
}

// send writes a packet, or hands it to a test that has no connection.
func (s *session) send(pk packet.Packet) error {
	if s.sent != nil {
		s.sent(pk)
		return nil
	}
	if s.c == nil {
		return nil
	}
	return s.c.WritePacket(pk)
}

// note keeps the latest packet of a kind that only matters to a script.
func (s *session) note(name string, fields object) {
	if s.notes == nil {
		s.notes = object{}
	}
	fields["tick"] = s.tick
	s.notes[name] = fields
}
