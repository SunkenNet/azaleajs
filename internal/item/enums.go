package item

import (
	"fmt"

	"azaleajs/internal/buf"
)

// enumNames is the codec name of each variant of a fieldless enum, in
// discriminant order.
type enumNames []string

func (n enumNames) name(v int32) string {
	if v < 0 || int(v) >= len(n) {
		return fmt.Sprintf("unknown(%d)", v)
	}
	return n[v]
}

func (n enumNames) parse(s string) (int32, bool) {
	for i, name := range n {
		if name == s {
			return int32(i), true
		}
	}
	return 0, false
}

// readEnum is azalea's derived AzBuf for a fieldless enum: a VarInt, where an
// unknown value reads as the first variant.
func readEnum[T ~int32](r *buf.Reader, count int) T {
	v := r.VarInt()
	if v < 0 || int(v) >= count {
		return 0
	}
	return T(v)
}

func writeEnum[T ~int32](w *buf.Writer, v T) { w.VarInt(int32(v)) }

type Rarity int32

const (
	RarityCommon Rarity = iota
	RarityUncommon
	RarityRare
	RarityEpic
)

var rarityNames = enumNames{"common", "uncommon", "rare", "epic"}

func (v Rarity) String() string { return rarityNames.name(int32(v)) }
func (Rarity) names() enumNames { return rarityNames }

type DyeColor int32

const (
	DyeWhite DyeColor = iota
	DyeOrange
	DyeMagenta
	DyeLightBlue
	DyeYellow
	DyeLime
	DyePink
	DyeGray
	DyeLightGray
	DyeCyan
	DyePurple
	DyeBlue
	DyeBrown
	DyeGreen
	DyeRed
	DyeBlack
)

var dyeColorNames = enumNames{
	"white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray",
	"light_gray", "cyan", "purple", "blue", "brown", "green", "red", "black",
}

func (v DyeColor) String() string { return dyeColorNames.name(int32(v)) }
func (DyeColor) names() enumNames { return dyeColorNames }

func ReadDyeColor(r *buf.Reader) DyeColor     { return readNamedEnum[DyeColor](r) }
func WriteDyeColor(w *buf.Writer, v DyeColor) { writeEnum(w, v) }

// EquipmentSlot is an inventory slot that can hold equipment. Body is for
// animal armor; Chest is the chestplate slot.
type EquipmentSlot int32

const (
	EquipmentMainhand EquipmentSlot = iota
	EquipmentOffhand
	EquipmentFeet
	EquipmentLegs
	EquipmentChest
	EquipmentHead
	EquipmentBody
	EquipmentSaddle
)

var equipmentSlotNames = enumNames{"mainhand", "offhand", "feet", "legs", "chest", "head", "body", "saddle"}

// EquipmentSlots is every slot in discriminant order.
var EquipmentSlots = [...]EquipmentSlot{
	EquipmentMainhand, EquipmentOffhand, EquipmentFeet, EquipmentLegs,
	EquipmentChest, EquipmentHead, EquipmentBody, EquipmentSaddle,
}

// EquipmentSlotFromByte is the slot with the given discriminant, if any.
func EquipmentSlotFromByte(b uint8) (EquipmentSlot, bool) {
	if int(b) >= len(equipmentSlotNames) {
		return 0, false
	}
	return EquipmentSlot(b), true
}

func (v EquipmentSlot) String() string { return equipmentSlotNames.name(int32(v)) }
func (EquipmentSlot) names() enumNames { return equipmentSlotNames }

type EquipmentSlotGroup int32

const (
	SlotGroupAny EquipmentSlotGroup = iota
	SlotGroupMainhand
	SlotGroupOffhand
	SlotGroupHand
	SlotGroupFeet
	SlotGroupLegs
	SlotGroupChest
	SlotGroupHead
	SlotGroupArmor
	SlotGroupBody
)

var equipmentSlotGroupNames = enumNames{
	"any", "mainhand", "offhand", "hand", "feet", "legs", "chest", "head", "armor", "body",
}

func (v EquipmentSlotGroup) String() string { return equipmentSlotGroupNames.name(int32(v)) }
func (EquipmentSlotGroup) names() enumNames { return equipmentSlotGroupNames }

