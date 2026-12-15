package matrix

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests are environment-gated and talk to a disposable homeserver.
// No address, token or account name lives in the repository.
//
//	MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
//	MATRIX_TEST_USER=some-user MATRIX_TEST_PASSWORD=some-password \
//	MATRIX_TEST_USER_B=other-user MATRIX_TEST_PASSWORD_B=other-password \
//	go test -tags goolm ./matrix -run TestRealMediaAndE2EE -v

type realCreds struct {
	server                     string
	userA, passA, userB, passB string
	tokenA, tokenB             string
}

func realCredentials(t *testing.T) realCreds {
	t.Helper()
	cr := realCreds{
		server: os.Getenv("MATRIX_TEST_HOMESERVER"),
		userA:  os.Getenv("MATRIX_TEST_USER"), passA: os.Getenv("MATRIX_TEST_PASSWORD"),
		userB: os.Getenv("MATRIX_TEST_USER_B"), passB: os.Getenv("MATRIX_TEST_PASSWORD_B"),
		tokenA: os.Getenv("MATRIX_TEST_TOKEN_A"), tokenB: os.Getenv("MATRIX_TEST_TOKEN_B"),
	}
	pairOK := cr.server != "" && ((cr.tokenA != "" && cr.tokenB != "") ||
		(cr.userA != "" && cr.passA != "" && cr.userB != "" && cr.passB != ""))
	if !pairOK {
		t.Skip("set MATRIX_TEST_HOMESERVER and either a token pair or a user/password pair")
	}
	return cr
}

func loginReal(t *testing.T, ctx context.Context, server, token, user, password string) *Client {
	t.Helper()
	c, err := NewClient(server, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		c.Token = token
		if _, err := c.Whoami(ctx); err != nil {
			t.Fatalf("whoami: %v", err)
		}
	} else {
		// A shared test homeserver may still be rate-limiting from an earlier
		// run; honour retry_after_ms instead of failing the whole chain.
		for attempt := 0; attempt < 10; attempt++ {
			if err = c.Login(ctx, user, password); err == nil {
				break
			}
			var me *MatrixError
			if !errors.As(err, &me) || me.Code != "M_LIMIT_EXCEEDED" {
				break
			}
			wait := time.Duration(me.RetryAfterMS) * time.Millisecond
			if wait <= 0 || wait > 10*time.Second {
				wait = time.Second
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(wait):
			}
		}
		if err != nil {
			t.Fatalf("login %s: %v", user, err)
		}
	}
	if c.DeviceID == "" {
		t.Fatalf("no device_id available for %s", user)
	}
	c.SyncTimeout = 2 * time.Second
	return c
}

// pollSync is the exact order Session.Run uses: crypto to-device handling
// must happen before the same timeline is folded into the store.
func pollSync(t *testing.T, ctx context.Context, c *Client, st *Store, cr *Crypto) *SyncResponse {
	t.Helper()
	since := st.Since()
	resp, err := c.Sync(ctx, since)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	encState := 0
	for _, joined := range resp.Rooms.Join {
		for _, ev := range joined.State.Events {
			if ev.Type == "m.room.encryption" {
				encState++
			}
		}
		for _, ev := range joined.Timeline.Events {
			if ev.Type == "m.room.encryption" {
				encState++
			}
		}
	}
	t.Logf("sync: join=%d enc_state=%d to_device=%d otk=%+v device_changes=%d",
		len(resp.Rooms.Join), encState, len(resp.ToDevice.Events),
		resp.DeviceOTKCount, len(resp.DeviceLists.Changed))
	if cr != nil {
		cr.ProcessSync(ctx, resp, since)
	}
	st.ApplySync(resp)
	return resp
}

// doRateLimited retries setup calls that a shared homeserver may throttle on
// repeated runs, honouring retry_after_ms instead of failing the chain.
func doRateLimited(t *testing.T, ctx context.Context, c *Client,
	method, path string, body, out any) error {
	t.Helper()
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		if err = c.do(ctx, method, path, body, out); err == nil {
			return nil
		}
		var me *MatrixError
		if !errors.As(err, &me) || me.Code != "M_LIMIT_EXCEEDED" {
			return err
		}
		wait := time.Duration(me.RetryAfterMS) * time.Millisecond
		if wait <= 0 || wait > 10*time.Second {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	return err
}

func stateKey(identity string) string {
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:8])
}

func lastBody(st *Store, roomID string) string {
	rows := st.Snapshot().Messages[roomID]
	if len(rows) == 0 {
		return ""
	}
	return rows[len(rows)-1].Body
}

