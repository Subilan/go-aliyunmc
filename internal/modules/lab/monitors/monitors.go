package monitors

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/modules/lab/tasks"
)

var emptyValueError = fmt.Errorf("empty_value")
var missingTargetError = fmt.Errorf("missing_target")

var (
	serverMonitor           *ServerStatusMonitor
	instanceMonitor         *InstanceStatusMonitor
	fileSyncPoller          *FileSyncPoller
	autoArchiveIdle         *AutoArchiveIdleMonitor
	backupMonitor           *BackupMonitor
	spotInterruptionMonitor *SpotInterruptionMonitor
	bestEcsCandidateMonitor *BestEcsCandidateMonitor
	balanceSampler          *BalanceSampler
	systemMetricsSampler    *SystemMetricsSampler
	initializeOnce          sync.Once
)

// GetSystemMetricsSampler 返回实例 CPU 与内存占用采样器实例。
func GetSystemMetricsSampler() *SystemMetricsSampler {
	return systemMetricsSampler
}

// GetBalanceSampler 返回余额采样器实例。
func GetBalanceSampler() *BalanceSampler {
	return balanceSampler
}

// GetServerStatusMonitor 返回服务器状态监控器实例。
func GetServerStatusMonitor() *ServerStatusMonitor {
	return serverMonitor
}

// GetPlayerCountRealtimeHistory 返回实时人数历史快照；from/to 为零值时该侧不设边界。
// 监控未初始化时返回空切片。
func GetPlayerCountRealtimeHistory(from, to time.Time) []PlayerCountPoint {
	if serverMonitor == nil {
		return []PlayerCountPoint{}
	}
	return serverMonitor.PlayerCountHistory(from, to)
}

// GetAutoArchiveIdleMonitor 返回空服自动归档监控器实例。
func GetAutoArchiveIdleMonitor() *AutoArchiveIdleMonitor {
	return autoArchiveIdle
}

// GetInstanceStatusMonitor 返回实例状态监控器实例。
func GetInstanceStatusMonitor() *InstanceStatusMonitor {
	return instanceMonitor
}

// GetBestEcsCandidateMonitor 返回最佳ECS候选监控器实例。
func GetBestEcsCandidateMonitor() *BestEcsCandidateMonitor {
	return bestEcsCandidateMonitor
}

// GetSpotInterruptionMonitor 返回抢占式实例回收监控器实例。
func GetSpotInterruptionMonitor() *SpotInterruptionMonitor {
	return spotInterruptionMonitor
}

// MustInitialize 启动所有常驻 monitor 和 sampler。
func MustInitialize(ctx context.Context) {
	initializeOnce.Do(func() {
		serverMonitor = newServerStatusMonitor()
		instanceMonitor = newInstanceStatusMonitor()
		fileSyncPoller = newFileSyncPoller()
		autoArchiveIdle = newAutoArchiveIdleMonitor()
		backupMonitor = newBackupMonitor()
		spotInterruptionMonitor = newSpotInterruptionMonitor()
		bestEcsCandidateMonitor = newBestEcsCandidateMonitor()
		balanceSampler = newBalanceSampler()
		systemMetricsSampler = newSystemMetricsSampler()
		playerPresenceMonitor := newPlayerPresenceMonitor()
		whitelistNameMonitor := newWhitelistNameMonitor()

		tasks.SnapshotServerStatus = serverMonitor.Snapshot
		tasks.SnapshotBestEcsCandidate = bestEcsCandidateMonitor.Snapshot
		tasks.WaitInstanceSnapshot = instanceMonitor.WaitSnapshot

		go serverMonitor.run(ctx)
		go instanceMonitor.run(ctx)
		go fileSyncPoller.run(ctx)
		go autoArchiveIdle.run(ctx)
		go backupMonitor.run(ctx)
		go spotInterruptionMonitor.run(ctx)
		go bestEcsCandidateMonitor.run(ctx)
		go balanceSampler.run(ctx)
		go systemMetricsSampler.run(ctx)
		go playerPresenceMonitor.run(ctx)
		go whitelistNameMonitor.run(ctx)
	})
}