// ItemUseAnimation keeps azalea's codec names, so the vanilla "block" is
// "block_kind" here.
type ItemUseAnimation int32

const (
	UseAnimationNone ItemUseAnimation = iota
	UseAnimationEat
	UseAnimationDrink
	UseAnimationBlock
	UseAnimationBow
	UseAnimationSpear
	UseAnimationCrossbow
	UseAnimationSpyglass
	UseAnimationTootHorn
	UseAnimationBrush
)

var itemUseAnimationNames = enumNames{
	"none", "eat", "drink", "block_kind", "bow", "spear", "crossbow", "spyglass", "toot_horn", "brush",
}

func (v ItemUseAnimation) String() string { return itemUseAnimationNames.name(int32(v)) }
func (ItemUseAnimation) names() enumNames { return itemUseAnimationNames }

type MapPostProcessing int32

const (
	MapPostProcessingLock MapPostProcessing = iota
	MapPostProcessingScale
)

var mapPostProcessingNames = enumNames{"lock", "scale"}

func (v MapPostProcessing) String() string { return mapPostProcessingNames.name(int32(v)) }
func (MapPostProcessing) names() enumNames { return mapPostProcessingNames }

type FireworkExplosionShape int32

const (
	ShapeSmallBall FireworkExplosionShape = iota
	ShapeLargeBall
	ShapeStar
	ShapeCreeper
	ShapeBurst
)

var fireworkExplosionShapeNames = enumNames{"small_ball", "large_ball", "star", "creeper", "burst"}

func (v FireworkExplosionShape) String() string { return fireworkExplosionShapeNames.name(int32(v)) }
func (FireworkExplosionShape) names() enumNames { return fireworkExplosionShapeNames }

type SalmonSize int32

const (
	SalmonSmall SalmonSize = iota
	SalmonMedium
	SalmonLarge
)

var salmonSizeNames = enumNames{"small", "medium", "large"}

func (v SalmonSize) String() string { return salmonSizeNames.name(int32(v)) }
func (SalmonSize) names() enumNames { return salmonSizeNames }

type TropicalFishPattern int32

const (
	PatternKob TropicalFishPattern = iota
	PatternSunstreak
	PatternSnooper
	PatternDasher
	PatternBrinely
	PatternSpotty
	PatternFlopper
	PatternStripey
	PatternGlitter
	PatternBlockfish
	PatternBetty
	PatternClayfish
)

var tropicalFishPatternNames = enumNames{
	"kob", "sunstreak", "snooper", "dasher", "brinely", "spotty",
	"flopper", "stripey", "glitter", "blockfish", "betty", "clayfish",
}

func (v TropicalFishPattern) String() string { return tropicalFishPatternNames.name(int32(v)) }
func (TropicalFishPattern) names() enumNames { return tropicalFishPatternNames }

type SwingAnimationKind int32

const (
	SwingNone SwingAnimationKind = iota
	SwingWhack
	SwingStab
)

var swingAnimationKindNames = enumNames{"none", "whack", "stab"}

func (v SwingAnimationKind) String() string { return swingAnimationKindNames.name(int32(v)) }
func (SwingAnimationKind) names() enumNames { return swingAnimationKindNames }

type PlayerModelType int32

const (
	PlayerModelWide PlayerModelType = iota
	PlayerModelSlim
)

var playerModelTypeNames = enumNames{"wide", "slim"}

func (v PlayerModelType) String() string { return playerModelTypeNames.name(int32(v)) }
func (PlayerModelType) names() enumNames { return playerModelTypeNames }

// The variant kinds below are azalea's registry! enums: a VarInt on the wire
// and a namespaced name ("minecraft:red") in the codec.

type FoxVariantKind int32

const (
	FoxRed FoxVariantKind = iota
	FoxSnow
)

var foxVariantKindNames = enumNames{"red", "snow"}

func (v FoxVariantKind) String() string { return foxVariantKindNames.name(int32(v)) }
func (FoxVariantKind) names() enumNames { return foxVariantKindNames }
func (FoxVariantKind) isRegistryEnum()  {}

type ParrotVariantKind int32

