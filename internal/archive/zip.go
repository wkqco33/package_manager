package archive

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"

	"github.com/wkqco33/package_manager/internal/apperr"
)

// ZipArchiver implements pkg.Archiver for .zip archives.
type ZipArchiver struct{}

// Extract unpacks the .zip archive from r into destDir.
func (a *ZipArchiver) Extract(r io.Reader, destDir string) error {
	// zip.NewReader requires a ReaderAt, so a temporary file is used to reduce memory usage.
	tmpFile, err := os.CreateTemp("", "ppm-zip-*.tmp")
	if err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create temporary zip file")
	}
	defer func() {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
	}()

	size, err := io.Copy(tmpFile, r)
	if err != nil {
		return apperr.Wrap(apperr.CodeArchive, err, "failed to write zip to temporary file")
	}

	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to seek temporary zip file")
	}

	zr, err := zip.NewReader(tmpFile, size)
	if err != nil {
		return apperr.Wrap(apperr.CodeArchive, err, "failed to create zip reader")
	}

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create dest directory")
	}

	for _, f := range zr.File {
		target, err := archiveTargetPath(destDir, f.Name)
		if err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive path %q", f.Name)
		}
		if f.UncompressedSize64 > uint64(maxExtractedFileSize) {
			return apperr.New(apperr.CodeArchive, "archive member %q exceeds the maximum extracted file size", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := ensureNoSymlinkPath(destDir, target); err != nil {
				return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive directory %q", f.Name)
			}
			if err := os.MkdirAll(target, 0755); err != nil {
				return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create archive directory")
			}
			continue
		}

		if err := ensureNoSymlinkPath(destDir, target); err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive file %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create parent dir")
		}

		rc, err := f.Open()
		if err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "failed to open zip file member")
		}

		// Only permission bits are carried over: setuid/setgid/sticky bits from an
		// archive must not survive extraction. Symlink entries are written as plain
		// files (their target path is the content), so no link is ever created.
		perm := f.Mode().Perm()
		if perm == 0 {
			// Archives built without Unix mode bits would otherwise create an
			// unreadable file.
			perm = 0644
		}
		outFile, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
		if err != nil {
			rc.Close()
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create file")
		}

		n, copyErr := io.Copy(outFile, io.LimitReader(rc, maxExtractedFileSize+1))
		if copyErr != nil {
			outFile.Close()
			rc.Close()
			return apperr.Wrap(apperr.CodeFileSystem, copyErr, "failed to write file")
		}
		if n > maxExtractedFileSize {
			outFile.Close()
			rc.Close()
			return apperr.New(apperr.CodeArchive, "archive member %q exceeds the maximum extracted file size", f.Name)
		}

		outFile.Close()
		rc.Close()
	}

	return nil
}

// Link creates a symbolic link or copies the binary.
func (a *ZipArchiver) Link(extractedDir, binName, targetLinkPath string) error {
	return findAndLinkExecutable(extractedDir, binName, targetLinkPath)
}
