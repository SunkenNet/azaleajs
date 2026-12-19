// Command gen writes the generated tables of internal/protocol/packetid,
// internal/registry and internal/block from the vanilla server's data reports
// and, with -jar, from data that only the server jar holds (block behaviour,
// shapes and entity metadata), extracted by running Extract.java on a JDK.
//
//	go run ./cmd/gen -reports <dir> [-jar <server.jar>] [-java <java>] [-cache <dir>] [-out <module root>]
package main

import (
	"flag"
	"fmt"
	"os"
)

type config struct {
	reports string
	jar     string
	java    string
	cache   string
	out     string
	log     func(format string, args ...any)
}

func main() {
	var cfg config
	flag.StringVar(&cfg.reports, "reports", "", "directory of the server's data reports (packets.json, registries.json, blocks.json)")
	flag.StringVar(&cfg.jar, "jar", "", "the vanilla server jar (bundler); without it the jar-derived files are left as they are")
	flag.StringVar(&cfg.java, "java", "", "java executable, JDK 25 or later (default $JAVA_HOME/bin/java, then java on PATH)")
	flag.StringVar(&cfg.cache, "cache", "", "directory for the unpacked jar and extracted data (default <user cache>/azaleajs/gen)")
	flag.StringVar(&cfg.out, "out", ".", "root of the Go module to write into")
	flag.Parse()
	if cfg.reports == "" {
		fmt.Fprintln(os.Stderr, "gen: -reports is required")
		flag.Usage()
		os.Exit(2)
	}
	cfg.log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "gen: "+format+"\n", args...) }
	files, err := generate(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	for _, f := range files {
		if err := f.write(cfg.out); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
		cfg.log("wrote %s (%d bytes)", f.path, len(f.data))
	}
}

type generator struct {
	path string
	gen  func(*writer) error
}

func generate(cfg config) ([]file, error) {
	rep, err := loadReports(cfg.reports)
	if err != nil {
		return nil, err
	}
	reg, err := buildRegistries(rep.registries)
	if err != nil {
		return nil, err
	}
	blk, err := buildBlocks(rep.blocks, reg)
	if err != nil {
		return nil, err
	}
	defaults, err := readDefaultComponents(cfg.reports, reg)
	if err != nil {
		return nil, err
	}
	gens := []generator{
		{packetIDPath, func(w *writer) error { return genPacketIDs(w, rep.packets) }},
		{registryPath, func(w *writer) error { return genRegistries(w, reg) }},
		{blocksPath, func(w *writer) error { return genBlocks(w, blk) }},
		{defaultComponentsPath, func(w *writer) error { return genDefaultComponents(w, defaults, reg) }},
	}
	if cfg.jar != "" {
		jarGens, err := jarGenerators(cfg, reg, blk)
		if err != nil {
			return nil, err
		}
		gens = append(gens, jarGens...)
	}
	files := make([]file, len(gens))
	for i, g := range gens {
		w := newWriter()
		if err := g.gen(w); err != nil {
			return nil, fmt.Errorf("%s: %w", g.path, err)
		}
		data, err := w.format()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g.path, err)
		}
		files[i] = file{path: g.path, data: data}
	}
	return files, nil
}

// jarGenerators are the files made from data that only the server jar holds.
func jarGenerators(cfg config, reg *registries, blk *blocks) ([]generator, error) {
	ext, err := extractJar(cfg)
	if err != nil {
		return nil, err
	}
	if err := checkExtract(ext, reg, blk); err != nil {
		return nil, err
	}
	entityData, err := extractEntityData(cfg)
	if err != nil {
		return nil, err
	}
	tags, err := readBlockTags(cfg.jar, reg)
	if err != nil {
		return nil, err
	}
	dims, err := readDimensionTypes(cfg.jar)
	if err != nil {
		return nil, err
	}
	return []generator{
		{behaviorPath, func(w *writer) error { return genBehavior(w, ext, blk) }},
		{entitiesPath, func(w *writer) error { return genEntities(w, ext, reg) }},
		{entityMetadataPath, func(w *writer) error { return genEntityMetadata(w, ext, reg) }},
		{entityAttributesPath, func(w *writer) error { return genEntityAttributes(w, entityData, reg) }},
		{blockTagsPath, func(w *writer) error { return genBlockTags(w, tags, reg) }},
		{dimensionTypesPath, func(w *writer) error { return genDimensionTypes(w, dims) }},
	}, nil
}
