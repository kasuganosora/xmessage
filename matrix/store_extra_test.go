package matrix

import (
	"encoding/json"
	"os"
	"testing"
)

func syncFromJSON(t *testing.T, raw string) *SyncResponse {
	t.Helper()
	var resp SyncResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	resp.Raw = json.RawMessage(raw)
	return &resp
}

func TestRichEventFolding(t *testing.T) {
	st := NewStore()
	st.SetIdentity("@me:example.org", "https://example.org")
	st.ApplySync(syncFromJSON(t, `{"next_batch":"s1","rooms":{"join":{"!r:example.org":{
		"timeline":{"events":[
			{"type":"m.room.message","event_id":"$1","sender":"@b:example.org","origin_server_ts":1000,
			 "content":{"msgtype":"m.text","body":"original","format":"org.matrix.custom.html","formatted_body":"<b>original</b>"}},
			{"type":"m.room.message","event_id":"$2","sender":"@b:example.org","origin_server_ts":2000,
			 "content":{"msgtype":"m.text","body":"> quote\n\nreply","m.relates_to":{"m.in_reply_to":{"event_id":"$1"}}}},
			{"type":"m.room.message","event_id":"$3","sender":"@b:example.org","origin_server_ts":3000,
			 "content":{"msgtype":"m.text","body":"* edited","m.relates_to":{"rel_type":"m.replace","event_id":"$1"},
			  "m.new_content":{"msgtype":"m.text","body":"edited"}}},
			{"type":"m.reaction","event_id":"$4","sender":"@me:example.org","origin_server_ts":4000,
			 "content":{"m.relates_to":{"rel_type":"m.annotation","event_id":"$1"},"key":"👍"}}
		]}}}}}`))
	rows := st.Snapshot().Messages["!r:example.org"]
	if len(rows) != 2 {
		t.Fatalf("relation events must not add rows: %d", len(rows))
	}
	// An edit without a formatted body must clear the stale HTML, otherwise
	// the renderer would show the old formatted text over the new body.
	if rows[0].Body != "edited" || !rows[0].Edited || rows[0].Formatted != "" {
		t.Fatalf("edit not applied: %+v", rows[0])
	}
	if rows[0].Reactions["👍"] != 1 {
		t.Fatalf("reaction not applied: %+v", rows[0].Reactions)
	}
	if rows[1].ReplyTo != "$1" {
		t.Fatalf("reply not recorded: %+v", rows[1])
	}
	// Replaying the same relation (e.g. /sync + /messages overlap) is a no-op.
	st.ApplySync(syncFromJSON(t, `{"next_batch":"s2","rooms":{"join":{"!r:example.org":{
		"timeline":{"events":[{"type":"m.reaction","event_id":"$4","sender":"@me:example.org","origin_server_ts":4000,
		 "content":{"m.relates_to":{"rel_type":"m.annotation","event_id":"$1"},"key":"👍"}}]}}}}}`))
	if st.Snapshot().Messages["!r:example.org"][0].Reactions["👍"] != 1 {
		t.Fatal("relation replay was applied twice")
	}
	st.ApplySync(syncFromJSON(t, `{"next_batch":"s3","rooms":{"join":{"!r:example.org":{
		"timeline":{"events":[{"type":"m.room.redaction","event_id":"$5","sender":"@b:example.org",
		 "origin_server_ts":5000,"redacts":"$1","content":{}}]}}}}}`))
	rows = st.Snapshot().Messages["!r:example.org"]
	if !rows[0].Redacted || rows[0].Body != "[消息已撤回]" || rows[0].Reactions != nil {
		t.Fatalf("redaction not applied: %+v", rows[0])
	}
}

