package panel

import (
	"strings"
	"testing"

	"matrix-client/matrix"
)

func TestPushEditorRowsCoverScopeConditionsAndActions(t *testing.T) {
	c := formController(t)
	c.pushEditor = newPushRuleEditor()
	rows := c.pushEditorRows()
	keys := map[string]bool{}
	for _, r := range rows {
		keys[r.Key] = true
	}
	for _, k := range []string{"push:ed:scope", "push:ed:id", "push:ed:pattern",
		"push:ed:cond", "push:ed:condkey", "push:ed:condval", "push:ed:act:notify",
		"push:ed:act:dontnotify", "push:ed:act:highlight", "push:ed:act:sound",
		"push:ed:save", "push:list"} {
		if !keys[k] {
			t.Errorf("editor missing %s", k)
		}
	}
}

func TestPushEditorStateCyclesAndDraft(t *testing.T) {
	c := formController(t)
	c.pushEditor = newPushRuleEditor()
	e := &c.pushEditor
	e.cycleScope()
	if e.scope != "content" {
		t.Fatalf("scope cycle = %s", e.scope)
	}
	e.ruleID, e.pattern = "kw.test", "hello"
	d := e.draft()
	if d.Pattern != "hello" || len(d.Conditions) != 0 || len(d.Actions) != 1 {
		t.Fatalf("content draft = %+v", d)
	}
	// Scope and conditions are mutually exclusive on the wire.
	e.scope, e.condition, e.condKey, e.condValue = "override", condEventMatch, "type", "m.room.message"
	e.highlight, e.sound = true, true
	d = e.draft()
	if d.Pattern != "" || len(d.Conditions) != 1 || d.Conditions[0]["kind"] != "event_match" || len(d.Actions) != 3 {
		t.Fatalf("override draft = %+v", d)
	}
	e.dontNotify = true
	if a := e.actions(); len(a) != 1 || a[0] != "dont_notify" {
		t.Fatalf("dont_notify must be exclusive: %+v", a)
	}
}

func TestPushEditorActionHandlesInputAndToggles(t *testing.T) {
	c := formController(t)
	c.pushEditor = newPushRuleEditor()
	c.modalInput.SetValue("custom.rule")
	c.pushEditorAction("ed:id")
	c.modalInput.SetValue("content.body")
	c.pushEditorAction("ed:condkey")
	c.pushEditorAction("ed:cond")
	c.pushEditorAction("ed:act:highlight")
	if c.pushEditor.ruleID != "custom.rule" || c.pushEditor.condKey != "content.body" ||
		c.pushEditor.condition != condEventMatch || !c.pushEditor.highlight {
		t.Fatalf("editor state = %+v", c.pushEditor)
	}
	rows := c.ovRows
	found := false
	for _, r := range rows {
		if strings.Contains(r.Label, "custom.rule") {
			found = true
		}
	}
	if !found {
		t.Fatalf("editor sheet not refreshed: %+v", rows)
	}
}

func TestPushEditorLoadsExistingRule(t *testing.T) {
	c := formController(t)
	c.pushMu.Lock()
	c.pushRules = map[string][]matrix.PushRule{"override": {{
		RuleID: "custom.one", Enabled: true,
		Conditions: []map[string]any{{"kind": "event_match", "key": "type", "pattern": "m.room.message"}},
		Actions:    []any{"notify", map[string]any{"set_tweak": "highlight"}},
	}}}
	c.pushMu.Unlock()
	c.pushEditorAction("ed:load|override|custom.one")
	e := c.pushEditor
	if e.ruleID != "custom.one" || e.scope != "override" ||
		e.condition != condEventMatch || e.condValue != "m.room.message" ||
		!e.notify || !e.highlight {
		t.Fatalf("loaded editor = %+v", e)
	}
}

func TestPushEditorConditionKinds(t *testing.T) {
	e := newPushRuleEditor()
	e.condition, e.condValue = condMemberCount, ">=2"
	if c := e.conditions(); len(c) != 1 || c[0]["is"] != ">=2" {
		t.Fatalf("member count condition = %+v", c)
	}
	e.condition = condNotifPermission
	if c := e.conditions(); c[0]["key"] != "room" {
		t.Fatalf("permission condition = %+v", c)
	}
	e.condition = condDisplayName
	if c := e.conditions(); c[0]["kind"] != "contains_display_name" {
		t.Fatalf("display name condition = %+v", c)
	}
	e.condition = condNone
	if c := e.conditions(); c != nil {
		t.Fatalf("none condition = %+v", c)
	}
}
