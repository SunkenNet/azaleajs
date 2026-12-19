package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const blockTagsPath = "internal/entity/blocktags_gen.go"

const blockTagDir = "data/minecraft/tags/block/"

type blockTag struct {
	name   string
	blocks []int
}

// readBlockTags reads the vanilla block tags out of the server jar and
// resolves the tags they include, so each lists its blocks by id.
func readBlockTags(jar string, regs *registries) ([]blockTag, error) {
	server, err := openServerJar(jar)
	if err != nil {
		return nil, err
	}
	type rawTag struct {
		Values []json.RawMessage `json:"values"`
	}
	raw := map[string][]string{}
	for _, f := range server.File {
		name, ok := strings.CutPrefix(f.Name, blockTagDir)
		if !ok || !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := readZipFile(server, f.Name)
		if err != nil {
			return nil, err
		}
		var t rawTag
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		var values []string
		for _, v := range t.Values {
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				var entry struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(v, &entry); err != nil {
					return nil, fmt.Errorf("%s: %w", f.Name, err)
				}
				s = entry.ID
			}
			values = append(values, s)
		}
		raw[strings.TrimSuffix(name, ".json")] = values
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%s holds no block tags", jar)
	}
	blocks := regs.get("block")
	resolved := map[string][]int{}
	var resolve func(name string, seen []string) ([]int, error)
	resolve = func(name string, seen []string) ([]int, error) {
		if r, ok := resolved[name]; ok {
			return r, nil
		}
		if slices.Contains(seen, name) {
			return nil, fmt.Errorf("block tag %s includes itself", name)
		}
		values, ok := raw[name]
		if !ok {
			return nil, fmt.Errorf("unknown block tag %s", name)
		}
		var out []int
		for _, v := range values {
			if inner, ok := strings.CutPrefix(v, "#"); ok {
				ids, err := resolve(stripNamespace(inner), append(seen, name))
				if err != nil {
					return nil, err
				}
				out = append(out, ids...)
				continue
			}
			id, ok := blocks.index[stripNamespace(v)]
			if !ok {
				return nil, fmt.Errorf("block tag %s: unknown block %s", name, v)
			}
			out = append(out, id)
		}
		slices.Sort(out)
		out = slices.Compact(out)
		resolved[name] = out
		return out, nil
	}
	var tags []blockTag
	for name := range raw {
		ids, err := resolve(name, nil)
		if err != nil {
			return nil, err
		}
		tags = append(tags, blockTag{name: name, blocks: ids})
	}
	slices.SortFunc(tags, func(a, b blockTag) int { return strings.Compare(a.name, b.name) })
	return tags, nil
}

func openServerJar(jar string) (*zip.Reader, error) {
	bundler, err := zip.OpenReader(jar)
	if err != nil {
		return nil, err
	}
	defer bundler.Close()
	versions, err := readZipFile(&bundler.Reader, "META-INF/versions.list")
	if err != nil {
		return nil, fmt.Errorf("%s is not a bundler jar: %w", jar, err)
	}
	var serverPath string
	for line := range strings.Lines(string(versions)) {
		if fields := strings.Split(strings.TrimSpace(line), "\t"); len(fields) == 3 {
			serverPath = fields[2]
			break
		}
	}
	if serverPath == "" {
		return nil, fmt.Errorf("%s: META-INF/versions.list names no server jar", jar)
	}
	inner, err := readZipFile(&bundler.Reader, "META-INF/versions/"+serverPath)
	if err != nil {
		return nil, err
	}
	return zip.NewReader(bytes.NewReader(inner), int64(len(inner)))
}

func genBlockTags(w *writer, tags []blockTag, regs *registries) error {
	if len(regs.get("block").entries) > 1<<16 {
		return fmt.Errorf("block ids do not fit 16 bits")
	}
	names := make([]string, len(tags))
	starts := make([]uint32, 0, len(tags)+1)
	var members []uint16
	for i, t := range tags {
		names[i] = t.name
		starts = append(starts, uint32(len(members)))
		for _, b := range t.blocks {
			members = append(members, uint16(b))
		}
	}
	starts = append(starts, uint32(len(members)))
	w.p("package entity")
	w.p("")
	w.p("const vanillaBlockTagNames = %s", rawLines(names))
	w.p("")
	w.p("var vanillaBlockTagStarts = [...]uint32{")
	ints(w, starts, 16)
	w.p("}")
	w.p("")
	w.p("var vanillaBlockTagBlocks = [...]uint16{")
	ints(w, members, 16)
	w.p("}")
	return nil
}
