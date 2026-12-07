package monitors

import (
	"context"
	"errors"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/common/states"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/dao"

	"github.com/mcstatus-io/mcutil/v4/status"
	"gorm.io/gorm"
)

type ServerStatusMonitor struct {
	interval           time.Duration
	store              *states.HubbedStore[states.ServerStatusState]
	playerCountHistory *playerCountHistory
	logger             *log_util.NamedLogger
}

func newServerStatusMonitor() *ServerStatusMonitor {
	return &ServerStatusMonitor{
		interval:           time.Duration(config.Get().Monitors.Server.PollIntervalSec) * time.Second,
		store:              states.NewHubbedStore[states.ServerStatusState](),
		playerCountHistory: newPlayerCountHistory(),
		logger:             log_util.NewNamedLogger("[monitor/server] ", "server-status-monitor"),
	}
}

// PlayerCountHistory 返回实时人数历史快照；from/to 为零值时该侧不设边界。
func (m *ServerStatusMonitor) PlayerCountHistory(from, to time.Time) []PlayerCountPoint {
	if m == nil {
		return []PlayerCountPoint{}
	}
	return m.playerCountHistory.SnapshotRange(from, to)
}

func (m *ServerStatusMonitor) Snapshot() states.State[states.ServerStatusState] {
	return m.store.Snapshot()
}

func (m *ServerStatusMonitor) Subscribe() (<-chan states.State[states.ServerStatusState], func()) {
	return m.store.Subscribe()
}

func (m *ServerStatusMonitor) run(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	m.pollAndStore(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.pollAndStore(ctx)
		}
	}
}

func (m *ServerStatusMonitor) pollAndStore(ctx context.Context) {
	now := time.Now()

	ip, err := dao.GetActiveInstanceIpNonEmpty()

	if err != nil {
		m.store.StoreError(missingTargetError, m.logger)
		// 只有确认「没有活跃实例」才算 0 人；查询失败时留断点，避免画出假空服。
		if errors.Is(err, gorm.ErrRecordNotFound) {
			m.playerCountHistory.Append(now, 0)
		}
		return
	}

	statusCtx, statusCtxCancel := context.WithTimeout(ctx, 5*time.Second)
	statusValue, err := status.Modern(statusCtx, ip, config.Get().Server.Port)
	statusCtxCancel()

	next := states.ServerStatusState{}

	// 认为离线，不记录错误
	if err != nil {
		next.Online = false
		next.PlayerCount = 0
		next.MaxPlayerCount = 0
		m.store.ForceStore(next, m.logger)
		m.playerCountHistory.Append(now, 0)
		return
	}

	if statusValue != nil {
		next.Online = true
		if statusValue.Players.Online != nil {
			next.PlayerCount = *statusValue.Players.Online
		}
		if statusValue.Players.Max != nil {
			next.MaxPlayerCount = *statusValue.Players.Max
		}
	}

	m.playerCountHistory.Append(now, next.PlayerCount)
	m.store.Store(next, m.logger)
}
