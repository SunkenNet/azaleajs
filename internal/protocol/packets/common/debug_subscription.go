package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

type DebugBeeInfo struct {
	HivePos          *core.BlockPos
	FlowerPos        *core.BlockPos
	TravelTicks      int32
	BlacklistedHives []core.BlockPos
}

func ReadDebugBeeInfo(r *buf.Reader) DebugBeeInfo {
	return DebugBeeInfo{
		HivePos:          buf.Option(r, core.ReadBlockPos),
		FlowerPos:        buf.Option(r, core.ReadBlockPos),
		TravelTicks:      r.VarInt(),
		BlacklistedHives: buf.List(r, core.ReadBlockPos),
	}
}

func WriteDebugBeeInfo(w *buf.Writer, v DebugBeeInfo) {
	buf.WriteOption(w, v.HivePos, core.WriteBlockPos)
	buf.WriteOption(w, v.FlowerPos, core.WriteBlockPos)
	w.VarInt(v.TravelTicks)
	buf.WriteList(w, v.BlacklistedHives, core.WriteBlockPos)
}

type DebugBrainDump struct {
	Name          string
	Profession    string
	XP            int32
	Health        float32
	MaxHealth     float32
	Inventory     string
	WantsGolem    bool
	AngerLevel    int32
	Activities    []string
	Behaviors     []string
	Memories      []string
	Gossips       []string
	Pois          []core.BlockPos
	PotentialPois []core.BlockPos
}

func ReadDebugBrainDump(r *buf.Reader) DebugBrainDump {
	return DebugBrainDump{
		Name:          r.Text(),
		Profession:    r.Text(),
		XP:            r.I32(),
		Health:        r.F32(),
		MaxHealth:     r.F32(),
		Inventory:     r.Text(),
		WantsGolem:    r.Bool(),
		AngerLevel:    r.I32(),
		Activities:    buf.List(r, (*buf.Reader).Text),
		Behaviors:     buf.List(r, (*buf.Reader).Text),
		Memories:      buf.List(r, (*buf.Reader).Text),
		Gossips:       buf.List(r, (*buf.Reader).Text),
		Pois:          buf.List(r, core.ReadBlockPos),
		PotentialPois: buf.List(r, core.ReadBlockPos),
	}
}

func WriteDebugBrainDump(w *buf.Writer, v DebugBrainDump) {
	w.Text(v.Name)
	w.Text(v.Profession)
	w.I32(v.XP)
	w.F32(v.Health)
	w.F32(v.MaxHealth)
	w.Text(v.Inventory)
	w.Bool(v.WantsGolem)
	w.I32(v.AngerLevel)
	buf.WriteList(w, v.Activities, (*buf.Writer).Text)
	buf.WriteList(w, v.Behaviors, (*buf.Writer).Text)
	buf.WriteList(w, v.Memories, (*buf.Writer).Text)
	buf.WriteList(w, v.Gossips, (*buf.Writer).Text)
	buf.WriteList(w, v.Pois, core.WriteBlockPos)
	buf.WriteList(w, v.PotentialPois, core.WriteBlockPos)
}

type DebugBreezeInfo struct {
	AttackTarget *int32
	JumpTarget   *core.BlockPos
}

func ReadDebugBreezeInfo(r *buf.Reader) DebugBreezeInfo {
	return DebugBreezeInfo{
		AttackTarget: buf.Option(r, (*buf.Reader).VarInt),
		JumpTarget:   buf.Option(r, core.ReadBlockPos),
	}
}

func WriteDebugBreezeInfo(w *buf.Writer, v DebugBreezeInfo) {
	buf.WriteOption(w, v.AttackTarget, (*buf.Writer).VarInt)
	buf.WriteOption(w, v.JumpTarget, core.WriteBlockPos)
}

type DebugGoalInfo struct {
	Goals []DebugGoal
}

func ReadDebugGoalInfo(r *buf.Reader) DebugGoalInfo { return DebugGoalInfo{buf.List(r, ReadDebugGoal)} }

