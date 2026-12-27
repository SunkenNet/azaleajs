//go:build v8

package v8

import _ "embed"

//go:embed library/linux_amd64.so.gz
var packed []byte

func init() { embedded = packed }
