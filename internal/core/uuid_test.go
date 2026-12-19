package core

import (
	"encoding/json"
	"testing"

	"azaleajs/internal/buf"
)

func TestOfflineUUIDKnownVectors(t *testing.T) {
	vectors := map[string]string{
		"Notch":      "b50ad385-829d-3141-a216-7e7d7539ba7f",
		"jeb_":       "a762f560-4fce-3236-812a-b80efff0b62b",
		"Dinnerbone": "4d258a81-2358-3084-8166-05b9faccad80",
		"":           "fc5bc365-aedf-30a8-8b89-04e462e29bde",
	}
	for name, want := range vectors {
		if got := OfflineUUID(name).String(); got != want {
			t.Errorf("OfflineUUID(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestParseUUIDForms(t *testing.T) {
	want := "6536bfed-8695-48fd-83a1-ecd24cf2a0fd"
	for _, form := range []string{
		want,
		"6536bfed869548fd83a1ecd24cf2a0fd",
		"6536BFED-8695-48FD-83A1-ECD24CF2A0FD",
		"{6536bfed-8695-48fd-83a1-ecd24cf2a0fd}",
		"urn:uuid:6536bfed-8695-48fd-83a1-ecd24cf2a0fd",
	} {
		id, err := ParseUUID(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if id.String() != want || id.Simple() != "6536bfed869548fd83a1ecd24cf2a0fd" {
			t.Fatalf("%s parsed as %s", form, id)
		}
	}
	for _, bad := range []string{"", "6536bfed", "6536bfed-869548fd-83a1-ecd24cf2a0fd0", "6536bfed-8695-48fd-83a1-ecd24cf2a0fz", "6536bfed8-695-48fd-83a1-ecd24cf2a0fd"} {
		if _, err := ParseUUID(bad); err == nil {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestUUIDJSONAndWire(t *testing.T) {
	id := OfflineUUID("Notch")
	encoded, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `"b50ad385-829d-3141-a216-7e7d7539ba7f"` {
		t.Fatalf("got %s", encoded)
	}
	var decoded UUID
	if err := json.Unmarshal([]byte(`"b50ad385829d3141a2167e7d7539ba7f"`), &decoded); err != nil || decoded != id {
		t.Fatalf("got %v, %v", decoded, err)
	}
	if err := json.Unmarshal([]byte(`12`), &decoded); err == nil {
		t.Fatal("a number is not a UUID")
	}

	w := &buf.Writer{}
	WriteUUID(w, id)
	if len(w.B) != 16 {
		t.Fatalf("wire UUID is %d bytes", len(w.B))
	}
	r := buf.NewReader(w.B)
	if got := ReadUUID(r); got != id || r.Done() != nil {
		t.Fatalf("wire round trip gave %s", got)
	}
	short := buf.NewReader(w.B[:10])
	ReadUUID(short)
	if short.Err() == nil {
		t.Fatal("a short UUID must fail")
	}
}
