package assets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"azaleajs/internal/block"
)

type RawVariantDesc struct {
	Model     string
	XRotation int32
	YRotation int32
	UVLock    bool
}

func (d *RawVariantDesc) UnmarshalJSON(data []byte) error {
	var raw struct {
		Model  *string `json:"model"`
		X      int32   `json:"x"`
		Y      int32   `json:"y"`
		UVLock bool    `json:"uvlock"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Model == nil {
		return missingField("model")
	}
	*d = RawVariantDesc{Model: *raw.Model, XRotation: raw.X, YRotation: raw.Y, UVLock: raw.UVLock}
	return nil
}

// RawVariant is one model description (a JSON object) or several (an array, of which only the first is drawn).
type RawVariant []RawVariantDesc

func (v *RawVariant) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var many []RawVariantDesc
		if err := json.Unmarshal(trimmed, &many); err != nil {
			return errors.New("data did not match any variant of untagged enum Variant")
		}
		*v = many
		return nil
	}
	var single RawVariantDesc
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return errors.New("data did not match any variant of untagged enum Variant")
	}
	*v = RawVariant{single}
	return nil
}

type NamedVariant struct {
	States  string
	Variant RawVariant
}

type CaseConditionKind uint8

const (
	CaseDirect CaseConditionKind = iota
	CaseOr
	CaseAnd
)

type CaseCondition struct {
	Kind  CaseConditionKind
	Cases []map[string]string
}

func (c *CaseCondition) UnmarshalJSON(data []byte) error {
	var direct map[string]string
	if err := json.Unmarshal(data, &direct); err == nil {
		*c = CaseCondition{Kind: CaseDirect, Cases: []map[string]string{direct}}
		return nil
	}
	var or struct {
		Or *[]map[string]string `json:"OR"`
	}
	if err := json.Unmarshal(data, &or); err == nil && or.Or != nil {
		*c = CaseCondition{Kind: CaseOr, Cases: *or.Or}
		return nil
	}
	var and struct {
		And *[]map[string]string `json:"AND"`
	}
	if err := json.Unmarshal(data, &and); err == nil && and.And != nil {
		*c = CaseCondition{Kind: CaseAnd, Cases: *and.And}
		return nil
	}
	return errors.New("data did not match any variant of untagged enum CaseCondition")
}

func (c *CaseCondition) Matches(state block.State) bool {
	switch c.Kind {
	case CaseOr:
		return slices.ContainsFunc(c.Cases, func(m map[string]string) bool { return matchesDirect(m, state) })
	case CaseAnd:
		return !slices.ContainsFunc(c.Cases, func(m map[string]string) bool { return !matchesDirect(m, state) })
	}
	return matchesDirect(c.Cases[0], state)
}

func StateProperty(state block.State, name string) (string, bool) {
	property, ok := block.PropertyOf(state.Block(), name)
	if !ok {
		return "", false
	}
	return state.ValueName(property)
}

func matchesDirect(m map[string]string, state block.State) bool {
	for name, expected := range m {
		actual, ok := StateProperty(state, name)
		if !ok || !slices.Contains(strings.Split(expected, "|"), actual) {
			return false
		}
	}
	return true
}

type MultipartCase struct {
	When  *CaseCondition `json:"when"`
	Apply RawVariant     `json:"apply"`
}

type BlockRenderState struct {
	IsMultipart bool
	Variants    []NamedVariant
	Multipart   []MultipartCase
}

func ParseBlockRenderState(data []byte) (BlockRenderState, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return BlockRenderState{}, err
	}
	if len(top) != 1 {
		return BlockRenderState{}, errors.New("expected an object with exactly one of `variants`, `multipart`")
	}
	if body, ok := top["multipart"]; ok {
		var cases []MultipartCase
		if err := json.Unmarshal(body, &cases); err != nil {
			return BlockRenderState{}, err
		}
		for _, c := range cases {
			if c.Apply == nil {
				return BlockRenderState{}, missingField("apply")
			}
		}
		return BlockRenderState{IsMultipart: true, Multipart: cases}, nil
	}
	body, ok := top["variants"]
	if !ok {
		for name := range top {
			return BlockRenderState{}, fmt.Errorf("unknown variant `%s`, expected `variants` or `multipart`", name)
		}
	}
	variants, err := orderedVariants(body)
	if err != nil {
		return BlockRenderState{}, err
	}
	return BlockRenderState{Variants: variants}, nil
}

// The variants are tried in file order, which a Go map would lose.
func orderedVariants(body []byte) ([]NamedVariant, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	open, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := open.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("invalid type: expected a map of variants")
	}
	var variants []NamedVariant
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		var variant RawVariant
		if err := decoder.Decode(&variant); err != nil {
			return nil, err
		}
		variants = append(variants, NamedVariant{States: key.(string), Variant: variant})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	return variants, nil
}
