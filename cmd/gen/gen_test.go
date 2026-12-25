package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func homePath(parts ...string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(append([]string{home}, parts...)...)
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return path != "" && err == nil
}

func testConfig(t *testing.T) config {
	t.Helper()
	cfg := config{
		reports: envOr("AZALEAJS_REPORTS", homePath(".cache", "azaleajs", "reports", "26.4.1", "reports")),
		jar:     envOr("AZALEAJS_SERVER_JAR", homePath(".cache", "azaleajs", "server", "26.4.1", "server.jar")),
		java:    os.Getenv("AZALEAJS_JAVA"),
		log:     t.Logf,
	}
	if !exists(filepath.Join(cfg.reports, "blocks.json")) {
		t.Skipf("no data reports at %s; set AZALEAJS_REPORTS to a 26.4.1 reports directory to check the generated files", cfg.reports)
	}
	if cfg.java == "" {
		if jdk := homePath(".jdks", "temurin-25", "bin", "java"); exists(jdk) {
			cfg.java = jdk
		}
	}
	if cfg.java == "" {
		if _, err := findJava(""); err != nil {
			t.Logf("no java found; checking only the report-derived files")
			cfg.jar = ""
		}
	}
	if cfg.jar != "" && !exists(cfg.jar) {
		t.Logf("no server jar at %s; checking only the report-derived files (set AZALEAJS_SERVER_JAR)", cfg.jar)
		cfg.jar = ""
	}
	return cfg
}

func TestGeneratedFilesAreUpToDate(t *testing.T) {
	cfg := testConfig(t)
	first, err := generate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := generate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatalf("two runs wrote %d and %d files", len(first), len(second))
	}
	for i, f := range first {
		if f.path != second[i].path || !bytes.Equal(f.data, second[i].data) {
			t.Errorf("%s differs between two runs", f.path)
		}
		if !bytes.HasPrefix(f.data, []byte(header)) {
			t.Errorf("%s lacks the generated-code header", f.path)
		}
		onDisk, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(f.path)))
		if err != nil {
			t.Errorf("%s: %v", f.path, err)
			continue
		}
		if !bytes.Equal(onDisk, f.data) {
			t.Errorf("%s is stale: run go run ./cmd/gen -reports %s -jar %s", f.path, cfg.reports, cfg.jar)
		}
	}
}

func TestCamel(t *testing.T) {
	for in, want := range map[string]string{
		"music_disc.11":     "MusicDisc11",
		"debug/chunk_value": "DebugChunkValue",
		"brigadier:bool":    "BrigadierBool",
		"stone":             "Stone",
	} {
		if got := camel(in); got != want {
			t.Errorf("camel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRuns(t *testing.T) {
	got := runs([]int{3, 3, 3, 1, 2, 2})
	want := []int{3, 3, 1, 1, 2, 2}
	if !slices.Equal(got, want) {
		t.Errorf("runs = %v, want %v", got, want)
	}
}
