package panel

import (
	"testing"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func TestVerificationButtonsByStage(t *testing.T) {
	c := testController()
	cases := []struct {
		stage       matrix.VerificationStage
		left, right string
	}{
		{matrix.VerifyIdle, "取消验证", "发起验证"},
		{matrix.VerifyRequested, "拒绝", "接受请求"},
		{matrix.VerifyReady, "取消", "开始 emoji 比对"},
		{matrix.VerifyEmoji, "不一致", "一致，确认"},
		{matrix.VerifyDone, "关闭", "重新开始"},
		{matrix.VerifyCancelled, "关闭", "重新开始"},
	}
	for _, tc := range cases {
		c.verify.Stage = tc.stage
		left, right := c.verifyButtons()
		if left != tc.left || right != tc.right {
			t.Fatalf("stage %s: %q/%q", tc.stage, left, right)
		}
		if c.verifyStageText() == "" {
			t.Fatalf("stage %s has no description", tc.stage)
		}
	}
}

func TestVerificationEmojiGridStaysInSheet(t *testing.T) {
	c := testController()
	c.ovKind = ovVerify
	b := c.overlayBounds(c.width, c.height)
	c.verify = matrix.VerificationState{
		Stage: matrix.VerifyEmoji, Emojis: []rune{'🐶', '🐱', '🐭', '🐹', '🦊', '🐻', '🐼'},
		EmojiNames: []string{"Dog", "Cat", "Mouse", "Hamster", "Fox", "Bear", "Panda"},
		Decimals:   []int{1, 2, 3},
	}
	for i := range c.verify.Emojis {
		col, row := i/4, i%4
		r := uimath.NewRect(b.X+24+float32(col)*210, b.Y+160+float32(row)*46, 200, 40)
		if !inside(r, b) {
			t.Fatalf("emoji %d outside sheet: %+v", i, r)
		}
	}
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	// Drawing must not panic on a detached state with fewer names than emojis.
	c.drawVerification(p, b)
}

func TestVerificationSheetEntryPoints(t *testing.T) {
	c := formController(t)
	rows := c.cryptoRows()
	found := false
	for _, r := range rows {
		if r.Key == "crypto:verification" {
			found = true
		}
	}
	if !found {
		t.Fatal("crypto tools have no interactive verification entry")
	}
	c.openVerificationFor("@peer:example.org")
	if c.ovKind != ovVerify || c.modalInput.Value() != "@peer:example.org" {
		t.Fatalf("verification sheet not opened for the target: %d / %q",
			c.ovKind, c.modalInput.Value())
	}
	if got := c.verifyTarget(); got != "@peer:example.org" {
		t.Fatalf("verifyTarget = %q", got)
	}
}
