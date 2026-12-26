// Package printing sends plain-text receipts to the operating system's default
// printer. It relies on the platform's standard tools: `lp` (CUPS) on
// Linux/macOS and PowerShell's Out-Printer on Windows. When no printer is
// configured the caller can still save and open the receipt file manually.
package printing

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// DefaultTimeout bounds how long a print helper may block a receipt.
const DefaultTimeout = 15 * time.Second

// Command is the platform command used to print a receipt file.
type Command struct {
	Name string
	Args []string
}

// defaultCommand builds the print command for goos. It is separated from
// PrintFile so every platform can be tested from one machine.
func defaultCommand(goos, path string) (Command, error) {
	if strings.TrimSpace(path) == "" {
		return Command{}, fmt.Errorf("receipt file path is empty")
	}
	switch goos {
	case "linux", "darwin":
		return Command{Name: "lp", Args: []string{path}}, nil
	case "windows":
		escaped := strings.ReplaceAll(path, "'", "''")
		script := fmt.Sprintf("Get-Content -LiteralPath '%s' | Out-Printer", escaped)
		return Command{Name: "powershell", Args: []string{"-NoProfile", "-NonInteractive", "-Command", script}}, nil
	default:
		return Command{}, fmt.Errorf("direct printing is not supported on %s; save and open the receipt instead", goos)
	}
}

// PrintFile sends a plain-text receipt file to the default printer.
func PrintFile(path string) error {
	return PrintFileContext(context.Background(), path)
}

// PrintFileContext sends a receipt file to the default printer, cancelling the
// helper if ctx ends or the default timeout expires.
func PrintFileContext(ctx context.Context, path string) error {
	cmd, err := defaultCommand(runtime.GOOS, path)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, cmd.Name, cmd.Args...).CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("send receipt to printer (%s): %w", cmd.Name, ctxErr)
		}
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("send receipt to printer (%s): %w: %s", cmd.Name, err, msg)
		}
		return fmt.Errorf("send receipt to printer (%s): %w", cmd.Name, err)
	}
	return nil
}