func TestHistoryPaginationAndPersistence(t *testing.T) {
	st := NewStore()
	st.SetIdentity("@me:example.org", "https://example.org")
	st.ApplySync(syncFromJSON(t, `{"next_batch":"s9","rooms":{"join":{"!r:example.org":{
		"timeline":{"events":[{"type":"m.room.message","event_id":"$new","sender":"@b:example.org",
		"origin_server_ts":9000,"content":{"msgtype":"m.text","body":"new"}}]}}}}}`))
	st.SetHistoryToken("!r:example.org", "prev-batch")
	older := []Event{
		{Type: "m.room.message", EventID: "$old2", Sender: "@b:example.org", OriginServerTS: 2000,
			Content: map[string]any{"msgtype": "m.text", "body": "old2"}},
		{Type: "m.room.message", EventID: "$old1", Sender: "@b:example.org", OriginServerTS: 1000,
			Content: map[string]any{"msgtype": "m.text", "body": "old1"}},
	}
	if n := st.PrependHistory("!r:example.org", older, "next-page"); n != 2 {
		t.Fatalf("added %d rows, want 2", n)
	}
	rows := st.Snapshot().Messages["!r:example.org"]
	if len(rows) != 3 || rows[0].ID != "$old1" || rows[1].ID != "$old2" || rows[2].ID != "$new" {
		t.Fatalf("history order wrong: %+v", rows)
	}
	// Overlapping pages must not duplicate the current transcript.
	if n := st.PrependHistory("!r:example.org", append(older, Event{
		Type: "m.room.message", EventID: "$new", Sender: "@b:example.org", OriginServerTS: 9000,
		Content: map[string]any{"msgtype": "m.text", "body": "new"},
	}), ""); n != 0 {
		t.Fatalf("overlap added %d rows", n)
	}
	if len(st.Snapshot().Messages["!r:example.org"]) != 3 || st.HistoryToken("!r:example.org") != "" {
		t.Fatal("overlap duplicated rows or kept an exhausted token")
	}
	if hits := st.SearchMessages("OLD", 10); len(hits) != 2 || hits[0].ID != "$old2" {
		t.Fatalf("search: %+v", hits)
	}
	if _, ok := st.FindMessage("!r:example.org", "$old1"); !ok {
		t.Fatal("FindMessage missed a retained row")
	}

	p := &Persister{path: t.TempDir() + "/history.json"}
	st.SetPersister(p)
	st.MaybePersist(true)
	loaded, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != persistVersion || loaded.Since != "s9" || len(loaded.Messages["!r:example.org"]) != 3 {
		t.Fatalf("persisted state: %+v", loaded)
	}
	restored := NewStore()
	restored.Restore(loaded)
	snap := restored.Snapshot()
	if snap.Since != "s9" || len(snap.Messages["!r:example.org"]) != 3 || len(snap.Rooms) != 1 {
		t.Fatalf("restore: %+v", snap)
	}
	st.ClearPersisted()
	if _, err := os.Stat(p.path); !os.IsNotExist(err) {
		t.Fatal("logout must remove the local transcript")
	}
}

func TestLocalRichActionsAndFlags(t *testing.T) {
	st := NewStore()
	st.SetIdentity("@me:example.org", "https://example.org")
	st.ApplySync(syncFromJSON(t, `{"next_batch":"s1","rooms":{"join":{"!r:example.org":{
		"timeline":{"events":[{"type":"m.room.message","event_id":"$1","sender":"@b:example.org",
		"origin_server_ts":1000,"content":{"msgtype":"m.text","body":"hi"}}]}}}}}`))
	st.ApplyLocalEdit("!r:example.org", "$1", "edited")
	st.ApplyLocalReaction("!r:example.org", "$1", "🔥")
	row := st.Snapshot().Messages["!r:example.org"][0]
	if row.Body != "edited" || !row.Edited || row.Reactions["🔥"] != 1 {
		t.Fatalf("local actions: %+v", row)
	}
	if keys := row.ReactionKeys(); len(keys) != 1 || keys[0] != "🔥" {
		t.Fatalf("reaction keys: %+v", keys)
	}
	pinned, muted := true, true
	st.SetRoomFlag("!r:example.org", &pinned, &muted)
	if !st.RoomFlag("!r:example.org", true) || !st.RoomFlag("!r:example.org", false) {
		t.Fatal("room flags not set")
	}
	st.ApplyLocalRedaction("!r:example.org", "$1")
	if !st.Snapshot().Messages["!r:example.org"][0].Redacted {
		t.Fatal("local redaction not applied")
	}
}