func WriteDebugGoalInfo(w *buf.Writer, v DebugGoalInfo) { buf.WriteList(w, v.Goals, WriteDebugGoal) }

type DebugGoal struct {
	Priority  int32
	IsRunning bool
	Name      string
}

func ReadDebugGoal(r *buf.Reader) DebugGoal {
	return DebugGoal{
		Priority:  r.VarInt(),
		IsRunning: r.Bool(),
		Name:      r.LimitedText(255),
	}
}

func WriteDebugGoal(w *buf.Writer, v DebugGoal) {
	w.VarInt(v.Priority)
	w.Bool(v.IsRunning)
	w.LimitedText(v.Name, 255)
}

type DebugPathInfo struct {
	Path            MinecraftPath
	MaxNodeDistance float32
}

func ReadDebugPathInfo(r *buf.Reader) DebugPathInfo {
	return DebugPathInfo{
		Path:            ReadMinecraftPath(r),
		MaxNodeDistance: r.F32(),
	}
}

func WriteDebugPathInfo(w *buf.Writer, v DebugPathInfo) {
	WriteMinecraftPath(w, v.Path)
	w.F32(v.MaxNodeDistance)
}

type DebugEntityBlockIntersection int32

const (
	DebugEntityBlockIntersectionInBlock DebugEntityBlockIntersection = iota
	DebugEntityBlockIntersectionInFluid
	DebugEntityBlockIntersectionInAir
)

type DebugHiveInfo struct {
	Kind          registry.BlockKind
	OccupantCount int32
	HoneyLevel    int32
	Sedated       bool
}

func ReadDebugHiveInfo(r *buf.Reader) DebugHiveInfo {
	return DebugHiveInfo{
		Kind:          registry.Read[registry.BlockKind](r),
		OccupantCount: r.VarInt(),
		HoneyLevel:    r.VarInt(),
		Sedated:       r.Bool(),
	}
}

func WriteDebugHiveInfo(w *buf.Writer, v DebugHiveInfo) {
	registry.Write[registry.BlockKind](w, v.Kind)
	w.VarInt(v.OccupantCount)
	w.VarInt(v.HoneyLevel)
	w.Bool(v.Sedated)
}

type DebugPoiInfo struct {
	Pos             core.BlockPos
	PoiKind         registry.PointOfInterestKind
	FreeTicketCount int32
}

func ReadDebugPoiInfo(r *buf.Reader) DebugPoiInfo {
	return DebugPoiInfo{
		Pos:             core.ReadBlockPos(r),
		PoiKind:         registry.Read[registry.PointOfInterestKind](r),
		FreeTicketCount: r.VarInt(),
	}
}

func WriteDebugPoiInfo(w *buf.Writer, v DebugPoiInfo) {
	core.WriteBlockPos(w, v.Pos)
	registry.Write[registry.PointOfInterestKind](w, v.PoiKind)
	w.VarInt(v.FreeTicketCount)
}

type DebugRedstoneOrientation struct {
	ID uint32
}

type DebugStructureInfo struct {
	BoundingBox StructureBoundingBox
	Pieces      []StructurePiece
}

func ReadDebugStructureInfo(r *buf.Reader) DebugStructureInfo {
	return DebugStructureInfo{
		BoundingBox: ReadStructureBoundingBox(r),
		Pieces:      buf.List(r, ReadStructurePiece),
	}
}

func WriteDebugStructureInfo(w *buf.Writer, v DebugStructureInfo) {
	WriteStructureBoundingBox(w, v.BoundingBox)
	buf.WriteList(w, v.Pieces, WriteStructurePiece)
}

type DebugGameEventListenerInfo struct {
	ListenerRadius int32
}

type DebugGameEventInfo struct {
	Event registry.GameEvent
	Pos   core.Vec3
}

func ReadDebugGameEventInfo(r *buf.Reader) DebugGameEventInfo {
	return DebugGameEventInfo{
		Event: registry.Read[registry.GameEvent](r),
		Pos:   core.ReadVec3(r),
	}
}

