//go:build !linux

package toolrun

// limitMemory does nothing here: only the Linux image serves untrusted files.
func limitMemory(int, uint64) error { return nil }
