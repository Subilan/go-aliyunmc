package state_routes

import (
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/sse"
	"github.com/Subilan/go-aliyunmc/internal/common/states"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/global_states"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mid"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/monitors"

	"github.com/gin-gonic/gin"
)

type stateProvider[T any] interface {
	Snapshot() states.State[T]
	Subscribe() (<-chan states.State[T], func())
}

func Bind(router *gin.RouterGroup) {
	stateGroup := router.Group("/state")
	authorized := stateGroup.Group("")
	authorized.Use(mid.Auth())
	authorized.Use(mid.Perm())
	{
		// 所有状态共用一条 SSE 连接，避免 HTTP/1.1 下多个长连接
		// 占满浏览器的同源连接池（每个源通常只有 6 条连接）。
		authorized.GET("/watch", newWatchHandler)

		authorized.GET("/snapshot/server-status", h.G(func(c *gin.Context) (any, error) {
			return monitors.GetServerStatusMonitor().Snapshot(), nil
		}))
		authorized.GET("/snapshot/instance-status", h.G(func(c *gin.Context) (any, error) {
			return monitors.GetInstanceStatusMonitor().Snapshot(), nil
		}))
		authorized.GET("/snapshot/spot-interruption", h.G(func(c *gin.Context) (any, error) {
			return global_states.SpotInterruptionStore().Snapshot(), nil
		}))
	}
}

// newWatchHandler 在一个 SSE 连接中发送全部状态事件。
func newWatchHandler(c *gin.Context) {
	client, err := sse.NewClient(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, h.Details(err))
		return
	}

	events := make(chan sse.Event, 32)
	client.Attach(events)

	go streamState(client, events,
		func() stateProvider[states.ServerStatusState] { return monitors.GetServerStatusMonitor() },
		"server_status_snapshot", "server_status_update",
	)
	go streamState(client, events,
		func() stateProvider[string] { return monitors.GetInstanceStatusMonitor() },
		"instance_status_snapshot", "instance_status_update",
	)
	go streamState(client, events,
		func() stateProvider[global_states.SpotInterruptionState] {
			return global_states.SpotInterruptionStore()
		},
		"spot_interruption_snapshot", "spot_interruption_update",
	)

	client.Listen()
}

// streamState 先发送当前快照，再持续转发状态更新。所有事件都汇入同一个
// Client，由 Listen 串行写入响应，避免并发写 SSE 响应。
func streamState[T any](
	client *sse.Client,
	events chan<- sse.Event,
	getProvider func() stateProvider[T],
	snapshotEvent string,
	updateEvent string,
) {
	provider := getProvider()
	updates, unsubscribe := provider.Subscribe()
	defer unsubscribe()

	send := func(event string, data any) bool {
		select {
		case events <- sse.Event{Event: event, Data: data}:
			return true
		case <-client.Done():
			return false
		}
	}

	if !send(snapshotEvent, provider.Snapshot()) {
		return
	}

	for {
		select {
		case snapshot, ok := <-updates:
			if !ok || !send(updateEvent, snapshot) {
				return
			}
		case <-client.Done():
			return
		}
	}
}
