// Package world is the client's model of Minecraft worlds: chunks of
// paletted block states and biomes, heightmaps, the chunk storage that the
// bots in one world share, each bot's view-distance window into it, and the
// world's entity indexes. It ports azalea-world (azalea at protocol 777, Java
// Edition 26.3, MIT), with patch 0013's shared-world entity update counting.
//
// Palettes are sized as the 26.3 client sizes them (Strategy), which differs
// from azalea for linear block palettes (always 4 bits in memory and on the
// wire) and for global palettes (as many bits as the registry needs).
//
// Ownership: a World and its ChunkStorage are shared by the bots in it and
// are safe for concurrent use; each chunk has a read-write lock and the
// position map is sharded over read-write locks. A PartialWorld and its
// PartialChunkStorage belong to one bot's goroutine. Chunks are reference
// counted in place of azalea's Arc and Weak: a partial storage holds one
// reference per loaded slot and the shared storage forgets a chunk when the
// last one is released. Worlds counts the bots in each World the same way.
package world
