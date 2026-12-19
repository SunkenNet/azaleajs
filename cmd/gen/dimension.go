package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

const dimensionTypesPath = "internal/registry/data/dimension_types_gen.go"

const dimensionTypeDir = "data/minecraft/dimension_type/"

type dimensionType struct {
	name string
	json []byte
}

// readDimensionTypes reads the vanilla dimension types out of the server jar
// that the bundler jar holds, as compact JSON sorted by name.
func readDimensionTypes(jar string) ([]dimensionType, error) {
	server, err := openServerJar(jar)
	if err != nil {
		return nil, err
	}
	var out []dimensionType
	for _, f := range server.File {
		name, ok := strings.CutPrefix(f.Name, dimensionTypeDir)
		if !ok || strings.Contains(name, "/") || path.Ext(name) != ".json" {
			continue
		}
		data, err := readZipFile(server, f.Name)
		if err != nil {
			return nil, err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, data); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		out = append(out, dimensionType{name: strings.TrimSuffix(name, ".json"), json: compact.Bytes()})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s holds no %s*.json", jar, dimensionTypeDir)
	}
	slices.SortFunc(out, func(a, b dimensionType) int { return strings.Compare(a.name, b.name) })
	return out, nil
}

func readZipFile(zr *zip.Reader, name string) ([]byte, error) {
	f, err := zr.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func genDimensionTypes(w *writer, types []dimensionType) error {
	w.p("package data")
	w.p("")
	w.p("// vanillaDimensionTypes is data/minecraft/dimension_type/*.json from the")
	w.p("// vanilla server jar.")
	w.p("var vanillaDimensionTypes = map[string]string{")
	for _, t := range types {
		w.p("\t%s: %s,", strconv.Quote(t.name), strconv.Quote(string(t.json)))
	}
	w.p("}")
	return nil
}
