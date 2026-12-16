package matrix

import (
	"testing"
	"time"
)

// A send resolves the optimistic row before its /sync echo arrives. The echo
// is deduplicated by event ID, so appendEvent has to backfill the formatted
// fields instead of silently dropping them.
func TestSyncEchoBackfillsFormattedFields(t *testing.T) {
	s := NewStore()
	s.SetIdentity("@me:example.org", "")
	s.AddLocal("!r:example.org", "粗", "txn-1")
	s.ResolveLocal("!r:example.org", "txn-1", "$sent")
	if m := s.Snapshot().Messages["!r:example.org"][0]; m.Format != "" {
		t.Fatalf("plain optimistic row unexpectedly formatted: %+v", m)
	}
	var j JoinedRoom
	j.Timeline.Events = []Event{{
		Type: "m.room.message", EventID: "$sent", Sender: "@me:example.org",
		OriginServerTS: time.Now().UnixMilli(),
		Content: map[string]any{"msgtype": "m.text", "body": "粗",
			"format": FormatHTML, "formatted_body": "<strong>粗</strong>",
			"m.relates_to": map[string]any{"m.in_reply_to": map[string]any{"event_id": "$orig"}}},
	}}
	resp := &SyncResponse{NextBatch: "s1"}
	resp.Rooms.Join = map[string]JoinedRoom{"!r:example.org": j}
	s.ApplySync(resp)
	msgs := s.Snapshot().Messages["!r:example.org"]
	if len(msgs) != 1 {
		t.Fatalf("echo duplicated the row: %+v", msgs)
	}
	if msgs[0].Format != FormatHTML || msgs[0].Formatted != "<strong>粗</strong>" || msgs[0].ReplyTo != "$orig" {
		t.Fatalf("echo details not backfilled: %+v", msgs[0])
	}
}

func TestOptimisticFormattedRowIsStyledImmediately(t *testing.T) {
	s := NewStore()
	plain, formatted := MarkdownToMatrix("**粗** 和 `代码`")
	s.AddLocalFormatted("!r:example.org", plain, formatted, "txn-1")
	m := s.Snapshot().Messages["!r:example.org"][0]
	if !m.Pending || m.Format != FormatHTML || m.Formatted != formatted || m.Body != plain {
		t.Fatalf("optimistic row = %+v", m)
	}
	s.ResolveLocal("!r:example.org", "txn-1", "$sent")
	m = s.Snapshot().Messages["!r:example.org"][0]
	if m.Pending || m.Format != FormatHTML || m.Formatted != formatted {
		t.Fatalf("resolve dropped formatting: %+v", m)
	}
	s.AddLocal("!r:example.org", "纯文本", "txn-2")
	if m := s.Snapshot().Messages["!r:example.org"][1]; m.Format != "" || m.Formatted != "" {
		t.Fatalf("plain text row carries formatting: %+v", m)
	}
}
