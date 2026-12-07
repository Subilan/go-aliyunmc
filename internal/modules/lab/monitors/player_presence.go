package monitors

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/common/messages"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerevents"
)

// presenceMaxEventAge 是播报允许的最大事件延迟；更早的事件视为过期重试，不播报。
const presenceMaxEventAge = 5 * time.Minute

// playerPresenceMessageData 是 player_joined / player_left 消息模板可用的变量。
type playerPresenceMessageData struct {
	// Players 是以「、」分隔的玩家名列表。
	Players string
}

// PlayerPresenceMonitor 订阅插件上报的玩家事件，在播报窗口内合并净变化后播报。
type PlayerPresenceMonitor struct {
	enabled       bool
	batchInterval time.Duration
	buffer        *presenceBuffer
	logger        *log_util.NamedLogger
}

func newPlayerPresenceMonitor() *PlayerPresenceMonitor {
	interval := time.Duration(config.Get().Monitors.PlayerPresence.BatchSec) * time.Second
	if interval <= 0 {
		interval = 10 * time.Second
	}

	return &PlayerPresenceMonitor{
		enabled:       config.Get().Monitors.PlayerPresence.Enabled,
		batchInterval: interval,
		buffer:        newPresenceBuffer(),
		logger:        log_util.NewNamedLogger("[monitor/player-presence] ", "player-presence-monitor"),
	}
}

func (m *PlayerPresenceMonitor) run(ctx context.Context) {
	if !m.enabled {
		m.logger.Info("disabled")
		return
	}

	events, unsubscribe := playerevents.Subscribe()
	defer unsubscribe()

	ticker := time.NewTicker(m.batchInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if !freshPresenceEvent(event, time.Now()) {
				continue
			}
			m.buffer.Add(event)
		case <-ticker.C:
			joined, left := m.buffer.Flush()
			m.announce(joined, messages.PlayerJoined, "加入")
			m.announce(left, messages.PlayerLeft, "离开")
		}
	}
}

// freshPresenceEvent 报告事件是否足够新；过期重试不播报。
func freshPresenceEvent(event playerevents.Event, now time.Time) bool {
	return !event.OccurredAt.Before(now.Add(-presenceMaxEventAge))
}

func (m *PlayerPresenceMonitor) announce(names []string, templateKey, verb string) {
	if len(names) == 0 {
		return
	}

	players := strings.Join(names, "、")
	m.logger.Info("播报玩家%s: %s", verb, players)
	messages.Send(templateKey, playerPresenceMessageData{Players: players})
}

// presenceBuffer 合并一个窗口内的事件，输出净变化。
type presenceBuffer struct {
	joined map[string]struct{}
	left   map[string]struct{}
}

func newPresenceBuffer() *presenceBuffer {
	return &presenceBuffer{
		joined: make(map[string]struct{}),
		left:   make(map[string]struct{}),
	}
}

// Add 把事件并入窗口。窗口内先离后进（或先进后出）的净变化为零。
func (b *presenceBuffer) Add(event playerevents.Event) {
	switch event.Type {
	case playerevents.EventTypeLogin:
		if _, ok := b.left[event.Name]; ok {
			delete(b.left, event.Name)
			return
		}
		b.joined[event.Name] = struct{}{}
	case playerevents.EventTypeLogout:
		if _, ok := b.joined[event.Name]; ok {
			delete(b.joined, event.Name)
			return
		}
		b.left[event.Name] = struct{}{}
	}
}

// Flush 返回字典序的净变化，并清空窗口。
func (b *presenceBuffer) Flush() (joined, left []string) {
	joined = sortedNames(b.joined)
	left = sortedNames(b.left)

	clear(b.joined)
	clear(b.left)

	return joined, left
}

func sortedNames(names map[string]struct{}) []string {
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}
