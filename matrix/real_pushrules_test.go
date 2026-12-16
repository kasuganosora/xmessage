package matrix

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestRealPushRules checks the /pushrules write path on a real homeserver.
// Environment-gated; no address or token lives in the repository.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_TOKEN=<token> \
//	go test -tags goolm ./matrix -run TestRealPushRules -v
func TestRealPushRules(t *testing.T) {
	server, token := os.Getenv("MATRIX_TEST_HOMESERVER"), os.Getenv("MATRIX_TEST_TOKEN")
	if server == "" || token == "" {
		t.Skip("set MATRIX_TEST_HOMESERVER and MATRIX_TEST_TOKEN to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := loginReal(t, ctx, server, token, "", "")
	st := NewStore()
	s := NewSession(c, st)

	keyword := fmt.Sprintf("probe%d", time.Now().UnixNano()%1000000)
	id := "keyword." + keyword
	if err := s.AddPushRuleKeyword(ctx, keyword); err != nil {
		t.Fatalf("add keyword rule: %v", err)
	}
	defer func() { _ = s.DeletePushRule(ctx, "content", id) }()

	rules, err := s.PushRules(ctx)
	if err != nil {
		t.Fatalf("read rules: %v", err)
	}
	found := false
	for _, r := range rules["content"] {
		if r.RuleID == id && r.Pattern == keyword && r.Enabled {
			found = true
		}
	}
	if !found {
		t.Fatalf("new rule missing in /pushrules: %+v", rules["content"])
	}
	if err := s.SetPushRuleEnabled(ctx, "content", id, false); err != nil {
		t.Fatalf("disable rule: %v", err)
	}
	rules, err = s.PushRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules["content"] {
		if r.RuleID == id && r.Enabled {
			t.Fatal("rule still enabled after /enabled PUT")
		}
	}
	if err := s.DeletePushRule(ctx, "content", id); err != nil {
		t.Fatalf("delete rule: %v", err)
	}

	// The full editor upserts conditions + actions on an override rule, then
	// replaces the same rule with a different action set via a second PUT.
	editorID := "editor." + keyword
	defer func() { _ = s.DeletePushRule(ctx, "override", editorID) }()
	draft := PushRuleDraft{
		Scope:  "override",
		RuleID: editorID,
		Conditions: []map[string]any{
			{"kind": "event_match", "key": "type", "pattern": "m.room.message"},
		},
		Actions: []any{"notify", map[string]any{"set_tweak": "highlight"}},
	}
	if err := s.SavePushRule(ctx, draft); err != nil {
		t.Fatalf("save full rule: %v", err)
	}
	rules, err = s.PushRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var saved *PushRule
	for i := range rules["override"] {
		if rules["override"][i].RuleID == editorID {
			saved = &rules["override"][i]
		}
	}
	if saved == nil || len(saved.Conditions) != 1 || saved.Conditions[0]["kind"] != "event_match" ||
		len(saved.Actions) != 2 {
		t.Fatalf("saved override rule = %+v", saved)
	}
	draft.Actions = []any{"dont_notify"}
	if err := s.SavePushRule(ctx, draft); err != nil {
		t.Fatalf("replace full rule: %v", err)
	}
	rules, err = s.PushRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules["override"] {
		if r.RuleID == editorID {
			if len(r.Actions) != 1 || r.Actions[0] != "dont_notify" {
				t.Fatalf("upsert did not replace actions: %+v", r.Actions)
			}
		}
	}
	if err := s.DeletePushRule(ctx, "override", editorID); err != nil {
		t.Fatalf("delete editor rule: %v", err)
	}
	t.Logf("push rule %s created, disabled and removed; full editor rule upserted", id)
}
