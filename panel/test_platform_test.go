package panel

import (
	"os"
	"runtime"
	"testing"
)

// requireOwnerOnlyPerm checks the 0600 contract where POSIX mode bits exist.
// On Windows Go derives FileMode from the read-only attribute, so a writable
// file reports 0666 and a read-only one 0444; owner-only bits cannot be
// expressed. The application still writes with 0600 (ignored there), and the
// callers already verify existence, size and content.
func requireOwnerOnlyPerm(t *testing.T, info os.FileInfo) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("perms = %v, want 0600", got)
	}
}

// isolateUserDirs points the OS config/home lookup at a temp directory on all
// three desktop platforms, so state tests never touch the runner's real
// config. Go uses APPDATA / USERPROFILE on Windows and XDG_CONFIG_HOME / HOME
// elsewhere.
func isolateUserDirs(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", dir)
		t.Setenv("USERPROFILE", dir)
		return
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
}
