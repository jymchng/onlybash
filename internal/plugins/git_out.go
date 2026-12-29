package plugins

import (
	"bytes"
	"errors"
)

// maxGitOut bounds what git prints: a list of the files of a repository, and
// what its server says.
const maxGitOut = 64 << 20

type gitOut struct{ bytes.Buffer }

func (o *gitOut) Write(p []byte) (int, error) {
	if o.Len()+len(p) > maxGitOut {
		return 0, errors.New("git printed more than 64 MB")
	}
	return o.Buffer.Write(p)
}
