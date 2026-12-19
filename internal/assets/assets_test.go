package assets

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
)

func zipOf(t *testing.T, entries ...[2]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		file, err := writer.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func serverEntries() [][2]string {
	return [][2]string{
		{"version.json", `{"id":"26.3","name":"26.3"}`},
		{"data/minecraft/", ""},
		{"data/minecraft/recipe/stick.json", `{"type":"minecraft:crafting_shaped","pattern":["#","#"],"key":{"#":"#minecraft:planks"},"result":{"id":"minecraft:stick","count":4}}`},
		{"data/minecraft/loot_table/blocks/stone.json", `{"pools":[{"rolls":1.0,"bonus_rolls":0.0,"entries":[]}],"random_sequence":"x"}`},
		{"data/minecraft/worldgen/biome/plains.json", `{}`},
		{"data/minecraft/worldgen/biome/desert.json", `{}`},
		{"data/minecraft/worldgen/structure/village_plains.json", `{}`},
		{"data/minecraft/worldgen/noise/ignored.json", `{}`},
		{"data/minecraft/tags/item/planks.json", `{"values":["minecraft:oak_planks"]}`},
		{"assets/minecraft/lang/en_us.json", "{\"a\":\"\u00a7x \\u0001\",\"b\":\"<&>\"}"},
	}
}

const wantServerData = `{"format":1,"version":"26.3","files":{"recipe/stick":{"type":"minecraft:crafting_shaped","pattern":["#","#"],"key":{"#":"#minecraft:planks"},"result":{"id":"minecraft:stick","count":4}},"loot_table/blocks/stone":{"pools":[{"rolls":1.0,"bonus_rolls":0.0,"entries":[]}],"random_sequence":"x"},"tags/item/planks":{"values":["minecraft:oak_planks"]}},"biomes":["desert","plains"],"structures":["village_plains"],"lang":{"a":"` + "\u00a7x \\u0001" + `","b":"<&>"}}`

func TestExtractServerDataFromAPlainJar(t *testing.T) {
	data, err := ExtractServerData(zipOf(t, serverEntries()...))
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonv.Marshal(data); got != wantServerData {
		t.Fatalf("got\n%s\nwant\n%s", got, wantServerData)
	}
}

func TestExtractServerDataFromABundlerJar(t *testing.T) {
	inner := zipOf(t, serverEntries()...)
	outer := zipOf(t,
		[2]string{"META-INF/versions.list", "abc\t26.3\t26.3/server-26.3.jar\r\n"},
		[2]string{"META-INF/versions/26.3/server-26.3.jar", string(inner)},
	)
	data, err := ExtractServerData(outer)
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonv.Marshal(data); got != wantServerData {
		t.Fatalf("got\n%s", got)
	}
	missing := zipOf(t, [2]string{"META-INF/versions.list", "abc\t26.3\t26.3/gone.jar\n"})
	if _, err := ExtractServerData(missing); err == nil ||
		err.Error() != "the bundler jar has no META-INF/versions/26.3/gone.jar: specified file not found in archive" {
		t.Fatalf("got %v", err)
	}
}

func TestExtractServerDataNeedsRecipes(t *testing.T) {
	_, err := ExtractServerData(zipOf(t, [2]string{"version.json", `{"id":"x"}`}))
	if err == nil || err.Error() != "the server jar has no data/minecraft/recipe entries" {
		t.Fatalf("got %v", err)
	}
}

func TestFetchServerDataUsesTheCachedJarOnce(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AZALEAJS_CACHE", cache)
	jarPath := ServerJarPath("26.3")
	if want := filepath.Join(cache, "server", "26.3", "server.jar"); jarPath != want {
		t.Fatalf("jar path %s, want %s", jarPath, want)
	}
	if err := os.MkdirAll(filepath.Dir(jarPath), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jarPath, zipOf(t, serverEntries()...), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(jarPath), ".complete"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	file, err := FetchServerData("26.3", dest)
	if err != nil {
		t.Fatal(err)
	}
	if file != filepath.Join(dest, "26.3", "server-data.json") {
		t.Fatalf("file %s", file)
	}
	written, err := os.ReadFile(file)
	if err != nil || string(written) != wantServerData {
		t.Fatalf("%v: %s", err, written)
	}
	if err := os.Remove(jarPath); err != nil {
		t.Fatal(err)
	}
	if again, err := FetchServerData("26.3", dest); err != nil || again != file {
		t.Fatalf("a current file is not built again: %v", err)
	}
	if err := os.WriteFile(file, []byte(`{"format":0,"files":{}}`), 0o666); err != nil {
		t.Fatal(err)
	}
	if isCurrent(file) {
		t.Fatal("an old format is not current")
	}
}

func TestPathsAndNames(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/xdg")
	if got := CacheDir(); got != filepath.Join("/xdg", "azaleajs") && !strings.HasSuffix(got, "azaleajs") {
		t.Fatalf("cache dir %s", got)
	}
	if got := joinPath("a/", "b", "c"); got != "a/b"+string(filepath.Separator)+"c" {
		t.Fatalf("join %s", got)
	}
	if got := joinPath("./a", "b"); got != "./a"+string(filepath.Separator)+"b" {
		t.Fatalf("join keeps the path as given: %s", got)
	}
	for name, want := range map[string]string{
		"assets/minecraft/x.json":     "assets/minecraft/x.json",
		"assets/./minecraft//x.json":  "assets/minecraft/x.json",
		"assets/a/../minecraft/x.png": "assets/minecraft/x.png",
	} {
		if got, ok := enclosedName(name); !ok || got != want {
			t.Fatalf("%s: %s %v", name, got, ok)
		}
	}
	for _, name := range []string{"/etc/passwd", "../x", "a/../../x"} {
		if _, ok := enclosedName(name); ok {
			t.Fatalf("%s is not enclosed", name)
		}
	}
}

func TestExtractAssets(t *testing.T) {
	jar := zipOf(t,
		[2]string{"assets/minecraft/models/block/stone.json", `{"parent":"block/cube_all"}`},
		[2]string{"assets/minecraft/", ""},
		[2]string{"assets/realms/x.json", `{}`},
		[2]string{"assets/minecraft_extra/x.json", `{}`},
		[2]string{"../assets/minecraft/evil.json", `{}`},
		[2]string{"data/minecraft/recipe/stick.json", `{}`},
	)
	out := filepath.Join(t.TempDir(), "out")
	count, err := extractAssets(jar, out)
	if err != nil || count != 1 {
		t.Fatalf("%d %v", count, err)
	}
	if !isFile(filepath.Join(out, "minecraft", "models", "block", "stone.json")) {
		t.Fatal("not extracted")
	}
	if _, err := extractAssets(zipOf(t, [2]string{"a.txt", ""}), out); err == nil ||
		err.Error() != "the client jar has no assets/minecraft entries" {
		t.Fatalf("got %v", err)
	}
}

func TestIOErrorReadsAsRust(t *testing.T) {
	_, err := os.ReadFile(filepath.Join(t.TempDir(), "missing"))
	got := IOError(err).Error()
	if !strings.HasSuffix(got, "(os error 2)") || strings.Contains(got, "missing") {
		t.Fatalf("got %s", got)
	}
}
