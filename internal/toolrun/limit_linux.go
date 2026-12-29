package toolrun

import (
	"syscall"
	"unsafe"
)

// limitMemory caps the address space of a running child, so that a file made to
// use a lot of memory ends its reader and not the server.
func limitMemory(pid int, limit uint64) error {
	l := syscall.Rlimit{Cur: limit, Max: limit}
	_, _, e := syscall.RawSyscall6(syscall.SYS_PRLIMIT64, uintptr(pid), syscall.RLIMIT_AS, uintptr(unsafe.Pointer(&l)), 0, 0, 0) //nolint:gosec // the documented way to pass a struct to a system call
	if e != 0 {
		return e
	}
	return nil
}
