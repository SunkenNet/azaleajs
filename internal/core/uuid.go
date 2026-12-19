package core

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"azaleajs/internal/buf"
)

type UUID [16]byte

func (id UUID) String() string {
	var out [36]byte
	hex.Encode(out[0:8], id[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], id[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], id[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], id[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], id[10:16])
	return string(out[:])
}

func (id UUID) Simple() string { return hex.EncodeToString(id[:]) }

func (id UUID) IsNil() bool { return id == UUID{} }

func ParseUUID(text string) (UUID, error) {
	trimmed := text
	switch {
	case len(trimmed) == 45 && strings.EqualFold(trimmed[:9], "urn:uuid:"):
		trimmed = trimmed[9:]
	case len(trimmed) == 38 && trimmed[0] == '{' && trimmed[37] == '}':
		trimmed = trimmed[1:37]
	}
	var digits string
	switch len(trimmed) {
	case 32:
		digits = trimmed
	case 36:
		if trimmed[8] != '-' || trimmed[13] != '-' || trimmed[18] != '-' || trimmed[23] != '-' {
			return UUID{}, fmt.Errorf("invalid UUID %q: misplaced hyphens", text)
		}
		digits = trimmed[0:8] + trimmed[9:13] + trimmed[14:18] + trimmed[19:23] + trimmed[24:36]
	default:
		return UUID{}, fmt.Errorf("invalid UUID %q: wrong length", text)
	}
	var id UUID
	if _, err := hex.Decode(id[:], []byte(digits)); err != nil {
		return UUID{}, fmt.Errorf("invalid UUID %q: %w", text, err)
	}
	return id, nil
}

func (id UUID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

func (id *UUID) UnmarshalText(text []byte) error {
	parsed, err := ParseUUID(string(text))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}

func (id UUID) MarshalJSON() ([]byte, error) { return json.Marshal(id.String()) }

func (id *UUID) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("invalid UUID: %w", err)
	}
	return id.UnmarshalText([]byte(text))
}

// OfflineUUID is the UUID an offline-mode server gives a player: a version 3
// UUID of "OfflinePlayer:" + name.
func OfflineUUID(name string) UUID {
	id := UUID(md5.Sum([]byte("OfflinePlayer:" + name)))
	id[6] = id[6]&0x0f | 0x30
	id[8] = id[8]&0x3f | 0x80
	return id
}

func ReadUUID(r *buf.Reader) UUID {
	var id UUID
	copy(id[:], r.Bytes(16))
	return id
}

func WriteUUID(w *buf.Writer, id UUID) { w.Raw(id[:]) }
