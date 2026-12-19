// Package entity holds the wire types that azalea-protocol's packets take
// from azalea-entity: entity metadata, mob effect data, player abilities,
// the humanoid arm and the delta codec for entity movement.
package entity

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/particle"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

// MetadataItems is azalea's EntityMetadataItems: entity data values by
// index, ended on the wire by index 0xff.
type MetadataItems []DataItem

type DataItem struct {
	Index uint8
	Value DataValue
}

// DataValue is azalea's EntityDataValue: one value of the type its
// Serializer names.
type DataValue interface {
	Serializer() registry.DataSerializer
	writeValue(w *buf.Writer)
}

type (
	ByteValue                          uint8
	IntValue                           int32
	LongValue                          int64
	FloatValue                         float32
	StringValue                        string
	FormattedTextValue                 struct{ Text chat.FormattedText }
	OptionalFormattedTextValue         struct{ Text *chat.FormattedText }
	ItemStackValue                     struct{ Stack item.ItemStack }
	BooleanValue                       bool
	BlockPosValue                      core.BlockPos
	OptionalBlockPosValue              struct{ Pos *core.BlockPos }
	DirectionValue                     core.Direction
	OptionalLivingEntityReferenceValue struct{ UUID *core.UUID }
	BlockStateValue                    block.State
	// OptionalBlockStateValue is air when absent.
	OptionalBlockStateValue    block.State
	ParticleValue              struct{ Particle particle.Particle }
	ParticlesValue             []particle.Particle
	CatVariantValue            data.CatVariant
	CatSoundVariantValue       data.CatSoundVariant
	CowVariantValue            data.CowVariant
	CowSoundVariantValue       data.CowSoundVariant
	WolfVariantValue           data.WolfVariant
	WolfSoundVariantValue      data.WolfSoundVariant
	FrogVariantValue           data.FrogVariant
	PigVariantValue            data.PigVariant
	PigSoundVariantValue       data.PigSoundVariant
	ChickenVariantValue        data.ChickenVariant
	ChickenSoundVariantValue   data.ChickenSoundVariant
	ZombieNautilusVariantValue data.ZombieNautilusVariant
	OptionalGlobalPosValue     struct{ Pos *core.GlobalPos }
	PaintingVariantValue       data.PaintingVariant
	Vector3Value               core.Vec3f32
	ResolvableProfileValue     struct{ Profile item.Profile }
	DyeColorValue              item.DyeColor
)

type Rotations struct{ X, Y, Z float32 }

type Quaternion struct{ X, Y, Z, W float32 }

type VillagerData struct {
	Kind       registry.VillagerKind
	Profession registry.VillagerProfession
	Level      uint32
}

// OptionalUnsignedInt is a VarInt that is 0 for none and otherwise the value
// plus one.
type OptionalUnsignedInt struct{ Value *uint32 }

type Pose int32

const (
	PoseStanding Pose = iota
	PoseFallFlying
	PoseSleeping
	PoseSwimming
	PoseSpinAttack
	PoseCrouching
	PoseLongJumping
	PoseDying
	PoseCroaking
	PoseUsingTongue
	PoseSitting
	PoseRoaring
	PoseSniffing
	PoseEmerging
	PoseDigging
	PoseSliding
	PoseShooting
	PoseInhaling
	poseCount
)

type SnifferState int32

const (
	SnifferIdling SnifferState = iota
	SnifferFeelingHappy
	SnifferScenting
	SnifferSniffing
	SnifferSearching
	SnifferDigging
	SnifferRising
	snifferStateCount
)

type ArmadilloState int32

const (
	ArmadilloIdle ArmadilloState = iota
	ArmadilloRolling
	ArmadilloScared
	armadilloStateCount
)

type CopperGolemState int32

const (
	CopperGolemIdle CopperGolemState = iota
	CopperGolemGettingItem
	CopperGolemGettingNoItem
	CopperGolemDroppingItem
	CopperGolemDroppingNoItem
	copperGolemStateCount
)

type WeatheringCopperState int32

const (
	WeatheringCopperUnaffected WeatheringCopperState = iota
	WeatheringCopperExposed
	WeatheringCopperWeathered
	WeatheringCopperOxidized
	weatheringCopperStateCount
)

type HumanoidArm int32

const (
	ArmLeft HumanoidArm = iota
	ArmRight
	humanoidArmCount
)

