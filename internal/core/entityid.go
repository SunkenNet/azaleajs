package core

import (
	"strconv"

	"azaleajs/internal/buf"
)

// MinecraftEntityID is an entity id the server picked. It is an i32 on the
// wire, and a VarInt where a packet marks it #[var].
type MinecraftEntityID int32

func (id MinecraftEntityID) String() string { return "eid(" + strconv.Itoa(int(id)) + ")" }

func ReadMinecraftEntityID(r *buf.Reader) MinecraftEntityID { return MinecraftEntityID(r.I32()) }

func WriteMinecraftEntityID(w *buf.Writer, id MinecraftEntityID) { w.I32(int32(id)) }

func ReadMinecraftEntityIDVar(r *buf.Reader) MinecraftEntityID {
	return MinecraftEntityID(r.VarInt())
}

func WriteMinecraftEntityIDVar(w *buf.Writer, id MinecraftEntityID) { w.VarInt(int32(id)) }

// OptionalEntityID is one VarInt: 0 for none, otherwise the id plus one.
type OptionalEntityID struct {
	ID    MinecraftEntityID
	Valid bool
}

func SomeEntityID(id MinecraftEntityID) OptionalEntityID {
	return OptionalEntityID{ID: id, Valid: true}
}

func ReadOptionalEntityID(r *buf.Reader) OptionalEntityID {
	v := r.VarInt()
	if v == 0 {
		return OptionalEntityID{}
	}
	return SomeEntityID(MinecraftEntityID(v - 1))
}

func WriteOptionalEntityID(w *buf.Writer, id OptionalEntityID) {
	if !id.Valid {
		w.VarInt(0)
		return
	}
	w.VarInt(int32(id.ID) + 1)
}
