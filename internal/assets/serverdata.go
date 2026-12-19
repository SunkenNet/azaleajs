package assets

import (
	"archive/zip"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"azaleajs/internal/js/jsonv"
)

// ServerDataFormat is bumped when the file's layout changes, so that an old file is built again.
const ServerDataFormat uint64 = 1

var keptFolders = []string{
	"recipe/", "loot_table/", "tags/", "advancement/", "predicate/", "villager_trade/", "trade_set/",
}

type idFolder struct {
	prefix string
	key    string
}

var idFolders = []idFolder{{"worldgen/biome/", "biomes"}, {"worldgen/structure/", "structures"}}

func DefaultDataRoot() string {
	return joinPath(CacheDir(), "data")
}

func ServerDataFile(dest, mcVersion string) string {
	return joinPath(dest, mcVersion, "server-data.json")
}

// ServerJarPath is where the server jar of mcVersion is cached: the folder scripts/server.sh uses ($AZALEAJS_CACHE,
// else ~/.cache/azaleajs), so that a test server's jar is not downloaded twice.
func ServerJarPath(mcVersion string) string {
	base := CacheDir()
	if cache, ok := os.LookupEnv("AZALEAJS_CACHE"); ok && filepath.IsAbs(cache) {
		base = cache
	}
	return joinPath(base, "server", mcVersion, "server.jar")
}

func ServerJar(mcVersion string) ([]byte, error) {
	jarPath := ServerJarPath(mcVersion)
	folder := filepath.Dir(jarPath)
	// server.sh writes .complete once its download is whole; a jar without it may be half written
	if isFile(jarPath) && isFile(joinPath(folder, ".complete")) {
		jar, err := os.ReadFile(jarPath)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", jarPath, IOError(err))
		}
		return jar, nil
	}
	url, sum, err := DownloadInfo(mcVersion, "server")
	if err != nil {
		return nil, err
	}
	slog.Info(fmt.Sprintf("downloading the %s server jar from %s", mcVersion, url))
	jar, err := DownloadChecked(url, sum)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return nil, fmt.Errorf("creating %s: %w", folder, IOError(err))
	}
	partial := joinPath(folder, fmt.Sprintf("server.jar.%d.part", os.Getpid()))
	if err := os.WriteFile(partial, jar, 0o666); err != nil {
		return nil, IOError(err)
	}
	if err := os.Rename(partial, jarPath); err != nil {
		return nil, IOError(err)
	}
	if err := os.WriteFile(joinPath(folder, ".complete"), nil, 0o666); err != nil {
		return nil, IOError(err)
	}
	return jar, nil
}

func FetchServerData(mcVersion, dest string) (string, error) {
	file := ServerDataFile(dest, mcVersion)
	if isCurrent(file) {
		return file, nil
	}
	jar, err := ServerJar(mcVersion)
	if err != nil {
		return "", err
	}
	data, err := ExtractServerData(jar)
	if err != nil {
		return "", err
	}
	folder := filepath.Dir(file)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return "", fmt.Errorf("creating %s: %w", folder, IOError(err))
	}
	// written whole and renamed, one name per process, so that a crash or a second run never leaves a file that
	// looks complete
	partial := joinPath(folder, fmt.Sprintf(".server-data.json.%d.partial", os.Getpid()))
	if err := os.WriteFile(partial, []byte(jsonv.Marshal(data)), 0o666); err != nil {
		return "", IOError(err)
	}
	if err := os.Rename(partial, file); err != nil {
		return "", IOError(err)
	}
	slog.Info(fmt.Sprintf("wrote the %s game data to %s", mcVersion, file))
	return file, nil
}

func isCurrent(file string) bool {
	opened, err := os.Open(file)
	if err != nil {
		return false
	}
	defer opened.Close()
	head := make([]byte, 64)
	read, _ := opened.Read(head)
	return strings.HasPrefix(string(head[:read]), fmt.Sprintf(`{"format":%d,`, ServerDataFormat))
}

func ExtractServerData(jar []byte) (jsonv.Value, error) {
	inner, err := innerServerJar(jar)
	if err != nil {
		return nil, err
	}
	if inner != nil {
		jar = inner
	}
	archive, err := openZip(jar)
	if err != nil {
		return nil, fmt.Errorf("opening the server jar: %w", err)
	}
	files := jsonv.NewObject()
	ids := make([][]string, len(idFolders))
	var lang, version jsonv.Value
	hasRecipe := false
	for _, entry := range archive.File {
		if isDirEntry(entry.Name) {
			continue
		}
		name := entry.Name
		switch name {
		case "version.json":
			parsed, err := readJSON(entry, name)
			if err != nil {
				return nil, err
			}
			version = jsonv.Get(parsed, "id")
			continue
		case "assets/minecraft/lang/en_us.json":
			if lang, err = readJSON(entry, name); err != nil {
				return nil, err
			}
			continue
		}
		rest, ok := strings.CutPrefix(name, "data/minecraft/")
		if !ok {
			continue
		}
		dataPath, ok := strings.CutSuffix(rest, ".json")
		if !ok {
			continue
		}
		if index := slices.IndexFunc(idFolders, func(folder idFolder) bool {
			return strings.HasPrefix(dataPath, folder.prefix)
		}); index >= 0 {
			ids[index] = append(ids[index], dataPath[len(idFolders[index].prefix):])
			continue
		}
		if !slices.ContainsFunc(keptFolders, func(prefix string) bool { return strings.HasPrefix(dataPath, prefix) }) {
			continue
		}
		parsed, err := readJSON(entry, name)
		if err != nil {
			return nil, err
		}
		files.Set(dataPath, parsed)
		hasRecipe = hasRecipe || strings.HasPrefix(dataPath, "recipe/")
	}
	if !hasRecipe {
		return nil, errors.New("the server jar has no data/minecraft/recipe entries")
	}
	// format first: isCurrent reads it from the file's first bytes
	out := jsonv.Obj("format", jsonv.Uint(ServerDataFormat), "version", version, "files", files)
	for index, folder := range idFolders {
		list := ids[index]
		slices.Sort(list)
		out.Set(folder.key, jsonv.From(list))
	}
	out.Set("lang", lang)
	return out, nil
}

func innerServerJar(jar []byte) ([]byte, error) {
	archive, err := openZip(jar)
	if err != nil {
		return nil, fmt.Errorf("opening the server jar: %w", err)
	}
	list := findEntry(archive.File, "META-INF/versions.list")
	if list == nil {
		return nil, nil
	}
	text, err := readEntry(list)
	if err != nil {
		return nil, err
	}
	listed := ""
	for line := range strings.SplitSeq(string(text), "\n") {
		// <sha256>\t<id>\t<path under META-INF/versions/>
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(fields) >= 3 {
			listed = "META-INF/versions/" + fields[2]
			break
		}
	}
	if listed == "" {
		return nil, nil
	}
	entry := findEntry(archive.File, listed)
	if entry == nil {
		return nil, fmt.Errorf("the bundler jar has no %s: specified file not found in archive", listed)
	}
	return readEntry(entry)
}

func findEntry(files []*zip.File, name string) *zip.File {
	var found *zip.File
	for _, file := range files {
		if file.Name == name {
			found = file
		}
	}
	return found
}

func readJSON(entry *zip.File, name string) (jsonv.Value, error) {
	data, err := readEntry(entry)
	if err != nil {
		return nil, err
	}
	value, err := jsonv.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", name, err)
	}
	return value, nil
}
