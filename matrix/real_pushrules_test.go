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
	t.Logf("push rule %s created, disabled and removed", id)
}
