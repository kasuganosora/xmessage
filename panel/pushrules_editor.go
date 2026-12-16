package panel

import (
	"strings"

	"matrix-client/matrix"
)

// A full push-rule editor built on the existing sheet/list framework. One
// input box plus stateful rows covers scope, rule id, pattern, conditions and
// actions; saving upserts the whole rule with a single /pushrules PUT.

type pushRuleCondition string

const (
	condNone            pushRuleCondition = "none"
	condEventMatch      pushRuleCondition = "event_match"
	condDisplayName     pushRuleCondition = "contains_display_name"
	condMemberCount     pushRuleCondition = "room_member_count"
	condNotifPermission pushRuleCondition = "sender_notification_permission"
)

var pushRuleConditionOrder = []pushRuleCondition{
	condNone, condEventMatch, condDisplayName, condMemberCount, condNotifPermission,
}

type pushRuleEditor struct {
	scope      string
	ruleID     string
	pattern    string
	condition  pushRuleCondition
	condKey    string
	condValue  string
	notify     bool
	dontNotify bool
	highlight  bool
	sound      bool
}

func newPushRuleEditor() pushRuleEditor {
	return pushRuleEditor{scope: "override", condition: condNone, notify: true}
}

func (e *pushRuleEditor) cycleScope() {
	scopes := matrix.PushRuleScopes()
	for i, s := range scopes {
		if s == e.scope {
			e.scope = scopes[(i+1)%len(scopes)]
			return
		}
	}
	e.scope = scopes[0]
}

func (e *pushRuleEditor) cycleCondition() {
	for i, k := range pushRuleConditionOrder {
		if k == e.condition {
			e.condition = pushRuleConditionOrder[(i+1)%len(pushRuleConditionOrder)]
			return
		}
	}
	e.condition = condNone
}

func (e *pushRuleEditor) load(r matrix.PushRule, scope string) {
	*e = newPushRuleEditor()
	e.scope, e.ruleID, e.pattern = scope, r.RuleID, r.Pattern
	e.notify, e.dontNotify = false, false
	for _, a := range r.Actions {
		if s, ok := a.(string); ok {
			if s == "notify" {
				e.notify = true
			}
			if s == "dont_notify" {
				e.dontNotify = true
			}
		}
		if m, ok := a.(map[string]any); ok {
			switch m["set_tweak"] {
			case "highlight":
				e.highlight = m["value"] != false
			case "sound":
				e.sound = true
			}
		}
	}
	if len(r.Conditions) > 0 {
		c := r.Conditions[0]
		e.condition = pushRuleCondition(stringValue(c["kind"]))
		e.condKey = stringValue(c["key"])
		if v := stringValue(c["pattern"]); v != "" {
			e.condValue = v
		} else {
			e.condValue = stringValue(c["is"])
		}
	}
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}

func (e *pushRuleEditor) conditions() []map[string]any {
	switch e.condition {
	case condEventMatch:
		if e.condKey == "" || e.condValue == "" {
			return nil
		}
		return []map[string]any{{"kind": "event_match", "key": e.condKey, "pattern": e.condValue}}
	case condDisplayName:
		return []map[string]any{{"kind": "contains_display_name"}}
	case condMemberCount:
		if e.condValue == "" {
			return nil
		}
		return []map[string]any{{"kind": "room_member_count", "is": e.condValue}}
	case condNotifPermission:
		key := e.condKey
		if key == "" {
			key = "room"
		}
		return []map[string]any{{"kind": "sender_notification_permission", "key": key}}
	default:
		return nil
	}
}

func (e *pushRuleEditor) actions() []any {
	if e.dontNotify {
		return []any{"dont_notify"}
	}
	out := []any{}
	if e.notify {
		out = append(out, "notify")
	}
	if e.highlight {
		out = append(out, map[string]any{"set_tweak": "highlight"})
	}
	if e.sound {
		out = append(out, map[string]any{"set_tweak": "sound", "value": "default"})
	}
	return out
}

func (e *pushRuleEditor) draft() matrix.PushRuleDraft {
	conditions := e.conditions()
	// A content rule's pattern and an override/underride rule's conditions
	// are mutually exclusive in Matrix; scope decides which one is sent.
	if e.scope != "override" && e.scope != "underride" {
		conditions = nil
	}
	pattern := e.pattern
	if e.scope != "content" {
		pattern = ""
	}
	return matrix.PushRuleDraft{
		Scope: e.scope, RuleID: e.ruleID, Pattern: pattern,
		Conditions: conditions, Actions: e.actions(),
	}
}

func (e *pushRuleEditor) inputHint() string {
	switch e.condition {
	case condEventMatch:
		return "输入框填条件 key 或 pattern，点对应行写入"
	case condMemberCount:
		return "输入框填人数比较（如 2 / >=2）"
	case condNotifPermission:
		return "输入框填 key（默认 room）"
	default:
		return "输入框填规则 ID、pattern 或条件值，点对应行写入"
	}
}

