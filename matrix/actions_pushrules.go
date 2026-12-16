package matrix

import "context"

// Session-side push rule facade: the UI only sees detached rule values and
// never constructs a /pushrules URL.
func (s *Session) PushRules(ctx context.Context) (map[string][]PushRule, error) {
	if err := s.requireClient(); err != nil {
		return nil, err
	}
	return s.Client.PushRules(ctx)
}

func (s *Session) SetPushRuleEnabled(ctx context.Context, scope, ruleID string, enabled bool) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.SetPushRuleEnabled(ctx, scope, ruleID, enabled)
}

func (s *Session) AddPushRuleKeyword(ctx context.Context, pattern string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.AddPushRuleKeyword(ctx, pattern)
}

// SavePushRule upserts a full condition/actions draft from the settings UI.
func (s *Session) SavePushRule(ctx context.Context, d PushRuleDraft) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.PutPushRule(ctx, d)
}

func (s *Session) DeletePushRule(ctx context.Context, scope, ruleID string) error {
	if err := s.requireClient(); err != nil {
		return err
	}
	return s.Client.DeletePushRule(ctx, scope, ruleID)
}
