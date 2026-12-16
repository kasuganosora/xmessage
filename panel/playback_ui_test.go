package panel

import (
	"testing"

	"matrix-client/matrix"
)

func TestPlayableAttachment(t *testing.T) {
	cases := []struct {
		a    *matrix.Attachment
		want bool
	}{
		{nil, false},
		{&matrix.Attachment{Kind: "m.image", URI: "mxc://example.org/a"}, false},
		{&matrix.Attachment{Kind: "m.video"}, false},
		{&matrix.Attachment{Kind: "m.video", URI: "mxc://example.org/v"}, true},
		{&matrix.Attachment{Kind: "m.audio", URI: "mxc://example.org/a"}, true},
	}
	for _, tc := range cases {
		if got := playableAttachment(tc.a); got != tc.want {
			t.Fatalf("%+v = %v, want %v", tc.a, got, tc.want)
		}
	}
	if extensionFor("video/mp4") != ".mp4" || extensionFor("audio/mpeg") != ".mp3" ||
		extensionFor("application/octet-stream") != "" {
		t.Fatal("extension mapping wrong")
	}
}

func TestPlayContextMenuEntry(t *testing.T) {
	c := formController(t)
	c.openContextMenu(matrix.Message{ID: "$v", Attachment: &matrix.Attachment{
		Kind: "m.video", URI: "mxc://example.org/v",
	}}, 100, 100)
	found := false
	for _, row := range c.ovRows {
		if row.Key == "msg:play" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no playback row: %+v", c.ovRows)
	}
}

func TestHistoryWarningAndIndexHandler(t *testing.T) {
	c := formController(t)
	var enabled bool
	c.SetIndexHandler(func(on bool) { enabled = on })
	c.settings = DefaultSettings()
	c.settings.SearchIndex = false
	c.settingsAction("search_index")
	if !enabled || !c.settings.SearchIndex {
		t.Fatal("search index toggle did not reach the store handler")
	}
	c.NotifyHistoryWarning("本地历史读取失败：模拟")
	if status, _ := c.loginState(); status == "" || c.toastText() == "" {
		t.Fatal("history warning not surfaced")
	}
}
