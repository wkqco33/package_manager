package archive

import (
	"strings"

	"github.com/wkqco33/package_manager/internal/pkg"
)

// NewArchiver returns the archiver matching the source filename.
func NewArchiver(filename, binName string) pkg.Archiver {
	lowerName := strings.ToLower(filename)
	if strings.HasSuffix(lowerName, ".zip") {
		return &ZipArchiver{}
	}
	if strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz") {
		return &TarArchiver{}
	}

	// Treat anything that is not an archive format as a single binary
	return &BinaryArchiver{BinName: binName}
}
