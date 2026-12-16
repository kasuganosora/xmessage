package panel

import (
	"strings"
	"testing"

	"matrix-client/matrix"
)

func TestDiffWords(t *testing.T) {
	added, removed := diffWords("hello old world", "hello new world")
	if strings.Join(added, " ") != "new" || strings.Join(removed, " ") != "old" {
		t.Fatalf("diff = +%v -%v", added, removed)
	}
	added, removed = diffWords("a b c", "a b c d e")
	if strings.Join(added, " ") != "d e" || len(removed) != 0 {
		t.Fatalf("append diff = +%v -%v", added, removed)
	}
	added, removed = diffWords("same", "same")
	if len(added) != 0 || len(removed) != 0 {
		t.Fatalf("identical diff = +%v -%v", added, removed)
	}
	if got := diffSummary("a b c", "a b c"); got != "无文字变化" {
		t.Fatalf("summary = %q", got)
	}
	if got := diffSummary("one two", "one three"); !strings.Contains(got, "+three") ||
		!strings.Contains(got, "-two") {
		t.Fatalf("summary = %q", got)
	}
	if got := truncateWords([]string{"a", "b", "c", "d", "e", "f", "g", "h"}, 3); strings.Join(got, " ") != "a b c …" {
		t.Fatalf("truncated = %v", got)
	}
}

func TestReadByMenuAndSheet(t *testing.T) {
	c := formController(t)
	c.selected = "!r:example.org"
	c.rooms = []matrix.Room{{ID: c.selected, DisplayName: map[string]string{
		"@bob:example.org": "Bob",
	}}}
	m := matrix.Message{ID: "$ev", ReadBy: []string{"@bob:example.org", "@c:example.org"}}
	c.openContextMenu(m, 100, 100)
	found := false
	for _, row := range c.ovRows {
		if row.Key == "msg:readby" {
			found = true
		}
	}
	if !found {
		t.Fatalf("context menu = %+v", c.ovRows)
	}
	c.messageAction("readby")
	if c.ovKind != ovList || len(c.ovRows) != 2 {
		t.Fatalf("read-by sheet = %d / %+v", c.ovKind, c.ovRows)
	}
	if c.ovRows[0].Key != "user:@bob:example.org" || c.ovRows[0].Label != "Bob" {
		t.Fatalf("first reader = %+v", c.ovRows[0])
	}
}
