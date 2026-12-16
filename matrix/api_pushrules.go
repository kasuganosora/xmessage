package matrix

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Push rules live in account_data m.push_rules but are edited through the
// /pushrules endpoints. Our /sync filter excludes that account data section
// (it is large and rarely changes), so the settings screen reads it here.

// PushRule is one rule in a scope (override / content / room / sender /
// underride). Enabled is written through the dedicated /enabled endpoint so
// a patch never has to replay conditions and actions.
type PushRule struct {
	RuleID     string           `json:"rule_id"`
	Default    bool             `json:"default"`
	Enabled    bool             `json:"enabled"`
	Pattern    string           `json:"pattern,omitempty"`
	Conditions []map[string]any `json:"conditions,omitempty"`
	Actions    []any            `json:"actions,omitempty"`
}

var pushRuleScopes = []string{"override", "content", "room", "sender", "underride"}

// PushRuleScopes is the display order used by the settings sheet.
func PushRuleScopes() []string { return append([]string(nil), pushRuleScopes...) }

// PushRules reads every scope of the global push rule set.
func (c *Client) PushRules(ctx context.Context) (map[string][]PushRule, error) {
	var out struct {
		Global map[string][]PushRule `json:"global"`
	}
	if err := c.do(ctx, http.MethodGet, apiPrefix+"/pushrules/", nil, &out); err != nil {
		return nil, err
	}
	if out.Global == nil {
		out.Global = map[string][]PushRule{}
	}
	return out.Global, nil
}

func pushRulePath(scope, ruleID, suffix string) string {
	path := apiPrefix + "/pushrules/global/" + url.PathEscape(scope)
	if ruleID != "" {
		path += "/" + url.PathEscape(ruleID)
	}
	return path + suffix
}

// SetPushRuleEnabled toggles one rule without touching its conditions.
func (c *Client) SetPushRuleEnabled(ctx context.Context, scope, ruleID string, enabled bool) error {
	if !validPushScope(scope) || ruleID == "" {
		return fmt.Errorf("推送规则标识无效")
	}
	return c.doWithRateLimit(ctx, http.MethodPut,
		pushRulePath(scope, ruleID, "/enabled"), map[string]any{"enabled": enabled}, nil, maxSendRetries)
}

// AddPushRuleKeyword adds a content rule that highlights/notifies on a word.
// The rule ID is derived from the pattern so repeat clicks are idempotent.
func (c *Client) AddPushRuleKeyword(ctx context.Context, pattern string) error {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return fmt.Errorf("关键词不能为空")
	}
	id := "keyword." + strings.ToLower(strings.ReplaceAll(pattern, " ", "_"))
	return c.doWithRateLimit(ctx, http.MethodPut, pushRulePath("content", id, ""),
		map[string]any{
			"pattern": pattern,
			"actions": []any{"notify", map[string]any{"set_tweak": "highlight"}},
		}, nil, maxSendRetries)
}

// DeletePushRule removes a user-defined rule. Server defaults cannot be
// deleted; they can only be disabled.
func (c *Client) DeletePushRule(ctx context.Context, scope, ruleID string) error {
	if !validPushScope(scope) || ruleID == "" {
		return fmt.Errorf("推送规则标识无效")
	}
	return c.do(ctx, http.MethodDelete, pushRulePath(scope, ruleID, ""), nil, nil)
}

func validPushScope(scope string) bool {
	for _, s := range pushRuleScopes {
		if s == scope {
			return true
		}
	}
	return false
}