func TestRealMediaAndE2EE(t *testing.T) {
	creds := realCredentials(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	alice := loginReal(t, ctx, creds.server, creds.tokenA, creds.userA, creds.passA)
	bob := loginReal(t, ctx, creds.server, creds.tokenB, creds.userB, creds.passB)
	storeA, storeB := NewStore(), NewStore()
	storeA.SetIdentity(alice.UserID, alice.Server)
	storeB.SetIdentity(bob.UserID, bob.Server)

	// A fresh encrypted room with both devices present.
	var created struct {
		RoomID string `json:"room_id"`
	}
	err := doRateLimited(t, ctx, alice, http.MethodPost, apiPrefix+"/createRoom", map[string]any{
		"name":   fmt.Sprintf("e2ee-check-%d", time.Now().UnixNano()),
		"preset": "trusted_private_chat",
		"invite": []string{bob.UserID},
		"initial_state": []map[string]any{{
			"type": "m.room.encryption", "state_key": "",
			"content": map[string]any{"algorithm": "m.megolm.v1.aes-sha2"},
		}},
	}, &created)
	if err != nil || created.RoomID == "" {
		t.Fatalf("createRoom: %v / %+v", err, created)
	}
	roomID := created.RoomID
	if err := doRateLimited(t, ctx, bob, http.MethodPost,
		apiPrefix+"/rooms/"+roomID+"/join", map[string]any{}, nil); err != nil {
		t.Fatalf("join: %v", err)
	}

	// Key the persistent crypto state by device ID: that is the identity an
	// Olm account belongs to. A token pair and a user/password pair can point
	// at the same device, and deriving the path from credential strings would
	// silently create a fresh account for an existing device, whose server
	// one-time keys the new account cannot use.
	stateRoot := os.Getenv("MATRIX_TEST_STATE_DIR")
	if stateRoot == "" {
		stateRoot = filepath.Join(os.TempDir(), "matrix-client-e2ee-test")
	}
	stateA := filepath.Join(stateRoot, stateKey(alice.DeviceID), "crypto.json")
	stateB := filepath.Join(stateRoot, stateKey(bob.DeviceID), "crypto.json")
	crA, err := NewCrypto(ctx, alice, storeA, alice.DeviceID, stateA)
	if err != nil {
		t.Fatalf("alice crypto: %v", err)
	}
	crB, err := NewCrypto(ctx, bob, storeB, bob.DeviceID, stateB)
	if err != nil {
		t.Fatalf("bob crypto: %v", err)
	}
	sessA, sessB := NewSession(alice, storeA), NewSession(bob, storeB)
	sessA.AttachCrypto(crA)
	sessB.AttachCrypto(crB)

	// Initial polls upload device keys / OTKs and record the encryption state.
	// A room created moments ago can land in an incremental sync rather
	// than the initial snapshot. The real sync loop keeps polling, so wait
	// until both devices have seen m.room.encryption and the membership.
	// A long-lived pair of test devices accumulates many encrypted rooms;
	// an incremental sync may only surface a few of them at a time, so keep
	// polling until both crypto layers have seen this room's state.
	for attempt := 0; attempt < 20; attempt++ {
		pollSync(t, ctx, bob, storeB, crB)
		pollSync(t, ctx, alice, storeA, crA)
		if crA.RoomEncrypted(roomID) && crB.RoomEncrypted(roomID) {
			break
		}
	}
	if !crA.RoomEncrypted(roomID) || !crB.RoomEncrypted(roomID) {
		t.Fatalf("a crypto layer did not learn the room is encrypted: alice=%v bob=%v",
			crA.RoomEncrypted(roomID), crB.RoomEncrypted(roomID))
	}
	t.Logf("encrypted room %s, alice device=%s, bob device=%s", roomID, alice.DeviceID, bob.DeviceID)

	// --- encrypted text, alice -> bob ---
	secret := "端到端加密文本 " + fmt.Sprint(time.Now().UnixNano())
	if err := sessA.Send(ctx, roomID, secret); err != nil {
		t.Fatalf("encrypted send: %v", err)
	}
	pollSync(t, ctx, bob, storeB, crB)
	if got := lastBody(storeB, roomID); got != secret {
		t.Fatalf("bob decrypted %q, want %q; decrypt error=%q; rows=%+v", got, secret,
			crB.LastDecryptError(), storeB.Snapshot().Messages[roomID])
	}
	// The wire must be ciphertext, never the plaintext body.
	var timeline struct {
		Chunk []struct {
			Type    string         `json:"type"`
			Content map[string]any `json:"content"`
		} `json:"chunk"`
	}
	if err := bob.do(ctx, http.MethodGet,
		apiPrefix+"/rooms/"+roomID+"/messages?dir=b&limit=20", nil, &timeline); err != nil {
		t.Fatalf("messages: %v", err)
	}
	found := false
	for _, ev := range timeline.Chunk {
		if ev.Type == "m.room.encrypted" {
			found = true
			if ev.Content["algorithm"] != "m.megolm.v1.aes-sha2" || ev.Content["ciphertext"] == nil {
				t.Errorf("bad encrypted event: %+v", ev.Content)
			}
		}
		if strings.Contains(fmt.Sprint(ev.Content["body"]), secret) {
			t.Error("plaintext body leaked into the timeline")
		}
	}
	if !found {
		t.Error("no m.room.encrypted event on the wire")
	}

	// --- encrypted attachment, alice -> bob ---
	payload := []byte("attachment-bytes-" + fmt.Sprint(time.Now().UnixNano()))
	path := filepath.Join(t.TempDir(), "secret.bin")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sessA.SendAttachment(ctx, roomID, path); err != nil {
		t.Fatalf("encrypted attachment send: %v", err)
	}
	pollSync(t, ctx, bob, storeB, crB)
	rows := storeB.Snapshot().Messages[roomID]
	last := rows[len(rows)-1]
	if last.Attachment == nil || len(last.Attachment.EncryptedFile) == 0 {
		t.Fatalf("bob did not see an encrypted media event: %+v", last)
	}
	t.Logf("bob attachment: uri=%q kind=%q mime=%q file=%v",
		last.Attachment.URI, last.Kind, last.Attachment.MimeType, last.Attachment.EncryptedFile != nil)
	got, _, err := sessB.FetchAttachment(ctx, last, false)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("FetchAttachment = %q / %v, want %q", got, err, payload)
	}

	// --- plain media in an unencrypted room ---
	var plainRoom struct {
		RoomID string `json:"room_id"`
	}
	if err := doRateLimited(t, ctx, alice, http.MethodPost, apiPrefix+"/createRoom",
		map[string]any{"preset": "public_chat", "name": "media-check"}, &plainRoom); err != nil {
		t.Fatalf("plain createRoom: %v", err)
	}
	if err := sessA.SendAttachment(ctx, plainRoom.RoomID, path); err != nil {
		t.Fatalf("plain attachment send: %v", err)
	}
	// A fresh device (no crypto hook) receives the media event and downloads it.
	pollSync(t, ctx, alice, storeA, crA)
	plainRows := storeA.Snapshot().Messages[plainRoom.RoomID]
	var mediaRow Message
	for _, m := range plainRows {
		if m.Attachment != nil && m.Attachment.URI != "" {
			mediaRow = m
		}
	}
	if mediaRow.ID == "" {
		t.Fatalf("plain media event missing: %+v", plainRows)
	}
	fetched, _, err := sessA.FetchAttachment(ctx, mediaRow, false)
	if err != nil || string(fetched) != string(payload) {
		t.Fatalf("plain FetchAttachment = %q / %v", fetched, err)
	}

	// --- restart alice's crypto store, then decrypt a new bob message ---
	crA2, err := NewCrypto(ctx, alice, storeA, alice.DeviceID, stateA)
	if err != nil {
		t.Fatalf("restart crypto: %v", err)
	}
	sessA.AttachCrypto(crA2)
	reply := "重启后仍能解密 " + fmt.Sprint(time.Now().UnixNano())
	if err := sessB.Send(ctx, roomID, reply); err != nil {
		t.Fatalf("bob encrypted send: %v", err)
	}
	pollSync(t, ctx, alice, storeA, crA2)
	if got := lastBody(storeA, roomID); got != reply {
		t.Errorf("after restart alice decrypted %q, want %q", got, reply)
	}
}

