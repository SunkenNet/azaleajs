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

// Centered moves whole numbers to the middle of their block.
type BrigadierParserVec3 struct{ Centered bool }

type BrigadierParserVec2 struct{ Centered bool }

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

type BrigadierParserPattern struct{}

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
	Value BrigadierNumber[int32]
}

type BrigadierParserResourceOrTag struct {
	RegistryKey core.Identifier
}

type BrigadierParserResource struct {
	RegistryKey core.Identifier
}

type BrigadierParserResourceSelector struct {
	RegistryKey core.Identifier
}

type BrigadierParserTemplateMirror struct{}

type BrigadierParserTemplateRotation struct{}

type BrigadierParserHeightmap struct{}

// ContextKeySet is an id of the context_key_set registry: the loot parameters
// that a command gives the value it takes.
type ContextKeySet uint32

type BrigadierParserLootTable struct{ Context ContextKeySet }

type BrigadierParserLootPredicate struct{ Context ContextKeySet }

type BrigadierParserLootModifier struct{ Context ContextKeySet }

type BrigadierParserContextFloatProvider struct{ Context ContextKeySet }

type BrigadierParserContextIntProvider struct{ Context ContextKeySet }

type BrigadierParserSlotSource struct{ Context ContextKeySet }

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
func (BrigadierParserPattern) isBrigadierParser()              {}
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
func (BrigadierParserResource) isBrigadierParser()             {}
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
// registry of 26.4; the ones with fields are read by hand.
var brigadierParsers = [...]BrigadierParser{
	BrigadierParserAngle{},
	BrigadierParserBlockPos{},
	BrigadierParserBlockPredicate{},
	BrigadierParserBlockState{},
	BrigadierParserBool{},
	BrigadierParserColumnPos{},
	BrigadierParserFormattedText{},
	BrigadierParserContextFloatProvider{},
	BrigadierParserContextIntProvider{},
	BrigadierParserDialog{},
	BrigadierParserDimension{},
	BrigadierParserDouble{},
	BrigadierParserEntity{},
	BrigadierParserEntityAnchor{},
	BrigadierParserFeature{},
	BrigadierParserFloat{},
	BrigadierParserFloatRange{},
	BrigadierParserFunction{},
	BrigadierParserGameProfile{},
	BrigadierParserGameMode{},
	BrigadierParserString{Value: BrigadierStringGreedyPhrase},
	BrigadierParserHeightmap{},
	BrigadierParserHexColor{},
	BrigadierParserIntRange{},
	BrigadierParserInteger{},
	BrigadierParserItemPredicate{},
	BrigadierParserItemSlot{},
	BrigadierParserItemSlots{},
	BrigadierParserItemStack{},
	BrigadierParserLong{},
	BrigadierParserLootModifier{},
	BrigadierParserLootPredicate{},
	BrigadierParserLootTable{},
	BrigadierParserMessage{},
	BrigadierParserNbtCompoundTag{},
	BrigadierParserNbtPath{},
	BrigadierParserNbtTag{},
	BrigadierParserObjective{},
	BrigadierParserObjectiveCriteria{},
	BrigadierParserOperation{},
	BrigadierParserParticle{},
	BrigadierParserPattern{},
	BrigadierParserString{Value: BrigadierStringQuotablePhrase},
	BrigadierParserResource{},
	BrigadierParserIdentifier{},
	BrigadierParserResourceOrTag{},
	BrigadierParserResourceSelector{},
	BrigadierParserRotation{},
	BrigadierParserScoreHolder{},
	BrigadierParserScoreboardSlot{},
	BrigadierParserSlotSource{},
	BrigadierParserStyle{},
	BrigadierParserSwingAnimation{},
	BrigadierParserSwizzle{},
	BrigadierParserTeam{},
	BrigadierParserTeamColor{},
	BrigadierParserTemplateMirror{},
	BrigadierParserTemplateRotation{},
	BrigadierParserTime{},
	BrigadierParserUUID{},
	BrigadierParserVec2{},
	BrigadierParserVec3{},
	BrigadierParserString{Value: BrigadierStringSingleWord},
}

