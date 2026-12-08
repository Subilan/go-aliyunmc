package config

import (
	"testing"

	"github.com/creasty/defaults"
	"github.com/go-sql-driver/mysql"

	"github.com/Subilan/go-aliyunmc/internal/common/timezone"
)

// 这些用例先过一遍默认值填充，与运行时的加载顺序一致。
func TestStoreDSNDefaultValues(t *testing.T) {
	cfg := Store{}
	if err := defaults.Set(&cfg); err != nil {
		t.Fatalf("填充默认值失败: %v", err)
	}

	want := "gomcdev:123@tcp(localhost:3306)/gomc?charset=utf8mb4&loc=Asia%2FShanghai&parseTime=true&time_zone=%27%2B08%3A00%27"
	if got := cfg.DSN(); got != want {
		t.Errorf("DSN 生成错误，期望: %s, 实际: %s", want, got)
	}

	parsed, err := mysql.ParseDSN(want)
	if err != nil {
		t.Fatalf("解析 DSN 失败: %v", err)
	}
	if parsed.Loc.String() != timezone.Name {
		t.Errorf("DSN loc = %q, 期望 %q", parsed.Loc, timezone.Name)
	}
	if parsed.Params["time_zone"] != timezone.SessionValue {
		t.Errorf("DSN time_zone = %q, 期望 %q", parsed.Params["time_zone"], timezone.SessionValue)
	}
}

func TestStoreDSNCustomValues(t *testing.T) {
	cfg := Store{
		Host:     "db.example.com",
		Port:     3307,
		User:     "user",
		Password: "pass",
		DBName:   "mydb",
		Charset:  "utf8",
	}
	if err := defaults.Set(&cfg); err != nil {
		t.Fatalf("填充默认值失败: %v", err)
	}

	want := "user:pass@tcp(db.example.com:3307)/mydb?charset=utf8&loc=Asia%2FShanghai&parseTime=true&time_zone=%27%2B08%3A00%27"
	if got := cfg.DSN(); got != want {
		t.Errorf("DSN 生成错误，期望: %s, 实际: %s", want, got)
	}
}