// readEnum is azalea's derived AzBuf for a fieldless enum: a VarInt, where an
// unknown value reads as the first variant.
func readEnum[T ~int32](r *buf.Reader, count T) T {
	v := r.VarInt()
	if v < 0 || v >= int32(count) {
		return 0
	}
	return T(v)
}

func ReadPose(r *buf.Reader) Pose                   { return readEnum(r, poseCount) }
func WritePose(w *buf.Writer, p Pose)               { w.VarInt(int32(p)) }
func ReadHumanoidArm(r *buf.Reader) HumanoidArm     { return readEnum(r, humanoidArmCount) }
func WriteHumanoidArm(w *buf.Writer, a HumanoidArm) { w.VarInt(int32(a)) }

func ReadVillagerData(r *buf.Reader) VillagerData {
	return VillagerData{
		Kind:       registry.Read[registry.VillagerKind](r),
		Profession: registry.Read[registry.VillagerProfession](r),
		Level:      r.VarU32(),
	}
}

func WriteVillagerData(w *buf.Writer, d VillagerData) {
	registry.Write(w, d.Kind)
	registry.Write(w, d.Profession)
	w.VarU32(d.Level)
}

func ReadOptionalUnsignedInt(r *buf.Reader) OptionalUnsignedInt {
	v := r.VarU32()
	if v == 0 {
		return OptionalUnsignedInt{}
	}
	v--
	return OptionalUnsignedInt{&v}
}

func WriteOptionalUnsignedInt(w *buf.Writer, o OptionalUnsignedInt) {
	if o.Value == nil {
		w.VarU32(0)
		return
	}
	w.VarU32(*o.Value + 1)
}

func readBlockState(r *buf.Reader) block.State {
	id := r.VarU32()
	s := block.State(id)
	if r.Err() == nil && !s.Valid() {
		r.Failf("unexpected enum variant %d", id)
		return 0
	}
	return s
}

func (ByteValue) Serializer() registry.DataSerializer  { return registry.DataSerializerByte }
func (IntValue) Serializer() registry.DataSerializer   { return registry.DataSerializerInt }
func (LongValue) Serializer() registry.DataSerializer  { return registry.DataSerializerLong }
func (FloatValue) Serializer() registry.DataSerializer { return registry.DataSerializerFloat }
func (StringValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerString
}
func (FormattedTextValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerComponent
}
func (OptionalFormattedTextValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalComponent
}
func (ItemStackValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerItemStack
}
func (BooleanValue) Serializer() registry.DataSerializer { return registry.DataSerializerBoolean }
func (Rotations) Serializer() registry.DataSerializer    { return registry.DataSerializerRotations }
func (BlockPosValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerBlockPos
}
func (OptionalBlockPosValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalBlockPos
}
func (DirectionValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerDirection
}
func (OptionalLivingEntityReferenceValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalLivingEntityReference
}
func (BlockStateValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerBlockState
}
func (OptionalBlockStateValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalBlockState
}
func (ParticleValue) Serializer() registry.DataSerializer  { return registry.DataSerializerParticle }
func (ParticlesValue) Serializer() registry.DataSerializer { return registry.DataSerializerParticles }
func (VillagerData) Serializer() registry.DataSerializer {
	return registry.DataSerializerVillagerData
}
func (OptionalUnsignedInt) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalUnsignedInt
}
func (Pose) Serializer() registry.DataSerializer { return registry.DataSerializerPose }
func (CatVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerCatVariant
}
func (CatSoundVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerCatSoundVariant
}
func (CowVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerCowVariant
}
func (CowSoundVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerCowSoundVariant
}
func (WolfVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerWolfVariant
}
func (WolfSoundVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerWolfSoundVariant
}
func (FrogVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerFrogVariant
}
func (PigVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerPigVariant
}
func (PigSoundVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerPigSoundVariant
}
func (ChickenVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerChickenVariant
}
func (ChickenSoundVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerChickenSoundVariant
}
func (ZombieNautilusVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerZombieNautilusVariant
}
func (OptionalGlobalPosValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerOptionalGlobalPos
}
func (PaintingVariantValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerPaintingVariant
}
func (SnifferState) Serializer() registry.DataSerializer {
	return registry.DataSerializerSnifferState
}
func (ArmadilloState) Serializer() registry.DataSerializer {
	return registry.DataSerializerArmadilloState
}
func (CopperGolemState) Serializer() registry.DataSerializer {
	return registry.DataSerializerCopperGolemState
}
func (WeatheringCopperState) Serializer() registry.DataSerializer {
	return registry.DataSerializerWeatheringCopperState
}
func (Vector3Value) Serializer() registry.DataSerializer { return registry.DataSerializerVector3 }
func (Quaternion) Serializer() registry.DataSerializer   { return registry.DataSerializerQuaternion }
func (ResolvableProfileValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerResolvableProfile
}
func (HumanoidArm) Serializer() registry.DataSerializer { return registry.DataSerializerHumanoidArm }
func (DyeColorValue) Serializer() registry.DataSerializer {
	return registry.DataSerializerDyeColor
}

