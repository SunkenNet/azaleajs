package game

import (
	"slices"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundCommands struct {
	Entries   []BrigadierNodeStub
	RootIndex uint32
}

func (*ClientboundCommands) ID() int32 { return packetid.PlayClientboundCommands }

func (*ClientboundCommands) clientboundPacket() {}

func (p *ClientboundCommands) Read(r *buf.Reader) {
	p.Entries = buf.List(r, ReadBrigadierNodeStub)
	p.RootIndex = r.VarU32()
}

func (p *ClientboundCommands) Write(w *buf.Writer) {
	buf.WriteList(w, p.Entries, WriteBrigadierNodeStub)
	w.VarU32(p.RootIndex)
}

type BrigadierNodeStub struct {
	IsExecutable bool
	Children     []uint32
	RedirectNode *uint32
	NodeType     NodeType
	IsRestricted bool
}

type BrigadierString int32

const (
	BrigadierStringSingleWord BrigadierString = iota
	BrigadierStringQuotablePhrase
	BrigadierStringGreedyPhrase
)

type BrigadierParser interface{ isBrigadierParser() }

type BrigadierParserBool struct{}

type BrigadierParserFloat struct {
	Value BrigadierNumber[float32]
}

type BrigadierParserDouble struct {
	Value BrigadierNumber[float64]
}

type BrigadierParserInteger struct {
	Value BrigadierNumber[int32]
}

type BrigadierParserLong struct {
	Value BrigadierNumber[int64]
}

type BrigadierParserString struct {
	Value BrigadierString
}

type BrigadierParserEntity struct {
	Value EntityParser
}

type BrigadierParserGameProfile struct{}

type BrigadierParserBlockPos struct{}

type BrigadierParserColumnPos struct{}

type BrigadierParserVec3 struct{}

type BrigadierParserVec2 struct{}

type BrigadierParserBlockState struct{}

type BrigadierParserBlockPredicate struct{}

type BrigadierParserItemStack struct{}

type BrigadierParserItemPredicate struct{}

type BrigadierParserTeamColor struct{}

type BrigadierParserHexColor struct{}

type BrigadierParserFormattedText struct{}

type BrigadierParserStyle struct{}

type BrigadierParserMessage struct{}

type BrigadierParserNbtCompoundTag struct{}

type BrigadierParserNbtTag struct{}

type BrigadierParserNbtPath struct{}

type BrigadierParserObjective struct{}

type BrigadierParserObjectiveCriteria struct{}

type BrigadierParserOperation struct{}

type BrigadierParserParticle struct{}

type BrigadierParserAngle struct{}

type BrigadierParserRotation struct{}

type BrigadierParserScoreboardSlot struct{}

type BrigadierParserScoreHolder struct {
	AllowsMultiple bool
}

type BrigadierParserSwizzle struct{}

type BrigadierParserTeam struct{}

type BrigadierParserItemSlot struct{}

type BrigadierParserItemSlots struct{}

type BrigadierParserIdentifier struct{}

type BrigadierParserFunction struct{}

type BrigadierParserEntityAnchor struct{}

type BrigadierParserIntRange struct{}

type BrigadierParserFloatRange struct{}

type BrigadierParserDimension struct{}

type BrigadierParserGameMode struct{}

type BrigadierParserTime struct {
	Min int32
}

type BrigadierParserResourceOrTag struct {
	RegistryKey core.Identifier
}

type BrigadierParserResourceOrTagKey struct {
	RegistryKey core.Identifier
}

type BrigadierParserResource struct {
	RegistryKey core.Identifier
}

type BrigadierParserResourceKey struct {
	RegistryKey core.Identifier
}

type BrigadierParserResourceSelector struct {
	RegistryKey core.Identifier
}

type BrigadierParserTemplateMirror struct{}

type BrigadierParserTemplateRotation struct{}

type BrigadierParserHeightmap struct{}

type BrigadierParserLootTable struct{}

type BrigadierParserLootPredicate struct{}

type BrigadierParserLootModifier struct{}

type BrigadierParserContextFloatProvider struct{}

type BrigadierParserContextIntProvider struct{}

type BrigadierParserSlotSource struct{}

type BrigadierParserDialog struct{}

type BrigadierParserFeature struct{}

type BrigadierParserSwingAnimation struct{}

type BrigadierParserUUID struct{}

func (BrigadierParserBool) isBrigadierParser()                 {}
func (BrigadierParserFloat) isBrigadierParser()                {}
func (BrigadierParserDouble) isBrigadierParser()               {}
func (BrigadierParserInteger) isBrigadierParser()              {}
func (BrigadierParserLong) isBrigadierParser()                 {}
func (BrigadierParserString) isBrigadierParser()               {}
func (BrigadierParserEntity) isBrigadierParser()               {}
func (BrigadierParserGameProfile) isBrigadierParser()          {}
func (BrigadierParserBlockPos) isBrigadierParser()             {}
func (BrigadierParserColumnPos) isBrigadierParser()            {}
func (BrigadierParserVec3) isBrigadierParser()                 {}
func (BrigadierParserVec2) isBrigadierParser()                 {}
func (BrigadierParserBlockState) isBrigadierParser()           {}
func (BrigadierParserBlockPredicate) isBrigadierParser()       {}
func (BrigadierParserItemStack) isBrigadierParser()            {}
func (BrigadierParserItemPredicate) isBrigadierParser()        {}
func (BrigadierParserTeamColor) isBrigadierParser()            {}
func (BrigadierParserHexColor) isBrigadierParser()             {}
func (BrigadierParserFormattedText) isBrigadierParser()        {}
func (BrigadierParserStyle) isBrigadierParser()                {}
func (BrigadierParserMessage) isBrigadierParser()              {}
func (BrigadierParserNbtCompoundTag) isBrigadierParser()       {}
func (BrigadierParserNbtTag) isBrigadierParser()               {}
func (BrigadierParserNbtPath) isBrigadierParser()              {}
func (BrigadierParserObjective) isBrigadierParser()            {}
func (BrigadierParserObjectiveCriteria) isBrigadierParser()    {}
func (BrigadierParserOperation) isBrigadierParser()            {}
func (BrigadierParserParticle) isBrigadierParser()             {}
func (BrigadierParserAngle) isBrigadierParser()                {}
func (BrigadierParserRotation) isBrigadierParser()             {}
func (BrigadierParserScoreboardSlot) isBrigadierParser()       {}
func (BrigadierParserScoreHolder) isBrigadierParser()          {}
func (BrigadierParserSwizzle) isBrigadierParser()              {}
func (BrigadierParserTeam) isBrigadierParser()                 {}
func (BrigadierParserItemSlot) isBrigadierParser()             {}
func (BrigadierParserItemSlots) isBrigadierParser()            {}
func (BrigadierParserIdentifier) isBrigadierParser()           {}
func (BrigadierParserFunction) isBrigadierParser()             {}
func (BrigadierParserEntityAnchor) isBrigadierParser()         {}
func (BrigadierParserIntRange) isBrigadierParser()             {}
func (BrigadierParserFloatRange) isBrigadierParser()           {}
func (BrigadierParserDimension) isBrigadierParser()            {}
func (BrigadierParserGameMode) isBrigadierParser()             {}
func (BrigadierParserTime) isBrigadierParser()                 {}
func (BrigadierParserResourceOrTag) isBrigadierParser()        {}
func (BrigadierParserResourceOrTagKey) isBrigadierParser()     {}
func (BrigadierParserResource) isBrigadierParser()             {}
func (BrigadierParserResourceKey) isBrigadierParser()          {}
func (BrigadierParserResourceSelector) isBrigadierParser()     {}
func (BrigadierParserTemplateMirror) isBrigadierParser()       {}
func (BrigadierParserTemplateRotation) isBrigadierParser()     {}
func (BrigadierParserHeightmap) isBrigadierParser()            {}
func (BrigadierParserLootTable) isBrigadierParser()            {}
func (BrigadierParserLootPredicate) isBrigadierParser()        {}
func (BrigadierParserLootModifier) isBrigadierParser()         {}
func (BrigadierParserContextFloatProvider) isBrigadierParser() {}
func (BrigadierParserContextIntProvider) isBrigadierParser()   {}
func (BrigadierParserSlotSource) isBrigadierParser()           {}
func (BrigadierParserDialog) isBrigadierParser()               {}
func (BrigadierParserFeature) isBrigadierParser()              {}
func (BrigadierParserSwingAnimation) isBrigadierParser()       {}
func (BrigadierParserUUID) isBrigadierParser()                 {}

// brigadierParsers holds every parser at its id in the command_argument_type
// registry of 26.3; the ones with fields are read and written by hand.
var brigadierParsers = [...]BrigadierParser{
	BrigadierParserBool{}, BrigadierParserFloat{}, BrigadierParserDouble{}, BrigadierParserInteger{},
	BrigadierParserLong{}, BrigadierParserString{}, BrigadierParserEntity{}, BrigadierParserGameProfile{},
	BrigadierParserBlockPos{}, BrigadierParserColumnPos{}, BrigadierParserVec3{}, BrigadierParserVec2{},
	BrigadierParserBlockState{}, BrigadierParserBlockPredicate{}, BrigadierParserItemStack{},
	BrigadierParserItemPredicate{}, BrigadierParserTeamColor{}, BrigadierParserHexColor{},
	BrigadierParserFormattedText{}, BrigadierParserStyle{}, BrigadierParserMessage{}, BrigadierParserNbtCompoundTag{},
	BrigadierParserNbtTag{}, BrigadierParserNbtPath{}, BrigadierParserObjective{}, BrigadierParserObjectiveCriteria{},
	BrigadierParserOperation{}, BrigadierParserParticle{}, BrigadierParserAngle{}, BrigadierParserRotation{},
	BrigadierParserScoreboardSlot{}, BrigadierParserScoreHolder{}, BrigadierParserSwizzle{}, BrigadierParserTeam{},
	BrigadierParserItemSlot{}, BrigadierParserItemSlots{}, BrigadierParserIdentifier{}, BrigadierParserFunction{},
	BrigadierParserEntityAnchor{}, BrigadierParserIntRange{}, BrigadierParserFloatRange{}, BrigadierParserDimension{},
	BrigadierParserGameMode{}, BrigadierParserTime{}, BrigadierParserResourceOrTag{}, BrigadierParserResourceOrTagKey{},
	BrigadierParserResource{}, BrigadierParserResourceKey{}, BrigadierParserResourceSelector{},
	BrigadierParserTemplateMirror{}, BrigadierParserTemplateRotation{}, BrigadierParserHeightmap{},
	BrigadierParserLootTable{}, BrigadierParserLootPredicate{}, BrigadierParserLootModifier{},
	BrigadierParserContextFloatProvider{}, BrigadierParserContextIntProvider{}, BrigadierParserSlotSource{},
	BrigadierParserDialog{}, BrigadierParserFeature{}, BrigadierParserSwingAnimation{}, BrigadierParserUUID{},
}

func ReadBrigadierParser(r *buf.Reader) BrigadierParser {
	id := r.VarU32()
	switch id {
	case 1:
		return BrigadierParserFloat{Value: ReadBrigadierNumber(r, (*buf.Reader).F32)}
	case 2:
		return BrigadierParserDouble{Value: ReadBrigadierNumber(r, (*buf.Reader).F64)}
	case 3:
		return BrigadierParserInteger{Value: ReadBrigadierNumber(r, (*buf.Reader).I32)}
	case 4:
		return BrigadierParserLong{Value: ReadBrigadierNumber(r, (*buf.Reader).I64)}
	case 5:
		return BrigadierParserString{Value: common.ReadEnum[BrigadierString](r, 3)}
	case 6:
		return BrigadierParserEntity{Value: ReadEntityParser(r)}
	case 31:
		return BrigadierParserScoreHolder{AllowsMultiple: r.Bool()}
	case 43:
		return BrigadierParserTime{Min: r.I32()}
	case 44:
		return BrigadierParserResourceOrTag{RegistryKey: core.ReadIdentifier(r)}
	case 45:
		return BrigadierParserResourceOrTagKey{RegistryKey: core.ReadIdentifier(r)}
	case 46:
		return BrigadierParserResource{RegistryKey: core.ReadIdentifier(r)}
	case 47:
		return BrigadierParserResourceKey{RegistryKey: core.ReadIdentifier(r)}
	case 48:
		return BrigadierParserResourceSelector{RegistryKey: core.ReadIdentifier(r)}
	}
	if id < uint32(len(brigadierParsers)) {
		return brigadierParsers[id]
	}
	r.Failf("unknown command argument type %d", id)
	return BrigadierParserBool{}
}

func WriteBrigadierParser(w *buf.Writer, v BrigadierParser) {
	switch v := v.(type) {
	case BrigadierParserFloat:
		w.VarU32(1)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).F32)
	case BrigadierParserDouble:
		w.VarU32(2)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).F64)
	case BrigadierParserInteger:
		w.VarU32(3)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).I32)
	case BrigadierParserLong:
		w.VarU32(4)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).I64)
	case BrigadierParserString:
		w.VarU32(5)
		w.VarU32(uint32(v.Value))
	case BrigadierParserEntity:
		w.VarU32(6)
		WriteEntityParser(w, v.Value)
	case BrigadierParserScoreHolder:
		w.VarU32(31)
		w.Bool(v.AllowsMultiple)
	case BrigadierParserTime:
		w.VarU32(43)
		w.I32(v.Min)
	case BrigadierParserResourceOrTag:
		w.VarU32(44)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResourceOrTagKey:
		w.VarU32(45)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResource:
		w.VarU32(46)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResourceKey:
		w.VarU32(47)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResourceSelector:
		w.VarU32(48)
		core.WriteIdentifier(w, v.RegistryKey)
	default:
		id := slices.Index(brigadierParsers[:], v)
		if id < 0 {
			w.Failf("unknown BrigadierParser variant %T", v)
			return
		}
		w.VarU32(uint32(id))
	}
}

