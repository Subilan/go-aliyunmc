package plugin

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerevents"

	"github.com/gin-gonic/gin"
)

type playerEventsRequest struct {
	Events []playerevents.Event `json:"events"`
}

type playerEventsResponse struct {
	Accepted int `json:"accepted"`
}

// handlePlayerEvents 接收插件上报的玩家登录/登出事件并持久化。
// 合法但重复的事件按唯一键幂等，仍计入 accepted。
func handlePlayerEvents(c *gin.Context) {
	var request playerEventsRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, h.DetailsF("请求体格式错误"))
		return
	}

	accepted, err := playerevents.Record(c.Request.Context(), request.Events)
	if err != nil {
		var validation *playerevents.ValidationError
		if errors.As(err, &validation) {
			c.JSON(http.StatusBadRequest, h.Details(validation))
			return
		}

		log_util.Error("写入玩家事件失败: %v", err)
		c.JSON(http.StatusInternalServerError, h.DetailsF("服务器内部错误"))
		return
	}

	c.JSON(http.StatusOK, h.Data(playerEventsResponse{Accepted: accepted}))
}
