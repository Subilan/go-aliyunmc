package config

// Samplers 对应 [samplers]。
type Samplers struct {
	Balance       SamplersBalance       `toml:"balance"`
	SystemMetrics SamplersSystemMetrics `toml:"system_metrics"`
}

// SamplersBalance 对应 [samplers.balance]，定义了余额采样器的配置。
type SamplersBalance struct {
	// MaxDataPoints 表示余额采样器在内存中最多存储的数据点数量。
	MaxDataPoints int `toml:"max_data_points" default:"100" comment:"内存中最多存储的数据点数量"`
	// SampleIntervalSec 采样间隔，单位为秒。
	SampleIntervalSec int `toml:"sample_interval_sec" default:"300" comment:"采样间隔（秒）"`
}

// SamplersSystemMetrics 对应 [samplers.system_metrics]，定义了实例 CPU 与内存占用采样器的配置。
type SamplersSystemMetrics struct {
	// SampleIntervalSec 采样间隔，单位为秒。CPU 占用率由相邻两次采样的 /proc/stat 差值计算。
	SampleIntervalSec int `toml:"sample_interval_sec" default:"60" validate:"min=1" comment:"实例CPU与内存占用采样间隔（秒）"`
}
