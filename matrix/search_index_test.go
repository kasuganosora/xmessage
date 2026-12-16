package matrix

import (
	"strings"
	"testing"
)

func TestIndexTokens(t *testing.T) {
	got := strings.Join(indexTokens("Hello, 中文搜索 ABC123"), "|")
	for _, want := range []string{"hello", "abc123", "中文", "文搜", "搜索"} {
		if !strings.Contains(got, want) {
			t.Fatalf("tokens %q missing %q", got, want)
		}
	}
	if len(indexTokens("   ")) != 0 {
		t.Fatal("whitespace should produce no tokens")
	}
}

func seedIndexStore(t *testing.T) *Store {
	t.Helper()
	st := NewStore()
	st.SetIdentity("@me:example.org", "https://example.org")
	st.ApplySync(syncFromExtraJSON(t, `{
      "next_batch":"s1",
      "rooms":{"join":{"!r:example.org":{"timeline":{"events":[
        {"type":"m.room.message","event_id":"$a","sender":"@a:example.org","origin_server_ts":100,
         "content":{"msgtype":"m.text","body":"alpha beta"}},
        {"type":"m.room.message","event_id":"$b","sender":"@b:example.org","origin_server_ts":200,
         "content":{"msgtype":"m.text","body":"beta gamma"}},
        {"type":"m.room.message","event_id":"$c","sender":"@c:example.org","origin_server_ts":300,
         "content":{"msgtype":"m.text","body":"中文搜索"}}
      ]}}}}
    }`))
	return st
}

func TestSearchIndexMatchesLinearScan(t *testing.T) {
	st := seedIndexStore(t)
	queries := []string{"alpha", "beta", "gamma", "中文", "搜索", "be", "zzz", ""}
	for _, q := range queries {
		plain := st.SearchMessages(q, 50)
		st.SetSearchIndex(true)
		indexed := st.SearchMessages(q, 50)
		if len(plain) != len(indexed) {
			t.Fatalf("query %q: linear %d vs indexed %d", q, len(plain), len(indexed))
		}
		for i := range plain {
			if plain[i].ID != indexed[i].ID {
				t.Fatalf("query %q: order differs at %d", q, i)
			}
		}
		st.SetSearchIndex(false)
	}
}

func TestSearchIndexRebuildsAfterMutation(t *testing.T) {
	st := seedIndexStore(t)
	st.SetSearchIndex(true)
	if len(st.SearchMessages("delta", 50)) != 0 {
		t.Fatal("delta should not be indexed yet")
	}
	st.AddDemoMessage("!r:example.org", "@d:example.org", "delta epsilon")
	hits := st.SearchMessages("delta", 50)
	if len(hits) != 1 || hits[0].Body != "delta epsilon" {
		t.Fatalf("hits after mutation = %+v", hits)
	}
	// Edits and local rows must also be visible through the index.
	st.ApplyLocalEdit("!r:example.org", "$a", "delta replacement")
	if len(st.SearchMessages("replacement", 50)) != 1 {
		t.Fatal("edit did not invalidate the index")
	}
	if !st.SearchIndexEnabled() {
		t.Fatal("index flag lost")
	}
	st.SetSearchIndex(false)
	if got := st.SearchMessages("replacement", 50); len(got) != 1 {
		t.Fatalf("linear scan after disable = %+v", got)
	}
}

func TestSearchIndexCandidateIntersection(t *testing.T) {
	st := seedIndexStore(t)
	st.SetSearchIndex(true)
	keys, ok := st.candidateKeys("alpha beta")
	if !ok || len(keys) != 0 {
		// "alpha" only in $a, "beta" in $a and $b: intersection is $a only,
		// but the final substring filter for "alpha beta" keeps nothing.
		if len(keys) > 1 {
			t.Fatalf("intersection too broad: %+v", keys)
		}
	}
	if _, ok := st.candidateKeys("unknownterm"); ok {
		t.Fatal("unknown term must not restrict the scan")
	}
}
