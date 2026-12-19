package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

// TagMap is the tags of each registry, by registry identifier, in the order
// the server sent them.
type TagMap []buf.Pair[core.Identifier, []Tags]

// Tags is one tag and the protocol ids of its elements.
type Tags struct {
	Name     core.Identifier
	Elements []int32
}

func ReadTagMap(r *buf.Reader) TagMap {
	return buf.Map(r, core.ReadIdentifier, func(r *buf.Reader) []Tags { return buf.List(r, ReadTags) })
}

func WriteTagMap(w *buf.Writer, m TagMap) {
	buf.WriteMap(w, m, core.WriteIdentifier, func(w *buf.Writer, v []Tags) { buf.WriteList(w, v, WriteTags) })
}

func ReadTags(r *buf.Reader) Tags {
	return Tags{Name: core.ReadIdentifier(r), Elements: buf.List(r, (*buf.Reader).VarInt)}
}

func WriteTags(w *buf.Writer, t Tags) {
	core.WriteIdentifier(w, t.Name)
	buf.WriteList(w, t.Elements, (*buf.Writer).VarInt)
}
