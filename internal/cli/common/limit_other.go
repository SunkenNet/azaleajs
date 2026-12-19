//go:build !unix

package common

func RaiseFileLimit() {}

func FileLimit() (uint64, bool) { return 0, false }