const (
	ParrotRedBlue ParrotVariantKind = iota
	ParrotBlue
	ParrotGreen
	ParrotYellowBlue
	ParrotGray
)

var parrotVariantKindNames = enumNames{"red_blue", "blue", "green", "yellow_blue", "gray"}

func (v ParrotVariantKind) String() string { return parrotVariantKindNames.name(int32(v)) }
func (ParrotVariantKind) names() enumNames { return parrotVariantKindNames }
func (ParrotVariantKind) isRegistryEnum()  {}

type MooshroomVariantKind int32

const (
	MooshroomRed MooshroomVariantKind = iota
	MooshroomBrown
)

var mooshroomVariantKindNames = enumNames{"red", "brown"}

func (v MooshroomVariantKind) String() string { return mooshroomVariantKindNames.name(int32(v)) }
func (MooshroomVariantKind) names() enumNames { return mooshroomVariantKindNames }
func (MooshroomVariantKind) isRegistryEnum()  {}

type RabbitVariantKind int32

const (
	RabbitBrown RabbitVariantKind = iota
	RabbitWhite
	RabbitBlack
	RabbitWhiteSplotched
	RabbitGold
	RabbitSalt
	RabbitEvil
)

var rabbitVariantKindNames = enumNames{"brown", "white", "black", "white_splotched", "gold", "salt", "evil"}

func (v RabbitVariantKind) String() string { return rabbitVariantKindNames.name(int32(v)) }
func (RabbitVariantKind) names() enumNames { return rabbitVariantKindNames }
func (RabbitVariantKind) isRegistryEnum()  {}

type HorseVariantKind int32

const (
	HorseWhite HorseVariantKind = iota
	HorseCreamy
	HorseChestnut
	HorseBrown
	HorseBlack
	HorseGray
	HorseDarkBrown
)

var horseVariantKindNames = enumNames{"white", "creamy", "chestnut", "brown", "black", "gray", "dark_brown"}

func (v HorseVariantKind) String() string { return horseVariantKindNames.name(int32(v)) }
func (HorseVariantKind) names() enumNames { return horseVariantKindNames }
func (HorseVariantKind) isRegistryEnum()  {}

type LlamaVariantKind int32

const (
	LlamaCreamy LlamaVariantKind = iota
	LlamaWhite
	LlamaBrown
	LlamaGray
)

var llamaVariantKindNames = enumNames{"creamy", "white", "brown", "gray"}

func (v LlamaVariantKind) String() string { return llamaVariantKindNames.name(int32(v)) }
func (LlamaVariantKind) names() enumNames { return llamaVariantKindNames }
func (LlamaVariantKind) isRegistryEnum()  {}

type AxolotlVariantKind int32

const (
	AxolotlLucy AxolotlVariantKind = iota
	AxolotlWild
	AxolotlGold
	AxolotlCyan
	AxolotlBlue
)

var axolotlVariantKindNames = enumNames{"lucy", "wild", "gold", "cyan", "blue"}

func (v AxolotlVariantKind) String() string { return axolotlVariantKindNames.name(int32(v)) }
func (AxolotlVariantKind) names() enumNames { return axolotlVariantKindNames }
func (AxolotlVariantKind) isRegistryEnum()  {}

// namedEnum is a fieldless enum with codec names. The codec names of a
// registryEnum carry the minecraft namespace.
type namedEnum interface{ names() enumNames }

type registryEnum interface{ isRegistryEnum() }

func readNamedEnum[T interface {
	~int32
	namedEnum
}](r *buf.Reader) T {
	var zero T
	return readEnum[T](r, len(zero.names()))
}

func enumCodecName(e namedEnum, v int32) string {
	if _, ok := e.(registryEnum); ok {
		return "minecraft:" + e.names().name(v)
	}
	return e.names().name(v)
}

func parseEnumCodecName(e namedEnum, s string) (int32, bool) {
	if _, ok := e.(registryEnum); ok {
		s = trimMinecraft(s)
	}
	return e.names().parse(s)
}

func trimMinecraft(s string) string {
	if len(s) > 10 && s[:10] == "minecraft:" {
		return s[10:]
	}
	return s
}
