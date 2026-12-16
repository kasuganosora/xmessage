package matrix

import (
	"context"
	"fmt"
)

// Verification facades: the panel never sees the Olm machine or the mautrix
// verification helper, only a detached state snapshot.
func (s *Session) verificationManager() (*VerificationManager, error) {
	if s.crypto == nil || s.crypto.verification == nil {
		return nil, fmt.Errorf("端到端加密未启用，无法进行交互式验证")
	}
	return s.crypto.verification, nil
}

func (s *Session) VerificationState() VerificationState {
	if s.crypto == nil || s.crypto.verification == nil {
		return VerificationState{}
	}
	return s.crypto.verification.Snapshot()
}

func (s *Session) StartVerification(ctx context.Context, userID string) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.Start(ctx, userID)
}

func (s *Session) StartInRoomVerification(ctx context.Context, roomID, userID string) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.StartInRoom(ctx, roomID, userID)
}

func (s *Session) AcceptVerification(ctx context.Context) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.Accept(ctx)
}

func (s *Session) BeginSAS(ctx context.Context) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.BeginSAS(ctx)
}

func (s *Session) ConfirmSAS(ctx context.Context) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.Confirm(ctx)
}

func (s *Session) CancelVerification(ctx context.Context) error {
	v, err := s.verificationManager()
	if err != nil {
		return err
	}
	return v.Cancel(ctx)
}

func (s *Session) DismissVerification(ctx context.Context) {
	if v, err := s.verificationManager(); err == nil {
		v.Dismiss(ctx)
	}
}

// DMPeer returns the other user in a direct conversation. The display-name
// map is populated from membership events and includes ourselves, so any key
// that is not our own user ID is the peer.
func (s *Session) DMPeer(roomID string) string {
	st := s.Store.Snapshot()
	for _, r := range st.Rooms {
		if r.ID != roomID || !r.Direct {
			continue
		}
		for userID := range r.DisplayName {
			if userID != st.UserID {
				return userID
			}
		}
	}
	return ""
}
