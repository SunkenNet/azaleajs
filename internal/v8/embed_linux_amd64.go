package v8

import "embed"

//go:embed all:library/linux_amd64
var library embed.FS

func init() { embedded = library }
