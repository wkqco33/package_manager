//go:build !(linux || darwin || freebsd || netbsd || openbsd)

package pkg

import "os"

// archiveBytes returns the archive contents as a copy on platforms without a
// portable read-only file mapping.
func archiveBytes(file *os.File) ([]byte, func(), error) {
	data, err := readArchiveBytes(file)
	if err != nil {
		return nil, nil, err
	}
	return data, func() {}, nil
}
