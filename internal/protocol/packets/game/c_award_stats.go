package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundAwardStats struct {
	Stats []buf.Pair[Stat, int32]
}

func (*ClientboundAwardStats) ID() int32 { return packetid.PlayClientboundAwardStats }

func (*ClientboundAwardStats) clientboundPacket() {}

func (p *ClientboundAwardStats) Read(r *buf.Reader) {
	p.Stats = buf.Map(r, ReadStat, (*buf.Reader).VarInt)
}

func (p *ClientboundAwardStats) Write(w *buf.Writer) {
	buf.WriteMap(w, p.Stats, WriteStat, (*buf.Writer).VarInt)
}

type Stat interface{ isStat() }

type StatMined struct {
	Value registry.BlockKind
}

type StatCrafted struct {
	Value registry.ItemKind
}

type StatUsed struct {
	Value registry.ItemKind
}

type StatBroken struct {
	Value registry.ItemKind
}

type StatPickedUp struct {
	Value registry.ItemKind
}

type StatDropped struct {
	Value registry.ItemKind
}

type StatKilled struct {
	Value registry.EntityKind
}

type StatKilledBy struct {
	Value registry.EntityKind
}

type StatCustom struct {
	Value registry.CustomStat
}

func (StatMined) isStat()    {}
func (StatCrafted) isStat()  {}
func (StatUsed) isStat()     {}
func (StatBroken) isStat()   {}
func (StatPickedUp) isStat() {}
func (StatDropped) isStat()  {}
func (StatKilled) isStat()   {}
func (StatKilledBy) isStat() {}
func (StatCustom) isStat()   {}

func ReadStat(r *buf.Reader) Stat {
	switch r.VarU32() {
	case 1:
		return StatCrafted{Value: registry.Read[registry.ItemKind](r)}
	case 2:
		return StatUsed{Value: registry.Read[registry.ItemKind](r)}
	case 3:
		return StatBroken{Value: registry.Read[registry.ItemKind](r)}
	case 4:
		return StatPickedUp{Value: registry.Read[registry.ItemKind](r)}
	case 5:
		return StatDropped{Value: registry.Read[registry.ItemKind](r)}
	case 6:
		return StatKilled{Value: registry.Read[registry.EntityKind](r)}
	case 7:
		return StatKilledBy{Value: registry.Read[registry.EntityKind](r)}
	case 8:
		return StatCustom{Value: registry.Read[registry.CustomStat](r)}
	}
	return StatMined{Value: registry.Read[registry.BlockKind](r)}
}

func WriteStat(w *buf.Writer, v Stat) {
	switch v := v.(type) {
	case StatMined:
		w.VarU32(0)
		registry.Write[registry.BlockKind](w, v.Value)
	case StatCrafted:
		w.VarU32(1)
		registry.Write[registry.ItemKind](w, v.Value)
	case StatUsed:
		w.VarU32(2)
		registry.Write[registry.ItemKind](w, v.Value)
	case StatBroken:
		w.VarU32(3)
		registry.Write[registry.ItemKind](w, v.Value)
	case StatPickedUp:
		w.VarU32(4)
		registry.Write[registry.ItemKind](w, v.Value)
	case StatDropped:
		w.VarU32(5)
		registry.Write[registry.ItemKind](w, v.Value)
	case StatKilled:
		w.VarU32(6)
		registry.Write[registry.EntityKind](w, v.Value)
	case StatKilledBy:
		w.VarU32(7)
		registry.Write[registry.EntityKind](w, v.Value)
	case StatCustom:
		w.VarU32(8)
		registry.Write[registry.CustomStat](w, v.Value)
	default:
		w.Failf("unknown Stat variant %T", v)
	}
}
