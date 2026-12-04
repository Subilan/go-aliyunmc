package task_routes

import (
	"errors"
	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/tasks"
	"net/http"

	"github.com/gin-gonic/gin"
)

type TriggerTaskExecutionRequest struct {
	Type labmodels.TaskType `json:"type" binding:"required"`
	Args map[string]any     `json:"args"`
}

// TriggerTaskExecutionResponse 是触发任务的响应：任务本身，外加该任务类型的静态总步数。
// 总步数只取决于类型与参数，前端触发时取一次即可计算进度，不需要随输出逐条下发。
type TriggerTaskExecutionResponse struct {
	*labmodels.Task
	TotalSteps uint `json:"total_steps"`
}

func HandleTriggerTaskExecution(body TriggerTaskExecutionRequest, c *gin.Context) (any, error) {
	user, ok := context_util.GetUser(c)

	if !ok {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	_, task, err := tasks.TriggerTask(body.Type, user, body.Args)

	if err != nil {
		if errors.Is(err, tasks.ErrTaskTypeNotFound) {
			return nil, h.HttpError(http.StatusNotFound, err.Error())
		}
		if errors.Is(err, tasks.ErrTaskTypeExecuting) {
			return nil, h.HttpError(http.StatusConflict, err.Error())
		}
		return nil, err
	}

	return TriggerTaskExecutionResponse{
		Task:       task,
		TotalSteps: tasks.TaskStepCount(body.Type, body.Args),
	}, nil
}
