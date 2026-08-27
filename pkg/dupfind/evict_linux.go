package dupfind

import "syscall"

// adviceDontNeed is POSIX_FADV_DONTNEED (4): tell the kernel the pages will not
// be accessed again, so it may evict them from the page cache.
const adviceDontNeed = 4

// syscallPosixFadvise hints the kernel to drop cached pages for the open file
// descriptor fd. It calls fadvise64(2) directly (the stdlib syscall package on
// this Go version does not expose PosixFadvise). Best-effort: errors are
// ignored because fadvise may fail on some filesystems.
func syscallPosixFadvise(fd uintptr) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_FADVISE64, fd, 0, 0, adviceDontNeed, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
