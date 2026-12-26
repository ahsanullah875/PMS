package printing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDefaultCommand(t *testing.T) {
	cases := []struct {
		goos     string
		path     string
		wantName string
		wantArgs []string
	}{
		{"linux", "/data/receipts/RCT-000001.txt", "lp", []string{"/data/receipts/RCT-000001.txt"}},
		{"darwin", "/data/receipts/RCT-000001.txt", "lp", []string{"/data/receipts/RCT-000001.txt"}},
		{"windows", `C:\Users\O'Brien\AppData\Recipes\RCT-1.txt`, "powershell",
			[]string{"-NoProfile", "-NonInteractive", "-Command",
				`Get-Content -LiteralPath 'C:\Users\O''Brien\AppData\Recipes\RCT-1.txt' | Out-Printer`}},
	}
	for _, tc := range cases {
		cmd, err := defaultCommand(tc.goos, tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.goos, err)
		}
		if cmd.Name != tc.wantName {
			t.Errorf("%s: name = %q, want %q", tc.goos, cmd.Name, tc.wantName)
		}
		if strings.Join(cmd.Args, "\x00") != strings.Join(tc.wantArgs, "\x00") {
			t.Errorf("%s: args = %q, want %q", tc.goos, cmd.Args, tc.wantArgs)
		}
	}
}

func TestDefaultCommandRejectsBadInput(t *testing.T) {
	if _, err := defaultCommand("linux", "  "); err == nil {
		t.Fatal("empty path must be refused")
	}
	if _, err := defaultCommand("plan9", "/x"); err == nil {
		t.Fatal("unsupported OS must be refused")
	}
}

func TestPrintFileUsesLpOnUnix(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("lp test only runs on Unix")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "printed")
	lp := filepath.Join(dir, "lp")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > \"$PRINT_MARKER\"\n"
	if err := os.WriteFile(lp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PRINT_MARKER", marker)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	receipt := filepath.Join(dir, "RCT-000001.txt")
	if err := os.WriteFile(receipt, []byte("receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := PrintFile(receipt); err != nil {
		t.Fatalf("PrintFile: %v", err)
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != receipt {
		t.Fatalf("lp received %q, want %q", got, receipt)
	}
}

func TestPrintFileContextStopsHungPrinterCommand(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("lp test only runs on Unix")
	}
	dir := t.TempDir()
	lp := filepath.Join(dir, "lp")
	if err := os.WriteFile(lp, []byte("#!/bin/sh\nexec sleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	receipt := filepath.Join(dir, "RCT-000001.txt")
	if err := os.WriteFile(receipt, []byte("receipt"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := PrintFileContext(ctx, receipt)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hung printer error = %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("PrintFileContext blocked for %s after its deadline", elapsed)
	}
}