func (c *Controller) pushEditorRows() []overlayRow {
	e := &c.pushEditor
	d := e.draft()
	rows := []overlayRow{
		{Key: "push:ed:scope", Label: "作用域：" + e.scope, Sub: "点击循环 5 个 scope"},
		{Key: "push:ed:id", Label: "规则 ID：" + orDefault(e.ruleID, "未设置"), Sub: "输入框填 ID 后点本行写入"},
		{Key: "push:ed:pattern", Label: "pattern：" + orDefault(e.pattern, "无"), Sub: "content 规则的关键词（支持通配符）"},
		{Key: "push:ed:cond", Label: "条件类型：" + string(e.condition), Sub: "点击循环 event_match / 显示名 / 人数 / 权限"},
		{Key: "push:ed:condkey", Label: "条件 key：" + orDefault(e.condKey, "无"), Sub: "如 type / content.body / room_id"},
		{Key: "push:ed:condval", Label: "条件值：" + orDefault(e.condValue, "无"), Sub: e.inputHint()},
		{Key: "push:ed:act:notify", Label: boolMark(e.notify) + " notify", Sub: "动作：通知"},
		{Key: "push:ed:act:dontnotify", Label: boolMark(e.dontNotify) + " dont_notify", Sub: "动作：静音（与其它动作互斥）"},
		{Key: "push:ed:act:highlight", Label: boolMark(e.highlight) + " highlight", Sub: "动作：高亮 set_tweak"},
		{Key: "push:ed:act:sound", Label: boolMark(e.sound) + " sound", Sub: "动作：提示音 set_tweak"},
		{Key: "push:ed:save", Label: "保存规则", Sub: pushEditorSummary(d)},
		{Key: "push:list", Label: "‹ 返回通知规则"},
	}
	return rows
}

func pushEditorSummary(d matrix.PushRuleDraft) string {
	parts := []string{d.Scope + "/" + d.RuleID}
	if d.Pattern != "" {
		parts = append(parts, "pattern="+d.Pattern)
	}
	parts = append(parts, itoa(len(d.Conditions))+" 个条件", itoa(len(d.Actions))+" 个动作")
	return strings.Join(parts, " · ")
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func boolMark(on bool) string {
	if on {
		return "✓"
	}
	return "○"
}

func (c *Controller) showPushEditor() {
	c.openList("推送规则编辑器", c.pushEditorRows())
}

// pushEditorAction handles push:ed:* keys. It runs on the UI thread; only
// the final save goes out on a goroutine and reports back via postUI.
func (c *Controller) pushEditorAction(key string) {
	e := &c.pushEditor
	value := strings.TrimSpace(c.modalInput.Value())
	switch key {
	case "ed:new":
		c.pushEditor = newPushRuleEditor()
		c.showPushEditor()
		return
	case "ed:scope":
		e.cycleScope()
	case "ed:cond":
		e.cycleCondition()
	case "ed:id":
		e.ruleID = value
	case "ed:pattern":
		e.pattern = value
	case "ed:condkey":
		e.condKey = value
	case "ed:condval":
		e.condValue = value
	case "ed:act:notify":
		e.notify = !e.notify
		if e.notify {
			e.dontNotify = false
		}
	case "ed:act:dontnotify":
		e.dontNotify = !e.dontNotify
		if e.dontNotify {
			e.notify = false
		}
	case "ed:act:highlight":
		e.highlight = !e.highlight
	case "ed:act:sound":
		e.sound = !e.sound
	case "ed:save":
		d := e.draft()
		if d.RuleID == "" {
			c.showToast("先在输入框填规则 ID 并点击「规则 ID」行")
			return
		}
		if len(d.Actions) == 0 {
			c.showToast("至少选择一个动作")
			return
		}
		if c.session == nil {
			c.showToast("通知规则需要连接 homeserver")
			return
		}
		go func() {
			err := c.session.SavePushRule(c.ctx, d)
			c.postUI(func() {
				if err != nil {
					c.showToast("保存失败：" + err.Error())
					return
				}
				c.showToast("规则已保存")
				c.showPushRules()
			})
		}()
		return
	default:
		if strings.HasPrefix(key, "ed:load|") {
			parts := strings.SplitN(strings.TrimPrefix(key, "ed:load|"), "|", 2)
			if len(parts) == 2 {
				c.pushMu.RLock()
				rules := c.pushRules[parts[0]]
				c.pushMu.RUnlock()
				for _, r := range rules {
					if r.RuleID == parts[1] && !r.Default {
						e.load(r, parts[0])
						c.showPushEditor()
						return
					}
				}
				c.showToast("找不到可编辑的自定义规则")
			}
		}
		return
	}
	c.showPushEditor()
}
