package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
)

const maxClickPayload = 65536

// ReadClickPayload reads custom_click_action's payload as vanilla 26.3
// frames it: a VarInt byte length, then one optional unnamed tag of any type.
// An absent payload is nil.
func ReadClickPayload(r *buf.Reader) nbt.Tag {
	n := r.LimitedLength(maxClickPayload)
	b := r.Bytes(n)
	if r.Err() != nil {
		return nil
	}
	sub := buf.NewReader(b)
	tag := nbt.ReadOptionalTag(sub)
	if err := sub.Done(); err != nil {
		r.Fail(err)
	}
	return tag
}

func WriteClickPayload(w *buf.Writer, tag nbt.Tag) {
	var sub buf.Writer
	nbt.WriteOptionalTag(&sub, tag)
	if err := sub.Err(); err != nil {
		w.Fail(err)
	}
	w.ByteArray(sub.B)
}
