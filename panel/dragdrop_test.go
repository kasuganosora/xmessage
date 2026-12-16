package panel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDroppedPaths(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.png")
	if err := os.WriteFile(a, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("b"), 0600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	got := normalizeDroppedPaths([]string{
		"file://" + a, // URL form
		" " + a + " ", // duplicate, whitespace
		b,
		sub,                           // directory
		filepath.Join(dir, "missing"), // missing
	})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("normalized = %+v, want [%s %s]", got, a, b)
	}
	if got := normalizeDroppedPaths(nil); len(got) != 0 {
		t.Fatalf("empty drop = %+v", got)
	}
}

func TestDroppedFilesHopToUIThreadAndDrainConcurrently(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c.HandleDroppedFiles([]string{a, b})
	// The platform callback only queues work; nothing runs before a Layout.
	c.dropMu.Lock()
	queued := len(c.dropQueue)
	c.dropMu.Unlock()
	if queued != 0 {
		t.Fatalf("drop ran outside the UI thread: %d queued paths", queued)
	}
	// Demo mode has no session, so each send is rejected immediately. The
	// queue must still advance instead of getting stuck on the busy gate.
	for frame := 0; frame < 4; frame++ {
		e.frame(root, c)
	}
	c.dropMu.Lock()
	defer c.dropMu.Unlock()
	if len(c.dropQueue) != 0 || c.dropBusy != 0 {
		t.Fatalf("queue stuck: %+v busy=%v", c.dropQueue, c.dropBusy)
	}
}

func TestDroppedFilesAreCapped(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 0, maxDroppedFiles+3)
	for i := 0; i < maxDroppedFiles+3; i++ {
		p := filepath.Join(dir, "f"+itoa(i))
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if got := normalizeDroppedPaths(paths); len(got) != maxDroppedFiles {
		t.Fatalf("drop cap = %d, want %d", len(got), maxDroppedFiles)
	}
}