type EntityParser struct {
	Single      bool
	PlayersOnly bool
}

type NodeType interface{ isNodeType() }

type NodeTypeRoot struct{}

type NodeTypeLiteral struct {
	Name string
}

type NodeTypeArgument struct {
	Name            string
	Parser          BrigadierParser
	SuggestionsType *core.Identifier
}

func (NodeTypeRoot) isNodeType()     {}
func (NodeTypeLiteral) isNodeType()  {}
func (NodeTypeArgument) isNodeType() {}

// BrigadierNumber is a numeric argument's optional bounds.
type BrigadierNumber[T any] struct {
	Min *T
	Max *T
}

func ReadBrigadierNumber[T any](r *buf.Reader, read func(*buf.Reader) T) BrigadierNumber[T] {
	flags := core.ReadFixedBitSet(r, 2)
	var n BrigadierNumber[T]
	if flags.Index(0) {
		v := read(r)
		n.Min = &v
	}
	if flags.Index(1) {
		v := read(r)
		n.Max = &v
	}
	return n
}

func WriteBrigadierNumber[T any](w *buf.Writer, n BrigadierNumber[T], write func(*buf.Writer, T)) {
	common.WriteFlags(w, n.Min != nil, n.Max != nil)
	if n.Min != nil {
		write(w, *n.Min)
	}
	if n.Max != nil {
		write(w, *n.Max)
	}
}

