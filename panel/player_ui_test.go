package panel

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	uimath "github.com/kasuganosora/ui/math"
	"github.com/kasuganosora/ui/render"

	"matrix-client/matrix"
)

func makeTestWAV(samples int) []byte {
	frames := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := int16(12000 * math.Sin(float64(i)/20))
		if i > samples/2 {
			v = int16(3000 * math.Sin(float64(i)/20))
		}
		binary.LittleEndian.PutUint16(frames[i*2:], uint16(v))
	}
	out := make([]byte, 44+len(frames))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(frames)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], 1)
	binary.LittleEndian.PutUint32(out[24:28], 8000)
	binary.LittleEndian.PutUint32(out[28:32], 16000)
	binary.LittleEndian.PutUint16(out[32:34], 2)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(frames)))
	copy(out[44:], frames)
	return out
}

func TestWaveformFromWAV(t *testing.T) {
	bars := waveformFromWAV(makeTestWAV(8000), waveformBars)
	if len(bars) != waveformBars {
		t.Fatalf("bars = %d", len(bars))
	}
	var first, last float32
	for i, b := range bars {
		if b < 0 || b > 1.001 {
			t.Fatalf("bar %d out of range: %f", i, b)
		}
		if i < waveformBars/2 {
			first += b
		} else {
			last += b
		}
	}
	if first <= last {
		t.Fatalf("loud first half not reflected: %f vs %f", first, last)
	}
	if got := waveformFromWAV([]byte("not a wav"), waveformBars); got != nil {
		t.Fatalf("non-WAV produced a waveform: %+v", got)
	}
}

func TestPlayerBarStateAndHitRegions(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	e.frame(root, c)
	if c.playerSnapshot().Name != "" {
		t.Fatal("player should start closed")
	}
	r := c.playerBarRect(c.chatRect())
	p := &painter{cfg: c.cfg, buf: &render.CommandBuffer{}}
	c.drawPlayerBar(p, c.chatRect())
	c.playerMu.Lock()
	c.player = &playerState{
		name: "voice.wav", duration: 65000,
		bars:    waveformFromWAV(makeTestWAV(4000), waveformBars),
		playing: true, started: time.Now().Add(-2 * time.Second),
	}
	c.playerMu.Unlock()
	v := c.playerSnapshot()
	if !v.Playing || v.Elapsed < 1900 || v.Duration != 65000 || len(v.Bars) != waveformBars {
		t.Fatalf("snapshot = %+v", v)
	}
	c.drawPlayerBar(p, c.chatRect())
	if !c.hitPlayer(r.X+20, r.Y+20, c.chatRect()) {
		t.Fatal("play button hit region missed")
	}
	// No afplay cmd in the fixture, so toggle falls through to the external
	// message instead of panicking on a nil process.
	if c.playerSnapshot().Playing != true {
		t.Fatal("toggle without a process changed the state")
	}
	if !c.hitPlayer(r.X+56, r.Y+20, c.chatRect()) {
		t.Fatal("stop button hit region missed")
	}
	if c.playerSnapshot().Name != "" {
		t.Fatal("stop did not close the player")
	}
	if c.hitPlayer(r.X+20, r.Y+20, c.chatRect()) {
		t.Fatal("closed player consumed a click")
	}
}

func TestFormatPlayerTimeAndMenuEntry(t *testing.T) {
	if got := formatPlayerTime(65000); got != "01:05" {
		t.Fatalf("time = %q", got)
	}
	if got := formatPlayerTime(-5); got != "00:00" {
		t.Fatalf("negative time = %q", got)
	}
	c := formController(t)
	c.openContextMenu(matrix.Message{ID: "$a", Attachment: &matrix.Attachment{
		Kind: "m.audio", URI: "mxc://example.org/a",
	}}, 100, 100)
	found := false
	for _, row := range c.ovRows {
		if row.Key == "msg:embedplay" {
			found = true
		}
	}
	if !found {
		t.Fatalf("context menu has no in-app player entry: %+v", c.ovRows)
	}
}

func TestPlayerBarRectUsesChatFrame(t *testing.T) {
	e := newHeadlessEnv(1280, 800)
	root, c, _ := e.build(t)
	e.frame(root, c)
	r := c.playerBarRect(uimath.NewRect(c.frame.leftW, c.frame.chatTop, c.frame.chatW, c.frame.chatH))
	if r.X != c.frame.leftW+16 || r.Y != c.frame.chatTop+c.frame.headerH+8 || r.Height != playerBarH {
		t.Fatalf("player bar rect = %+v", r)
	}
}
