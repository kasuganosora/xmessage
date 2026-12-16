package panel

import (
	"strings"
	"testing"

	"matrix-client/matrix"
)

func TestRoomRowsCoverGovernance(t *testing.T) {
	c := testController()
	rows := c.rowsFor(ovRooms)
	want := []string{"room:createpublic", "room:createspace", "room:settings", "room:knock"}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Key] {
			t.Fatalf("duplicate room row %q", r.Key)
		}
		seen[r.Key] = true
	}
	for _, k := range want {
		if !seen[k] {
			t.Errorf("missing room action %q", k)
		}
	}
}

func TestSettingsRowsCoverAllGovernance(t *testing.T) {
	c := testController()
	r := matrix.Room{
		ID: "!r:example.org", Name: "群", RoomVersion: "10",
		JoinRule: "public", CanonicalAlias: "#r:example.org",
		Tombstone: "!new:example.org", Power: matrix.DefaultPowerLevels(),
	}
	rows := c.settingsRows(r)
	// Every gov: key in the settings sheet must have a matching op in
	// governanceAction, otherwise a row is a dead click.
	handled := map[string]bool{}
	for _, op := range []string{
		"permissions", "joinrule", "history", "guest", "directory", "alias",
		"avatar", "tags", "bans", "hierarchy", "upgrade", "forget", "knock",
		"state", "successor", "goto", "setjoin", "sethistory", "setguest",
		"setdirectory", "poweruser", "powerbyid", "threshold", "setlevel",
		"setthresholdlevel", "unban", "upgradeversion", "setalias", "canonical",
		"delalias", "resolve", "child", "parent", "settings",
		"allowed", "spaces", "allowedadd", "alloweddel",
		"spaceaddchild", "spaceaddparent", "spacedelchild", "spacedelparent",
	} {
		handled[op] = true
	}
	found := map[string]bool{}
	for _, row := range rows {
		if !strings.HasPrefix(row.Key, "gov:") {
			continue
		}
		op := strings.SplitN(strings.TrimPrefix(row.Key, "gov:"), "|", 2)[0]
		if !handled[op] {
			t.Errorf("settings row %q has no action handler", row.Key)
		}
		found[op] = true
	}
	for _, op := range []string{"permissions", "joinrule", "history", "guest", "directory",
		"alias", "avatar", "tags", "bans", "hierarchy", "upgrade", "forget", "knock",
		"state", "successor"} {
		if !found[op] {
			t.Errorf("settings sheet is missing %q", op)
		}
	}
}

func TestSettingsRowsStayInsideTheSheet(t *testing.T) {
	c := testController()
	c.ovKind = ovList
	c.ovRows = c.settingsRows(matrix.Room{ID: "!r:example.org", Name: "群"})
	b := c.overlayBounds(c.width, c.height)
	for page := 0; page < c.overlayPages(); page++ {
		c.ovPage = page
		rows := c.visibleOverlayRows()
		if len(rows) == 0 || len(rows) > overlayRowsPerPage {
			t.Fatalf("page %d has %d rows", page, len(rows))
		}
		for i := range rows {
			r := c.overlayRowRect(b, i)
			if r.Y+r.Height > b.Y+b.Height-16 {
				t.Fatalf("settings row %d on page %d overflows the sheet", i, page)
			}
		}
	}
}

func TestDetailInfoRowsTracksOptionalFields(t *testing.T) {
	base := matrix.Room{ID: "!r:example.org"}
	if got := detailInfoRows(base); got != 3 {
		t.Fatalf("base rows = %d, want members/type/governance", got)
	}
	full := matrix.Room{ID: "!r:example.org", Topic: "t", Encrypted: true, Unread: 2}
	if got := detailInfoRows(full); got != 6 {
		t.Fatalf("full rows = %d, want 6", got)
	}
}

func TestGovernanceLabels(t *testing.T) {
	if joinRuleText("knock") != "申请加入" || joinRuleText("") != "仅邀请（默认）" {
		t.Error("join rule labels are wrong")
	}
	if historyText("world_readable") != "任何人" || guestText("can_join") != "允许访客" {
		t.Error("visibility labels are wrong")
	}
	if !strings.Contains(joinRuleText("restricted"), "受限") {
		t.Error("restricted join rule label is wrong")
	}
}
