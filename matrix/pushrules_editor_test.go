package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type pushRuleCapture struct {
	mu   sync.Mutex
	path string
	body map[string]any
}

func TestPutPushRuleWireShapeAndUpsert(t *testing.T) {
	cap := &pushRuleCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut && strings.Contains(req.URL.Path, "/pushrules/") {
			var b map[string]any
			_ = json.NewDecoder(req.Body).Decode(&b)
			cap.mu.Lock()
			cap.path, cap.body = req.URL.Path, b
			cap.mu.Unlock()
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := PushRuleDraft{
		Scope: "override", RuleID: "editor.test",
		Conditions: []map[string]any{{"kind": "event_match", "key": "type", "pattern": "m.room.message"}},
		Actions:    []any{"notify", map[string]any{"set_tweak": "highlight"}},
	}
	if err := c.PutPushRule(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	cap.mu.Lock()
	path, body := cap.path, cap.body
	cap.mu.Unlock()
	if !strings.HasSuffix(path, "/pushrules/global/override/editor.test") {
		t.Fatalf("PUT path = %s", path)
	}
	if _, ok := body["conditions"]; !ok {
		t.Fatalf("conditions missing: %+v", body)
	}
	actions, _ := body["actions"].([]any)
	if len(actions) != 2 || actions[0] != "notify" {
		t.Fatalf("actions = %+v", actions)
	}
	// Saving the same rule ID with different actions is still a PUT.
	d.Actions = []any{"dont_notify"}
	if err := c.PutPushRule(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	cap.mu.Lock()
	actions, _ = cap.body["actions"].([]any)
	cap.mu.Unlock()
	if len(actions) != 1 || actions[0] != "dont_notify" {
		t.Fatalf("upsert actions = %+v", actions)
	}
}

func TestBuildPushRuleBodyValidation(t *testing.T) {
	cases := []struct {
		name string
		d    PushRuleDraft
	}{
		{"bad scope", PushRuleDraft{Scope: "global", RuleID: "x", Actions: []any{"notify"}}},
		{"empty id", PushRuleDraft{Scope: "content", Actions: []any{"notify"}}},
		{"slash id", PushRuleDraft{Scope: "content", RuleID: "a/b", Actions: []any{"notify"}}},
		{"no actions", PushRuleDraft{Scope: "content", RuleID: "x"}},
		{"pattern outside content", PushRuleDraft{Scope: "override", RuleID: "x", Pattern: "p", Actions: []any{"notify"}}},
		{"conditions on room", PushRuleDraft{Scope: "room", RuleID: "x",
			Conditions: []map[string]any{{"kind": "event_match"}}, Actions: []any{"notify"}}},
	}
	for _, tc := range cases {
		if _, err := buildPushRuleBody(tc.d); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
	body, err := buildPushRuleBody(PushRuleDraft{Scope: "content", RuleID: "x",
		Pattern: " hi ", Actions: []any{"notify"}})
	if err != nil || body["pattern"] != "hi" {
		t.Fatalf("valid draft = %+v / %v", body, err)
	}
}
