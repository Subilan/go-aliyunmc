package monitors

import (
	"slices"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerevents"
)

func presenceEvent(name, eventType string, occurredAt time.Time) playerevents.Event {
	return playerevents.Event{UUID: name, Name: name, Type: eventType, OccurredAt: occurredAt}
}

func TestPresenceBufferNetChanges(t *testing.T) {
	now := time.Now()

	t.Run("进入与离开分开播报", func(t *testing.T) {
		buffer := newPresenceBuffer()
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))
		buffer.Add(presenceEvent("b", playerevents.EventTypeLogout, now))

		joined, left := buffer.Flush()
		if !slices.Equal(joined, []string{"a"}) {
			t.Fatalf("joined = %v，期望 [a]", joined)
		}
		if !slices.Equal(left, []string{"b"}) {
			t.Fatalf("left = %v，期望 [b]", left)
		}
	})

	t.Run("窗口内加入又离开不播报", func(t *testing.T) {
		buffer := newPresenceBuffer()
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogout, now))

		joined, left := buffer.Flush()
		if len(joined) != 0 || len(left) != 0 {
			t.Fatalf("净变化为零时不应播报: joined=%v left=%v", joined, left)
		}
	})

	t.Run("窗口内先离开再加入不播报", func(t *testing.T) {
		buffer := newPresenceBuffer()
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogout, now))
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))

		joined, left := buffer.Flush()
		if len(joined) != 0 || len(left) != 0 {
			t.Fatalf("净变化为零时不应播报: joined=%v left=%v", joined, left)
		}
	})

	t.Run("重复事件只播报一次", func(t *testing.T) {
		buffer := newPresenceBuffer()
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))

		joined, _ := buffer.Flush()
		if !slices.Equal(joined, []string{"a"}) {
			t.Fatalf("joined = %v，期望 [a]", joined)
		}
	})

	t.Run("Flush 后清空窗口", func(t *testing.T) {
		buffer := newPresenceBuffer()
		buffer.Add(presenceEvent("a", playerevents.EventTypeLogin, now))
		buffer.Flush()

		joined, left := buffer.Flush()
		if len(joined) != 0 || len(left) != 0 {
			t.Fatalf("Flush 后应清空: joined=%v left=%v", joined, left)
		}
	})
}

func TestFreshPresenceEvent(t *testing.T) {
	now := time.Now()

	if !freshPresenceEvent(presenceEvent("a", playerevents.EventTypeLogin, now.Add(-4*time.Minute)), now) {
		t.Fatal("4 分钟前的事件应当播报")
	}
	if freshPresenceEvent(presenceEvent("a", playerevents.EventTypeLogin, now.Add(-6*time.Minute)), now) {
		t.Fatal("6 分钟前的事件不应播报")
	}
}
