package packettest

import "azaleajs/internal/protocol/packets/common"

func init() {
	RegisterEnum(common.ChatVisibilityFull, common.ChatVisibilitySystem, common.ChatVisibilityHidden)
	RegisterEnum(common.ParticleStatusAll, common.ParticleStatusDecreased, common.ParticleStatusMinimal)
	RegisterEnum(common.DebugEntityBlockIntersectionInBlock, common.DebugEntityBlockIntersectionInFluid, common.DebugEntityBlockIntersectionInAir)
	RegisterEnum(common.MinecraftPathNodeKindBlocked, common.MinecraftPathNodeKindOpen, common.MinecraftPathNodeKindWalkable, common.MinecraftPathNodeKindWalkableDoor, common.MinecraftPathNodeKindTrapdoor, common.MinecraftPathNodeKindPowderSnow, common.MinecraftPathNodeKindDangerPowderSnow, common.MinecraftPathNodeKindFence, common.MinecraftPathNodeKindLava, common.MinecraftPathNodeKindWater, common.MinecraftPathNodeKindWaterBorder, common.MinecraftPathNodeKindRail, common.MinecraftPathNodeKindUnpassableRail, common.MinecraftPathNodeKindDangerFire, common.MinecraftPathNodeKindDamageFire, common.MinecraftPathNodeKindDangerOther, common.MinecraftPathNodeKindDamageOther, common.MinecraftPathNodeKindDoorOpen, common.MinecraftPathNodeKindDoorWoodClosed, common.MinecraftPathNodeKindDoorIronClosed, common.MinecraftPathNodeKindBreach, common.MinecraftPathNodeKindLeaves, common.MinecraftPathNodeKindStickyHoney, common.MinecraftPathNodeKindCocoa, common.MinecraftPathNodeKindDamageCautious, common.MinecraftPathNodeKindDangerTrapdoor)
	RegisterVariants[common.NumberFormat](common.NumberFormatBlank{}, common.NumberFormatStyled{}, common.NumberFormatFixed{})
	RegisterVariants[common.RecipeDisplayData](common.RecipeDisplayDataShapeless{}, common.RecipeDisplayDataShaped{}, common.RecipeDisplayDataFurnace{}, common.RecipeDisplayDataStonecutter{}, common.RecipeDisplayDataSmithing{})
	RegisterVariants[common.SlotDisplayData](common.SlotDisplayDataEmpty{}, common.SlotDisplayDataAnyFuel{}, common.SlotDisplayDataWithAnyPotion{}, common.SlotDisplayDataOnlyWithComponent{}, common.SlotDisplayDataItem{}, common.SlotDisplayDataItemStack{}, common.SlotDisplayDataTag{}, common.SlotDisplayDataDyed{}, common.SlotDisplayDataSmithingTrim{}, common.SlotDisplayDataWithRemainder{}, common.SlotDisplayDataComposite{})
	RegisterVariants[common.ServerLinkKind](common.ServerLinkKindComponent{}, common.ServerLinkKindKnown{})
	RegisterEnum(common.KnownLinkKindBugReport, common.KnownLinkKindCommunityGuidelines, common.KnownLinkKindSupport, common.KnownLinkKindStatus, common.KnownLinkKindFeedback, common.KnownLinkKindCommunity, common.KnownLinkKindWebsite, common.KnownLinkKindForums, common.KnownLinkKindNews, common.KnownLinkKindAnnouncements)
}
