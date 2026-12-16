package matrix

import (
	"fmt"
	"time"
)

// LoadDemo fills the store with a realistic offline conversation set. It goes
// through the same ApplySync path as a real homeserver, so the layout, unread
// badges, date separators and bubble groups are exercised without credentials.
func LoadDemo(s *Store, self string) {
	LoadDemoAt(s, self, time.Now())
}

// LoadDemoAt is LoadDemo with an explicit clock, so visual golden screenshots
// can be reproduced without the message timestamps drifting every run.
func LoadDemoAt(s *Store, self string, now time.Time) {
	base := now.Add(-26 * time.Hour).UnixMilli()
	at := func(hours float64) int64 { return base + int64(hours*float64(time.Hour/time.Millisecond)) }

	var resp SyncResponse
	resp.NextBatch = "demo-sync-1"
	resp.Rooms.Join = map[string]JoinedRoom{}
	type line struct {
		sender, body string
		hours        float64
	}
	type roomData struct {
		id, name, topic                  string
		unread, members                  int
		pinned, muted, direct, encrypted bool
		lines                            []line
	}
	rooms := []roomData{
		{
			id: "!design:example.org", name: "设计组", topic: "界面、交互与素材 · 每周三同步",
			unread: 3, members: 12, pinned: true,
			lines: []line{
				{"@lin:example.org", "新版聊天页的高保真我传到共享盘了，气泡圆角和间距都调过", 0.2},
				{"@mei:example.org", "收到，我看下浅色主题下的对比度", 0.5},
				{"@lin:example.org", "左侧列表宽度固定 320，窄窗口会自动收起右栏", 1.0},
				{self, "好，我这边按这个尺寸先把布局跑起来", 1.4},
				{"@mei:example.org", "未读徽章的颜色用主题蓝，别用红色，太像报错", 24.1},
				{"@lin:example.org", "已改。顺便把置顶会话的图标也统一了", 24.6},
				{"@mei:example.org", "看起来舒服多了 👍", 24.9},
			},
		},
		{
			id: "!kanna:example.org", name: "栞娜", topic: "",
			unread: 1, members: 2, direct: true,
			lines: []line{
				{"@kanna:example.org", "今天把内核那边的收尾做完了", 2.0},
				{self, "辛苦，测试全绿我就放心了", 2.2},
				{"@kanna:example.org", "嗯，剩下的是文档和提交", 2.3},
				{"@kanna:example.org", "新项目用 ui 库做界面，布局我照着三栏来", 25.3},
			},
		},
		{
			id: "!golang:example.org", name: "Go 语言中文网", topic: "闲聊 / 招聘 / 分享",
			unread: 12, members: 2481, muted: true,
			lines: []line{
				{"@a:example.org", "有人用过新的 sync 包吗？", 3.0},
				{"@b:example.org", "用过，配合 atomic.Pointer 挺顺手", 3.1},
				{"@c:example.org", "分享一篇文章：Go 1.26 的运行时变化", 25.8},
			},
		},
		{
			id: "!matrixhq:example.org", name: "Matrix HQ", topic: "Matrix protocol & ecosystem",
			unread: 0, members: 6320,
			lines: []line{
				{"@matthew:example.org", "Welcome to Matrix HQ!", 4.0},
				{"@nad:example.org", "The spec update landed, /sync filters are now lazy-loaded", 4.4},
				{self, "Nice. Does that change the initial room state payload?", 4.6},
				{"@nad:example.org", "Only for members; names and topics still arrive in state.events", 4.8},
			},
		},
		{
			id: "!release:example.org", name: "发布通告", topic: "只发版本与上线通知",
			unread: 0, members: 38, pinned: true, encrypted: true,
			lines: []line{
				{"@bot:example.org", "v0.4.6 已发布：表格支持横向滚动", 6.0},
				{"@bot:example.org", "下一版计划：气泡视图与虚拟列表", 25.0},
			},
		},
		{
			id: "!hiking:example.org", name: "周末爬山", topic: "集合地点与天气",
			unread: 0, members: 8,
			lines: []line{
				{"@yun:example.org", "周六早上 8 点，地铁口见", 8.0},
				{self, "好，我带水", 8.2},
			},
		},
	}

	for _, d := range rooms {
		var j JoinedRoom
		sk := ""
		j.State.Events = append(j.State.Events,
			Event{Type: "m.room.name", StateKey: &sk, Sender: "@admin:example.org",
				Content: map[string]any{"name": d.name}},
			Event{Type: "m.room.topic", StateKey: &sk, Sender: "@admin:example.org",
				Content: map[string]any{"topic": d.topic}},
		)
		people := []struct{ id, name string }{{self, "我"}, {"@lin:example.org", "林"},
			{"@mei:example.org", "梅"}, {"@kanna:example.org", "栞娜"}, {"@nad:example.org", "Nad"}}
		for _, p := range people {
			key := p.id
			j.State.Events = append(j.State.Events, Event{
				Type: "m.room.member", StateKey: &key, Sender: p.id,
				Content: map[string]any{"membership": "join", "displayname": p.name},
			})
		}
		if d.encrypted {
			j.State.Events = append(j.State.Events, Event{Type: "m.room.encryption", StateKey: &sk,
				Content: map[string]any{"algorithm": "m.megolm.v1.aes-sha2"}})
		}
		for i, l := range d.lines {
			j.Timeline.Events = append(j.Timeline.Events, Event{
				Type: "m.room.message", EventID: fmt.Sprintf("$demo-%s-%d", d.id, i),
				Sender: l.sender, OriginServerTS: at(l.hours),
				Content: map[string]any{"msgtype": "m.text", "body": l.body},
			})
		}
		j.Unread.NotificationCount = d.unread
		resp.Rooms.Join[d.id] = j
	}

	s.SetIdentity(self, "demo")
	s.ApplySync(&resp)
	for _, d := range rooms {
		s.SetRoomMeta(d.id, d.direct, d.members)
		yes, no := d.pinned, d.muted
		s.SetRoomFlag(d.id, &yes, &no)
	}
	s.SetConnected(true, "")
}

// DemoReplies returns a deterministic auto-reply for demo sends, so the
// composer is testable without a homeserver.
func DemoReply(body string) string {
	runes := []rune(body)
	if len(runes) == 0 {
		return ""
	}
	switch runes[len(runes)-1] {
	case '?', '？':
		return "这个我确认一下再回你"
	default:
		return "收到～"
	}
}
