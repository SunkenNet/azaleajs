package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundWaypoint struct {
	Operation WaypointOperation
	Waypoint  TrackedWaypoint
}

func (*ClientboundWaypoint) ID() int32 { return packetid.PlayClientboundWaypoint }

func (*ClientboundWaypoint) clientboundPacket() {}

func (p *ClientboundWaypoint) Read(r *buf.Reader) {
	p.Operation = common.ReadEnum[WaypointOperation](r, 3)
	p.Waypoint = ReadTrackedWaypoint(r)
}

func (p *ClientboundWaypoint) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Operation))
	WriteTrackedWaypoint(w, p.Waypoint)
}

type WaypointOperation int32

const (
	WaypointOperationTrack WaypointOperation = iota
	WaypointOperationUntrack
	WaypointOperationUpdate
)

type TrackedWaypoint struct {
	Identifier WaypointIdentifier
	Icon       WaypointIcon
	Data       WaypointData
}

func ReadTrackedWaypoint(r *buf.Reader) TrackedWaypoint {
	return TrackedWaypoint{
		Identifier: ReadWaypointIdentifier(r),
		Icon:       ReadWaypointIcon(r),
		Data:       ReadWaypointData(r),
	}
}

func WriteTrackedWaypoint(w *buf.Writer, v TrackedWaypoint) {
	WriteWaypointIdentifier(w, v.Identifier)
	WriteWaypointIcon(w, v.Icon)
	WriteWaypointData(w, v.Data)
}

type WaypointIdentifier interface{ isWaypointIdentifier() }

type WaypointIdentifierString struct {
	Value string
}

type WaypointIdentifierUUID struct {
	Value core.UUID
}

func (WaypointIdentifierString) isWaypointIdentifier() {}
func (WaypointIdentifierUUID) isWaypointIdentifier()   {}

func ReadWaypointIdentifier(r *buf.Reader) WaypointIdentifier {
	switch r.VarU32() {
	case 1:
		return WaypointIdentifierUUID{Value: core.ReadUUID(r)}
	}
	return WaypointIdentifierString{Value: r.Text()}
}

func WriteWaypointIdentifier(w *buf.Writer, v WaypointIdentifier) {
	switch v := v.(type) {
	case WaypointIdentifierString:
		w.VarU32(0)
		w.Text(v.Value)
	case WaypointIdentifierUUID:
		w.VarU32(1)
		core.WriteUUID(w, v.Value)
	default:
		w.Failf("unknown WaypointIdentifier variant %T", v)
	}
}

type WaypointIcon struct {
	Style core.Identifier
	Color *core.RgbColor
}

type CompactRgbColor struct {
	R uint8
	G uint8
	B uint8
}

func ReadCompactRgbColor(r *buf.Reader) CompactRgbColor {
	return CompactRgbColor{
		R: r.U8(),
		G: r.U8(),
		B: r.U8(),
	}
}

func WriteCompactRgbColor(w *buf.Writer, v CompactRgbColor) {
	w.U8(v.R)
	w.U8(v.G)
	w.U8(v.B)
}

type WaypointData interface{ isWaypointData() }

type WaypointDataEmpty struct{}

type WaypointDataVec3i struct {
	Value core.Vec3i
}

type WaypointDataChunk struct {
	X int32
	Z int32
}

type WaypointDataAzimuth struct {
	Angle float32
}

func (WaypointDataEmpty) isWaypointData()   {}
func (WaypointDataVec3i) isWaypointData()   {}
func (WaypointDataChunk) isWaypointData()   {}
func (WaypointDataAzimuth) isWaypointData() {}

func ReadWaypointData(r *buf.Reader) WaypointData {
	switch r.VarU32() {
	case 1:
		return WaypointDataVec3i{Value: core.ReadVec3i(r)}
	case 2:
		return WaypointDataChunk{X: r.VarInt(), Z: r.VarInt()}
	case 3:
		return WaypointDataAzimuth{Angle: r.F32()}
	}
	return WaypointDataEmpty{}
}

func WriteWaypointData(w *buf.Writer, v WaypointData) {
	switch v := v.(type) {
	case WaypointDataEmpty:
		w.VarU32(0)
	case WaypointDataVec3i:
		w.VarU32(1)
		core.WriteVec3i(w, v.Value)
	case WaypointDataChunk:
		w.VarU32(2)
		w.VarInt(v.X)
		w.VarInt(v.Z)
	case WaypointDataAzimuth:
		w.VarU32(3)
		w.F32(v.Angle)
	default:
		w.Failf("unknown WaypointData variant %T", v)
	}
}

// ReadWaypointIcon reads the style and an optional color in three bytes,
// where RgbColor elsewhere takes four.
func ReadWaypointIcon(r *buf.Reader) WaypointIcon {
	icon := WaypointIcon{Style: core.ReadIdentifier(r)}
	if c := buf.Option(r, ReadCompactRgbColor); c != nil {
		color := core.NewRgbColor(c.R, c.G, c.B)
		icon.Color = &color
	}
	return icon
}

func WriteWaypointIcon(w *buf.Writer, v WaypointIcon) {
	core.WriteIdentifier(w, v.Style)
	var c *CompactRgbColor
	if v.Color != nil {
		c = &CompactRgbColor{R: v.Color.Red(), G: v.Color.Green(), B: v.Color.Blue()}
	}
	buf.WriteOption(w, c, WriteCompactRgbColor)
}
