package config

// Turnstile 对应 [turnstile]：Cloudflare Turnstile 人机验证。
type Turnstile struct {
	// Enabled 控制登录、注册等受保护接口是否校验 Turnstile Token。
	Enabled bool `toml:"enabled" default:"false" comment:"是否校验 Cloudflare Turnstile；关闭时不要求验证 Token"`

	// Secret 是 Turnstile Widget 的 Secret Key，只允许出现在服务端配置中。
	Secret string `toml:"secret,commented" validate:"required_if=Enabled true,omitempty" comment:"Turnstile Widget Secret Key；启用时必填，禁止提交到前端仓库"`

	// AllowedHostnames 是 Siteverify 返回的页面主机名白名单。
	// 生产环境只能包含生产前端域名，不能包含 localhost 或 127.0.0.1。
	AllowedHostnames []string `toml:"allowed_hostnames" validate:"required_if=Enabled true,omitempty,dive,required" comment:"允许通过校验的前端主机名，例如 ['seatide.net']；开发配置可包含 localhost"`
}
