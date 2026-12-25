package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMoveEntityPosRot struct {
	EntityID      core.MinecraftEntityID
	Delta         VecDelta
	LookDirection core.CompactLookDirection
	Properties    MoveEntityProperties
}

func (*ClientboundMoveEntityPosRot) ID() int32 { return packetid.PlayClientboundMoveEntityPosRot }

func (*ClientboundMoveEntityPosRot) clientboundPacket() {}

type VecDelta interface{ isVecDelta() }

type VecDeltaLinear struct {
	Value core.PositionDelta8
}

type VecDeltaStepped struct {
	Value            []DeltaStep
	StartImmediately bool
}

func (VecDeltaLinear) isVecDelta()  {}
func (VecDeltaStepped) isVecDelta() {}

type DeltaStep struct {
	Ticks int32
	Pos   core.PositionDelta8
}

func ReadDeltaStep(r *buf.Reader) DeltaStep {
	return DeltaStep{
		Ticks: r.VarInt(),
		Pos:   core.ReadPositionDelta8(r),
	}
}

func WriteDeltaStep(w *buf.Writer, v DeltaStep) {
	w.VarInt(v.Ticks)
	core.WritePositionDelta8(w, v.Pos)
}

type MoveEntityProperties struct {
	Data uint32
}

// Read reads the entity id, the properties, then a delta whose form the
// properties' step count gives, then the look.
func (p *ClientboundMoveEntityPosRot) Read(r *buf.Reader) {
	p.EntityID, p.Properties, p.Delta = readMoveEntity(r)
	p.LookDirection = core.ReadCompactLookDirection(r)
}

func (p *ClientboundMoveEntityPosRot) Write(w *buf.Writer) {
	writeMoveEntity(w, p.EntityID, p.Properties, p.Delta)
	core.WriteCompactLookDirection(w, p.LookDirection)
}

func readMoveEntity(r *buf.Reader) (core.MinecraftEntityID, MoveEntityProperties, VecDelta) {
	id := core.ReadMinecraftEntityIDVar(r)
	properties := MoveEntityProperties{Data: r.VarU32()}
	return id, properties, ReadVecDelta(r, properties.StepCount())
}

func writeMoveEntity(w *buf.Writer, id core.MinecraftEntityID, properties MoveEntityProperties, delta VecDelta) {
	core.WriteMinecraftEntityIDVar(w, id)
	w.VarU32(properties.Data)
	WriteVecDelta(w, delta)
}

// ReadVecDelta reads one delta when steps is not positive, otherwise that
// many steps.
func ReadVecDelta(r *buf.Reader, steps int32) VecDelta {
	if steps <= 0 {
		return VecDeltaLinear{Value: core.ReadPositionDelta8(r)}
	}
	startImmediately := r.Bool()
	return VecDeltaStepped{Value: buf.Fixed(r, int(steps), ReadDeltaStep), StartImmediately: startImmediately}
}

// WriteVecDelta writes the delta alone; its step count goes in the
// properties.
func WriteVecDelta(w *buf.Writer, v VecDelta) {
	switch v := v.(type) {
	case VecDeltaLinear:
		core.WritePositionDelta8(w, v.Value)
	case VecDeltaStepped:
		w.Bool(v.StartImmediately)
		for _, step := range v.Value {
			WriteDeltaStep(w, step)
		}
	default:
		w.Failf("unknown VecDelta variant %T", v)
	}
}

func (p MoveEntityProperties) OnGround() bool { return p.Data&1 != 0 }

func (p MoveEntityProperties) WithOnGround(onGround bool) MoveEntityProperties {
	if onGround {
		p.Data |= 1
	} else {
		p.Data &^= 1
	}
	return p
}

func (p MoveEntityProperties) StepCount() int32 { return int32(p.Data >> 1) }

func (p MoveEntityProperties) WithStepCount(steps uint32) MoveEntityProperties {
	p.Data = steps<<1 | p.Data&1
	return p
}

// DecodeVecDelta turns a delta into positions from the codec's base, each
// step based on the one before.
func DecodeVecDelta(v VecDelta, codec entity.VecDeltaCodec) PositionPath {
	switch v := v.(type) {
	case VecDeltaLinear:
		return PositionPathLinear{Value: codec.Decode(v.Value)}
	case VecDeltaStepped:
		if len(v.Value) == 0 {
			return PositionPathLinear{Value: codec.Base()}
		}
		steps := make([]PositionStep, 0, len(v.Value))
		for _, step := range v.Value {
			pos := codec.Decode(step.Pos)
			steps = append(steps, PositionStep{Pos: pos, TickOffset: step.Ticks})
			codec.SetBase(pos)
		}
		return PositionPathStepped{Value: steps, StartImmediately: v.StartImmediately}
	}
	return nil
}
