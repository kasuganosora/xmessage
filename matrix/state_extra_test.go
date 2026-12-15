package matrix

import (
	"encoding/json"
	"testing"
)

func syncFromExtraJSON(t *testing.T, raw string) *SyncResponse {
	t.Helper()
	var resp SyncResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

const richSyncFixture = `{
  "next_batch": "s1",
  "rooms": {
    "join": {
      "!r:example.org": {
        "state": {"events": [
          {"type":"m.room.pinned_events","state_key":"","event_id":"$state1",
           "sender":"@a:example.org","origin_server_ts":1,"content":{"pinned":["$one"]}}
        ]},
        "timeline": {"events": [
          {"type":"m.room.message","event_id":"$one","sender":"@a:example.org","origin_server_ts":100,
           "content":{"msgtype":"m.text","body":"first"}},
          {"type":"m.room.message","event_id":"$edit","sender":"@a:example.org","origin_server_ts":200,
           "content":{"msgtype":"m.text","body":"ignored",
             "m.relates_to":{"rel_type":"m.replace","event_id":"$one"},
             "m.new_content":{"msgtype":"m.text","body":"second"}}},
          {"type":"m.room.redaction","event_id":"$red","sender":"@a:example.org","origin_server_ts":300,
           "redacts":"$one","content":{"reason":"spam"}},
          {"type":"m.room.topic","state_key":"","event_id":"$topic","sender":"@a:example.org",
           "origin_server_ts":400,"content":{"topic":"new topic"}}
        ]},
        "ephemeral": {"events": [
          {"type":"m.receipt","content":{"$one":{"m.read":{
            "@b:example.org":{"ts":123},"@me:example.org":{"ts":124}
          }}}}
        ]},
        "account_data": {"events": [
          {"type":"m.tag","content":{"tags":{"m.favourite":{}}}}
        ]}
      }
    },
    "invite": {
      "!inv:example.org": {
        "invite_state": {"events": [{"type":"m.room.name","content":{"name":"Invited"}}]}
      }
    }
  }
}`

func TestSyncFoldsReceiptsPinsInvitesAndRichEvents(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplySync(syncFromExtraJSON(t, richSyncFixture))

	st := s.Snapshot()
	var joined, invited Room
	for _, r := range st.Rooms {
		switch r.ID {
		case "!r:example.org":
			joined = r
		case "!inv:example.org":
			invited = r
		}
	}
	if joined.ID == "" || invited.ID == "" {
		t.Fatalf("room rows missing: %+v", st.Rooms)
	}
	if !joined.Pinned || joined.Invited {
		t.Fatalf("m.tag favourite did not set pinned: %+v", joined)
	}
	if len(joined.PinnedEvents) != 1 || joined.PinnedEvents[0] != "$one" {
		t.Fatalf("pinned events: %v", joined.PinnedEvents)
	}
	if !invited.Invited || invited.Name != "Invited" {
		t.Fatalf("invite row: %+v", invited)
	}

	ms := st.Messages["!r:example.org"]
	var one Message
	found := false
	for _, m := range ms {
		if m.ID == "$one" {
			one, found = m, true
		}
	}
	if !found {
		t.Fatalf("anchor message missing: %+v", ms)
	}
	if !one.Pinned {
		t.Fatal("pinned state did not reach the message row")
	}
	if len(one.ReadBy) != 1 || one.ReadBy[0] != "@b:example.org" {
		t.Fatalf("read receipts: %v (own receipt must be excluded)", one.ReadBy)
	}
	if one.RedactReason != "spam" || !one.Redacted {
		t.Fatalf("redaction: reason=%q redacted=%v", one.RedactReason, one.Redacted)
	}
	if !one.Edited || len(one.Edits) != 1 || one.Edits[0] != "first" {
		t.Fatalf("edit history: edited=%v edits=%v", one.Edited, one.Edits)
	}
	hasTopic := false
	for _, m := range ms {
		if m.Kind == "m.room.topic" && m.Body != "" {
			hasTopic = true
		}
	}
	if !hasTopic {
		t.Fatal("m.room.topic state event produced no system message")
	}
}

const receiptSyncFixture = `{
  "next_batch": "s1",
  "rooms": {"join": {"!r:example.org": {
    "timeline": {"events": [
      {"type":"m.room.message","event_id":"$one","sender":"@a:example.org",
       "origin_server_ts":100,"content":{"msgtype":"m.text","body":"hello"}}
    ]},
    "ephemeral": {"events": [
      {"type":"m.receipt","content":{"$one":{"m.read":{"@b:example.org":{"ts":1}}}}}
    ]}
  }}}
}`

func TestStoreExtraMutations(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "https://example.org")
	s.ApplySync(syncFromExtraJSON(t, receiptSyncFixture))
	st := s.Snapshot()
	if len(st.Messages["!r:example.org"][0].ReadBy) != 1 {
		t.Fatal("receipt was not folded")
	}

	s.SetRoomPinnedEvents("!r:example.org", []string{"$one"})
	if r, ok := s.RoomByID("!r:example.org"); !ok || len(r.PinnedEvents) != 1 {
		t.Fatalf("pinned events not stored: %+v", r)
	}
	if got := s.Snapshot().Messages["!r:example.org"][0]; !got.Pinned {
		t.Fatal("pin did not reach the next snapshot")
	}
	s.SetInvited("!r:example.org", true)
	if r, _ := s.RoomByID("!r:example.org"); !r.Invited {
		t.Fatal("SetInvited did not flip the row")
	}
	s.DropRoom("!r:example.org")
	if _, ok := s.RoomByID("!r:example.org"); ok {
		t.Fatal("DropRoom left the row behind")
	}

	// Restore must not resurrect ephemeral receipts from a previous session.
	s2 := NewStore()
	s2.Restore(PersistedState{UserID: "@me:example.org", Rooms: []Room{{ID: "!r:example.org"}},
		Messages: map[string][]Message{"!r:example.org": {{ID: "$one", Body: "hello"}}}})
	if got := s2.Snapshot().Messages["!r:example.org"][0]; len(got.ReadBy) != 0 {
		t.Fatalf("restored stale receipts: %v", got.ReadBy)
	}
}

func TestEditHistoryDeduplicatesSameBody(t *testing.T) {
	ms := []Message{{ID: "$one", Body: "first"}}
	if !editMessage(ms, "$one", "second", "", "") {
		t.Fatal("edit did not apply")
	}
	if !editMessage(ms, "$one", "second", "", "") {
		t.Fatal("replayed edit must still report success")
	}
	if len(ms[0].Edits) != 1 || ms[0].Edits[0] != "first" {
		t.Fatalf("duplicate version recorded: %v", ms[0].Edits)
	}
}
