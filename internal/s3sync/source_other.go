//go:build !windows

package s3sync

import (
	"errors"
	"io/fs"
	"os"
)

func desktopPath() (string, error) {
	return "", errors.New("set --source when running outside Windows")
}

func skipSource(_ *os.Root, _ string, entry fs.DirEntry) (bool, error) {
	return !entry.IsDir() && !entry.Type().IsRegular(), nil
}

func openSource(root *os.Root, path string) (*os.File, error) {
	return root.Open(path)
}
