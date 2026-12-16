package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type threadReq struct {
	method string
	path   string
	body   map[string]any
}

type threadCapture struct {
	mu   sync.Mutex
	reqs []threadReq
}

func (c *threadCapture) add(r threadReq) {
	c.mu.Lock()
	c.reqs = append(c.reqs, r)
	c.mu.Unlock()
}

func (c *threadCapture) snapshot() []threadReq {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]threadReq(nil), c.reqs...)
}

func TestThreadEndpointsWireShape(t *testing.T) {
	cap := &threadCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(req.Body).Decode(&b)
		cap.add(threadReq{req.Method, req.URL.Path, b})
		if req.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"automatic":false}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	room, root, event := "!r:example.org", "$root", "$reply"
	ctx := context.Background()
	subscribed, automatic, err := c.ThreadSubscription(ctx, room, root)
	if err != nil || !subscribed || automatic {
		t.Fatalf("subscription = %v / %v / %v", subscribed, automatic, err)
	}
	if err := c.SubscribeThread(ctx, room, root); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := c.UnsubscribeThread(ctx, room, root); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	if err := c.MarkThreadRead(ctx, room, root, event); err != nil {
		t.Fatalf("thread read receipt: %v", err)
	}
	wantPath := "/_matrix/client/unstable/io.element.msc4306/rooms/!r:example.org/thread/$root/subscription"
	reqs := cap.snapshot()
	if len(reqs) != 4 {
		t.Fatalf("requests = %+v", reqs)
	}
	for i, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		if reqs[i].method != method || reqs[i].path != wantPath {
			t.Fatalf("request %d = %+v, want %s %s", i, reqs[i], method, wantPath)
		}
	}
	if _, ok := reqs[1].body["automatic"]; ok {
		t.Fatalf("manual subscribe must not send an automatic cause event: %+v", reqs[1].body)
	}
	receipt := reqs[3]
	if receipt.method != http.MethodPost ||
		receipt.path != apiPrefix+"/rooms/!r:example.org/receipt/m.read/$reply" ||
		receipt.body["thread_id"] != root {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func TestThreadSubscriptionServerShapes(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantSub    bool
		wantAuto   bool
		wantErr    bool
		errContain string
	}{
		{"automatic", 200, `{"automatic":true}`, true, true, false, ""},
		{"manual", 200, `{"automatic":false}`, true, false, false, ""},
		{"no automatic field", 200, `{}`, true, false, false, ""},
		{"not subscribed", 404, `{"errcode":"M_NOT_FOUND","error":"Not subscribed."}`, false, false, false, ""},
		{"unstable prefix missing", 404,
			`{"errcode":"M_UNRECOGNIZED","error":"Unrecognized request"}`, false, false, true, "MSC4306"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c, err := NewClient(srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			sub, auto, err := c.ThreadSubscription(context.Background(), "!r:example.org", "$root")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want err=%v", err, tc.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), tc.errContain) {
				t.Fatalf("err = %q, want %q", err, tc.errContain)
			}
			if sub != tc.wantSub || auto != tc.wantAuto {
				t.Fatalf("subscription = %v / %v, want %v / %v", sub, auto, tc.wantSub, tc.wantAuto)
			}
		})
	}
}

func TestThreadEndpointValidation(t *testing.T) {
	c, err := NewClient("http://example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, root := range []string{"", "root", "$a/b", `$a\b`} {
		if err := c.MarkThreadRead(ctx, "!r:example.org", root, "$reply"); err == nil {
			t.Errorf("MarkThreadRead accepted root %q", root)
		}
		if _, _, err := c.ThreadSubscription(ctx, "!r:example.org", root); err == nil {
			t.Errorf("ThreadSubscription accepted root %q", root)
		}
		if err := c.SubscribeThread(ctx, "!r:example.org", root); err == nil {
			t.Errorf("SubscribeThread accepted root %q", root)
		}
		if err := c.UnsubscribeThread(ctx, "!r:example.org", root); err == nil {
			t.Errorf("UnsubscribeThread accepted root %q", root)
		}
	}
	for _, event := range []string{"", "local:1"} {
		if err := c.MarkThreadRead(ctx, "!r:example.org", "$root", event); err == nil {
			t.Errorf("MarkThreadRead accepted event %q", event)
		}
	}
}
