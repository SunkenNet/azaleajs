package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateDimensionTypes = flag.Bool("update-dimension-types", false, "rewrite "+dimensionTypesPath+" from the server jar")

func TestDimensionTypesAreUpToDate(t *testing.T) {
	jar := envOr("AZALEAJS_SERVER_JAR", homePath(".cache", "azaleajs", "server", "26.4.1", "server.jar"))
	if !exists(jar) {
		t.Skipf("no server jar at %s; set AZALEAJS_SERVER_JAR to check %s", jar, dimensionTypesPath)
	}
	types, err := readDimensionTypes(jar)
	if err != nil {
		t.Fatal(err)
	}
	w := newWriter()
	if err := genDimensionTypes(w, types); err != nil {
		t.Fatal(err)
	}
	data, err := w.format()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	if *updateDimensionTypes {
		if err := (file{path: dimensionTypesPath, data: data}).write(root); err != nil {
			t.Fatal(err)
		}
	}
	onDisk, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dimensionTypesPath)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(onDisk, data) {
		t.Fatalf("%s is out of date; run go test ./cmd/gen -run TestDimensionTypesAreUpToDate -update-dimension-types", dimensionTypesPath)
	}
}
