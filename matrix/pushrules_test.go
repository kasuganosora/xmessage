package matrix

import (
	"context"
	"strings"
	"testing"
)

func TestPushRuleEndpoints(t *testing.T) {
	rec := &apiRecorder{reply: map[string]any{"global": map[string]any{
		"content": []any{map[string]any{
			"rule_id": "keyword.hi", "default": false, "enabled": true,
			"pattern": "hi", "actions": []any{"notify", map[string]any{"set_tweak": "highlight"}},
		}},
	}}}
	c, srv := rec.server(t)
	defer srv.Close()
	ctx := context.Background()

	rules, err := c.PushRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r := rules["content"]
	if len(r) != 1 || r[0].RuleID != "keyword.hi" || !r[0].Enabled || r[0].Pattern != "hi" {
		t.Fatalf("parsed rules = %+v", r)
	}

	if err := c.SetPushRuleEnabled(ctx, "content", "keyword.hi", false); err != nil {
		t.Fatal(err)
	}
	method, path, body := rec.last()
	if method != "PUT" || path != apiPrefix+"/pushrules/global/content/keyword.hi/enabled" ||
		body != `{"enabled":false}` {
		t.Fatalf("toggle = %s %s %s", method, path, body)
	}

	if err := c.AddPushRuleKeyword(ctx, "  Hello World  "); err != nil {
		t.Fatal(err)
	}
	method, path, body = rec.last()
	if method != "PUT" || path != apiPrefix+"/pushrules/global/content/keyword.hello_world" {
		t.Fatalf("add = %s %s %s", method, path, body)
	}
	if strings.Contains(body, `"pattern":"Hello World"`) == false ||
		strings.Contains(body, `"set_tweak":"highlight"`) == false {
		t.Fatalf("keyword body = %s", body)
	}

	if err := c.DeletePushRule(ctx, "content", "keyword.hi"); err != nil {
		t.Fatal(err)
	}
	method, path, _ = rec.last()
	if method != "DELETE" || path != apiPrefix+"/pushrules/global/content/keyword.hi" {
		t.Fatalf("delete = %s %s", method, path)
	}
}

func TestPushRuleValidation(t *testing.T) {
	c, err := NewClient("https://example.org", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.AddPushRuleKeyword(ctx, "   "); err == nil {
		t.Fatal("empty keyword must fail before HTTP")
	}
	if err := c.SetPushRuleEnabled(ctx, "bogus", "id", true); err == nil {
		t.Fatal("unknown scope must fail before HTTP")
	}
	if err := c.DeletePushRule(ctx, "content", ""); err == nil {
		t.Fatal("empty rule id must fail before HTTP")
	}
	if len(PushRuleScopes()) != 5 || PushRuleScopes()[0] != "override" {
		t.Fatalf("scopes = %v", PushRuleScopes())
	}
}
