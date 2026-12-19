package auth

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

func stringPointer(text string) *string { return &text }

func TestGameProfileDeserializeAzaleaVector(t *testing.T) {
	data := `{
		"id": "f1a2b3c4-d5e6-f7a8-b9c0-d1e2f3a4b5c6",
		"name": "Notch",
		"properties": [
			{
				"name": "qwer",
				"value": "asdf",
				"signature": "zxcv"
			}
		]
	}`
	var profile GameProfile
	if err := json.Unmarshal([]byte(data), &profile); err != nil {
		t.Fatal(err)
	}
	id, _ := core.ParseUUID("f1a2b3c4-d5e6-f7a8-b9c0-d1e2f3a4b5c6")
	want := GameProfile{
		UUID:       id,
		Name:       "Notch",
		Properties: []ProfileProperty{{Name: "qwer", Value: "asdf", Signature: stringPointer("zxcv")}},
	}
	if !reflect.DeepEqual(profile, want) {
		t.Fatalf("got %+v", profile)
	}
}

func TestGameProfileJSON(t *testing.T) {
	profile := GameProfile{UUID: core.OfflineUUID("Notch"), Name: "Notch"}
	encoded, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"id":"b50ad385-829d-3141-a216-7e7d7539ba7f","name":"Notch"}` {
		t.Fatalf("without properties: %s", encoded)
	}

	profile = profile.WithProperty(ProfileProperty{Name: "textures", Value: "v1"})
	profile = profile.WithProperty(ProfileProperty{Name: "other", Value: "o", Signature: stringPointer("s")})
	encoded, _ = json.Marshal(profile)
	want := `{"id":"b50ad385-829d-3141-a216-7e7d7539ba7f","name":"Notch","properties":[{"name":"textures","value":"v1"},{"name":"other","value":"o","signature":"s"}]}`
	if string(encoded) != want {
		t.Fatalf("with properties: %s", encoded)
	}
	var decoded GameProfile
	if err := json.Unmarshal(encoded, &decoded); err != nil || !reflect.DeepEqual(decoded, profile) {
		t.Fatalf("round trip: %+v, %v", decoded, err)
	}

	var empty GameProfile
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil || !empty.UUID.IsNil() || empty.Name != "" || empty.Properties != nil {
		t.Fatalf("empty object: %+v, %v", empty, err)
	}
	if err := json.Unmarshal([]byte(`{"id":null,"name":null}`), &empty); err != nil {
		t.Fatalf("null id and name are absent: %v", err)
	}

	var duplicated GameProfile
	if err := json.Unmarshal([]byte(`{"properties":[{"name":"a","value":"1"},{"name":"b","value":"2"},{"name":"a","value":"3"}]}`), &duplicated); err != nil {
		t.Fatal(err)
	}
	if len(duplicated.Properties) != 2 || duplicated.Properties[0].Value != "3" || duplicated.Properties[1].Name != "b" {
		t.Fatalf("a repeated property keeps its first place and last value: %+v", duplicated.Properties)
	}

	for _, bad := range []string{`{"properties":[{"name":"a"}]}`, `{"id":"nope"}`, `{"properties":null}`, `[]`} {
		if err := json.Unmarshal([]byte(bad), &duplicated); err == nil {
			t.Errorf("%s must fail", bad)
		}
	}
}

func TestGameProfileWire(t *testing.T) {
	profile := GameProfile{UUID: core.OfflineUUID("Notch"), Name: "Notch"}.
		WithProperty(ProfileProperty{Name: "textures", Value: "abc", Signature: stringPointer("sig")}).
		WithProperty(ProfileProperty{Name: "plain", Value: "x"})

	w := &buf.Writer{}
	WriteGameProfile(w, profile)
	if w.Err() != nil {
		t.Fatal(w.Err())
	}
	id := core.OfflineUUID("Notch")
	want := append([]byte{}, id[:]...)
	want = append(want, 5, 'N', 'o', 't', 'c', 'h', 2)
	want = append(want, 8, 't', 'e', 'x', 't', 'u', 'r', 'e', 's', 3, 'a', 'b', 'c', 1, 3, 's', 'i', 'g')
	want = append(want, 5, 'p', 'l', 'a', 'i', 'n', 1, 'x', 0)
	if string(w.B) != string(want) {
		t.Fatalf("wire\n got %v\nwant %v", w.B, want)
	}

	r := buf.NewReader(w.B)
	decoded := ReadGameProfile(r)
	if err := r.Done(); err != nil || !reflect.DeepEqual(decoded, profile) {
		t.Fatalf("round trip %+v, %v", decoded, err)
	}
}

func TestGameProfileWireLimits(t *testing.T) {
	encode := func(build func(w *buf.Writer)) *buf.Reader {
		w := &buf.Writer{}
		core.WriteUUID(w, core.UUID{})
		w.Text("Notch")
		build(w)
		return buf.NewReader(w.B)
	}

	tooMany := encode(func(w *buf.Writer) {
		w.Length(17)
		for range 17 {
			w.Text("k")
			w.Text("v")
			w.Bool(false)
		}
	})
	ReadGameProfile(tooMany)
	if tooMany.Err() == nil {
		t.Fatal("17 properties must fail")
	}

	longName := encode(func(w *buf.Writer) {
		w.Length(1)
		w.Text(strings.Repeat("k", 65))
		w.Text("v")
		w.Bool(false)
	})
	ReadGameProfile(longName)
	if longName.Err() == nil {
		t.Fatal("a property name over 16*4 bytes must fail")
	}

	longSignature := encode(func(w *buf.Writer) {
		w.Length(1)
		w.Text("k")
		w.Text("v")
		w.Bool(true)
		w.Text(strings.Repeat("s", 4097))
	})
	ReadGameProfile(longSignature)
	if longSignature.Err() == nil {
		t.Fatal("a signature over 1024*4 bytes must fail")
	}

	truncated := buf.NewReader(make([]byte, 10))
	ReadGameProfile(truncated)
	if truncated.Err() == nil {
		t.Fatal("a truncated profile must fail")
	}
}

func TestGameProfileTextures(t *testing.T) {
	payload := `{"timestamp":1700000000000,"profileId":"069a79f444e94726a5befca90e38aaf5","profileName":"Notch","signatureRequired":true,"textures":{"SKIN":{"url":"http://textures.minecraft.net/texture/abc","metadata":{"model":"slim"}},"CAPE":{"url":"http://textures.minecraft.net/texture/cape"}}}`
	profile := GameProfile{Name: "Notch"}.WithProperty(ProfileProperty{
		Name:      "textures",
		Value:     base64.StdEncoding.EncodeToString([]byte(payload)),
		Signature: stringPointer("c2ln"),
	})
	textures, found, err := profile.Textures()
	if err != nil || !found {
		t.Fatalf("found %v, %v", found, err)
	}
	if textures.ProfileName != "Notch" || !textures.SignatureRequired || textures.Textures["SKIN"].Metadata["model"] != "slim" ||
		textures.Textures["CAPE"].URL != "http://textures.minecraft.net/texture/cape" || textures.Timestamp != 1700000000000 {
		t.Fatalf("textures %+v", textures)
	}

	if _, found, _ := (GameProfile{}).Textures(); found {
		t.Fatal("no textures property")
	}
	broken := GameProfile{}.WithProperty(ProfileProperty{Name: "textures", Value: "!!"})
	if _, _, err := broken.Textures(); err == nil {
		t.Fatal("bad base64 must fail")
	}
	notJSON := GameProfile{}.WithProperty(ProfileProperty{Name: "textures", Value: base64.StdEncoding.EncodeToString([]byte("nope"))})
	if _, _, err := notJSON.Textures(); err == nil {
		t.Fatal("bad JSON must fail")
	}
}
