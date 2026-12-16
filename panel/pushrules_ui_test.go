package panel

import (
	"testing"

	"matrix-client/matrix"
)

func TestPushRulesSettingEntry(t *testing.T) {
	c := testController()
	c.settings = DefaultSettings()
	found := false
	for _, r := range c.appSettingsRows() {
		if r.Key == "set:pushrules" {
			found = true
		}
	}
	if !found {
		t.Fatal("settings sheet has no push rules entry")
	}
}

func TestPushRuleActionDescriptions(t *testing.T) {
	cases := []struct {
		rule matrix.PushRule
		want string
	}{
		{matrix.PushRule{}, "无动作"},
		{matrix.PushRule{Actions: []any{"dont_notify"}}, "静音"},
		{matrix.PushRule{Actions: []any{"notify"}}, "通知"},
		{matrix.PushRule{Actions: []any{"notify", map[string]any{"set_tweak": "highlight"}}}, "高亮并通知"},
	}
	for _, tc := range cases {
		if got := pushRuleActions(tc.rule); got != tc.want {
			t.Fatalf("actions %+v = %q, want %q", tc.rule.Actions, got, tc.want)
		}
	}
}

func TestPushRuleToggleUsesSnapshot(t *testing.T) {
	c := testController()
	c.pushRules = map[string][]matrix.PushRule{
		"content": {{RuleID: "keyword.hi", Enabled: true}},
	}
	if !c.pushRuleEnabled("content", "keyword.hi") {
		t.Fatal("cached rule should be enabled")
	}
	if c.pushRuleEnabled("content", "missing") {
		t.Fatal("unknown rule must not be considered enabled")
	}
}
