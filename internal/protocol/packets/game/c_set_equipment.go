package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetEquipment struct {
	EntityID core.MinecraftEntityID
	Slots    EquipmentSlots
}

func (*ClientboundSetEquipment) ID() int32 { return packetid.PlayClientboundSetEquipment }

func (*ClientboundSetEquipment) clientboundPacket() {}

func (p *ClientboundSetEquipment) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Slots = ReadEquipmentSlots(r)
}

func (p *ClientboundSetEquipment) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	WriteEquipmentSlots(w, p.Slots)
}

type EquipmentSlots struct {
	Slots []buf.Pair[item.EquipmentSlot, item.ItemStack]
}

// ReadEquipmentSlots reads slot bytes, each followed by its item, until one
// without the 0x80 continuation bit.
func ReadEquipmentSlots(r *buf.Reader) EquipmentSlots {
	var slots []buf.Pair[item.EquipmentSlot, item.ItemStack]
	for {
		b := r.U8()
		if r.Err() != nil {
			return EquipmentSlots{}
		}
		slot, ok := item.EquipmentSlotFromByte(b & 127)
		if !ok {
			r.Failf("unexpected enum variant %d", b)
			return EquipmentSlots{}
		}
		slots = append(slots, buf.Pair[item.EquipmentSlot, item.ItemStack]{Key: slot, Value: item.ReadItemStack(r)})
		if r.Err() != nil {
			return EquipmentSlots{}
		}
		if b&128 == 0 {
			return EquipmentSlots{Slots: slots}
		}
	}
}

func WriteEquipmentSlots(w *buf.Writer, v EquipmentSlots) {
	for i, s := range v.Slots {
		b := uint8(s.Key)
		if i != len(v.Slots)-1 {
			b |= 128
		}
		w.U8(b)
		item.WriteItemStack(w, s.Value)
	}
}
