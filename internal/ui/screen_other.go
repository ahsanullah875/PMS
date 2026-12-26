//go:build !windows

package ui

// screenWorkArea is only implemented on Windows; other platforms keep the
// default window size.
func screenWorkArea() (int, int) { return 0, 0 }
