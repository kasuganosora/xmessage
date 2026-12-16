package panel

import "testing"

func TestPostUIRunsOnLayoutOnlyOnce(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	layout := func() {
		c.Layout(e.tree, root, float32(e.width), float32(e.height))
	}
	calls := 0
	c.postUI(func() { calls++ })
	if calls != 0 {
		t.Fatal("postUI callback ran before Layout, i.e. off the UI thread")
	}
	layout()
	if calls != 1 {
		t.Fatalf("callback count = %d, want 1", calls)
	}
	layout()
	if calls != 1 {
		t.Fatalf("callback was replayed: %d", calls)
	}

	// A task queued from inside another task is deferred to the next frame,
	// so drainUITasks cannot loop forever on a self-rescheduling callback.
	c.postUI(func() { c.postUI(func() { calls += 10 }) })
	layout()
	if calls != 1 {
		t.Fatalf("nested task ran too early: %d", calls)
	}
	layout()
	if calls != 11 {
		t.Fatalf("nested task never ran: %d", calls)
	}
}
