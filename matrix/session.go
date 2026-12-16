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
	crypto *Crypto
	txnSeq atomic.Uint64
	// Composer Markdown is turned into org.matrix.custom.html on send. Plain
	// text never produces a formatted_body, so legacy clients are unaffected.
	richFormatting bool
}

func NewSession(c *Client, s *Store) *Session {
	return &Session{Client: c, Store: s, richFormatting: true}
}

func (s *Session) SetRichFormatting(on bool) { s.richFormatting = on }

func (s *Session) formatText(body string) (string, string) {
	if !s.richFormatting {
		return body, ""
	}
	return MarkdownToMatrix(body)
}

// AttachCrypto enables E2EE for this session. Nil leaves everything
// plaintext, which is what demo mode and token-less runs use.
func (s *Session) AttachCrypto(cr *Crypto) { s.crypto = cr }

// Run long-polls /sync until the context is cancelled. Transient failures
// back off instead of spinning a hot loop against an unreachable server.
func (s *Session) Run(ctx context.Context) {
	defer s.Store.MaybePersist(true)
	backoff := 500 * time.Millisecond
	joinedChecked := false
	for {
		if ctx.Err() != nil {
			return
		}
		since := s.Store.Since()
		resp, err := s.Client.Sync(ctx, since)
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
		// to-device room keys must be consumed before the timeline that uses
		// them is folded into the store.
		if s.crypto != nil {
			s.crypto.ProcessSync(ctx, resp, since)
		}
		// A limited timeline means the server skipped events. Remember the
		// prev_batch cursor so /messages can fill the gap on demand.
		for id, joined := range resp.Rooms.Join {
			if joined.Timeline.Limited && joined.Timeline.PrevBatch != "" {
				s.Store.SetHistoryToken(id, joined.Timeline.PrevBatch)
			}
		}
		s.Store.ApplySync(resp)
		// Key requests need the network, so they run after the store lock
		// is released by ApplySync.
		if s.crypto != nil {
			s.crypto.RequestMissingKeys(ctx)
		}
		s.Store.MaybePersist(false)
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
	plain, formatted := s.formatText(body)
	txn := s.nextTxn()
	s.Store.AddLocalFormatted(roomID, plain, formatted, txn)

	var eventID string
	var err error
	if s.crypto != nil && s.crypto.RoomEncrypted(roomID) {
		content, encErr := s.crypto.EncryptTextFormatted(ctx, roomID, plain, formatted)
		if encErr != nil {
			s.Store.FailLocal(roomID, txn)
			return encErr
		}
		eventID, err = s.Client.SendEvent(ctx, roomID, "m.room.encrypted", content, txn)
	} else {
		content := AddFormatted(map[string]any{"msgtype": "m.text", "body": plain}, formatted)
		eventID, err = s.Client.SendEvent(ctx, roomID, "m.room.message", content, txn)
	}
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
	// /read_markers sets both m.read and m.fully_read. Homeservers reject
	// m.fully_read written through the account_data API (M_BAD_JSON 405 on
	// Synapse), so there is no second request here.
	if s.Client != nil {
		_ = s.Client.MarkRead(ctx, roomID, eventID)
	}
}
