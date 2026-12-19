package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
)

type ServerLinkEntry struct {
	Kind ServerLinkKind
	Link string
}

func ReadServerLinkEntry(r *buf.Reader) ServerLinkEntry {
	return ServerLinkEntry{
		Kind: ReadServerLinkKind(r),
		Link: r.Text(),
	}
}

func WriteServerLinkEntry(w *buf.Writer, v ServerLinkEntry) {
	WriteServerLinkKind(w, v.Kind)
	w.Text(v.Link)
}

type ServerLinkKind interface{ isServerLinkKind() }

type ServerLinkKindComponent struct {
	Value chat.FormattedText
}

type ServerLinkKindKnown struct {
	Value KnownLinkKind
}

func (ServerLinkKindComponent) isServerLinkKind() {}
func (ServerLinkKindKnown) isServerLinkKind()     {}

func ReadServerLinkKind(r *buf.Reader) ServerLinkKind {
	switch r.VarU32() {
	case 1:
		return ServerLinkKindKnown{Value: ReadEnum[KnownLinkKind](r, 10)}
	}
	return ServerLinkKindComponent{Value: chat.Read(r)}
}

func WriteServerLinkKind(w *buf.Writer, v ServerLinkKind) {
	switch v := v.(type) {
	case ServerLinkKindComponent:
		w.VarU32(0)
		chat.Write(w, v.Value)
	case ServerLinkKindKnown:
		w.VarU32(1)
		w.VarU32(uint32(v.Value))
	default:
		w.Failf("unknown ServerLinkKind variant %T", v)
	}
}

type KnownLinkKind int32

const (
	KnownLinkKindBugReport KnownLinkKind = iota
	KnownLinkKindCommunityGuidelines
	KnownLinkKindSupport
	KnownLinkKindStatus
	KnownLinkKindFeedback
	KnownLinkKindCommunity
	KnownLinkKindWebsite
	KnownLinkKindForums
	KnownLinkKindNews
	KnownLinkKindAnnouncements
)