func WriteDebugGameEventInfo(w *buf.Writer, v DebugGameEventInfo) {
	registry.Write[registry.GameEvent](w, v.Event)
	core.WriteVec3(w, v.Pos)
}

type StructureBoundingBox struct {
	Min core.BlockPos
	Max core.BlockPos
}

func ReadStructureBoundingBox(r *buf.Reader) StructureBoundingBox {
	return StructureBoundingBox{
		Min: core.ReadBlockPos(r),
		Max: core.ReadBlockPos(r),
	}
}

func WriteStructureBoundingBox(w *buf.Writer, v StructureBoundingBox) {
	core.WriteBlockPos(w, v.Min)
	core.WriteBlockPos(w, v.Max)
}

type StructurePiece struct {
	BoundingBox StructureBoundingBox
	IsStart     bool
}

func ReadStructurePiece(r *buf.Reader) StructurePiece {
	return StructurePiece{
		BoundingBox: ReadStructureBoundingBox(r),
		IsStart:     r.Bool(),
	}
}

func WriteStructurePiece(w *buf.Writer, v StructurePiece) {
	WriteStructureBoundingBox(w, v.BoundingBox)
	w.Bool(v.IsStart)
}

type MinecraftPath struct {
	Reached       bool
	NextNodeIndex int32
	BlockPos      core.BlockPos
	Nodes         []MinecraftPathNode
	DebugData     MinecraftPathDebugData
}

func ReadMinecraftPath(r *buf.Reader) MinecraftPath {
	return MinecraftPath{
		Reached:       r.Bool(),
		NextNodeIndex: r.I32(),
		BlockPos:      core.ReadBlockPos(r),
		Nodes:         buf.List(r, ReadMinecraftPathNode),
		DebugData:     ReadMinecraftPathDebugData(r),
	}
}

func WriteMinecraftPath(w *buf.Writer, v MinecraftPath) {
	w.Bool(v.Reached)
	w.I32(v.NextNodeIndex)
	core.WriteBlockPos(w, v.BlockPos)
	buf.WriteList(w, v.Nodes, WriteMinecraftPathNode)
	WriteMinecraftPathDebugData(w, v.DebugData)
}

type MinecraftPathNode struct {
	X        int32
	Y        int32
	Z        int32
	Contents MinecraftPathNodeContents
}

func ReadMinecraftPathNode(r *buf.Reader) MinecraftPathNode {
	return MinecraftPathNode{
		X:        r.I32(),
		Y:        r.I32(),
		Z:        r.I32(),
		Contents: ReadMinecraftPathNodeContents(r),
	}
}

func WriteMinecraftPathNode(w *buf.Writer, v MinecraftPathNode) {
	w.I32(v.X)
	w.I32(v.Y)
	w.I32(v.Z)
	WriteMinecraftPathNodeContents(w, v.Contents)
}

type MinecraftPathNodeContents struct {
	WalkedDistance float32
	CostMalus      float32
	Closed         bool
	Kind           MinecraftPathNodeKind
	F              float32
}

func ReadMinecraftPathNodeContents(r *buf.Reader) MinecraftPathNodeContents {
	return MinecraftPathNodeContents{
		WalkedDistance: r.F32(),
		CostMalus:      r.F32(),
		Closed:         r.Bool(),
		Kind:           ReadEnum[MinecraftPathNodeKind](r, 26),
		F:              r.F32(),
	}
}

func WriteMinecraftPathNodeContents(w *buf.Writer, v MinecraftPathNodeContents) {
	w.F32(v.WalkedDistance)
	w.F32(v.CostMalus)
	w.Bool(v.Closed)
	w.VarU32(uint32(v.Kind))
	w.F32(v.F)
}

type MinecraftPathNodeKind int32

