package monitors

import (
	"context"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"
)

// whitelistNameMonitor 定时向 Mojang 按 UUID 全量刷新白名单名称。UUID 是不变
// 身份，名称只是会过期的快照。
type whitelistNameMonitor struct {
	enabled  bool
	interval time.Duration
	logger   *log_util.NamedLogger
}

func newWhitelistNameMonitor() *whitelistNameMonitor {
	cfg := config.Get().Monitors.WhitelistNames
	return &whitelistNameMonitor{
		enabled:  cfg.Enabled,
		interval: time.Duration(cfg.IntervalHours) * time.Hour,
		logger:   log_util.NewNamedLogger("[monitor/whitelist-names] ", "whitelist-name-monitor"),
	}
}

func (m *whitelistNameMonitor) run(ctx context.Context) {
	if !m.enabled {
		m.logger.Info("disabled")
		return
	}

	m.refresh(ctx)

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.refresh(ctx)
		}
	}
}

func (m *whitelistNameMonitor) refresh(ctx context.Context) {
	updated, err := whitelist.RefreshNames(
		ctx,
		whitelist.ResolveName,
		func(uuid string, err error) {
			m.logger.Warn("刷新白名单名称失败: uuid=%s err=%v", uuid, err)
		},
	)
	if err != nil {
		m.logger.Error("刷新白名单名称失败: %v", err)
		return
	}

	if updated > 0 {
		m.logger.Info("刷新了 %d 个白名单名称", updated)
	}
}