func (v ByteValue) writeValue(w *buf.Writer)   { w.U8(uint8(v)) }
func (v IntValue) writeValue(w *buf.Writer)    { w.VarInt(int32(v)) }
func (v LongValue) writeValue(w *buf.Writer)   { w.VarLong(int64(v)) }
func (v FloatValue) writeValue(w *buf.Writer)  { w.F32(float32(v)) }
func (v StringValue) writeValue(w *buf.Writer) { w.Text(string(v)) }
func (v FormattedTextValue) writeValue(w *buf.Writer) {
	chat.Write(w, v.Text)
}
func (v OptionalFormattedTextValue) writeValue(w *buf.Writer) {
	buf.WriteOption(w, v.Text, chat.Write)
}
func (v ItemStackValue) writeValue(w *buf.Writer) { item.WriteItemStack(w, v.Stack) }
func (v BooleanValue) writeValue(w *buf.Writer)   { w.Bool(bool(v)) }
func (v Rotations) writeValue(w *buf.Writer) {
	w.F32(v.X)
	w.F32(v.Y)
	w.F32(v.Z)
}
func (v BlockPosValue) writeValue(w *buf.Writer) { core.WriteBlockPos(w, core.BlockPos(v)) }
func (v OptionalBlockPosValue) writeValue(w *buf.Writer) {
	buf.WriteOption(w, v.Pos, core.WriteBlockPos)
}
func (v DirectionValue) writeValue(w *buf.Writer) { core.WriteDirection(w, core.Direction(v)) }
func (v OptionalLivingEntityReferenceValue) writeValue(w *buf.Writer) {
	buf.WriteOption(w, v.UUID, core.WriteUUID)
}
func (v BlockStateValue) writeValue(w *buf.Writer)         { w.VarU32(uint32(v)) }
func (v OptionalBlockStateValue) writeValue(w *buf.Writer) { w.VarU32(uint32(v)) }
func (v ParticleValue) writeValue(w *buf.Writer)           { particle.WriteParticle(w, v.Particle) }
func (v ParticlesValue) writeValue(w *buf.Writer) {
	buf.WriteList(w, []particle.Particle(v), particle.WriteParticle)
}
func (v VillagerData) writeValue(w *buf.Writer)        { WriteVillagerData(w, v) }
func (v OptionalUnsignedInt) writeValue(w *buf.Writer) { WriteOptionalUnsignedInt(w, v) }
func (v Pose) writeValue(w *buf.Writer)                { WritePose(w, v) }
func (v CatVariantValue) writeValue(w *buf.Writer)     { w.VarU32(uint32(v)) }
func (v CatSoundVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v CowVariantValue) writeValue(w *buf.Writer) { w.VarU32(uint32(v)) }
func (v CowSoundVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v WolfVariantValue) writeValue(w *buf.Writer) { w.VarU32(uint32(v)) }
func (v WolfSoundVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v FrogVariantValue) writeValue(w *buf.Writer) { w.VarU32(uint32(v)) }
func (v PigVariantValue) writeValue(w *buf.Writer)  { w.VarU32(uint32(v)) }
func (v PigSoundVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v ChickenVariantValue) writeValue(w *buf.Writer) { w.VarU32(uint32(v)) }
func (v ChickenSoundVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v ZombieNautilusVariantValue) writeValue(w *buf.Writer) {
	w.VarU32(uint32(v))
}
func (v OptionalGlobalPosValue) writeValue(w *buf.Writer) {
	buf.WriteOption(w, v.Pos, core.WriteGlobalPos)
}
func (v PaintingVariantValue) writeValue(w *buf.Writer)  { w.VarU32(uint32(v)) }
func (v SnifferState) writeValue(w *buf.Writer)          { w.VarInt(int32(v)) }
func (v ArmadilloState) writeValue(w *buf.Writer)        { w.VarInt(int32(v)) }
func (v CopperGolemState) writeValue(w *buf.Writer)      { w.VarInt(int32(v)) }
func (v WeatheringCopperState) writeValue(w *buf.Writer) { w.VarInt(int32(v)) }
func (v Vector3Value) writeValue(w *buf.Writer)          { core.WriteVec3f32(w, core.Vec3f32(v)) }
func (v Quaternion) writeValue(w *buf.Writer) {
	w.F32(v.X)
	w.F32(v.Y)
	w.F32(v.Z)
	w.F32(v.W)
}
func (v ResolvableProfileValue) writeValue(w *buf.Writer) { item.WriteProfile(w, v.Profile) }
func (v HumanoidArm) writeValue(w *buf.Writer)            { WriteHumanoidArm(w, v) }
func (v DyeColorValue) writeValue(w *buf.Writer)          { item.WriteDyeColor(w, item.DyeColor(v)) }

