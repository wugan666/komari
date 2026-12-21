package messageSender

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/push"
)

// broadcastPush 把事件通知推到已登记的 iOS 设备。与 notification_method 无关，
// 只要通知总开关打开且 APNs 已启用就发送；异步执行，不拖慢其他通知渠道。
func broadcastPush(ip, actor string, event models.EventMessage, rendered string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	eventName := ""
	if event.Event != nil {
		eventName = strings.TrimSpace(fmt.Sprint(event.Event))
	}
	title := eventName
	names := make([]string, 0, 3)
	for _, c := range event.Clients {
		if len(names) == 3 {
			names = append(names, fmt.Sprintf("+%d", len(event.Clients)-3))
			break
		}
		if c.Name != "" {
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		if title != "" {
			title += " · "
		}
		title += strings.Join(names, ", ")
	}
	if title == "" {
		title = "Komari"
	}
	msg := push.Message{Title: title, Body: strings.TrimSpace(rendered), ThreadID: eventName}
	if len(event.Clients) > 0 {
		msg.ClientUUID = event.Clients[0].UUID
	}
	results, err := push.Broadcast(ctx, msg)
	if err != nil {
		auditlog.Log(ip, actor, fmt.Sprintf("Failed to send APNs push: event=%s, error=%v", eventName, err), "error")
		return
	}
	if len(results) == 0 {
		return
	}
	ok := 0
	failures := []string{}
	for _, r := range results {
		if r.OK() {
			ok++
			continue
		}
		line := fmt.Sprintf("%s (%s): %s", r.Name, push.MaskToken(r.Token), r.Reason)
		if r.Removed {
			line += " [removed]"
		}
		failures = append(failures, line)
	}
	level := "info"
	if len(failures) > 0 {
		level = "warn"
	}
	auditlog.Log(ip, actor, auditlog.JoinLines(fmt.Sprintf("APNs push: event=%s, delivered %d/%d", eventName, ok, len(results)), failures...), level)
}
