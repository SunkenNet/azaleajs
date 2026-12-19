// Package core ports azalea-core: positions and their packed wire forms,
// directions and axes, bounding boxes and the ray clipping azalea-physics
// uses, game modes, difficulty, bit sets, identifiers, colors, compact
// rotation and delta encodings (LpVec3, PositionDelta8), and the small value
// types packets carry (Filterable, CustomSound, SoundSource, objectives,
// attribute modifier operations). It also holds the UUID shared by auth,
// crypto and the protocol.
//
// Every wire type T has ReadT and WriteT over a buf.Reader and buf.Writer, and
// ReadTVar and WriteTVar where azalea encodes it as a VarInt with #[var].
// Enums that azalea writes as a VarInt discriminant keep its numeric values
// and, like azalea's derive, read an unknown discriminant as the first
// variant.
//
// azalea hashes ChunkPos, ChunkBlockPos, ChunkSectionBlockPos and, with patch
// 0001, ChunkSectionPos. In Go every position is a comparable struct and is
// used as a map key directly; Pack gives the integer azalea hashes for the
// types that have one.
package core
