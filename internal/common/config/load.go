package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/creasty/defaults"
	"github.com/go-playground/validator/v10"
	"github.com/pelletier/go-toml/v2"

	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/common/paths"
)

// MustLoad 读取全部配置：config/store.toml 与 config/config.toml。run 使用。
func MustLoad() {
	var cfg Config

	if err := loadFile(filepath.Join(paths.ConfigDir(), "store.toml"), &cfg.Store); err != nil {
		log_util.Fatal("%v", err)
	}
	if err := loadFile(filepath.Join(paths.ConfigDir(), "config.toml"), &cfg); err != nil {
		log_util.Fatal("%v", err)
	}

	Set(&cfg)
}

// MustLoadStore 只读取 config/store.toml，供 migrate 与 create_user 使用。
func MustLoadStore() {
	var cfg Config

	if err := loadFile(filepath.Join(paths.ConfigDir(), "store.toml"), &cfg.Store); err != nil {
		log_util.Fatal("%v", err)
	}

	Set(&cfg)
}

// CheckConfigFile 按 config.toml 的结构校验指定文件，不读取任何其他配置文件。
func CheckConfigFile(path string) error {
	var cfg Config
	return loadFile(path, &cfg)
}

// CheckStoreFile 按 store.toml 的结构校验指定文件，不读取任何其他配置文件。
func CheckStoreFile(path string) error {
	var store Store
	return loadFile(path, &store)
}

// loadFile 把一个配置文件读进 obj：严格解码 → 填默认值 → 校验，三个步骤的顺序不可颠倒。
func loadFile(path string, obj any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("无法读取配置文件 %s: %w", path, err)
	}

	// DisallowUnknownFields：配置里出现结构体没有的键（拼错、或字段已删除）时直接报错。
	decoder := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields()
	if err := decoder.Decode(obj); err != nil {
		return fmt.Errorf("无法解析配置文件 %s: %s", path, describeDecodeError(err))
	}

	// defaults.Set 只填零值，配置里显式写过的值不会被覆盖。
	if err := defaults.Set(obj); err != nil {
		return fmt.Errorf("为配置文件 %s 填充默认值失败: %w", path, err)
	}

	if err := validator.New().Struct(obj); err != nil {
		return fmt.Errorf("配置文件 %s 不合要求: %w", path, err)
	}

	return nil
}

// describeDecodeError 返回解码错误的详细信息：StrictMissingError 的逐字段明细在 String() 里。
func describeDecodeError(err error) string {
	var missing *toml.StrictMissingError
	if errors.As(err, &missing) {
		return missing.String()
	}

	return err.Error()
}
