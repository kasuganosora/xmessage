package panel

import (
	"fmt"
	"strings"

	"matrix-client/matrix"
)

// Push-rule sheet. Rules come from account_data m.push_rules; /sync filters
// that section out, so they are read on demand when the sheet opens.

func (c *Controller) showPushRules() {
	if c.session == nil {
		c.showToast("通知规则需要连接 homeserver")
		return
	}
	c.openList("通知规则", []overlayRow{{Key: "hint", Label: "正在读取推送规则…"}})
	epoch := c.ovEpoch()
	go func() {
		rules, err := c.session.PushRules(c.ctx)
		if err != nil {
			c.postUI(func() { c.showToast("读取通知规则失败：" + err.Error()) })
			return
		}
		c.pushMu.Lock()
		c.pushRules = rules
		c.pushMu.Unlock()
		rows := []overlayRow{
			{Key: "push:add", Label: "添加关键词高亮", Sub: "在上方输入框填写关键词后点击本行"},
			{Key: "push:ed:new", Label: "打开完整规则编辑器", Sub: "编辑 condition / actions / scope 并保存"},
		}
		for _, scope := range matrix.PushRuleScopes() {
			for _, r := range rules[scope] {
				if len(rows) >= 40 {
					break
				}
				label := r.RuleID
				if r.Pattern != "" {
					label = r.Pattern
				}
				state := "○ 停用"
				if r.Enabled {
					state = "✓ 启用"
				}
				rows = append(rows, overlayRow{
					Key:   "push:toggle|" + scope + "|" + r.RuleID,
					Label: state + " · " + label,
					Sub:   scope + " · " + pushRuleActions(r),
				})
				if !r.Default {
					rows = append(rows,
						overlayRow{
							Key:   "push:ed:load|" + scope + "|" + r.RuleID,
							Label: "编辑规则 " + label, Sub: "载入完整编辑器",
						},
						overlayRow{
							Key:   "push:delete|" + scope + "|" + r.RuleID,
							Label: "删除规则 " + label, Sub: "只影响自定义规则",
						})
				}
			}
		}
		rows = append(rows, overlayRow{Key: "tool:settings", Label: "‹ 返回设置"})
		c.publishUI(epoch, func() { c.openList("通知规则", rows) })
	}()
}

func pushRuleActions(r matrix.PushRule) string {
	if len(r.Actions) == 0 {
		return "无动作"
	}
	for _, a := range r.Actions {
		if m, ok := a.(map[string]any); ok && m["set_tweak"] == "highlight" {
			return "高亮并通知"
		}
	}
	for _, a := range r.Actions {
		if a == "dont_notify" {
			return "静音"
		}
		if a == "notify" {
			return "通知"
		}
	}
	return fmt.Sprintf("%d 个动作", len(r.Actions))
}

func (c *Controller) pushRuleAction(key string) {
	if key == "list" {
		c.showPushRules()
		return
	}
	if strings.HasPrefix(key, "ed:") {
		c.pushEditorAction(key)
		return
	}
	if c.session == nil {
		c.showToast("通知规则需要连接 homeserver")
		return
	}
	if key == "add" {
		pattern := strings.TrimSpace(c.modalInput.Value())
		if pattern == "" {
			c.showToast("先在输入框填写关键词")
			return
		}
		go func() {
			err := c.session.AddPushRuleKeyword(c.ctx, pattern)
			c.postUI(func() {
				if err != nil {
					c.showToast("添加失败：" + err.Error())
					return
				}
				c.showToast("已添加关键词规则")
				c.showPushRules()
			})
		}()
		return
	}
	parts := strings.SplitN(key, "|", 3)
	if len(parts) != 3 {
		return
	}
	op, scope, id := parts[0], parts[1], parts[2]
	switch op {
	case "toggle":
		enabled := !c.pushRuleEnabled(scope, id)
		go func() {
			err := c.session.SetPushRuleEnabled(c.ctx, scope, id, enabled)
			c.postUI(func() {
				if err != nil {
					c.showToast("修改失败：" + err.Error())
					return
				}
				c.showPushRules()
			})
		}()
	case "delete":
		go func() {
			err := c.session.DeletePushRule(c.ctx, scope, id)
			c.postUI(func() {
				if err != nil {
					c.showToast("删除失败：" + err.Error())
					return
				}
				c.showToast("规则已删除")
				c.showPushRules()
			})
		}()
	}
}

// pushRuleEnabled reads the last fetched snapshot so a click can toggle a
// rule without an extra round trip before the /pushrules PUT.
func (c *Controller) pushRuleEnabled(scope, id string) bool {
	c.pushMu.RLock()
	defer c.pushMu.RUnlock()
	for _, r := range c.pushRules[scope] {
		if r.RuleID == id {
			return r.Enabled
		}
	}
	return false
}
