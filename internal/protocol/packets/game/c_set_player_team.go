package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundSetPlayerTeam struct {
	Name   string
	Method TeamMethod
}

func (*ClientboundSetPlayerTeam) ID() int32 { return packetid.PlayClientboundSetPlayerTeam }

func (*ClientboundSetPlayerTeam) clientboundPacket() {}

func (p *ClientboundSetPlayerTeam) Read(r *buf.Reader) {
	p.Name = r.Text()
	p.Method = ReadTeamMethod(r)
}

func (p *ClientboundSetPlayerTeam) Write(w *buf.Writer) {
	w.Text(p.Name)
	WriteTeamMethod(w, p.Method)
}

type TeamMethod interface{ isTeamMethod() }

type TeamMethodAdd struct {
	Parameters TeamParameters
	Players    []string
}

type TeamMethodRemove struct{}

type TeamMethodChange struct {
	Value TeamParameters
}

type TeamMethodJoin struct {
	Value []string
}

type TeamMethodLeave struct {
	Value []string
}

func (TeamMethodAdd) isTeamMethod()    {}
func (TeamMethodRemove) isTeamMethod() {}
func (TeamMethodChange) isTeamMethod() {}
func (TeamMethodJoin) isTeamMethod()   {}
func (TeamMethodLeave) isTeamMethod()  {}

func ReadTeamMethod(r *buf.Reader) TeamMethod {
	switch r.VarU32() {
	case 1:
		return TeamMethodRemove{}
	case 2:
		return TeamMethodChange{Value: ReadTeamParameters(r)}
	case 3:
		return TeamMethodJoin{Value: buf.List(r, (*buf.Reader).Text)}
	case 4:
		return TeamMethodLeave{Value: buf.List(r, (*buf.Reader).Text)}
	}
	return TeamMethodAdd{Parameters: ReadTeamParameters(r), Players: buf.List(r, (*buf.Reader).Text)}
}

func WriteTeamMethod(w *buf.Writer, v TeamMethod) {
	switch v := v.(type) {
	case TeamMethodAdd:
		w.VarU32(0)
		WriteTeamParameters(w, v.Parameters)
		buf.WriteList(w, v.Players, (*buf.Writer).Text)
	case TeamMethodRemove:
		w.VarU32(1)
	case TeamMethodChange:
		w.VarU32(2)
		WriteTeamParameters(w, v.Value)
	case TeamMethodJoin:
		w.VarU32(3)
		buf.WriteList(w, v.Value, (*buf.Writer).Text)
	case TeamMethodLeave:
		w.VarU32(4)
		buf.WriteList(w, v.Value, (*buf.Writer).Text)
	default:
		w.Failf("unknown TeamMethod variant %T", v)
	}
}

type TeamParameters struct {
	DisplayName       chat.FormattedText
	PlayerPrefix      chat.FormattedText
	PlayerSuffix      chat.FormattedText
	NametagVisibility NameTagVisibility
	CollisionRule     CollisionRule
	Color             *chat.Formatting
	Options           uint8
}

func ReadTeamParameters(r *buf.Reader) TeamParameters {
	return TeamParameters{
		DisplayName:       chat.Read(r),
		PlayerPrefix:      chat.Read(r),
		PlayerSuffix:      chat.Read(r),
		NametagVisibility: common.ReadEnum[NameTagVisibility](r, 4),
		CollisionRule:     common.ReadEnum[CollisionRule](r, 4),
		Color:             buf.Option(r, common.ReadChatFormatting),
		Options:           r.U8(),
	}
}

func WriteTeamParameters(w *buf.Writer, v TeamParameters) {
	chat.Write(w, v.DisplayName)
	chat.Write(w, v.PlayerPrefix)
	chat.Write(w, v.PlayerSuffix)
	w.VarU32(uint32(v.NametagVisibility))
	w.VarU32(uint32(v.CollisionRule))
	buf.WriteOption(w, v.Color, common.WriteChatFormatting)
	w.U8(v.Options)
}

type CollisionRule int32

const (
	CollisionRuleAlways CollisionRule = iota
	CollisionRuleNever
	CollisionRulePushOtherTeams
	CollisionRulePushOwnTeam
)

type NameTagVisibility int32

const (
	NameTagVisibilityAlways NameTagVisibility = iota
	NameTagVisibilityNever
	NameTagVisibilityHideForOtherTeams
	NameTagVisibilityHideForOwnTeam
)
