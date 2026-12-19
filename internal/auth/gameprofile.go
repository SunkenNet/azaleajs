package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

type GameProfile struct {
	UUID       core.UUID
	Name       string
	Properties []ProfileProperty
}

type ProfileProperty struct {
	Name      string
	Value     string
	Signature *string
}

func (profile GameProfile) Property(name string) (ProfileProperty, bool) {
	for _, property := range profile.Properties {
		if property.Name == name {
			return property, true
		}
	}
	return ProfileProperty{}, false
}

// An existing property keeps its place, as in azalea's IndexMap.
func (profile GameProfile) WithProperty(property ProfileProperty) GameProfile {
	profile.Properties = setProperty(slices.Clone(profile.Properties), property)
	return profile
}

func setProperty(properties []ProfileProperty, property ProfileProperty) []ProfileProperty {
	for index := range properties {
		if properties[index].Name == property.Name {
			properties[index] = property
			return properties
		}
	}
	return append(properties, property)
}

type serializableGameProfile struct {
	ID         *core.UUID                         `json:"id,omitempty"`
	Name       *string                            `json:"name,omitempty"`
	Properties []serializableProfilePropertyValue `json:"properties,omitempty"`
}

type serializableProfilePropertyValue struct {
	Name      string  `json:"name"`
	Value     string  `json:"value"`
	Signature *string `json:"signature,omitempty"`
}

func (profile GameProfile) MarshalJSON() ([]byte, error) {
	id, name := profile.UUID, profile.Name
	serializable := serializableGameProfile{ID: &id, Name: &name}
	for _, property := range profile.Properties {
		serializable.Properties = append(serializable.Properties, serializableProfilePropertyValue(property))
	}
	return marshalCompact(serializable)
}

func (profile *GameProfile) UnmarshalJSON(data []byte) error {
	var serializable serializableGameProfile
	if err := decodeStrict(data, &serializable); err != nil {
		return err
	}
	decoded := GameProfile{}
	if serializable.ID != nil {
		decoded.UUID = *serializable.ID
	}
	if serializable.Name != nil {
		decoded.Name = *serializable.Name
	}
	for _, property := range serializable.Properties {
		decoded.Properties = setProperty(decoded.Properties, ProfileProperty(property))
	}
	*profile = decoded
	return nil
}

const (
	maxProfileProperties   = 16
	maxPropertyNameLength  = 16
	maxPropertyValueLength = 32767
	maxSignatureLength     = 1024
)

func ReadGameProfile(r *buf.Reader) GameProfile {
	return GameProfile{UUID: core.ReadUUID(r), Name: r.Text(), Properties: ReadGameProfileProperties(r)}
}

func WriteGameProfile(w *buf.Writer, profile GameProfile) {
	core.WriteUUID(w, profile.UUID)
	w.Text(profile.Name)
	WriteGameProfileProperties(w, profile.Properties)
}

func ReadGameProfileProperties(r *buf.Reader) []ProfileProperty {
	count := r.LimitedLength(maxProfileProperties)
	var properties []ProfileProperty
	for range count {
		name := r.LimitedText(maxPropertyNameLength)
		value := r.LimitedText(maxPropertyValueLength)
		signature := buf.Option(r, func(r *buf.Reader) string { return r.LimitedText(maxSignatureLength) })
		if r.Err() != nil {
			return nil
		}
		properties = setProperty(properties, ProfileProperty{Name: name, Value: value, Signature: signature})
	}
	return properties
}

func WriteGameProfileProperties(w *buf.Writer, properties []ProfileProperty) {
	w.Length(len(properties))
	for _, property := range properties {
		w.Text(property.Name)
		w.Text(property.Value)
		buf.WriteOption(w, property.Signature, (*buf.Writer).Text)
	}
}

type Textures struct {
	Timestamp         int64              `json:"timestamp"`
	ProfileID         string             `json:"profileId"`
	ProfileName       string             `json:"profileName"`
	SignatureRequired bool               `json:"signatureRequired,omitempty"`
	Textures          map[string]Texture `json:"textures"`
}

type Texture struct {
	URL      string            `json:"url"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

func (profile GameProfile) Textures() (textures Textures, found bool, err error) {
	property, found := profile.Property("textures")
	if !found {
		return Textures{}, false, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(property.Value)
	if err != nil {
		return Textures{}, true, fmt.Errorf("textures property is not base64: %w", err)
	}
	if err := json.Unmarshal(decoded, &textures); err != nil {
		return Textures{}, true, fmt.Errorf("textures property is not JSON: %w", err)
	}
	return textures, true, nil
}
