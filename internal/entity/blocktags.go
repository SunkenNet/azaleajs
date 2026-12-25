package entity

import (
	"slices"
	"strings"
	"sync"

	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

// BlockTags answers whether a block is in a tag. A server sends its own tags
// (update_tags); VanillaBlockTags are the vanilla server's, which stand in
// until then.
type BlockTags interface {
	Contains(tag core.Identifier, block registry.BlockKind) bool
}

// VanillaBlockTags is data/minecraft/tags/block from the 26.4.1 server jar,
// with included tags resolved.
var VanillaBlockTags BlockTags = vanillaBlockTags{}

type vanillaBlockTags struct{}

var vanillaBlockTagIndex = sync.OnceValue(func() map[string]int {
	names := strings.Split(vanillaBlockTagNames, "\n")
	index := make(map[string]int, len(names))
	for i, n := range names {
		index[n] = i
	}
	return index
})

// VanillaBlockTag lists a vanilla block tag's blocks in id order. The name
// may omit the minecraft namespace.
func VanillaBlockTag(name string) ([]registry.BlockKind, bool) {
	members, ok := vanillaTagMembers(name)
	if !ok {
		return nil, false
	}
	out := make([]registry.BlockKind, len(members))
	for i, b := range members {
		out[i] = registry.BlockKind(b)
	}
	return out, true
}

func vanillaTagMembers(name string) ([]uint16, bool) {
	i, ok := vanillaBlockTagIndex()[strings.TrimPrefix(name, "minecraft:")]
	if !ok {
		return nil, false
	}
	return vanillaBlockTagBlocks[vanillaBlockTagStarts[i]:vanillaBlockTagStarts[i+1]], true
}

func (vanillaBlockTags) Contains(tag core.Identifier, block registry.BlockKind) bool {
	members, ok := vanillaTagMembers(tag.String())
	if !ok {
		return false
	}
	_, found := slices.BinarySearch(members, uint16(block))
	return found
}

// TagSet is a server's block tags, as update_tags sends them: block ids by
// tag name.
type TagSet map[core.Identifier][]registry.BlockKind

func (t TagSet) Contains(tag core.Identifier, block registry.BlockKind) bool {
	return slices.Contains(t[tag], block)
}

// InHolderSet reports whether a block is in a holder set: a tag, looked up
// in tags, or a list.
func InHolderSet(set registry.HolderSet[registry.BlockKind], block registry.BlockKind, tags BlockTags) bool {
	if set.Named {
		if tags == nil {
			tags = VanillaBlockTags
		}
		return tags.Contains(set.Key, block)
	}
	return slices.Contains(set.Contents, block)
}
