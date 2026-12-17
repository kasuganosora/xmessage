package panel

import (
	"errors"
	"testing"
	"time"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render/capture"

	"matrix-client/matrix"
)

func TestLoginRequestValid(t *testing.T) {
	cases := []struct {
		req  LoginRequest
		mode int
		want string
	}{
		{LoginRequest{}, loginModePassword, "先填写 homeserver 地址"},
		{LoginRequest{Server: "https://example.org"}, loginModePassword, "先填写用户 ID"},
		{LoginRequest{Server: "https://example.org", User: "@me:example.org"}, loginModePassword, "先填写密码"},
		{LoginRequest{Server: "https://example.org", User: "@me:example.org", Password: "pw"}, loginModePassword, ""},
		{LoginRequest{Server: "https://example.org"}, loginModeToken, "先填写 access token"},
		{LoginRequest{Server: "https://example.org", Token: "tok"}, loginModeToken, ""},
	}
	for _, tc := range cases {
		if got := loginRequestValid(tc.req, tc.mode); got != tc.want {
			t.Fatalf("%+v mode=%d: %q, want %q", tc.req, tc.mode, got, tc.want)
		}
	}
}

func TestLoginFormGeometry(t *testing.T) {
	c := testController()
	c.ovKind = ovLogin
	b := c.overlayBounds(c.width, c.height)
	if b.Width != 480 || b.Height != 520 {
		t.Fatalf("login bounds = %+v", b)
	}
	for i := 0; i < 3; i++ {
		if r := c.loginTabRect(b, i); !inside(r, b) {
			t.Fatalf("tab %d outside panel: %+v", i, r)
		}
	}
	for i := 0; i < 3; i++ {
		if r := c.loginFieldRect(b, i); !inside(r, b) {
			t.Fatalf("field %d outside panel: %+v", i, r)
		}
	}
	for i := 0; i < 2; i++ {
		if r := c.overlayButtonRect(b, i); !inside(r, b) {
			t.Fatalf("button %d outside panel: %+v", i, r)
		}
	}
	c.ovKind = ovNone
}

func inside(r, b uimath.Rect) bool {
	return r.X >= b.X && r.Y >= b.Y && r.X+r.Width <= b.X+b.Width && r.Y+r.Height <= b.Y+b.Height
}

// formController builds a full widget tree so placeOverlay/openOverlay can run
// without a native window (no frame is submitted here).
func formController(t *testing.T) *Controller {
	t.Helper()
	e := newHeadlessEnv(1280, 800)
	_, c, _ := e.build(t)
	return c
}

func TestLoginTabsAndSavedAccounts(t *testing.T) {
	c := formController(t)
	c.SetSavedAccounts(func() []LoginAccount {
		return []LoginAccount{{Key: "@a:example.org|DEV", Label: "@a:example.org", Sub: "example.org"}}
	})
	c.OpenLogin("")
	if c.ovKind != ovLogin || c.loginMode != loginModePassword {
		t.Fatal("login sheet did not open in password mode")
	}
	c.loginMode = loginModeAccounts
	c.refreshLoginRows()
	if len(c.ovRows) != 1 || c.ovRows[0].Key != "loginacct:@a:example.org|DEV" {
		t.Fatalf("account rows = %+v", c.ovRows)
	}
	c.loginMode = loginModeToken
	c.refreshLoginRows()
	if len(c.ovRows) != 0 {
		t.Fatal("token mode should not show account rows")
	}
}

func TestLoginHandlerSuccessAndFailure(t *testing.T) {
	c := formController(t)
	called := make(chan LoginRequest, 1)
	c.SetLoginHandler(func(req LoginRequest) (string, error) {
		called <- req
		return "@me:example.org", nil
	})
	c.SetLoginServer("https://example.org")
	c.loginUser.SetValue("@me:example.org")
	c.loginPass.SetValue("pw")
	c.submitLogin()
	req := <-called
	if req.Server != "https://example.org" || req.User != "@me:example.org" || req.Password != "pw" {
		t.Fatalf("request = %+v", req)
	}
	waitStatus(t, c, "")

	c.SetLoginHandler(func(LoginRequest) (string, error) { return "", errors.New("凭据无效") })
	c.loginPass.SetValue("pw") // success clears the password field
	c.submitLogin()
	waitStatus(t, c, "登录失败：凭据无效")
	// A validation failure must not call the host at all.
	c.loginPass.SetValue("")
	c.submitLogin()
	if got, _ := c.loginState(); got != "先填写密码" {
		t.Fatalf("validation status = %q", got)
	}
}

func waitStatus(t *testing.T, c *Controller, want string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		status, busy := c.loginState()
		if status == want && !busy {
			return
		}
		time.Sleep(time.Millisecond)
	}
	status, busy := c.loginState()
	t.Fatalf("status = %q busy=%v, want %q", status, busy, want)
}

func TestAttachSessionAndEnableDemo(t *testing.T) {
	c := formController(t)
	s := matrix.NewSession(nil, c.store)
	c.AttachSession(s)
	if c.session != s || c.demo {
		t.Fatal("AttachSession did not install the session")
	}
	c.EnableDemo()
	if !c.demo || c.session != nil {
		t.Fatal("EnableDemo did not switch to offline mode")
	}
	if len(c.store.Snapshot().Rooms) == 0 {
		t.Fatal("demo rooms were not loaded")
	}
}

// TestVisualLoginScreen needs a real off-screen framebuffer for the pixel
// check, so it belongs to the windowed group excluded from make race's
// -race step (AppKit requires NSWindow on the main thread).
func TestVisualLoginScreen(t *testing.T) {
	e := newVisualEnv(t, 1280, 800)
	defer e.close()
	root, c, _ := e.build(t)
	c.SetLoginServer("https://example.org")
	c.OpenLogin("")
	e.frame(root, c)
	img, err := capture.Screenshot(e.backend)
	if err != nil {
		t.Fatal(err)
	}
	// The centered 480x520 sheet must contain real text and tab/button fills;
	// a blank or unpainted login screen shows up as ~0 here.
	b := c.overlayBounds(c.width, c.height)
	scale := int(e.win.DPIScale())
	if scale < 1 {
		scale = 1
	}
	ratio := paintedRatio(img, scale, light.modal, int(b.X+20), int(b.Y+50), int(b.X+b.Width-20), int(b.Y+150))
	if ratio < 0.01 {
		t.Fatalf("login sheet looks blank: paintedRatio=%v", ratio)
	}
}

func TestApplySettingsChangesPaletteAndScale(t *testing.T) {
	c := formController(t)
	c.ApplySettings(Settings{Theme: "dark", TextScale: 1.2})
	if light != darkPalette || c.cfg.TextScale != 1.2 {
		t.Fatalf("dark/scale not applied: %+v", c.cfg.TextScale)
	}
	c.ApplySettings(DefaultSettings())
	if light != darkPalette || c.cfg.TextScale != 1 {
		t.Fatal("default night theme was not restored")
	}
}
