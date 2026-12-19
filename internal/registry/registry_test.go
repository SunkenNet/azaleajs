package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, r := range All() {
		if r.Len() == 0 {
			continue
		}
		back, ok := ByName(r.Name())
		if !ok || back != r {
			t.Errorf("registry %s does not round-trip", r)
		}
		for id := range int32(r.Len()) {
			name, ok := r.Entry(id)
			if !ok {
				t.Fatalf("%s %d has no name", r, id)
			}
			if got, ok := r.ID(name); !ok || got != id {
				t.Errorf("%s %s: id %d round-trips to %d", r, name, id, got)
			}
			if !strings.Contains(name, ":") {
				if got, ok := r.ID("minecraft:" + name); !ok || got != id {
					t.Errorf("%s minecraft:%s does not resolve", r, name)
				}
			}
		}
		if _, ok := r.Entry(int32(r.Len())); ok {
			t.Errorf("%s: an id past the end has a name", r)
		}
	}
}

func TestTypedConstants(t *testing.T) {
	if BlockKindAir != 0 || BlockKindStone != 1 || BlockKindStone.Name() != "stone" {
		t.Errorf("stone is %d %q", BlockKindStone, BlockKindStone.Name())
	}
	if k, ok := BlockKindByName("minecraft:oak_log"); !ok || k != BlockKindOakLog {
		t.Errorf("oak_log resolves to %d", k)
	}
	if ItemKindAir != 0 || ItemKindDiamondPickaxe.Name() != "diamond_pickaxe" {
		t.Errorf("diamond_pickaxe is %q", ItemKindDiamondPickaxe.Name())
	}
	if EntityKindZombie.Name() != "zombie" || !EntityKindPlayer.Valid() || EntityKind(NumEntityKind).Valid() {
		t.Error("entity kinds are wrong")
	}
	if CommandArgumentKindBrigadierBool.Name() != "brigadier:bool" {
		t.Errorf("brigadier:bool is %q", CommandArgumentKindBrigadierBool.Name())
	}
	if def, ok := RegistryEntityType.Default(); !ok || EntityKind(def) != EntityKindPig {
		t.Errorf("entity_type default is %d", def)
	}
	if _, ok := RegistryMenu.Default(); ok {
		t.Error("menu has no default")
	}
	if RegistryBlock.Len() != NumBlockKind || RegistrySoundEvent.Len() != NumSoundEvent {
		t.Error("registry lengths disagree with the enum sizes")
	}
}

func reportsDir() string {
	if dir := os.Getenv("AZALEAJS_REPORTS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "azaleajs", "reports", "26.3", "reports")
}

func TestMatchesReport(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(reportsDir(), "registries.json"))
	if err != nil {
		t.Skipf("no registries report (%v); set AZALEAJS_REPORTS", err)
	}
	var report map[string]struct {
		Default    string `json:"default"`
		ProtocolID int    `json:"protocol_id"`
		Entries    map[string]struct {
			ID int32 `json:"protocol_id"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report) != len(All()) {
		t.Errorf("%d registries, report has %d", len(All()), len(report))
	}
	for name, rep := range report {
		r, ok := ByName(name)
		if !ok || int(r) != rep.ProtocolID {
			t.Errorf("registry %s: %d, report has %d", name, r, rep.ProtocolID)
			continue
		}
		if r.Len() != len(rep.Entries) {
			t.Errorf("%s: %d entries, report has %d", name, r.Len(), len(rep.Entries))
		}
		for entry, e := range rep.Entries {
			if got, ok := r.ID(entry); !ok || got != e.ID {
				t.Errorf("%s %s: id %d, report has %d", name, entry, got, e.ID)
			}
		}
		def, hasDef := r.Default()
		if hasDef != (rep.Default != "") {
			t.Errorf("%s: default %v, report has %q", name, hasDef, rep.Default)
		} else if hasDef {
			if want, _ := r.ID(rep.Default); want != def {
				t.Errorf("%s: default %d, report has %s", name, def, rep.Default)
			}
		}
	}
}
