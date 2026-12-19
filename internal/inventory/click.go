package inventory

import "azaleajs/internal/buf"

// ClickType is the mode of a container click on the wire.
type ClickType int32

const (
	ClickPickup ClickType = iota
	ClickQuickMove
	ClickSwap
	ClickClone
	ClickThrow
	ClickQuickCraft
	ClickPickupAll
	clickTypeCount
)

var clickTypeNames = [clickTypeCount]string{"pickup", "quick_move", "swap", "clone", "throw", "quick_craft", "pickup_all"}

func (c ClickType) String() string {
	if c < 0 || c >= clickTypeCount {
		return "unknown"
	}
	return clickTypeNames[c]
}

// ReadClickType reads a VarInt, where an unknown value reads as Pickup as
// azalea's derived enum read does.
func ReadClickType(r *buf.Reader) ClickType {
	v := r.VarInt()
	if v < 0 || v >= int32(clickTypeCount) {
		return ClickPickup
	}
	return ClickType(v)
}

func WriteClickType(w *buf.Writer, c ClickType) { w.VarInt(int32(c)) }

// ClickOperation is one of PickupClick, QuickMoveClick, SwapClick,
// CloneClick, ThrowClick, QuickCraftClick and PickupAllClick. Each gives the
// slot, button and click type the container_click packet sends for it.
type ClickOperation interface {
	// SlotNum is the clicked slot, when the click has one.
	SlotNum() (uint16, bool)
	ButtonNum() uint8
	ClickType() ClickType
}

type PickupKind uint8

const (
	PickupLeft PickupKind = iota
	PickupRight
	PickupLeftOutside
	PickupRightOutside
)

// PickupClick is a left or right click on a slot, or outside the menu when
// Slot is nil or the kind is an outside one.
type PickupClick struct {
	Kind PickupKind
	Slot *uint16
}

type QuickMoveClick struct {
	Right bool
	Slot  uint16
}

// SwapClick swaps a slot with a hotbar slot (0 to 8) or, with 40, the
// offhand.
type SwapClick struct {
	SourceSlot uint16
	TargetSlot uint8
}

type CloneClick struct {
	Slot uint16
}

type ThrowClick struct {
	All  bool
	Slot uint16
}

type QuickCraftKind uint8

const (
	QuickCraftLeft QuickCraftKind = iota
	QuickCraftRight
	QuickCraftMiddle
)

type QuickCraftStatusKind uint8

const (
	QuickCraftStart QuickCraftStatusKind = iota
	QuickCraftAdd
	QuickCraftEnd
)

// QuickCraftStatus is a stage of a drag; Slot is the slot added by an Add.
type QuickCraftStatus struct {
	Kind QuickCraftStatusKind
	Slot uint16
}

type QuickCraftClick struct {
	Kind   QuickCraftKind
	Status QuickCraftStatus
}

type PickupAllClick struct {
	Slot     uint16
	Reversed bool
}

func (c PickupClick) SlotNum() (uint16, bool) {
	if c.Kind == PickupLeftOutside || c.Kind == PickupRightOutside || c.Slot == nil {
		return 0, false
	}
	return *c.Slot, true
}

func (c PickupClick) ButtonNum() uint8 {
	if c.Kind == PickupRight || c.Kind == PickupRightOutside {
		return 1
	}
	return 0
}

func (c PickupClick) ClickType() ClickType { return ClickPickup }

func (c QuickMoveClick) SlotNum() (uint16, bool) { return c.Slot, true }

func (c QuickMoveClick) ButtonNum() uint8 {
	if c.Right {
		return 1
	}
	return 0
}

func (c QuickMoveClick) ClickType() ClickType { return ClickQuickMove }

func (c SwapClick) SlotNum() (uint16, bool) { return c.SourceSlot, true }
func (c SwapClick) ButtonNum() uint8        { return c.TargetSlot }
func (c SwapClick) ClickType() ClickType    { return ClickSwap }

func (c CloneClick) SlotNum() (uint16, bool) { return c.Slot, true }
func (c CloneClick) ButtonNum() uint8        { return 2 }
func (c CloneClick) ClickType() ClickType    { return ClickClone }

func (c ThrowClick) SlotNum() (uint16, bool) { return c.Slot, true }

func (c ThrowClick) ButtonNum() uint8 {
	if c.All {
		return 1
	}
	return 0
}

func (c ThrowClick) ClickType() ClickType { return ClickThrow }

func (c QuickCraftClick) SlotNum() (uint16, bool) {
	if c.Status.Kind == QuickCraftAdd {
		return c.Status.Slot, true
	}
	return 0, false
}

// ButtonNum is the stage (0 start, 1 add, 2 end) plus 4 times the kind.
func (c QuickCraftClick) ButtonNum() uint8 { return uint8(c.Kind)*4 + uint8(c.Status.Kind) }

func (c QuickCraftClick) ClickType() ClickType { return ClickQuickCraft }

func (c PickupAllClick) SlotNum() (uint16, bool) { return c.Slot, true }
func (c PickupAllClick) ButtonNum() uint8        { return 0 }
func (c PickupAllClick) ClickType() ClickType    { return ClickPickupAll }
