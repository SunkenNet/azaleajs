// Package assets fetches the vanilla game files azaleajs needs, as the Rust crate azaleajs-assets does: the client
// jar's assets/minecraft tree (Fetch, extracted under <dest>/<version>/), and the server jar's game data (recipes,
// loot tables, tags, advancements, villager trades, biome and structure ids and the English names), written once per
// version to <dest>/<version>/server-data.json by FetchServerData. Downloads come from Mojang's version manifest and
// are sha1-checked; the server jar is shared with the cache scripts/server.sh keeps (~/.cache/azaleajs/server). The
// files, their paths and their JSON are byte for byte those of the Rust build, so either build reads the other's
// cache.
package assets
