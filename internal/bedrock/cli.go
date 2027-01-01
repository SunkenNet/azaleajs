package bedrock

import (
	"flag"
	"fmt"
	"log"
	"net/netip"
	"strings"
)

func Main() {
	addr := flag.String("address", "", "loopback BDS address")
	name := flag.String("name", "", "offline username")
	path := flag.String("endpoint", "", "private endpoint filename")
	trace := flag.String("replay", "", "render camera traces from this folder")
	movie := flag.String("movie", "", "render every tick of a movie trace")
	packs := flag.String("packs", "", "comma-separated resource pack folders, top of the stack first")
	assets := flag.String("assets", "", "folder or zip with the game's own resource pack, below the others")
	size := flag.String("size", "320x180", "movie frame size")
	flag.Parse()
	if err := fit(); err != nil {
		log.Fatal(err)
	}
	vanilla, err := openVanilla(*assets)
	if err != nil {
		log.Fatal(err)
	}
	switch {
	case *movie != "":
		var w, h int
		if _, err = fmt.Sscanf(*size, "%dx%d", &w, &h); err == nil {
			err = replayMovie(*movie, vanilla, strings.Split(*packs, ","), w, h)
		}
	case *trace != "":
		err = replay(*trace)
	default:
		if a, perr := netip.ParseAddrPort(*addr); perr != nil || !a.Addr().IsLoopback() || a.Port() == 0 || *path == "" {
			log.Fatal("expected a loopback address and private endpoint")
		}
		err = serve(*addr, *name, *path, vanilla)
	}
	if err != nil {
		log.Fatal(err)
	}
}
