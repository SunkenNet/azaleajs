// Package packetid maps Java Edition packet names to ids for every protocol
// state and direction, as the server's packets report lists them.
package packetid

import (
	"strings"
	"sync"
)

type State uint8

const (
	Handshake State = iota
	Status
	Login
	Configuration
	Play
	stateCount
)

var stateNames = [stateCount]string{"handshake", "status", "login", "configuration", "play"}

func (s State) String() string {
	if s >= stateCount {
		return "unknown"
	}
	return stateNames[s]
}

type Direction uint8

const (
	Clientbound Direction = iota
	Serverbound
	directionCount
)

func (d Direction) String() string {
	if d >= directionCount {
		return "unknown"
	}
	return [directionCount]string{"clientbound", "serverbound"}[d]
}

type table struct {
	names []string
	ids   map[string]int32
}

var tables = sync.OnceValue(func() *[stateCount][directionCount]table {
	var t [stateCount][directionCount]table
	for s := range stateCount {
		for d := range directionCount {
			blob := packetNames[s][d]
			if blob == "" {
				continue
			}
			names := strings.Split(blob, "\n")
			ids := make(map[string]int32, len(names))
			for id, name := range names {
				ids[name] = int32(id)
			}
			t[s][d] = table{names: names, ids: ids}
		}
	}
	return &t
})

func lookup(s State, d Direction) *table {
	if s >= stateCount || d >= directionCount {
		return &table{}
	}
	return &tables()[s][d]
}

// Name is the packet's resource path without the minecraft namespace, such as
// "keep_alive".
func Name(s State, d Direction, id int32) (string, bool) {
	t := lookup(s, d)
	if id < 0 || int(id) >= len(t.names) {
		return "", false
	}
	return t.names[id], true
}

// ID accepts the name with or without the minecraft namespace.
func ID(s State, d Direction, name string) (int32, bool) {
	id, ok := lookup(s, d).ids[strings.TrimPrefix(name, "minecraft:")]
	return id, ok
}

func Count(s State, d Direction) int { return len(lookup(s, d).names) }
