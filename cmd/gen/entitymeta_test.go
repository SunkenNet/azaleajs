package main

import (
	"testing"
)

func TestPrettifyMetaField(t *testing.T) {
	for in, want := range map[string]string{
		"DATA_HEALTH_ID":          "health",
		"DATA_SHARED_FLAGS_ID":    "shared_flags",
		"ID_FLAGS":                "flags",
		"DATA_PLAYER_MAIN_HAND":   "player_main_hand",
		"DATA_TICKS_FROZEN":       "ticks_frozen",
		"DATA_ITEM_DISPLAY_ID":    "item_display",
		"DATA_CUSTOM_NAME":        "custom_name",
		"DATA_LIVING_ENTITY_FLAG": "living_entity_flag",
	} {
		if got := prettifyMetaField(in); got != want {
			t.Errorf("prettifyMetaField(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMetaDefault(t *testing.T) {
	for _, c := range []struct{ serializer, text, want string }{
		{"byte", "-1", "255"},
		{"byte", "0", ""},
		{"int", "300", "300"},
		{"float", "1.0", "1"},
		{"string", "", ""},
		{"boolean", "true", "true"},
	} {
		got, err := metaDefault(c.serializer, c.text, nil)
		if err != nil || got != c.want {
			t.Errorf("metaDefault(%s, %q) = %q, %v; want %q", c.serializer, c.text, got, err, c.want)
		}
	}
}
