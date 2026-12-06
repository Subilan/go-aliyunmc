package config

// Plugin 对应 [plugin]：游戏服务器插件读取白名单的接口配置。
type Plugin struct {
	// Enabled 控制是否注册 /plugin-v1 路由。
	Enabled bool `toml:"enabled" default:"false" comment:"是否启用游戏插件接口；关闭时不注册 /plugin-v1 路由"`

	// Token 是插件访问接口所需的 Bearer Token。启用时必填且至少 32 个字符。
	Token string `toml:"token,commented" validate:"required_if=Enabled true,omitempty,min=32" comment:"插件访问接口使用的 Bearer Token，启用时至少 32 个字符；建议用 openssl rand -hex 32 生成"`

	// RateLimitPerMinute 是按来源地址限制的每分钟请求数；0 表示不限制。
	RateLimitPerMinute int `toml:"rate_limit_per_minute" default:"120" validate:"min=0" comment:"每分钟允许的请求数；0 表示不限制"`
}