func ReadBrigadierParser(r *buf.Reader) BrigadierParser {
	id := r.VarU32()
	switch id {
	case 15:
		return BrigadierParserFloat{Value: ReadBrigadierNumber(r, (*buf.Reader).F32)}
	case 11:
		return BrigadierParserDouble{Value: ReadBrigadierNumber(r, (*buf.Reader).F64)}
	case 24:
		return BrigadierParserInteger{Value: ReadBrigadierNumber(r, (*buf.Reader).I32)}
	case 29:
		return BrigadierParserLong{Value: ReadBrigadierNumber(r, (*buf.Reader).I64)}
	case 12:
		return BrigadierParserEntity{Value: ReadEntityParser(r)}
	case 48:
		return BrigadierParserScoreHolder{AllowsMultiple: r.Bool()}
	case 58:
		return BrigadierParserTime{Value: ReadBrigadierNumber(r, (*buf.Reader).I32)}
	case 45:
		return BrigadierParserResourceOrTag{RegistryKey: core.ReadIdentifier(r)}
	case 43:
		return BrigadierParserResource{RegistryKey: core.ReadIdentifier(r)}
	case 46:
		return BrigadierParserResourceSelector{RegistryKey: core.ReadIdentifier(r)}
	case 60:
		return BrigadierParserVec2{Centered: r.Bool()}
	case 61:
		return BrigadierParserVec3{Centered: r.Bool()}
	case 7:
		return BrigadierParserContextFloatProvider{Context: ContextKeySet(r.VarU32())}
	case 8:
		return BrigadierParserContextIntProvider{Context: ContextKeySet(r.VarU32())}
	case 30:
		return BrigadierParserLootModifier{Context: ContextKeySet(r.VarU32())}
	case 31:
		return BrigadierParserLootPredicate{Context: ContextKeySet(r.VarU32())}
	case 32:
		return BrigadierParserLootTable{Context: ContextKeySet(r.VarU32())}
	case 50:
		return BrigadierParserSlotSource{Context: ContextKeySet(r.VarU32())}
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
		w.VarU32(15)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).F32)
	case BrigadierParserDouble:
		w.VarU32(11)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).F64)
	case BrigadierParserInteger:
		w.VarU32(24)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).I32)
	case BrigadierParserLong:
		w.VarU32(29)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).I64)
	case BrigadierParserTime:
		w.VarU32(58)
		WriteBrigadierNumber(w, v.Value, (*buf.Writer).I32)
	case BrigadierParserEntity:
		w.VarU32(12)
		WriteEntityParser(w, v.Value)
	case BrigadierParserScoreHolder:
		w.VarU32(48)
		w.Bool(v.AllowsMultiple)
	case BrigadierParserVec2:
		w.VarU32(60)
		w.Bool(v.Centered)
	case BrigadierParserVec3:
		w.VarU32(61)
		w.Bool(v.Centered)
	case BrigadierParserResourceOrTag:
		w.VarU32(45)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResource:
		w.VarU32(43)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserResourceSelector:
		w.VarU32(46)
		core.WriteIdentifier(w, v.RegistryKey)
	case BrigadierParserContextFloatProvider:
		writeContextArgument(w, 7, v.Context)
	case BrigadierParserContextIntProvider:
		writeContextArgument(w, 8, v.Context)
	case BrigadierParserLootModifier:
		writeContextArgument(w, 30, v.Context)
	case BrigadierParserLootPredicate:
		writeContextArgument(w, 31, v.Context)
	case BrigadierParserLootTable:
		writeContextArgument(w, 32, v.Context)
	case BrigadierParserSlotSource:
		writeContextArgument(w, 50, v.Context)
	default:
		id := slices.Index(brigadierParsers[:], v)
		if id < 0 {
			w.Failf("no 26.4 form of %T", v)
			return
		}
		w.VarU32(uint32(id))
	}
}

func writeContextArgument(w *buf.Writer, id uint32, context ContextKeySet) {
	w.VarU32(id)
	w.VarU32(uint32(context))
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
	// SuggestedValues are what the literal suggestions type suggests.
	SuggestedValues []string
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
			suggestions, values := readSuggestions(r)
			arg.SuggestionsType, arg.SuggestedValues = &suggestions, values
		}
		n.NodeType = arg
	case 1:
		n.NodeType = NodeTypeLiteral{Name: r.Text()}
	default:
		n.NodeType = NodeTypeRoot{}
	}
	return n
}

var suggestionTypes = [...]string{"ask_server", "available_sounds", "summonable_entities", "post_effects", "literal"}

// readSuggestions reads a node's own suggestions; the literal ones carry their values.
func readSuggestions(r *buf.Reader) (kind core.Identifier, values []string) {
	id := r.VarU32()
	if id >= uint32(len(suggestionTypes)) {
		r.Failf("unknown suggestion type %d", id)
		return core.Identifier{}, nil
	}
	if suggestionTypes[id] == "literal" {
		values = buf.List(r, (*buf.Reader).Text)
	}
	return core.MinecraftID(suggestionTypes[id]), values
}

func writeSuggestions(w *buf.Writer, kind core.Identifier, values []string) {
	id := slices.IndexFunc(suggestionTypes[:], func(name string) bool { return core.MinecraftID(name) == kind })
	if id < 0 {
		w.Failf("unknown suggestion type %v", kind)
		return
	}
	w.VarU32(uint32(id))
	if suggestionTypes[id] == "literal" {
		buf.WriteList(w, values, (*buf.Writer).Text)
	}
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
			writeSuggestions(w, *t.SuggestionsType, t.SuggestedValues)
		}
	}
}