const (
	MinecraftPathNodeKindBlocked MinecraftPathNodeKind = iota
	MinecraftPathNodeKindOpen
	MinecraftPathNodeKindWalkable
	MinecraftPathNodeKindWalkableDoor
	MinecraftPathNodeKindTrapdoor
	MinecraftPathNodeKindPowderSnow
	MinecraftPathNodeKindDangerPowderSnow
	MinecraftPathNodeKindFence
	MinecraftPathNodeKindLava
	MinecraftPathNodeKindWater
	MinecraftPathNodeKindWaterBorder
	MinecraftPathNodeKindRail
	MinecraftPathNodeKindUnpassableRail
	MinecraftPathNodeKindDangerFire
	MinecraftPathNodeKindDamageFire
	MinecraftPathNodeKindDangerOther
	MinecraftPathNodeKindDamageOther
	MinecraftPathNodeKindDoorOpen
	MinecraftPathNodeKindDoorWoodClosed
	MinecraftPathNodeKindDoorIronClosed
	MinecraftPathNodeKindBreach
	MinecraftPathNodeKindLeaves
	MinecraftPathNodeKindStickyHoney
	MinecraftPathNodeKindCocoa
	MinecraftPathNodeKindDamageCautious
	MinecraftPathNodeKindDangerTrapdoor
)

type MinecraftPathDebugData struct {
	TargetNodes []MinecraftPathNode
	OpenSet     []MinecraftPathNode
	ClosedSet   []MinecraftPathNode
}

func ReadMinecraftPathDebugData(r *buf.Reader) MinecraftPathDebugData {
	return MinecraftPathDebugData{
		TargetNodes: buf.List(r, ReadMinecraftPathNode),
		OpenSet:     buf.List(r, ReadMinecraftPathNode),
		ClosedSet:   buf.List(r, ReadMinecraftPathNode),
	}
}

func WriteMinecraftPathDebugData(w *buf.Writer, v MinecraftPathDebugData) {
	buf.WriteList(w, v.TargetNodes, WriteMinecraftPathNode)
	buf.WriteList(w, v.OpenSet, WriteMinecraftPathNode)
	buf.WriteList(w, v.ClosedSet, WriteMinecraftPathNode)
}

// DebugValue is the data of one debug subscription: DebugEmpty for the
// subscriptions that carry none, otherwise the type DebugSubscriptions.java
// gives it.
type DebugValue interface{ isDebugValue() }

// DebugEmpty is the value of DedicatedServerTickTime and VillageSections.
type DebugEmpty struct{}

// DebugRaids is the value of Raids: the centers of the active raids.
type DebugRaids []core.BlockPos

// DebugStructures is the value of Structures.
type DebugStructures []DebugStructureInfo

// DebugNeighborUpdate is the value of NeighborUpdates.
type DebugNeighborUpdate struct{ Pos core.BlockPos }

func (DebugEmpty) isDebugValue()                   {}
func (DebugBeeInfo) isDebugValue()                 {}
func (DebugBrainDump) isDebugValue()               {}
func (DebugBreezeInfo) isDebugValue()              {}
func (DebugGoalInfo) isDebugValue()                {}
func (DebugPathInfo) isDebugValue()                {}
func (DebugEntityBlockIntersection) isDebugValue() {}
func (DebugHiveInfo) isDebugValue()                {}
func (DebugPoiInfo) isDebugValue()                 {}
func (DebugRedstoneOrientation) isDebugValue()     {}
func (DebugRaids) isDebugValue()                   {}
func (DebugStructures) isDebugValue()              {}
func (DebugGameEventListenerInfo) isDebugValue()   {}
func (DebugNeighborUpdate) isDebugValue()          {}
func (DebugGameEventInfo) isDebugValue()           {}

// DebugSubscriptionEvent is a debug value of the kind Kind names. azalea's
// macro builds it as an enum with one variant per DebugSubscription entry.
type DebugSubscriptionEvent struct {
	Kind  registry.DebugSubscription
	Value DebugValue
}

// DebugSubscriptionUpdate is DebugSubscriptionEvent whose value may be
// absent (nil), which clears it.
type DebugSubscriptionUpdate struct {
	Kind  registry.DebugSubscription
	Value DebugValue
}

func ReadDebugSubscriptionEvent(r *buf.Reader) DebugSubscriptionEvent {
	kind := registry.Read[registry.DebugSubscription](r)
	return DebugSubscriptionEvent{Kind: kind, Value: readDebugValue(r, kind)}
}

