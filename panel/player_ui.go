package panel

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"time"

	uimath "github.com/kasuganosora/ui/math"

	"matrix-client/matrix"
)

// An in-app audio player: play / pause / stop, elapsed time, a progress track
// and a real PCM waveform for uncompressed WAV. Playback itself is delegated
// to afplay (no audio backend exists in the UI library), but the transport is
// owned by the app: SIGSTOP/SIGCONT give true pause/resume and the process'
// exit closes the player. Compressed formats get a flat progress track.

const (
	playerBarH       = 44
	waveformBars     = 48
	playerTickRedraw = 250 * time.Millisecond
)

type playerState struct {
	name     string
	path     string
	mime     string
	duration int // milliseconds, from info.duration when present
	bars     []float32
	cmd      *exec.Cmd
	playing  bool
	paused   bool
	started  time.Time
	elapsed  time.Duration
	external bool // system player fallback (afplay unavailable)
}

func (c *Controller) openPlayer(m matrix.Message) {
	if c.session == nil || !playableAttachment(m.Attachment) {
		c.showToast("该消息没有可播放的音视频")
		return
	}
	c.showToast("正在准备播放…")
	go func() {
		path, name, err := c.preparePlaybackFile(m)
		if err != nil {
			msg := "下载失败：" + err.Error()
			c.postUI(func() { c.showToast(msg) })
			return
		}
		data, _ := os.ReadFile(path)
		c.postUI(func() {
			c.stopPlayer()
			c.playerMu.Lock()
			c.player = &playerState{
				name: name, path: path, mime: m.Attachment.MimeType,
				duration: m.Attachment.Duration, bars: waveformFromWAV(data, waveformBars),
			}
			c.playerMu.Unlock()
			c.startPlayerProcess()
		})
	}()
}

func (c *Controller) startPlayerProcess() {
	c.playerMu.Lock()
	p := c.player
	if p == nil {
		c.playerMu.Unlock()
		return
	}
	c.playerMu.Unlock()
	cmd, err := startPlayerProcess(p.path)
	if err != nil {
		// Video and unsupported formats still get the timeline, but the OS
		// player owns the actual playback.
		openFile(p.path)
		c.playerMu.Lock()
		p.external = true
		c.playerMu.Unlock()
		c.showToast("已交给系统播放器")
		return
	}
	c.playerMu.Lock()
	p.cmd, p.playing, p.paused, p.started = cmd, true, false, time.Now()
	c.playerMu.Unlock()
	go func() {
		_ = cmd.Wait()
		c.postUI(func() {
			c.playerMu.Lock()
			if c.player != p || p.cmd != cmd {
				c.playerMu.Unlock()
				return
			}
			p.playing, p.paused = false, false
			if p.duration == 0 {
				p.elapsed += time.Since(p.started)
				p.duration = int(p.elapsed / time.Millisecond)
			}
			p.elapsed = 0
			p.started = time.Time{}
			c.playerMu.Unlock()
			c.markDirty()
		})
	}()
	c.tickPlayer()
}

func (c *Controller) tickPlayer() {
	c.markDirty()
	go func() {
		time.Sleep(playerTickRedraw)
		c.postUI(func() {
			if c.playerSnapshot().Playing {
				c.tickPlayer()
			}
		})
	}()
}

type playerView struct {
	Name     string
	Playing  bool
	Paused   bool
	External bool
	Elapsed  int // ms
	Duration int // ms
	Bars     []float32
}

func (c *Controller) playerSnapshot() playerView {
	c.playerMu.Lock()
	defer c.playerMu.Unlock()
	p := c.player
	if p == nil {
		return playerView{}
	}
	elapsed := p.elapsed
	if p.playing {
		elapsed += time.Since(p.started)
	}
	return playerView{
		Name: p.name, Playing: p.playing, Paused: p.paused, External: p.external,
		Elapsed: int(elapsed / time.Millisecond), Duration: p.duration, Bars: p.bars,
	}
}

func (c *Controller) togglePlayer() {
	c.playerMu.Lock()
	p := c.player
	if p == nil {
		c.playerMu.Unlock()
		c.showToast("当前没有播放任务")
		return
	}
	if p.external || p.cmd == nil {
		c.playerMu.Unlock()
		c.showToast("系统播放器已接管，请在外部窗口控制")
		return
	}
	if p.playing {
		if err := pausePlayerProcess(p.cmd); err != nil {
			c.playerMu.Unlock()
			c.showToast("暂停失败：" + err.Error())
			return
		}
		p.elapsed += time.Since(p.started)
		p.playing, p.paused = false, true
		c.playerMu.Unlock()
		return
	}
	if p.paused {
		if err := resumePlayerProcess(p.cmd); err != nil {
			c.playerMu.Unlock()
			c.showToast("继续播放失败：" + err.Error())
			return
		}
		p.playing, p.paused, p.started = true, false, time.Now()
		c.playerMu.Unlock()
		c.tickPlayer()
		return
	}
	c.playerMu.Unlock()
	c.startPlayerProcess()
}

func (c *Controller) stopPlayer() {
	c.playerMu.Lock()
	p := c.player
	c.player = nil
	c.playerMu.Unlock()
	if p != nil && p.cmd != nil {
		killPlayerProcess(p.cmd)
	}
}

// chatRect is the middle pane in window coordinates (the surface is placed
// at leftW, chatTop); clickChat receives window-space coordinates.
func (c *Controller) chatRect() uimath.Rect {
	f := c.frame
	return uimath.NewRect(f.leftW, f.chatTop, f.chatW, f.chatH)
}

