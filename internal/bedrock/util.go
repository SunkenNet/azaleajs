package bedrock

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

func unknownName(what, name string, known ...string) error {
	return fmt.Errorf("unknown %s %q, expected one of %s", what, name, strings.Join(known, ", "))
}

// Unique ids use all 64 bits, which a script's numbers cannot hold.
func formatID(id int64) string { return strconv.FormatInt(id, 10) }

func formatNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

var gameModes = map[int32]string{0: "survival", 1: "creative", 2: "adventure", 3: "survival_spectator", 4: "creative_spectator", 5: "default", 6: "spectator"}

func gameModeName(mode int32) string {
	if name, ok := gameModes[mode]; ok {
		return name
	}
	return fmt.Sprintf("mode_%d", mode)
}

// Blocks are kept under short names, which a script gets in full.
func fullName(name string) string {
	if strings.Contains(name, ":") {
		return name
	}
	return "minecraft:" + name
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
