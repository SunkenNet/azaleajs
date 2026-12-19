package main

import (
	_ "embed"
	"fmt"
	"math"
	"strings"
)

//go:embed ExtractEntityData.java
var entityDataSource []byte

const entityAttributesPath = "internal/entity/attributes_gen.go"

type entityData struct {
	Attributes []struct {
		Name     string   `json:"name"`
		Default  float64  `json:"default"`
		Min      *float64 `json:"min"`
		Max      *float64 `json:"max"`
		Syncable bool     `json:"syncable"`
	} `json:"attributes"`
	Entities []struct {
		Name       string `json:"name"`
		Attributes []struct {
			Name string  `json:"name"`
			Base float64 `json:"base"`
		} `json:"attributes"`
	} `json:"entities"`
	Sleeping    entityDimension `json:"sleeping"`
	AvatarPoses []struct {
		Pose       string          `json:"pose"`
		Dimensions entityDimension `json:"dimensions"`
	} `json:"avatarPoses"`
}

type entityDimension struct {
	Width     float32 `json:"width"`
	Height    float32 `json:"height"`
	EyeHeight float32 `json:"eyeHeight"`
	Fixed     bool    `json:"fixed"`
}

// extractEntityData runs ExtractEntityData.java, since the reports do not
// hold attribute ranges, the default attributes of entity types or the pose
// dimensions.
func extractEntityData(cfg config) (*entityData, error) {
	return runExtractor[entityData](cfg, entityDataSource, "ExtractEntityData.java", "entitydata", "src-entitydata-", "entity data")
}

func genEntityAttributes(w *writer, d *entityData, regs *registries) error {
	attrs := regs.get("attribute")
	kinds := regs.get("entity_type")
	if attrs == nil || kinds == nil {
		return fmt.Errorf("the reports lack the attribute or entity_type registry")
	}
	if len(d.Attributes) != len(attrs.entries) {
		return fmt.Errorf("the jar has %d attributes, the reports %d", len(d.Attributes), len(attrs.entries))
	}
	if len(d.Entities) != len(kinds.entries) {
		return fmt.Errorf("the jar has %d entity types, the reports %d", len(d.Entities), len(kinds.entries))
	}
	poses := map[string]bool{}
	for _, p := range poseNames {
		poses[p] = true
	}
	w.p("package entity")
	w.p("")
	w.p("import (")
	for _, a := range d.Attributes {
		if a.Min == nil || a.Max == nil {
			w.p(`"math"`)
			w.p("")
			break
		}
	}
	w.p(`"azaleajs/internal/registry"`)
	w.p(")")
	w.p("")
	w.p("var attributeInfos = [registry.NumAttribute]attributeInfo{")
	for i, a := range d.Attributes {
		if stripNamespace(a.Name) != attrs.entries[i] {
			return fmt.Errorf("attribute %d is %s in the jar and %s in the reports", i, a.Name, attrs.entries[i])
		}
		lo, hi := math.Inf(-1), math.Inf(1)
		if a.Min != nil {
			lo = *a.Min
		}
		if a.Max != nil {
			hi = *a.Max
		}
		w.p("registry.%s%s: {%s, %s, %s, %t},", attrs.typeName, camel(attrs.entries[i]), f64Lit(a.Default), f64Lit(lo), f64Lit(hi), a.Syncable)
	}
	w.p("}")
	w.p("")
	if len(attrs.entries) > 64 {
		return fmt.Errorf("%d attributes do not fit a 64-bit set", len(attrs.entries))
	}
	w.p("var entityAttributeSets = [registry.NumEntityKind]attributeSet{")
	for i, e := range d.Entities {
		if stripNamespace(e.Name) != kinds.entries[i] {
			return fmt.Errorf("entity type %d is %s in the jar and %s in the reports", i, e.Name, kinds.entries[i])
		}
		if e.Attributes == nil {
			continue
		}
		var has uint64
		var bases []string
		for _, a := range e.Attributes {
			name := stripNamespace(a.Name)
			id, ok := attrs.index[name]
			if !ok {
				return fmt.Errorf("entity type %s: unknown attribute %s", e.Name, a.Name)
			}
			has |= 1 << id
			if a.Base != d.Attributes[id].Default {
				bases = append(bases, fmt.Sprintf("{registry.%s%s, %s}", attrs.typeName, camel(name), f64Lit(a.Base)))
			}
		}
		w.p("registry.%s%s: {%#x, []attributeBase{%s}},", kinds.typeName, camel(kinds.entries[i]), has, strings.Join(bases, ", "))
	}
	w.p("}")
	w.p("")
	w.p("var sleepingDimensions = %s", dimensionLit(d.Sleeping))
	w.p("")
	w.p("var avatarPoseDimensions = map[Pose]Dimensions{")
	for _, p := range d.AvatarPoses {
		if !poses[p.Pose] {
			return fmt.Errorf("avatar pose %s is not a pose the entity package knows", p.Pose)
		}
		w.p("Pose%s: %s,", camel(p.Pose), dimensionLit(p.Dimensions))
	}
	w.p("}")
	return nil
}

func dimensionLit(d entityDimension) string {
	return fmt.Sprintf("Dimensions{Width: %s, Height: %s, EyeHeight: %s, Fixed: %t}", f32(d.Width), f32(d.Height), f32(d.EyeHeight), d.Fixed)
}

func f64Lit(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "math.Inf(1)"
	case math.IsInf(v, -1):
		return "math.Inf(-1)"
	}
	return f64(v)
}

// poseNames is the order of entity.Pose, which follows the game's Pose enum.
var poseNames = []string{
	"standing", "fall_flying", "sleeping", "swimming", "spin_attack", "crouching", "long_jumping", "dying",
	"croaking", "using_tongue", "sitting", "roaring", "sniffing", "emerging", "digging", "sliding", "shooting",
	"inhaling",
}