func (c *Controller) playerBarRect(b uimath.Rect) uimath.Rect {
	return uimath.NewRect(b.X+16, b.Y+c.frame.headerH+8, b.Width-32, playerBarH)
}

func (c *Controller) drawPlayerBar(p *painter, b uimath.Rect) {
	v := c.playerSnapshot()
	if v.Name == "" {
		return
	}
	r := c.playerBarRect(b)
	p.rect(r, light.line, 10, zFill)
	p.rect(uimath.NewRect(r.X+1, r.Y+1, r.Width-2, r.Height-2), light.page, 9, zFill)
	btn := uimath.NewRect(r.X+8, r.Y+8, 28, 28)
	p.rect(btn, light.hover, 7, zFill)
	label := "▶"
	if v.Playing {
		label = "❚❚"
	}
	p.text(label, btn.X+7, btn.Y+6, 12, 0, light.accent, zText)
	stop := uimath.NewRect(r.X+42, r.Y+8, 28, 28)
	p.rect(stop, light.hover, 7, zFill)
	p.text("■", stop.X+9, stop.Y+6, 12, 0, light.secondary, zText)
	p.text(p.truncate(v.Name, 22, r.Width*0.4), r.X+80, r.Y+5, 11, r.Width*0.4, light.text, zText)
	played := float32(0)
	if v.Duration > 0 {
		played = float32(v.Elapsed) / float32(v.Duration)
		if played > 1 {
			played = 1
		}
	}
	track := uimath.NewRect(r.X+80, r.Y+24, r.Width-190, 14)
	for i := 0; i < waveformBars; i++ {
		bw := track.Width / waveformBars
		amp := float32(0.18)
		if i < len(v.Bars) {
			amp = 0.12 + v.Bars[i]*0.88
		}
		h := 2 + amp*12
		color := light.line
		if float32(i)/waveformBars <= played {
			color = light.accent
		}
		p.rect(uimath.NewRect(track.X+float32(i)*bw, track.Y+(14-h)/2, bw-1, h), color, 1, zFill)
	}
	timeLabel := formatPlayerTime(v.Elapsed) + " / "
	if v.Duration > 0 {
		timeLabel += formatPlayerTime(v.Duration)
	} else {
		timeLabel += "--:--"
	}
	if v.External {
		timeLabel = "系统播放器"
	}
	p.text(timeLabel, r.X+r.Width-104, r.Y+14, 10, 96, light.secondary, zText)
}

// hitPlayer handles clicks on the pinned player bar. Returns true when the
// click was consumed so chat hit-testing does not run underneath it.
func (c *Controller) hitPlayer(x, y float32, b uimath.Rect) bool {
	if c.playerSnapshot().Name == "" {
		return false
	}
	r := c.playerBarRect(b)
	if x < r.X || x > r.X+r.Width || y < r.Y || y > r.Y+r.Height {
		return false
	}
	if x >= r.X+8 && x <= r.X+36 {
		c.togglePlayer()
	} else if x >= r.X+42 && x <= r.X+70 {
		c.stopPlayer()
	} else {
		c.markDirty()
	}
	return true
}

func formatPlayerTime(ms int) string {
	if ms < 0 {
		ms = 0
	}
	sec := ms / 1000
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

// waveformFromWAV computes normalized RMS buckets for 8/16-bit PCM WAV data.
// Other containers return nil, which the UI renders as a flat track instead
// of pretending to show a waveform it cannot decode.
func waveformFromWAV(data []byte, buckets int) []float32 {
	if buckets <= 0 || len(data) < 44 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil
	}
	var bits, channels, sampleRate int
	var pcm []byte
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		body := off + 8
		if size < 0 || body+size > len(data) {
			break
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				format := int(binary.LittleEndian.Uint16(data[body : body+2]))
				channels = int(binary.LittleEndian.Uint16(data[body+2 : body+4]))
				sampleRate = int(binary.LittleEndian.Uint32(data[body+4 : body+8]))
				bits = int(binary.LittleEndian.Uint16(data[body+14 : body+16]))
				if format != 1 || sampleRate <= 0 {
					return nil
				}
			}
		case "data":
			pcm = data[body : body+size]
		}
		off = body + size + size%2
	}
	if len(pcm) == 0 || channels <= 0 || channels > 8 || (bits != 8 && bits != 16) {
		return nil
	}
	bytesPerSample := bits / 8
	frame := bytesPerSample * channels
	frames := len(pcm) / frame
	out := make([]float32, buckets)
	if frames == 0 {
		return out
	}
	maxRMS := 0.0
	for i := 0; i < buckets; i++ {
		from := frames * i / buckets
		to := frames * (i + 1) / buckets
		if to <= from {
			to = from + 1
			if to > frames {
				to = frames
			}
		}
		sum, n := 0.0, 0
		for f := from; f < to; f++ {
			v := 0.0
			if bits == 8 {
				v = (float64(pcm[f*frame]) - 128) / 128
			} else {
				v = float64(int16(binary.LittleEndian.Uint16(pcm[f*frame:]))) / 32768
			}
			sum += v * v
			n++
		}
		rms := math.Sqrt(sum / float64(max(n, 1)))
		out[i] = float32(rms)
		if rms > maxRMS {
			maxRMS = rms
		}
	}
	if maxRMS > 0 {
		for i := range out {
			out[i] = float32(math.Sqrt(float64(out[i] / float32(maxRMS))))
		}
	}
	return out
}
