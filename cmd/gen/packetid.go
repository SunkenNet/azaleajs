package main

import (
	"fmt"
	"slices"
)

var packetStates = []string{"handshake", "status", "login", "configuration", "play"}
var packetDirections = []string{"clientbound", "serverbound"}

func genPacketIDs(w *writer, packets map[string]map[string]map[string]protocolID) error {
	for state := range packets {
		if !slices.Contains(packetStates, state) {
			return fmt.Errorf("packets.json has an unknown state %q", state)
		}
	}
	names := make([][][]string, len(packetStates))
	for si, state := range packetStates {
		names[si] = make([][]string, len(packetDirections))
		for di, dir := range packetDirections {
			for dirName := range packets[state] {
				if !slices.Contains(packetDirections, dirName) {
					return fmt.Errorf("packets.json has an unknown direction %q in %s", dirName, state)
				}
			}
			entries := packets[state][dir]
			list := make([]string, len(entries))
			for name, id := range entries {
				if id.ID < 0 || id.ID >= len(entries) || list[id.ID] != "" {
					return fmt.Errorf("%s %s packet ids are not 0..%d", state, dir, len(entries)-1)
				}
				list[id.ID] = stripNamespace(name)
			}
			names[si][di] = list
		}
	}

	ids := idents{}
	w.p("package packetid")
	w.p("")
	w.p("const (")
	for si, state := range packetStates {
		for di, dir := range packetDirections {
			for id, name := range names[si][di] {
				ident := camel(state) + camel(dir) + camel(name)
				if err := ids.add(ident, state+" "+dir+" "+name); err != nil {
					return err
				}
				w.p("%s int32 = %d", ident, id)
			}
		}
	}
	w.p(")")
	w.p("")
	w.p("var packetNames = [stateCount][directionCount]string{")
	for si := range packetStates {
		w.p("{")
		for di := range packetDirections {
			w.p("%s,", rawLines(names[si][di]))
		}
		w.p("},")
	}
	w.p("}")
	return nil
}
