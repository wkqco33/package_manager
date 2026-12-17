//go:build linux || darwin || freebsd || netbsd || openbsd

package pkg

import (
	"os"

	"golang.org/x/sys/unix"
)

// archiveBytes maps the archive read-only so a large signed download does not
// need a heap copy of the whole file. The returned release function unmaps it.
func archiveBytes(file *os.File) ([]byte, func(), error) {
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	size := info.Size()
	if size <= 0 || size > int64(int(^uint(0)>>1)) {
		data, readErr := readArchiveBytes(file)
		if readErr != nil {
			return nil, nil, readErr
		}
		return data, func() {}, nil
	}
	data, err := unix.Mmap(int(file.Fd()), 0, int(size), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		// Mapping can fail on filesystems that reject it; fall back to a copy.
		copied, readErr := readArchiveBytes(file)
		if readErr != nil {
			return nil, nil, readErr
		}
		return copied, func() {}, nil
	}
	return data, func() { _ = unix.Munmap(data) }, nil
}
