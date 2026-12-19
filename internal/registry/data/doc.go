// Package data holds the registries the server sends during configuration:
// the typed ids of every data-driven registry, the RegistryHolder that tracks
// what the server sent, and the element types azalea decodes from their NBT.
//
// Dimension types and enchantments decode into typed elements, world clocks
// into nothing, and every other registry keeps its entries as NBT. A
// dimension type the server sends without data takes vanilla's, from the
// 26.3 server jar.
package data
