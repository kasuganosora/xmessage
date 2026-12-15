package matrix

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// Session couples the transport to the store. It is the only component that
// starts goroutines; the UI never talks to the network directly.
type Session struct {
	Client *Client
	Store  *Store
	txnSeq atomic.Uint64
}

func NewSession(c *Client, s *Store) *Session {
	return &Session{Client: c, Store: s}
}

// Run long-polls /sync until the context is cancelled. Transient failures
// back off instead of spinning a hot loop against an unreachable server.
func (s *Session) Run(ctx context.Context) {
	backoff := 500 * time.Millisecond
	joinedChecked := false
	for {
		if ctx.Err() != nil {
			return
		}
		resp, err := s.Client.Sync(ctx, s.Store.Since())
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var me *MatrixError
			fatal := errors.As(err, &me) &&
				(me.Code == "M_UNKNOWN_TOKEN" || me.Code == "M_MISSING_TOKEN")
			if fatal {
				s.Store.SetConnected(false, "令牌已失效，请重新登录")
				return
			}
			s.Store.SetConnected(false, err.Error())
			// M_LIMIT_EXCEEDED carries retry_after_ms; retrying sooner just
			// earns another 429 and a longer exponential backoff.
			if errors.As(err, &me) && me.RetryAfterMS > 0 {
				wait := time.Duration(me.RetryAfterMS) * time.Millisecond
				if wait > 10*time.Second {
					wait = 10 * time.Second
				}
				if wait > backoff {
					backoff = wait
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 10*time.Second {
				backoff *= 2
				if backoff > 10*time.Second {
					backoff = 10 * time.Second
				}
			}
			continue
		}
		backoff = 500 * time.Millisecond
		s.Store.SetConnected(true, "")
		s.Store.ApplySync(resp)
		// Some servers answer the first /sync with no rooms at all. Ask once
		// for the joined-room IDs so the list is not empty until a later sync.
		if !joinedChecked {
			joinedChecked = true
			if len(s.Store.Snapshot().Rooms) == 0 {
				if ids, err := s.Client.JoinedRooms(ctx); err == nil {
					s.Store.EnsureRooms(ids)
				}
			}
		}
	}
}

func (s *Session) nextTxn() string {
	return fmt.Sprintf("matrix-client-%d-%d", time.Now().UnixNano(), s.txnSeq.Add(1))
}

// Send shows an optimistic echo, delivers the event, then reconciles the row.
// A failed send stays in the transcript marked as failed instead of vanishing.
func (s *Session) Send(ctx context.Context, roomID, body string) error {
	if s.Client == nil {
		return fmt.Errorf("未连接 homeserver（当前为演示模式）")
	}
	txn := s.nextTxn()
	s.Store.AddLocal(roomID, body, txn)
	eventID, err := s.Client.Send(ctx, roomID, body, txn)
	if err != nil {
		s.Store.FailLocal(roomID, txn)
		return err
	}
	s.Store.ResolveLocal(roomID, txn, eventID)
	return nil
}

// MarkRead clears the local badge and informs the homeserver.
func (s *Session) MarkRead(ctx context.Context, roomID, eventID string) {
	s.Store.MarkRead(roomID)
	if s.Client != nil {
		_ = s.Client.MarkRead(ctx, roomID, eventID)
	}
}
