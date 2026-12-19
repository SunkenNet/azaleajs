package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

type CommonPlayerSpawnInfo struct {
	DimensionType     data.DimensionKind
	Dimension         core.Identifier
	Seed              int64
	GameType          core.GameMode
	PreviousGameType  core.OptionalGameMode
	IsDebug           bool
	IsFlat            bool
	LastDeathLocation *core.GlobalPos
	PortalCooldown    uint32
	SeaLevel          int32
}

func ReadCommonPlayerSpawnInfo(r *buf.Reader) CommonPlayerSpawnInfo {
	return CommonPlayerSpawnInfo{
		DimensionType:     data.Read[data.DimensionKind](r),
		Dimension:         core.ReadIdentifier(r),
		Seed:              r.I64(),
		GameType:          core.ReadGameMode(r),
		PreviousGameType:  core.ReadOptionalGameMode(r),
		IsDebug:           r.Bool(),
		IsFlat:            r.Bool(),
		LastDeathLocation: buf.Option(r, core.ReadGlobalPos),
		PortalCooldown:    r.VarU32(),
		SeaLevel:          r.VarInt(),
	}
}

func WriteCommonPlayerSpawnInfo(w *buf.Writer, v CommonPlayerSpawnInfo) {
	data.Write[data.DimensionKind](w, v.DimensionType)
	core.WriteIdentifier(w, v.Dimension)
	w.I64(v.Seed)
	core.WriteGameMode(w, v.GameType)
	core.WriteOptionalGameMode(w, v.PreviousGameType)
	w.Bool(v.IsDebug)
	w.Bool(v.IsFlat)
	buf.WriteOption(w, v.LastDeathLocation, core.WriteGlobalPos)
	w.VarU32(v.PortalCooldown)
	w.VarInt(v.SeaLevel)
}

// DimensionTypeElement resolves the spawn's dimension type in the registries
// the server sent.
func (i CommonPlayerSpawnInfo) DimensionTypeElement(h *data.RegistryHolder) (core.Identifier, data.DimensionKindElement, bool) {
	return h.DimensionTypeElement(i.DimensionType)
}
