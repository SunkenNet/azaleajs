package bedrock

import (
	"strconv"
	"strings"
)

// enchantmentKeys are the names of enchantments in language files, by their
// numbers.
var enchantmentKeys = strings.Fields(`protect.all protect.fire protect.fall protect.explosion protect.projectile thorns oxygen waterWalker waterWorker damage.all damage.undead
	damage.arthropods knockback fire lootBonus digging untouching durability lootBonusDigger arrowDamage arrowKnockback arrowFire arrowInfinite lootBonusFishing fishingSpeed
	frostwalker mending curse.binding curse.vanishing tridentImpaling tridentRiptide tridentLoyalty tridentChanneling crossbowMultishot crossbowPiercing crossbowQuickCharge
	soul_speed swift_sneak heavy_weapon.windburst heavy_weapon.density heavy_weapon.breach lunge`)

const maxEnchantmentLines = 64

// enchantmentLines name the enchantments of an item. An item with an empty list
// of them has one empty line.
func (s *session) enchantmentLines(stack itemStack) []string {
	raw, ok := stack.NBTData["ench"]
	if !ok {
		return nil
	}
	list := nbtList(raw)
	var out []string
	for _, entry := range list[:min(len(list), maxEnchantmentLines)] {
		e := nbtMap(entry)
		id, level := nbtInt(e["id"], -1), nbtInt(e["lvl"], 1)
		if id < 0 || id >= len(enchantmentKeys) {
			continue
		}
		key := "enchantment." + enchantmentKeys[id]
		color := "§7"
		if strings.HasPrefix(enchantmentKeys[id], "curse.") {
			color = "§c"
		}
		number, ok := s.lookup("enchantment.level." + strconv.Itoa(level))
		if !ok {
			number = strconv.Itoa(level)
		}
		out = append(out, color+s.label(key)+" "+number)
	}
	if out == nil {
		out = []string{""}
	}
	return out
}

// heldItem is what the client takes for one item in the hand.
type heldItem struct {
	slot int
	id   int32
	meta uint32
	name string
}

// watchHand shows the name of an item when it comes into the hand. An empty hand
// leaves the last one until its time is over.
func (s *session) watchHand() {
	if s.assets.library() == nil {
		return
	}
	stack := s.heldStack().Stack
	now := heldItem{slot: s.held}
	if stack.Count > 0 {
		now.id, now.meta, now.name = stack.NetworkID, stack.MetadataValue, nbtString(nbtMap(stack.NBTData["display"])["Name"])
	}
	if now == s.ui.held {
		return
	}
	s.ui.held = now
	if stack.Count > 0 {
		s.screen.itemText.set(strings.Join(append([]string{s.itemTitle(stack)}, s.enchantmentLines(stack)...), "\n"), s.tick)
		s.screen.itemMore = ""
	}
}
