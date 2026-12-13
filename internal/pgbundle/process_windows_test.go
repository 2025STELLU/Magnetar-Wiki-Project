package pgbundle

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsStartLogFallsBackWhenPreviousLogIsOpen(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, startLogFile)
	if err := os.WriteFile(old, []byte("previous startup"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := windows.UTF16PtrFromString(old)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)

	next, err := prepareWindowsStartLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if next == old || filepath.Dir(next) != dir {
		t.Fatalf("unexpected fallback log: %q", next)
	}
	if got, err := os.ReadFile(old); err != nil || string(got) != "previous startup" {
		t.Fatalf("previous log changed: %q, %v", got, err)
	}
	if err := os.WriteFile(next, []byte("new startup"), 0600); err != nil {
		t.Fatal(err)
	}
}
