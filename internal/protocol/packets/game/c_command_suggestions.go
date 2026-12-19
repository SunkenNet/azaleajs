package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundCommandSuggestions struct {
	RequestID   uint32
	Suggestions Suggestions
}

func (*ClientboundCommandSuggestions) ID() int32 { return packetid.PlayClientboundCommandSuggestions }

func (*ClientboundCommandSuggestions) clientboundPacket() {}

func (p *ClientboundCommandSuggestions) Read(r *buf.Reader) {
	p.RequestID = r.VarU32()
	p.Suggestions = ReadSuggestions(r)
}

func (p *ClientboundCommandSuggestions) Write(w *buf.Writer) {
	w.VarU32(p.RequestID)
	WriteSuggestions(w, p.Suggestions)
}

// Suggestions is the wire form of brigadier's Suggestions: the replaced
// range and each suggestion's text and tooltip, in the order sent. azalea
// sorts them and flattens tooltips to strings; this keeps them as sent so
// that the packet re-encodes byte for byte.
type Suggestions struct {
	Start       uint32
	Length      uint32
	Suggestions []Suggestion
}

// Suggestion is one completion and its optional tooltip.
type Suggestion struct {
	Text    string
	Tooltip chat.FormattedText
}

func ReadSuggestions(r *buf.Reader) Suggestions {
	return Suggestions{Start: r.VarU32(), Length: r.VarU32(), Suggestions: buf.List(r, ReadSuggestion)}
}

func WriteSuggestions(w *buf.Writer, s Suggestions) {
	w.VarU32(s.Start)
	w.VarU32(s.Length)
	buf.WriteList(w, s.Suggestions, WriteSuggestion)
}

func ReadSuggestion(r *buf.Reader) Suggestion {
	return Suggestion{Text: r.Text(), Tooltip: common.ReadNilable(r, chat.Read)}
}

func WriteSuggestion(w *buf.Writer, s Suggestion) {
	w.Text(s.Text)
	common.WriteNilable(w, s.Tooltip, chat.Write)
}