func WriteDebugSubscriptionEvent(w *buf.Writer, e DebugSubscriptionEvent) {
	registry.Write(w, e.Kind)
	writeDebugValue(w, e.Kind, e.Value)
}

func ReadDebugSubscriptionUpdate(r *buf.Reader) DebugSubscriptionUpdate {
	kind := registry.Read[registry.DebugSubscription](r)
	if !r.Bool() || r.Err() != nil {
		return DebugSubscriptionUpdate{Kind: kind}
	}
	return DebugSubscriptionUpdate{Kind: kind, Value: readDebugValue(r, kind)}
}

func WriteDebugSubscriptionUpdate(w *buf.Writer, u DebugSubscriptionUpdate) {
	registry.Write(w, u.Kind)
	w.Bool(u.Value != nil)
	if u.Value != nil {
		writeDebugValue(w, u.Kind, u.Value)
	}
}

func readDebugValue(r *buf.Reader, kind registry.DebugSubscription) DebugValue {
	switch kind {
	case registry.DebugSubscriptionBees:
		return ReadDebugBeeInfo(r)
	case registry.DebugSubscriptionBrains:
		return ReadDebugBrainDump(r)
	case registry.DebugSubscriptionBreezes:
		return ReadDebugBreezeInfo(r)
	case registry.DebugSubscriptionGoalSelectors:
		return ReadDebugGoalInfo(r)
	case registry.DebugSubscriptionEntityPaths:
		return ReadDebugPathInfo(r)
	case registry.DebugSubscriptionEntityBlockIntersections:
		return ReadEnum[DebugEntityBlockIntersection](r, 3)
	case registry.DebugSubscriptionBeeHives:
		return ReadDebugHiveInfo(r)
	case registry.DebugSubscriptionPois:
		return ReadDebugPoiInfo(r)
	case registry.DebugSubscriptionRedstoneWireOrientations:
		return DebugRedstoneOrientation{ID: r.VarU32()}
	case registry.DebugSubscriptionRaids:
		return DebugRaids(buf.List(r, core.ReadBlockPos))
	case registry.DebugSubscriptionStructures:
		return DebugStructures(buf.List(r, ReadDebugStructureInfo))
	case registry.DebugSubscriptionGameEventListeners:
		return DebugGameEventListenerInfo{ListenerRadius: r.VarInt()}
	case registry.DebugSubscriptionNeighborUpdates:
		return DebugNeighborUpdate{Pos: core.ReadBlockPos(r)}
	case registry.DebugSubscriptionGameEvents:
		return ReadDebugGameEventInfo(r)
	}
	return DebugEmpty{}
}

func writeDebugValue(w *buf.Writer, kind registry.DebugSubscription, v DebugValue) {
	switch v := v.(type) {
	case DebugEmpty:
	case DebugBeeInfo:
		WriteDebugBeeInfo(w, v)
	case DebugBrainDump:
		WriteDebugBrainDump(w, v)
	case DebugBreezeInfo:
		WriteDebugBreezeInfo(w, v)
	case DebugGoalInfo:
		WriteDebugGoalInfo(w, v)
	case DebugPathInfo:
		WriteDebugPathInfo(w, v)
	case DebugEntityBlockIntersection:
		w.VarU32(uint32(v))
	case DebugHiveInfo:
		WriteDebugHiveInfo(w, v)
	case DebugPoiInfo:
		WriteDebugPoiInfo(w, v)
	case DebugRedstoneOrientation:
		w.VarU32(v.ID)
	case DebugRaids:
		buf.WriteList(w, v, core.WriteBlockPos)
	case DebugStructures:
		buf.WriteList(w, v, WriteDebugStructureInfo)
	case DebugGameEventListenerInfo:
		w.VarInt(v.ListenerRadius)
	case DebugNeighborUpdate:
		core.WriteBlockPos(w, v.Pos)
	case DebugGameEventInfo:
		WriteDebugGameEventInfo(w, v)
	default:
		w.Failf("unknown debug value %T for %v", v, kind)
	}
}
