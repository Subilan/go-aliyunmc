package config

import (
	"fmt"
	"net/url"

	"github.com/Subilan/go-aliyunmc/internal/common/timezone"
)

// Store 对应 config/store.toml：数据库配置。
// 系统仅支持 MySQL（生产为 MariaDB）。
type Store struct {
	// Host 数据库主机地址
	Host string `toml:"host" default:"localhost" comment:"数据库主机地址"`
	// Port 数据库端口
	Port int `toml:"port" default:"3306" validate:"min=1,max=65535" comment:"数据库端口，MySQL 常用 3306"`
	// User 数据库用户名
	User string `toml:"user" default:"gomcdev" comment:"数据库用户名"`
	// Password 数据库密码
	Password string `toml:"password" default:"123" comment:"数据库密码"`
	// DBName 数据库名称
	DBName string `toml:"dbname" default:"gomc" comment:"数据库名称"`
	// Charset 数据库字符集
	Charset string `toml:"charset" default:"utf8mb4" comment:"数据库字符集"`
}

// DSN 返回 MySQL 连接字符串。
func (s *Store) DSN() string {
	params := url.Values{}
	params.Set("charset", s.Charset)
	params.Set("parseTime", "true")
	params.Set("loc", timezone.Name)
	params.Set("time_zone", timezone.SessionValue)

	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?%s",
		s.User, s.Password, s.Host, s.Port, s.DBName, params.Encode())
}
