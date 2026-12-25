package client

import (
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
)

func TestTagRefs(t *testing.T) {
	overworld := nbt.Compound{
		{Name: "infiniburn", Value: nbt.String("#minecraft:infiniburn_overworld")},
		{Name: "sky_color", Value: nbt.String("#78a7ff")},
		{Name: "spawn_conditions", Value: nbt.Compound{{Name: "structures", Value: nbt.String("#minecraft:cats_spawn_as_black")}}},
		{Name: "effects", Value: nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
			nbt.Compound{{Name: "blocks", Value: nbt.String("#minecraft:lightning_rods")}},
		}}},
	}
	var refs tagRefs
	refs.element("minecraft:dimension_type/minecraft:overworld", overworld)
	block := func(names ...string) *config.ClientboundUpdateTags {
		tags := make([]common.Tags, len(names))
		for i, n := range names {
			tags[i].Name = core.NewIdentifier(n)
		}
		return &config.ClientboundUpdateTags{Tags: common.TagMap{buf.Pair[core.Identifier, []common.Tags]{Key: core.NewIdentifier("block"), Value: tags}}}
	}
	refs.tags(block("lightning_rods"))
	reason := refs.missing()
	if reason == nil || !strings.Contains(plain(reason), "#minecraft:infiniburn_overworld of minecraft:dimension_type/minecraft:overworld") ||
		strings.Contains(plain(reason), "lightning_rods") || strings.Contains(plain(reason), "cats") {
		t.Fatalf("missing() = %v", reason)
	}

	// The next configuration starts anew, and a tag with nothing in it is a tag.
	refs.element("minecraft:dimension_type/minecraft:overworld", overworld)
	refs.tags(block("infiniburn_overworld", "lightning_rods"))
	if reason := refs.missing(); reason != nil {
		t.Fatalf("missing() = %v", plain(reason))
	}
}
