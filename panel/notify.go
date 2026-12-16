package panel

import "matrix-client/matrix"

// notifyNewMessages is called from refresh, which only runs when the store
// signalled a change. The first refresh seeds the watermark so a launch with
// a restored transcript does not re-notify old messages.
func (c *Controller) notifyNewMessages(msgs map[string][]matrix.Message) {
	var max int64
	var latest *matrix.Message
	for _, rows := range msgs {
		for i := range rows {
			m := &rows[i]
			if m.TS > max {
				max = m.TS
			}
			if !c.notifyInit {
				continue
			}
			if m.Mine || m.TS <= c.lastNotifyTS || m.Redacted || m.Pending {
				continue
			}
			if latest == nil || m.TS > latest.TS {
				latest = m
			}
		}
	}
	if latest != nil && c.settings.Notifications {
		body := latest.Body
		if !c.settings.NotifyPreview {
			body = "有新消息"
		} else if len([]rune(body)) > 60 {
			body = string([]rune(body)[:60]) + "…"
		}
		notifyDesktop(latest.SenderName, body)
	}
	c.notifyInit = true
	if max > c.lastNotifyTS {
		c.lastNotifyTS = max
	}
}
