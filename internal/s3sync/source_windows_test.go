package s3sync

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSourceReadLock(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const name = "账单.txt"
	if err := root.WriteFile(name, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := openSource(root, name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer, err := os.OpenFile(filepath.Join(root.Name(), name), os.O_WRONLY, 0)
	if err == nil {
		writer.Close()
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("open writer while reading: got %v, want sharing violation", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name, []byte("updated"), 0o600); err != nil {
		t.Fatal(err)
	}
}
