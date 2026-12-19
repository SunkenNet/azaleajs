//go:build !linux

package osthread

// Elsewhere the Rust build reads no thread's CPU time (it reads /proc), so a thread is locked but not named or listed.
func currentID() int { return 0 }

func setName(string) {}
