// Package bundled is this folder, the bundled scripts, compiled into the binary.
package bundled

import "embed"

// FS is js/: `azaleajs/runtime.js`, `archetypes/miner.js`, ...
//
//go:embed all:archetypes all:azaleajs all:classes all:examples all:goals all:reactions all:scenarios all:types
var FS embed.FS
