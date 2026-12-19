package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundMerchantOffers struct {
	ContainerID   int32
	Offers        []MerchantOffer
	VillagerLevel uint32
	VillagerXP    uint32
	ShowProgress  bool
	CanRestock    bool
}

func (*ClientboundMerchantOffers) ID() int32 { return packetid.PlayClientboundMerchantOffers }

func (*ClientboundMerchantOffers) clientboundPacket() {}

func (p *ClientboundMerchantOffers) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.Offers = buf.List(r, ReadMerchantOffer)
	p.VillagerLevel = r.VarU32()
	p.VillagerXP = r.VarU32()
	p.ShowProgress = r.Bool()
	p.CanRestock = r.Bool()
}

func (p *ClientboundMerchantOffers) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	buf.WriteList(w, p.Offers, WriteMerchantOffer)
	w.VarU32(p.VillagerLevel)
	w.VarU32(p.VillagerXP)
	w.Bool(p.ShowProgress)
	w.Bool(p.CanRestock)
}

type MerchantOffer struct {
	BaseCostA        ItemCost
	Result           item.ItemStack
	CostB            *ItemCost
	OutOfStock       bool
	Uses             int32
	MaxUses          int32
	XP               int32
	SpecialPriceDiff int32
	PriceMultiplier  float32
	Demand           int32
}

func ReadMerchantOffer(r *buf.Reader) MerchantOffer {
	return MerchantOffer{
		BaseCostA:        ReadItemCost(r),
		Result:           item.ReadItemStack(r),
		CostB:            buf.Option(r, ReadItemCost),
		OutOfStock:       r.Bool(),
		Uses:             r.I32(),
		MaxUses:          r.I32(),
		XP:               r.I32(),
		SpecialPriceDiff: r.I32(),
		PriceMultiplier:  r.F32(),
		Demand:           r.I32(),
	}
}

func WriteMerchantOffer(w *buf.Writer, v MerchantOffer) {
	WriteItemCost(w, v.BaseCostA)
	item.WriteItemStack(w, v.Result)
	buf.WriteOption(w, v.CostB, WriteItemCost)
	w.Bool(v.OutOfStock)
	w.I32(v.Uses)
	w.I32(v.MaxUses)
	w.I32(v.XP)
	w.I32(v.SpecialPriceDiff)
	w.F32(v.PriceMultiplier)
	w.I32(v.Demand)
}

type ItemCost struct {
	Item       registry.ItemKind
	Count      int32
	Components DataComponentExactPredicate
}

func ReadItemCost(r *buf.Reader) ItemCost {
	return ItemCost{
		Item:       registry.Read[registry.ItemKind](r),
		Count:      r.VarInt(),
		Components: DataComponentExactPredicate{Expected: buf.List(r, item.ReadDataComponent)},
	}
}

func WriteItemCost(w *buf.Writer, v ItemCost) {
	registry.Write[registry.ItemKind](w, v.Item)
	w.VarInt(v.Count)
	buf.WriteList(w, v.Components.Expected, item.WriteDataComponent)
}

type DataComponentExactPredicate struct {
	Expected []item.Component
}
