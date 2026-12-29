package update

import (
	"archive/zip"
	"bytes"
	"io"
	"path/filepath"
)

const archiveExt = "zip"

// unpack returns the binary in a release archive.
func unpack(archive []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == "onlybash.exe" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer func() { _ = rc.Close() }()
			return readProgram(rc)
		}
	}
	return nil, errNoBinary
}
