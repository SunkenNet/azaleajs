package chat

import (
	_ "embed"
	"encoding/json"
	"sync"
)

// en_us.json is assets/minecraft/lang/en_us.json from the vanilla 26.4.1
// client and server jars, the same strings azalea-language embeds. Replace it
// from the jar when the target version moves.
//
//go:embed en_us.json
var englishJSON []byte

var english = sync.OnceValue(func() map[string]string {
	var table map[string]string
	if err := json.Unmarshal(englishJSON, &table); err != nil {
		panic("chat: embedded en_us.json: " + err.Error())
	}
	return table
})

// Translation is the en_us text for a translation key.
func Translation(key string) (string, bool) {
	text, ok := english()[key]
	return text, ok
}