// TestRealCrossSigning verifies the advanced E2EE path against a real
// homeserver: UIA-backed cross-signing setup, SSSS recovery key round-trip,
// seed export/import and device trust listing.
func TestRealCrossSigning(t *testing.T) {
	creds := realCredentials(t)
	password := os.Getenv("MATRIX_TEST_PASSWORD_A")
	if password == "" {
		t.Skip("set MATRIX_TEST_PASSWORD_A for the UIA cross-signing test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := loginReal(t, ctx, creds.server, creds.tokenA, creds.userA, creds.passA)
	c.Password = password
	st := NewStore()
	st.SetIdentity(c.UserID, c.Server)
	stateRoot := os.Getenv("MATRIX_TEST_STATE_DIR")
	if stateRoot == "" {
		stateRoot = filepath.Join(os.TempDir(), "matrix-client-e2ee-test")
	}
	// Match the media/E2EE test's per-device state directory exactly: a
	// second Olm account for one device ID makes the server reject the keys.
	state := filepath.Join(stateRoot, stateKey(c.DeviceID), "crypto.json")
	cr, err := NewCrypto(ctx, c, st, c.DeviceID, state)
	if err != nil {
		t.Fatalf("crypto init: %v", err)
	}
	key, err := cr.SetupCrossSigning(ctx)
	if err != nil {
		t.Fatalf("cross-signing setup: %v", err)
	}
	if key == "" {
		t.Fatal("empty recovery key")
	}
	if got, err := cr.ExportRecoveryKey(); err != nil || got != key {
		t.Fatalf("export recovery key: %q / %v", got, err)
	}
	if err := cr.ImportRecoveryKey(ctx, key); err != nil {
		t.Fatalf("verify recovery key: %v", err)
	}
	seeds, err := cr.ExportSeeds()
	if err != nil || seeds == "" {
		t.Fatalf("export seeds: %q / %v", seeds, err)
	}
	if err := cr.ImportSeeds(ctx, seeds); err != nil {
		t.Fatalf("import seeds: %v", err)
	}
	devices := cr.Devices(ctx)
	if len(devices) == 0 {
		t.Fatal("device list is empty")
	}
	t.Logf("cross-signing ready, %d devices: %v", len(devices), devices)
}
