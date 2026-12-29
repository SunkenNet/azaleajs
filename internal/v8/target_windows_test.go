package v8

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The library is unpacked once and found again; half a library is replaced, and that of another build goes.
func TestTheLibraryIsKeptInTheCacheFolder(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LocalAppData", cache)
	pack := func(content string) *bytes.Reader {
		var packed bytes.Buffer
		writer := gzip.NewWriter(&packed)
		writer.Write([]byte(content))
		writer.Close()
		return bytes.NewReader(packed.Bytes())
	}
	place := func(content string) string {
		t.Helper()
		path, release, err := placeLibrary(pack(content))
		if err != nil {
			t.Fatal(err)
		}
		release()
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Fatalf("%q, %v at %s", got, err, path)
		}
		return path
	}
	first := place("one library")
	long := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(first, long, long); err != nil {
		t.Fatal(err)
	}
	if again := place("one library"); again != first {
		t.Fatalf("%s, then %s", first, again)
	}
	if info, _ := os.Stat(first); !info.ModTime().Equal(long) {
		t.Fatal("unpacked again")
	}
	if err := os.WriteFile(first, []byte("one lib"), 0o644); err != nil {
		t.Fatal(err)
	}
	place("one library")
	second := place("another library")
	if files, _ := filepath.Glob(filepath.Join(cache, "azaleajs", "*")); len(files) != 1 || files[0] != second {
		t.Fatalf("left: %v", files)
	}
}