func dataVar[T ~uint32](r *buf.Reader) T { return T(r.VarU32()) }

// dataReaders is indexed by serializer, in azalea's EntityDataValue order.
var dataReaders = [...]func(*buf.Reader) DataValue{
	registry.DataSerializerByte:   func(r *buf.Reader) DataValue { return ByteValue(r.U8()) },
	registry.DataSerializerInt:    func(r *buf.Reader) DataValue { return IntValue(r.VarInt()) },
	registry.DataSerializerLong:   func(r *buf.Reader) DataValue { return LongValue(r.VarLong()) },
	registry.DataSerializerFloat:  func(r *buf.Reader) DataValue { return FloatValue(r.F32()) },
	registry.DataSerializerString: func(r *buf.Reader) DataValue { return StringValue(r.Text()) },
	registry.DataSerializerComponent: func(r *buf.Reader) DataValue {
		return FormattedTextValue{chat.Read(r)}
	},
	registry.DataSerializerOptionalComponent: func(r *buf.Reader) DataValue {
		return OptionalFormattedTextValue{buf.Option(r, chat.Read)}
	},
	registry.DataSerializerItemStack: func(r *buf.Reader) DataValue { return ItemStackValue{item.ReadItemStack(r)} },
	registry.DataSerializerBoolean:   func(r *buf.Reader) DataValue { return BooleanValue(r.Bool()) },
	registry.DataSerializerRotations: func(r *buf.Reader) DataValue { return Rotations{r.F32(), r.F32(), r.F32()} },
	registry.DataSerializerBlockPos:  func(r *buf.Reader) DataValue { return BlockPosValue(core.ReadBlockPos(r)) },
	registry.DataSerializerOptionalBlockPos: func(r *buf.Reader) DataValue {
		return OptionalBlockPosValue{buf.Option(r, core.ReadBlockPos)}
	},
	registry.DataSerializerDirection: func(r *buf.Reader) DataValue { return DirectionValue(core.ReadDirection(r)) },
	registry.DataSerializerOptionalLivingEntityReference: func(r *buf.Reader) DataValue {
		return OptionalLivingEntityReferenceValue{buf.Option(r, core.ReadUUID)}
	},
	registry.DataSerializerBlockState: func(r *buf.Reader) DataValue { return BlockStateValue(readBlockState(r)) },
	registry.DataSerializerOptionalBlockState: func(r *buf.Reader) DataValue {
		return OptionalBlockStateValue(readBlockState(r))
	},
	registry.DataSerializerParticle: func(r *buf.Reader) DataValue { return ParticleValue{particle.ReadParticle(r)} },
	registry.DataSerializerParticles: func(r *buf.Reader) DataValue {
		return ParticlesValue(buf.List(r, particle.ReadParticle))
	},
	registry.DataSerializerVillagerData:        func(r *buf.Reader) DataValue { return ReadVillagerData(r) },
	registry.DataSerializerOptionalUnsignedInt: func(r *buf.Reader) DataValue { return ReadOptionalUnsignedInt(r) },
	registry.DataSerializerPose:                func(r *buf.Reader) DataValue { return ReadPose(r) },
	registry.DataSerializerCatVariant:          func(r *buf.Reader) DataValue { return dataVar[CatVariantValue](r) },
	registry.DataSerializerCatSoundVariant:     func(r *buf.Reader) DataValue { return dataVar[CatSoundVariantValue](r) },
	registry.DataSerializerCowVariant:          func(r *buf.Reader) DataValue { return dataVar[CowVariantValue](r) },
	registry.DataSerializerCowSoundVariant:     func(r *buf.Reader) DataValue { return dataVar[CowSoundVariantValue](r) },
	registry.DataSerializerWolfVariant:         func(r *buf.Reader) DataValue { return dataVar[WolfVariantValue](r) },
	registry.DataSerializerWolfSoundVariant:    func(r *buf.Reader) DataValue { return dataVar[WolfSoundVariantValue](r) },
	registry.DataSerializerFrogVariant:         func(r *buf.Reader) DataValue { return dataVar[FrogVariantValue](r) },
	registry.DataSerializerPigVariant:          func(r *buf.Reader) DataValue { return dataVar[PigVariantValue](r) },
	registry.DataSerializerPigSoundVariant:     func(r *buf.Reader) DataValue { return dataVar[PigSoundVariantValue](r) },
	registry.DataSerializerChickenVariant:      func(r *buf.Reader) DataValue { return dataVar[ChickenVariantValue](r) },
	registry.DataSerializerChickenSoundVariant: func(r *buf.Reader) DataValue {
		return dataVar[ChickenSoundVariantValue](r)
	},
	registry.DataSerializerZombieNautilusVariant: func(r *buf.Reader) DataValue {
		return dataVar[ZombieNautilusVariantValue](r)
	},
	registry.DataSerializerOptionalGlobalPos: func(r *buf.Reader) DataValue {
		return OptionalGlobalPosValue{buf.Option(r, core.ReadGlobalPos)}
	},
	registry.DataSerializerPaintingVariant: func(r *buf.Reader) DataValue { return dataVar[PaintingVariantValue](r) },
	registry.DataSerializerSnifferState:    func(r *buf.Reader) DataValue { return readEnum(r, snifferStateCount) },
	registry.DataSerializerArmadilloState:  func(r *buf.Reader) DataValue { return readEnum(r, armadilloStateCount) },
	registry.DataSerializerCopperGolemState: func(r *buf.Reader) DataValue {
		return readEnum(r, copperGolemStateCount)
	},
	registry.DataSerializerWeatheringCopperState: func(r *buf.Reader) DataValue {
		return readEnum(r, weatheringCopperStateCount)
	},
	registry.DataSerializerVector3: func(r *buf.Reader) DataValue { return Vector3Value(core.ReadVec3f32(r)) },
	registry.DataSerializerQuaternion: func(r *buf.Reader) DataValue {
		return Quaternion{r.F32(), r.F32(), r.F32(), r.F32()}
	},
	registry.DataSerializerResolvableProfile: func(r *buf.Reader) DataValue {
		return ResolvableProfileValue{item.ReadProfile(r)}
	},
	registry.DataSerializerHumanoidArm: func(r *buf.Reader) DataValue { return ReadHumanoidArm(r) },
	registry.DataSerializerDyeColor:    func(r *buf.Reader) DataValue { return DyeColorValue(item.ReadDyeColor(r)) },
}