func ReadEntityParser(r *buf.Reader) EntityParser {
	flags := core.ReadFixedBitSet(r, 2)
	return EntityParser{Single: flags.Index(0), PlayersOnly: flags.Index(1)}
}

func WriteEntityParser(w *buf.Writer, v EntityParser) {
	common.WriteFlags(w, v.Single, v.PlayersOnly)
}

// Name is the node's name; the root has none.
func (n BrigadierNodeStub) Name() (string, bool) {
	switch t := n.NodeType.(type) {
	case NodeTypeLiteral:
		return t.Name, true
	case NodeTypeArgument:
		return t.Name, true
	}
	return "", false
}

// ReadBrigadierNodeStub reads a node's flags byte then its parts. A node type
// of 3 reads as the root, as in azalea.
func ReadBrigadierNodeStub(r *buf.Reader) BrigadierNodeStub {
	flags := core.ReadFixedBitSet(r, 8)
	if r.Err() != nil {
		return BrigadierNodeStub{}
	}
	nodeType := 0
	if flags.Index(0) {
		nodeType++
	}
	if flags.Index(1) {
		nodeType += 2
	}
	n := BrigadierNodeStub{
		IsExecutable: flags.Index(2),
		IsRestricted: flags.Index(5),
		Children:     buf.List(r, (*buf.Reader).VarU32),
	}
	if flags.Index(3) {
		redirect := r.VarU32()
		n.RedirectNode = &redirect
	}
	switch nodeType {
	case 2:
		arg := NodeTypeArgument{Name: r.Text(), Parser: ReadBrigadierParser(r)}
		if flags.Index(4) {
			suggestions := core.ReadIdentifier(r)
			arg.SuggestionsType = &suggestions
		}
		n.NodeType = arg
	case 1:
		n.NodeType = NodeTypeLiteral{Name: r.Text()}
	default:
		n.NodeType = NodeTypeRoot{}
	}
	return n
}

// WriteBrigadierNodeStub writes the restricted flag too, which azalea drops,
// so that a node re-encodes as the server sent it.
func WriteBrigadierNodeStub(w *buf.Writer, n BrigadierNodeStub) {
	var flags uint8
	if n.IsExecutable {
		flags |= 1 << 2
	}
	if n.RedirectNode != nil {
		flags |= 1 << 3
	}
	if n.IsRestricted {
		flags |= 1 << 5
	}
	switch t := n.NodeType.(type) {
	case NodeTypeLiteral:
		flags |= 1
	case NodeTypeArgument:
		flags |= 2
		if t.SuggestionsType != nil {
			flags |= 1 << 4
		}
	}
	w.U8(flags)
	buf.WriteList(w, n.Children, (*buf.Writer).VarU32)
	if n.RedirectNode != nil {
		w.VarU32(*n.RedirectNode)
	}
	switch t := n.NodeType.(type) {
	case NodeTypeLiteral:
		w.Text(t.Name)
	case NodeTypeArgument:
		w.Text(t.Name)
		WriteBrigadierParser(w, t.Parser)
		if t.SuggestionsType != nil {
			core.WriteIdentifier(w, *t.SuggestionsType)
		}
	}
}
