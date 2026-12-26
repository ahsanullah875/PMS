package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pharmacy-pos.log")
	w, err := newRotatingWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	chunk := []byte(strings.Repeat("x", maxLogBytes/2+1024))
	if _, err := w.Write(chunk); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(chunk); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("expected rotated file .1 to exist: %v", err)
	}
}
