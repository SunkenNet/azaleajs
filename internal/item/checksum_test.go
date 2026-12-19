package item

import (
	"testing"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

func checksumOf(t *testing.T, c Component) uint32 {
	t.Helper()
	sum, err := Checksum(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func ptr[T any](v T) *T { return &v }

// The cases of azalea-inventory/tests/components.rs.
func TestAzaleaChecksums(t *testing.T) {
	red, ok := chat.ParseColor("red")
	if !ok {
		t.Fatal("no red")
	}
	styled := chat.TextComponent{Text: "meow", Base: chat.Base{Style: chat.Style{Color: &red, Underlined: ptr(true)}}}
	grow := AttributeModifiers{Modifiers: []AttributeModifiersEntry{{
		Attribute: registry.AttributeScale,
		Modifier: AttributeModifier{
			ID:        core.NewIdentifier("example:grow"),
			Amount:    4,
			Operation: core.AttributeModifierOperation(1),
		},
		Slot:    SlotGroupHand,
		Display: AttributeModifierDisplay{Kind: DisplayDefault},
	}}}
	cat := One(registry.ItemKindMusicDiscCat)
	nested := cat.WithoutComponent(registry.DataComponentKindJukeboxPlayable).
		WithComponent(ChargedProjectiles{Items: []ItemStack{cat}})
	for _, tc := range []struct {
		name string
		c    Component
		want uint32
	}{
		{"custom_name", CustomName{chat.Text("meow")}, 2222287064},
		{"custom_name_2", CustomName{styled}, 187682122},
		{"lore", Lore{[]chat.FormattedText{chat.Text("first"), chat.Text("second")}}, 1545409323},
		{"rarity", RarityRare, 2874400570},
		{"can_place_on", CanPlaceOn{AdventureModePredicate{[]BlockPredicate{{
			Blocks: ptr(registry.DirectHolderSet(registry.BlockKindGrassBlock)),
		}}}}, 227436005},
		{"custom_data", CustomData{nbt.Compound{
			{Name: "meow", Value: nbt.String("mrrp")},
			{Name: "nya", Value: nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
				nbt.Compound{{Name: "", Value: nbt.Int(1)}},
				nbt.Compound{{Name: "", Value: nbt.Int(2)}},
				nbt.Compound{},
				nbt.Compound{{Name: "data", Value: nbt.Byte(1)}},
			}}},
		}}, 1035780974},
		{"attribute_modifiers", grow, 2501379836},
		{"charged_projectiles", ChargedProjectiles{[]ItemStack{cat}}, 3435761017},
		{"charged_projectiles_with_components", ChargedProjectiles{[]ItemStack{nested}}, 170375255},
		{"lodestone_tracker", LodestoneTracker{
			Target:  &core.GlobalPos{Dimension: core.NewIdentifier("meow"), Pos: core.BlockPos{X: 1, Y: 2, Z: 3}},
			Tracked: true,
		}, 4138292505},
		{"pot_decorations", PotDecorations{
			Back:  ptr(One(registry.ItemKindStick)),
			Left:  ptr(One(registry.ItemKindBrick)),
			Right: ptr(One(registry.ItemKindBrick)),
			Front: ptr(One(registry.ItemKindBrick)),
		}, 3819469984},
		{"glider", Glider{}, 3312760008},
	} {
		if got := checksumOf(t, tc.c); got != tc.want {
			t.Errorf("%s: checksum %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestChecksumPrimitives(t *testing.T) {
	if got := crc([]byte("123456789")); got != 0xe3069283 {
		t.Fatalf("crc32c check value %#x", got)
	}
	if crc([]byte("1234"), []byte("56789")) != crc([]byte("123456789")) {
		t.Fatal("crc does not append")
	}
}

func TestChecksumNeedsRegistriesForDataEntries(t *testing.T) {
	if _, err := Checksum(Enchantments{EnchantmentLevels{{Enchantment: 0, Level: 1}}}, nil); err == nil {
		t.Fatal("enchantments hashed without registries")
	}
	if _, err := Checksum(Enchantments{}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestHashedStack(t *testing.T) {
	stack := One(registry.ItemKindMusicDiscCat).
		WithoutComponent(registry.DataComponentKindJukeboxPlayable).
		WithComponent(RarityRare)
	h, err := HashedStackFromItemStack(stack, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := HashedActualItem{
		Kind:  registry.ItemKindMusicDiscCat,
		Count: 1,
		Components: HashedPatchMap{
			Added:   []ComponentChecksum{{registry.DataComponentKindRarity, 2874400570}},
			Removed: []registry.DataComponentKind{registry.DataComponentKindJukeboxPlayable},
		},
	}
	if h.Item == nil || !valuesEqualAny(*h.Item, want) {
		t.Fatalf("hashed %+v, want %+v", h.Item, want)
	}
	w := newWriter()
	WriteHashedStack(w, h)
	r := newReader(w.B)
	back := ReadHashedStack(r)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	if back.Item == nil || !valuesEqualAny(*back.Item, want) {
		t.Fatalf("read back %+v", back.Item)
	}
	empty, err := HashedStackFromItemStack(ItemStack{}, nil)
	if err != nil || empty.Item != nil {
		t.Fatalf("empty stack hashed to %+v, %v", empty, err)
	}
	w = newWriter()
	WriteHashedStack(w, empty)
	if string(w.B) != "\x00" {
		t.Fatalf("empty hashed stack wrote %x", w.B)
	}
}
