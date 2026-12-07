package sample_routes

import (
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/monitors"

	"github.com/gin-gonic/gin"
)

// HandleGetPlayerCountRealtimeHistory 返回实时人数历史（内存缓冲，仅最近 3 小时）。
// from/to 可选，按 RFC3339 解析；只过滤已记录的点，不插值、不补点。
func HandleGetPlayerCountRealtimeHistory(c *gin.Context) (any, error) {
	var from, to time.Time

	if fromStr := c.Query("from"); fromStr != "" {
		t, err := time.Parse(time.RFC3339, fromStr)
		if err != nil {
			return nil, h.HttpError(400, "from 参数格式无效，请使用 RFC3339")
		}
		from = t
	}
	if toStr := c.Query("to"); toStr != "" {
		t, err := time.Parse(time.RFC3339, toStr)
		if err != nil {
			return nil, h.HttpError(400, "to 参数格式无效，请使用 RFC3339")
		}
		to = t
	}

	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return nil, h.HttpError(400, "时间范围无效：from 不能晚于 to")
	}

	return monitors.GetPlayerCountRealtimeHistory(from, to), nil
}
