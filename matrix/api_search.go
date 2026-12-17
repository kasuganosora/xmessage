package matrix

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// Server-side full-text search (POST /search). Synapse indexes plaintext
// events only: encrypted rooms are indexed by their ciphertext envelope, so
// they cannot be found by /search. Local search still covers decrypted
// transcripts, which is why both modes exist.

const searchPageSize = 20

type SearchQuery struct {
	Term      string
	RoomIDs   []string // nil/empty = every room the user has joined
	OrderBy   string   // "rank" or "recent"
	NextBatch string
}

func (q SearchQuery) normalized() SearchQuery {
	q.Term = strings.TrimSpace(q.Term)
	if q.OrderBy != "rank" {
		q.OrderBy = "recent"
	}
	return q
}

type SearchHit struct {
	RoomID    string
	EventID   string
	Sender    string
	Body      string
	TS        int64
	Rank      float64
	Highlight string
}

type SearchResult struct {
	Hits       []SearchHit
	Count      int
	NextBatch  string
	Highlights []string
}

type searchWire struct {
	Categories struct {
		RoomEvents struct {
			Count      int      `json:"count"`
			NextBatch  string   `json:"next_batch"`
			Highlights []string `json:"highlights"`
			Results    []struct {
				Rank   float64 `json:"rank"`
				Result struct {
					EventID        string         `json:"event_id"`
					RoomID         string         `json:"room_id"`
					Sender         string         `json:"sender"`
					OriginServerTS int64          `json:"origin_server_ts"`
					Content        map[string]any `json:"content"`
				} `json:"result"`
			} `json:"results"`
		} `json:"room_events"`
	} `json:"search_categories"`
}

func (c *Client) searchCategories(ctx context.Context, q SearchQuery) (*searchWire, error) {
	q = q.normalized()
	if q.Term == "" {
		return nil, fmt.Errorf("搜索关键词不能为空")
	}
	events := map[string]any{
		"search_term": q.Term,
		"order_by":    q.OrderBy,
		"keys":        []string{"content.body"},
		"filter":      map[string]any{"limit": searchPageSize},
		"event_context": map[string]any{
			"before_limit": 0, "after_limit": 0, "include_profile": false,
		},
		"include_state_events": false,
	}
	if len(q.RoomIDs) > 0 {
		// room_events.filter is a RoomEventFilter: room scoping is "rooms",
		// NOT "room_ids" (that key belongs to the /sync filter). Synapse
		// silently ignores an unknown key and searches every joined room.
		f := events["filter"].(map[string]any)
		f["rooms"] = q.RoomIDs
	}
	if q.NextBatch != "" {
		events["next_batch"] = q.NextBatch
	}
	var out searchWire
	err := c.do(ctx, http.MethodPost, apiPrefix+"/search",
		map[string]any{"search_categories": map[string]any{"room_events": events}}, &out)
	if err != nil {
		if isUnrecognized(err) {
			return nil, fmt.Errorf("服务端不支持全文检索（/search）")
		}
		return nil, err
	}
	return &out, nil
}

// SearchMessagesServer queries the homeserver's room_events search category.
// Highlights are returned for the whole page; individual hits fall back to
// the event body when no per-event highlight is available.
func (c *Client) SearchMessagesServer(ctx context.Context, q SearchQuery) (*SearchResult, error) {
	wire, err := c.searchCategories(ctx, q)
	if err != nil {
		return nil, err
	}
	cat := wire.Categories.RoomEvents
	out := &SearchResult{
		Count: cat.Count, NextBatch: cat.NextBatch,
		Highlights: append([]string(nil), cat.Highlights...),
	}
	for _, r := range cat.Results {
		// A hit without an event ID cannot be opened via /context, and one
		// without a room ID cannot even select a conversation. Such results
		// would render as dead "goto:room|" rows, so drop them at the wire.
		if r.Result.EventID == "" || r.Result.RoomID == "" {
			continue
		}
		body, _ := r.Result.Content["body"].(string)
		out.Hits = append(out.Hits, SearchHit{
			RoomID: r.Result.RoomID, EventID: r.Result.EventID,
			Sender: r.Result.Sender, Body: body,
			TS: r.Result.OriginServerTS, Rank: r.Rank,
		})
	}
	// Synapse's highlights are a flat list of the terms it matched. Attach
	// the first one to a hit that contains it, so the UI can show context.
	for i := range out.Hits {
		for _, h := range out.Highlights {
			term := stripSearchHighlight(h)
			if term != "" && strings.Contains(strings.ToLower(out.Hits[i].Body), strings.ToLower(term)) {
				out.Hits[i].Highlight = term
				break
			}
		}
	}
	return out, nil
}

func stripSearchHighlight(s string) string {
	// Synapse wraps matches in <em>…</em>; the UI only needs the term.
	s = strings.ReplaceAll(s, "<em>", "")
	s = strings.ReplaceAll(s, "</em>", "")
	return strings.TrimSpace(s)
}
