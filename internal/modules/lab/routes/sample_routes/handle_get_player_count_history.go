package sample_routes

import (
	"strconv"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/timezone"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerevents"

	"github.com/gin-gonic/gin"
)

const (
	// countHistoryDefaultWindow 是未指定 from 时的默认回看窗口。
	countHistoryDefaultWindow = 3 * time.Hour
	// countHistoryMaxSpan 是一次查询允许的最大时间跨度。
	countHistoryMaxSpan = 24 * time.Hour
	// countHistoryMaxPoints 是一次查询允许的最大网格点数。
	countHistoryMaxPoints = 10000
	countHistoryMinStep   = 5
	countHistoryMaxStep   = 86400
)

// HandleGetPlayerCountHistory 把 [from, to] 按 step 拆成时间网格，逐点返回由
// player_events 推断的真实在线人数。
func HandleGetPlayerCountHistory(c *gin.Context) (any, error) {
	to := timezone.Now()
	if toStr := c.Query("to"); toStr != "" {
		t, err := time.Parse(time.RFC3339, toStr)
		if err != nil {
			return nil, h.HttpError(400, "to 参数格式无效，请使用 RFC3339")
		}
		to = t
	}

	from := to.Add(-countHistoryDefaultWindow)
	if fromStr := c.Query("from"); fromStr != "" {
		t, err := time.Parse(time.RFC3339, fromStr)
		if err != nil {
			return nil, h.HttpError(400, "from 参数格式无效，请使用 RFC3339")
		}
		from = t
	}

	stepSec := countHistoryMinStep
	if stepStr := c.Query("step"); stepStr != "" {
		parsed, err := strconv.Atoi(stepStr)
		if err != nil || parsed < countHistoryMinStep || parsed > countHistoryMaxStep {
			return nil, h.HttpError(400, "step 参数格式无效，请使用 5 到 86400 之间的整数秒")
		}
		stepSec = parsed
	}

	if from.After(to) {
		return nil, h.HttpError(400, "时间范围无效：from 不能晚于 to")
	}
	if to.Sub(from) > countHistoryMaxSpan {
		return nil, h.HttpError(400, "时间范围不能超过 24 小时")
	}
	if points := int(to.Sub(from)/(time.Duration(stepSec)*time.Second)) + 1; points > countHistoryMaxPoints {
		return nil, h.HttpError(400, "数据点过多，请增大粒度或缩小时间范围")
	}

	return playerevents.CountHistory(c.Request.Context(), from, to, time.Duration(stepSec)*time.Second)
}
