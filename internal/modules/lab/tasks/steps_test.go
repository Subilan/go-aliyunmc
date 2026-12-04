package tasks

import (
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
)

// 总步数预算必须与各任务 nextStep 的实际调用次数一致，否则前端百分比会失真。
func TestCreateInstanceTotalSteps(t *testing.T) {
	cases := []struct {
		name   string
		params CreateInstanceTaskArgs
		want   uint
	}{
		{"默认交换机+启动", CreateInstanceTaskArgs{UseDefaultVSwitch: true, StartWhenCreated: true}, 6},
		{"默认交换机不启动", CreateInstanceTaskArgs{UseDefaultVSwitch: true}, 4},
		{"自定义交换机+启动", CreateInstanceTaskArgs{StartWhenCreated: true}, 5},
		{"自定义交换机不启动", CreateInstanceTaskArgs{}, 3},
	}

	for _, c := range cases {
		if got := createInstanceTotalSteps(c.params); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// 跟随 start_server 的 deploy 把后续步骤计入自身总步数，保证跨任务百分比连续。
func TestDeployTotalSteps(t *testing.T) {
	if got := deployTaskStepCount(); got != 10 {
		t.Fatalf("deploy step count: got %d, want 10", got)
	}
	if got := deployTotalSteps(true); got != 10+startServerTaskSteps {
		t.Fatalf("deploy followed by start_server: got %d, want %d", got, 10+startServerTaskSteps)
	}
	if got := deployTotalSteps(false); got != 10 {
		t.Fatalf("standalone deploy: got %d, want 10", got)
	}
}

// TaskStepCount 是前端拿到的一次性静态预算，必须覆盖启动流程的每种触发方式。
func TestTaskStepCount(t *testing.T) {
	cases := []struct {
		name string
		typ  labmodels.TaskType
		args map[string]any
		want uint
	}{
		{"一键启动", labmodels.TaskTypeOneClickStartGame, nil, 18},
		{
			"一键启动自定义交换机",
			labmodels.TaskTypeOneClickStartGame,
			map[string]any{"useDefaultVSwitch": false, "vSwitchId": "vsw-test"},
			17,
		},
		{"部署", labmodels.TaskTypeDeploy, nil, 10},
		{"部署后接启动服务器", labmodels.TaskTypeDeploy, map[string]any{"followedByStartServer": true}, 12},
		{"启动服务器", labmodels.TaskTypeStartServer, nil, 2},
		{"创建实例", labmodels.TaskTypeCreateInstance, nil, 3},
		{
			"创建实例并启动",
			labmodels.TaskTypeCreateInstance,
			map[string]any{"useDefaultVSwitch": true, "startWhenCreated": true},
			6,
		},
		{"测试任务不提供进度", labmodels.TaskTypeTest, nil, 0},
	}

	for _, c := range cases {
		if got := TaskStepCount(c.typ, c.args); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}
