package host

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestHostLocksDataFolderUntilClosed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	first, _, err := Open(context.Background(), Config{DataDir: dir, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(context.Background(), Config{DataDir: dir, Version: "test"}); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Open() error = %v, want ErrAlreadyRunning", err)
	}
	if err := first.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	second, _, err := Open(context.Background(), Config{DataDir: dir, Version: "test"})
	if err != nil {
		t.Fatalf("Open() after lock release: %v", err)
	}
	if err := second.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestResolveDataDirKeepsDemoSeparate(t *testing.T) {
	root := t.TempDir()
	got, err := ResolveDataDir(root, true)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "demo")
	if got != want {
		t.Fatalf("ResolveDataDir() = %q, want %q", got, want)
	}
}