// ReadDataValue reads a VarInt serializer, where an unknown one reads as
// Byte as azalea's derived enum read does, then the value.
func ReadDataValue(r *buf.Reader) DataValue {
	s := r.VarInt()
	if r.Err() != nil {
		return nil
	}
	if s < 0 || int(s) >= len(dataReaders) {
		s = 0
	}
	if !r.Enter() {
		r.Leave()
		return nil
	}
	defer r.Leave()
	v := dataReaders[s](r)
	if r.Err() != nil {
		return nil
	}
	return v
}

func WriteDataValue(w *buf.Writer, v DataValue) {
	w.VarInt(int32(v.Serializer()))
	v.writeValue(w)
}

func ReadMetadataItems(r *buf.Reader) MetadataItems {
	var items MetadataItems
	for {
		index := r.U8()
		if r.Err() != nil {
			return nil
		}
		if index == 0xff {
			return items
		}
		v := ReadDataValue(r)
		if r.Err() != nil {
			return nil
		}
		items = append(items, DataItem{Index: index, Value: v})
	}
}

func WriteMetadataItems(w *buf.Writer, items MetadataItems) {
	for _, it := range items {
		if it.Index == 0xff {
			w.Failf("entity metadata index 0xff ends the list")
			return
		}
		w.U8(it.Index)
		WriteDataValue(w, it.Value)
	}
	w.U8(0xff)
}

// Get is the value at index, when items has one.
func (items MetadataItems) Get(index uint8) (DataValue, bool) {
	for _, it := range items {
		if it.Index == index {
			return it.Value, true
		}
	}
	return nil, false
}
