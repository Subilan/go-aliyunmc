package tasks

import "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"

// TaskStepCount 返回任务类型在 args 下按静态预算应当推进到的总步数。
// 前端在触发任务时取一次，用 step / 总步数计算启动进度；0 表示该任务不提供进度。
// 预算是纯静态信息：只取决于任务类型与参数，与执行状态无关，也不需要随输出逐条下发。
func TaskStepCount(taskType labmodels.TaskType, args map[string]any) uint {
	switch taskType {
	case labmodels.TaskTypeCreateInstance:
		var params CreateInstanceTaskArgs
		if err := ShouldBindArgs(args, &params); err != nil {
			return 0
		}
		return createInstanceTotalSteps(params)

	case labmodels.TaskTypeDeploy:
		// followedByStartServer 为 true 时把随后 start_server 的步骤计入，
		// 让前端在跨任务衔接时百分比连续。
		followedByStartServer, _ := args["followedByStartServer"].(bool)
		return deployTotalSteps(followedByStartServer)

	case labmodels.TaskTypeStartServer:
		return startServerTaskSteps

	case labmodels.TaskTypeOneClickStartGame:
		var params CreateInstanceTaskArgs
		if err := ShouldBindArgs(normalizeOneClickStartGameArgs(args), &params); err != nil {
			return 0
		}
		return createInstanceTotalSteps(params) + deployTaskStepCount() + startServerTaskSteps
	}

	return 0
}
