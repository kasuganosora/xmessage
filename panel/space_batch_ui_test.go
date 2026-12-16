package panel

import (
	"testing"

	"matrix-client/matrix"
)

func TestParseRoomIDs(t *testing.T) {
	got := parseRoomIDs("!a:example.org, !b:example.org !a:example.org\nnot-an-id ;; !c:example.org")
	want := []string{"!a:example.org", "!b:example.org", "!c:example.org"}
	if len(got) != len(want) {
		t.Fatalf("ids = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v", got)
		}
	}
	if got := parseRoomIDs("nothing here"); len(got) != 0 {
		t.Fatalf("junk input = %v", got)
	}
}

func TestViaServers(t *testing.T) {
	if got := viaServers("!a:example.org"); len(got) != 1 || got[0] != "example.org" {
		t.Fatalf("via = %v", got)
	}
	if got := viaServers("malformed"); got != nil {
		t.Fatalf("via for malformed = %v", got)
	}
}

func TestSpaceBatchRows(t *testing.T) {
	c := formController(t)
	c.selected = "!r:example.org"
	c.rooms = []matrix.Room{{
		ID: "!r:example.org", Name: "空间",
		SpaceChildren: []string{"!c:example.org"}, SpaceParents: []string{"!p:example.org"},
	}}
	c.showSpaceBatch()
	if c.ovKind != ovList {
		t.Fatal("batch sheet did not open")
	}
	want := map[string]bool{
		"gov:spaceaddchild":                 false,
		"gov:spaceaddparent":                false,
		"gov:spacedelchild|!c:example.org":  false,
		"gov:spacedelparent|!p:example.org": false,
		"gov:settings":                      false,
	}
	for _, row := range c.ovRows {
		if _, ok := want[row.Key]; ok {
			want[row.Key] = true
		}
	}
	for key, seen := range want {
		if !seen {
			t.Fatalf("missing batch row %q", key)
		}
	}
}

func TestSpaceBatchActionRecognisesItsOps(t *testing.T) {
	c := formController(t)
	if !c.spaceBatchAction("spaceaddchild", "", "") {
		t.Fatal("spaceaddchild not routed to the batch handler")
	}
	if c.spaceBatchAction("unrelated", "", "") {
		t.Fatal("unrelated op must fall through to the regular dispatcher")
	}
}
