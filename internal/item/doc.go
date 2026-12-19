// Package item is a port of azalea-registry's item module: item stacks, their
// data components with each component's wire form, the component patch, the
// CRC32C checksums of components that container clicks carry (HashedStack),
// consume effects, resolvable profiles and the vanilla default components of
// every item.
//
// Wire functions follow azalea's AzBuf: ReadX and WriteX for each type, and
// enum discriminants keep azalea's numeric values. An enum read with an
// unknown discriminant takes its first variant, as azalea's derived readers
// do.
//
// Checksums follow azalea's codec (azalea-codec with ChecksumOps), which is
// what the Rust build sends; where that differs from vanilla's codec the
// server only resynchronises the slot.
//
// Default components come from the server's item reports through cmd/gen
// (defaults_gen.go) and are decoded on first use.
package item
