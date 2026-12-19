package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry/data"
)

type ClientboundPlayerChat struct {
	GlobalIndex     uint32
	Sender          core.UUID
	Index           uint32
	Signature       *crypto.MessageSignature
	Body            PackedSignedMessageBody
	UnsignedContent chat.FormattedText
	FilterMask      FilterMask
	ChatType        ChatTypeBound
}

func (*ClientboundPlayerChat) ID() int32 { return packetid.PlayClientboundPlayerChat }

func (*ClientboundPlayerChat) clientboundPacket() {}

func (p *ClientboundPlayerChat) Read(r *buf.Reader) {
	p.GlobalIndex = r.VarU32()
	p.Sender = core.ReadUUID(r)
	p.Index = r.VarU32()
	p.Signature = buf.Option(r, crypto.ReadMessageSignature)
	p.Body = ReadPackedSignedMessageBody(r)
	p.UnsignedContent = common.ReadNilable(r, chat.Read)
	p.FilterMask = ReadFilterMask(r)
	p.ChatType = ReadChatTypeBound(r)
}

func (p *ClientboundPlayerChat) Write(w *buf.Writer) {
	w.VarU32(p.GlobalIndex)
	core.WriteUUID(w, p.Sender)
	w.VarU32(p.Index)
	buf.WriteOption(w, p.Signature, crypto.WriteMessageSignature)
	WritePackedSignedMessageBody(w, p.Body)
	common.WriteNilable(w, p.UnsignedContent, chat.Write)
	WriteFilterMask(w, p.FilterMask)
	WriteChatTypeBound(w, p.ChatType)
}

type PackedSignedMessageBody struct {
	Content   string
	Timestamp uint64
	Salt      uint64
	LastSeen  PackedLastSeenMessages
}

func ReadPackedSignedMessageBody(r *buf.Reader) PackedSignedMessageBody {
	return PackedSignedMessageBody{
		Content:   r.Text(),
		Timestamp: r.U64(),
		Salt:      r.U64(),
		LastSeen:  PackedLastSeenMessages{Entries: buf.List(r, ReadPackedMessageSignature)},
	}
}

func WritePackedSignedMessageBody(w *buf.Writer, v PackedSignedMessageBody) {
	w.Text(v.Content)
	w.U64(v.Timestamp)
	w.U64(v.Salt)
	buf.WriteList(w, v.LastSeen.Entries, WritePackedMessageSignature)
}

type PackedLastSeenMessages struct {
	Entries []PackedMessageSignature
}

type PackedMessageSignature interface{ isPackedMessageSignature() }

type PackedMessageSignatureSignature struct {
	Value crypto.MessageSignature
}

type PackedMessageSignatureID struct {
	Value uint32
}

func (PackedMessageSignatureSignature) isPackedMessageSignature() {}
func (PackedMessageSignatureID) isPackedMessageSignature()        {}

type FilterMask interface{ isFilterMask() }

type FilterMaskPassThrough struct{}

type FilterMaskFullyFiltered struct{}

type FilterMaskPartiallyFiltered struct {
	Value core.BitSet
}

func (FilterMaskPassThrough) isFilterMask()       {}
func (FilterMaskFullyFiltered) isFilterMask()     {}
func (FilterMaskPartiallyFiltered) isFilterMask() {}

func ReadFilterMask(r *buf.Reader) FilterMask {
	switch r.VarU32() {
	case 1:
		return FilterMaskFullyFiltered{}
	case 2:
		return FilterMaskPartiallyFiltered{Value: core.ReadBitSet(r)}
	}
	return FilterMaskPassThrough{}
}

func WriteFilterMask(w *buf.Writer, v FilterMask) {
	switch v := v.(type) {
	case FilterMaskPassThrough:
		w.VarU32(0)
	case FilterMaskFullyFiltered:
		w.VarU32(1)
	case FilterMaskPartiallyFiltered:
		w.VarU32(2)
		core.WriteBitSet(w, v.Value)
	default:
		w.Failf("unknown FilterMask variant %T", v)
	}
}

type ChatTypeBound struct {
	ChatType   common.DataHolder[data.ChatKind, DirectChatType]
	Name       chat.FormattedText
	TargetName chat.FormattedText
}

func ReadChatTypeBound(r *buf.Reader) ChatTypeBound {
	return ChatTypeBound{
		ChatType:   common.ReadDataHolder[data.ChatKind](r, ReadDirectChatType),
		Name:       chat.Read(r),
		TargetName: common.ReadNilable(r, chat.Read),
	}
}

func WriteChatTypeBound(w *buf.Writer, v ChatTypeBound) {
	common.WriteDataHolder(w, v.ChatType, WriteDirectChatType)
	chat.Write(w, v.Name)
	common.WriteNilable(w, v.TargetName, chat.Write)
}

type DirectChatType struct {
	Chat      ChatTypeDecoration
	Narration ChatTypeDecoration
}

func ReadDirectChatType(r *buf.Reader) DirectChatType {
	return DirectChatType{
		Chat:      ReadChatTypeDecoration(r),
		Narration: ReadChatTypeDecoration(r),
	}
}

func WriteDirectChatType(w *buf.Writer, v DirectChatType) {
	WriteChatTypeDecoration(w, v.Chat)
	WriteChatTypeDecoration(w, v.Narration)
}

type ChatTypeDecoration struct {
	TranslationKey string
	Parameters     []ChatTypeDecorationParameter
	Style          nbt.Compound
}

func ReadChatTypeDecoration(r *buf.Reader) ChatTypeDecoration {
	return ChatTypeDecoration{
		TranslationKey: r.Text(),
		Parameters:     buf.List(r, ReadChatTypeDecorationParameter),
		Style:          nbt.ReadCompound(r),
	}
}

func WriteChatTypeDecoration(w *buf.Writer, v ChatTypeDecoration) {
	w.Text(v.TranslationKey)
	buf.WriteList(w, v.Parameters, WriteChatTypeDecorationParameter)
	nbt.WriteCompound(w, v.Style)
}

type ChatTypeDecorationParameter int32

const (
	ChatTypeDecorationParameterSender ChatTypeDecorationParameter = iota
	ChatTypeDecorationParameterTarget
	ChatTypeDecorationParameterContent
)

func ReadChatTypeDecorationParameter(r *buf.Reader) ChatTypeDecorationParameter {
	return common.ReadEnum[ChatTypeDecorationParameter](r, 3)
}

func WriteChatTypeDecorationParameter(w *buf.Writer, v ChatTypeDecorationParameter) {
	w.VarU32(uint32(v))
}

func ReadPackedMessageSignature(r *buf.Reader) PackedMessageSignature {
	id := r.VarU32()
	if r.Err() != nil {
		return nil
	}
	if id == 0 {
		return PackedMessageSignatureSignature{Value: crypto.ReadMessageSignature(r)}
	}
	return PackedMessageSignatureID{Value: id - 1}
}

func WritePackedMessageSignature(w *buf.Writer, v PackedMessageSignature) {
	switch v := v.(type) {
	case PackedMessageSignatureSignature:
		w.VarU32(0)
		crypto.WriteMessageSignature(w, v.Value)
	case PackedMessageSignatureID:
		w.VarU32(v.Value + 1)
	default:
		w.Failf("unknown PackedMessageSignature variant %T", v)
	}
}

// Content is the unsigned content when the server sent one, otherwise the
// signed body's plain text.
func (p *ClientboundPlayerChat) Content() chat.FormattedText {
	if p.UnsignedContent != nil {
		return p.UnsignedContent
	}
	return chat.Text(p.Body.Content)
}
