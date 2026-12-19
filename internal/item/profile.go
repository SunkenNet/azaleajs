package item

import (
	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

// Profile is azalea's ResolvableProfile: a full game profile when Full is
// set, otherwise a partial one, plus skin overrides.
type Profile struct {
	Full    *auth.GameProfile
	Partial PartialProfile
	Skin    PlayerSkinPatch
}

type PartialProfile struct {
	Name       *string                `codec:"name,optional"`
	ID         *core.UUID             `codec:"id,optional"`
	Properties []auth.ProfileProperty `codec:"properties,optional"`
}

type PlayerSkinPatch struct {
	Body   *core.Identifier `codec:"texture,optional"`
	Cape   *core.Identifier `codec:"cape,optional"`
	Elytra *core.Identifier `codec:"elytra,optional"`
	Model  *PlayerModelType `codec:"model,optional"`
}

func ReadPartialProfile(r *buf.Reader) PartialProfile {
	return PartialProfile{
		Name:       buf.Option(r, func(r *buf.Reader) string { return r.LimitedText(16) }),
		ID:         buf.Option(r, core.ReadUUID),
		Properties: auth.ReadGameProfileProperties(r),
	}
}

func WritePartialProfile(w *buf.Writer, p PartialProfile) {
	buf.WriteOption(w, p.Name, func(w *buf.Writer, s string) { w.LimitedText(s, 16) })
	buf.WriteOption(w, p.ID, core.WriteUUID)
	auth.WriteGameProfileProperties(w, p.Properties)
}

func ReadPlayerSkinPatch(r *buf.Reader) PlayerSkinPatch {
	return PlayerSkinPatch{
		Body:   readIdentifierOption(r),
		Cape:   readIdentifierOption(r),
		Elytra: readIdentifierOption(r),
		Model:  buf.Option(r, readNamedEnum[PlayerModelType]),
	}
}

func WritePlayerSkinPatch(w *buf.Writer, p PlayerSkinPatch) {
	writeIdentifierOption(w, p.Body)
	writeIdentifierOption(w, p.Cape)
	writeIdentifierOption(w, p.Elytra)
	buf.WriteOption(w, p.Model, writeEnum[PlayerModelType])
}

// ReadProfile reads a VarInt that is 0 for a partial profile and 1 for a
// full one (anything else reads as partial), then the profile and the skin
// patch.
func ReadProfile(r *buf.Reader) Profile {
	var p Profile
	if readEnum[int32](r, 2) == 1 {
		full := auth.ReadGameProfile(r)
		p.Full = &full
	} else {
		p.Partial = ReadPartialProfile(r)
	}
	p.Skin = ReadPlayerSkinPatch(r)
	return p
}

func WriteProfile(w *buf.Writer, p Profile) {
	if p.Full != nil {
		w.VarInt(1)
		auth.WriteGameProfile(w, *p.Full)
	} else {
		w.VarInt(0)
		WritePartialProfile(w, p.Partial)
	}
	WritePlayerSkinPatch(w, p.Skin)
}
