// Package config 三段式配置：默认值 → CONFIG_PATH JSON → 环境变量。
//
// 任何一段不合法都直接启动失败，不带病跑。字段名与环境变量一一对应，
// 变量表见 docs/user-guide.md。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config 运行配置。
type Config struct {
	Addr            string `json:"addr"`
	StoreDriver     string `json:"store_driver"`
	StorePath       string `json:"store_path"`
	OSSEndpoint     string `json:"oss_endpoint"`
	OSSAccessKeyID  string `json:"oss_access_key_id"`
	OSSAccessSecret string `json:"oss_access_key_secret"`
	// SecretKey 账号表加密密钥（64 位 hex）。空 = 不加密（兼容旧存储）。
	// 钥匙与锁要分居：别写进与数据同盘的 CONFIG_PATH 文件，本机放 shell、
	// FC 放控制台环境变量（不走 terraform，tfstate 存明文）。
	SecretKey string `json:"secret_key"`
	LogFormat string `json:"log_format"`

	// FeatureWechat 微信公众号功能开关（`QTCLOUD_MEDIA_FEATURE_WECHAT`）：默认关。
	// 关着时发布、历史文章、扫码授权全部 503（账号存取不受影响），
	// 开关与具体动作无关的数字全收在内部：对外只有一个"能不能用公众号"。
	FeatureWechat bool `json:"feature_wechat"`

	// 第三方平台（服务商）托管：五项齐全才启用，未配则账号走 AppID+AppSecret 手动录入。
	ComponentAppID     string `json:"component_appid"`
	ComponentAppSecret string `json:"component_appsecret"`
	ComponentToken     string `json:"component_token"`
	ComponentAESKey    string `json:"component_aes_key"`
	AuthRedirectURI    string `json:"auth_redirect_uri"`

	// 与 CLI 共用的本地正本目录（草稿接力 meta、旧账号迁移来源）
	StateDir string `json:"state_dir"`
	DataDir  string `json:"data_dir"`
}

// Defaults 无环境读取的默认配置（测试与构建用）。
func Defaults() *Config {
	return &Config{
		Addr:        "127.0.0.1:8787",
		StoreDriver: "file",
		StorePath:   "data",
		OSSEndpoint: "https://oss-cn-hangzhou.aliyuncs.com",
		LogFormat:   "text",
		StateDir:    filepath.Join(xdgHome("XDG_STATE_HOME", ".local/state"), "qtcloud-media"),
		DataDir:     filepath.Join(xdgHome("XDG_DATA_HOME", ".local/share"), "qtcloud-media"),
	}
}

func xdgHome(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, fallback)
}

// Load 加载并校验配置。
func Load() (*Config, error) {
	cfg := Defaults()
	if path := os.Getenv("CONFIG_PATH"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取 CONFIG_PATH 失败：%w", err)
		}
		if err := json.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("解析 CONFIG_PATH 失败：%w", err)
		}
	}
	overlayEnv(cfg)
	return cfg, cfg.Validate()
}

func overlayEnv(cfg *Config) {
	set := func(dst *string, key string) {
		if v := os.Getenv(key); v != "" {
			*dst = v
		}
	}
	set(&cfg.Addr, "QTCLOUD_MEDIA_ADDR")
	set(&cfg.StoreDriver, "QTCLOUD_MEDIA_STORE_DRIVER")
	set(&cfg.StorePath, "QTCLOUD_MEDIA_STORE_PATH")
	set(&cfg.OSSEndpoint, "QTCLOUD_OSS_ENDPOINT")
	set(&cfg.OSSAccessKeyID, "QTCLOUD_OSS_ACCESS_KEY_ID")
	set(&cfg.OSSAccessSecret, "QTCLOUD_OSS_ACCESS_KEY_SECRET")
	set(&cfg.SecretKey, "QTCLOUD_MEDIA_SECRET_KEY")
	set(&cfg.LogFormat, "QTCLOUD_MEDIA_LOG_FORMAT")
	set(&cfg.ComponentAppID, "QTCLOUD_MEDIA_COMPONENT_APPID")
	set(&cfg.ComponentAppSecret, "QTCLOUD_MEDIA_COMPONENT_APPSECRET")
	set(&cfg.ComponentToken, "QTCLOUD_MEDIA_COMPONENT_TOKEN")
	set(&cfg.ComponentAESKey, "QTCLOUD_MEDIA_COMPONENT_AES_KEY")
	set(&cfg.AuthRedirectURI, "QTCLOUD_MEDIA_AUTH_REDIRECT_URI")
	set(&cfg.StateDir, "QTCLOUD_MEDIA_STATE_DIR")
	set(&cfg.DataDir, "QTCLOUD_MEDIA_DATA_DIR")
	cfg.OSSEndpoint = strings.TrimRight(cfg.OSSEndpoint, "/")
	cfg.AuthRedirectURI = strings.TrimRight(cfg.AuthRedirectURI, "/")
	cfg.LogFormat = strings.ToLower(cfg.LogFormat)
	if v := os.Getenv("QTCLOUD_MEDIA_FEATURE_WECHAT"); v != "" {
		cfg.FeatureWechat = truthy(v)
	}
}

// truthy 收环境变量里的开：1 / true / on / yes（不分大小写）。
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

// Validate 启动前校验；不合法即失败。
func (c *Config) Validate() error {
	if c.StoreDriver != "file" && c.StoreDriver != "oss" {
		return fmt.Errorf("未知的存储驱动：%s（只支持 file / oss）", c.StoreDriver)
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		return fmt.Errorf("未知的日志格式：%s（只支持 text / json）", c.LogFormat)
	}
	if c.StoreDriver == "oss" && (c.OSSAccessKeyID == "" || c.OSSAccessSecret == "") {
		return errors.New("store_driver=oss 但 OSS 凭证未配置（QTCLOUD_OSS_ACCESS_KEY_ID / QTCLOUD_OSS_ACCESS_KEY_SECRET），拒绝启动")
	}
	if c.SecretKey != "" && !isHex64(c.SecretKey) {
		return errors.New("QTCLOUD_MEDIA_SECRET_KEY 不合法：应为 64 位 hex（生成：openssl rand -hex 32）")
	}
	anyComponent := c.ComponentAppID != "" || c.ComponentAppSecret != "" ||
		c.ComponentToken != "" || c.ComponentAESKey != "" || c.AuthRedirectURI != ""
	if anyComponent {
		var missing []string
		for _, f := range []struct{ key, val string }{
			{"QTCLOUD_MEDIA_COMPONENT_APPID", c.ComponentAppID},
			{"QTCLOUD_MEDIA_COMPONENT_APPSECRET", c.ComponentAppSecret},
			{"QTCLOUD_MEDIA_COMPONENT_TOKEN", c.ComponentToken},
			{"QTCLOUD_MEDIA_COMPONENT_AES_KEY", c.ComponentAESKey},
			{"QTCLOUD_MEDIA_AUTH_REDIRECT_URI", c.AuthRedirectURI},
		} {
			if f.val == "" {
				missing = append(missing, f.key)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("第三方平台配置不完整，缺：%s（要么全配，要么全不配走 AppSecret 手动录入）",
				strings.Join(missing, "、"))
		}
		if len(c.ComponentAESKey) != 43 {
			return fmt.Errorf("QTCLOUD_MEDIA_COMPONENT_AES_KEY 长度 %d，EncodingAESKey 固定 43 字符", len(c.ComponentAESKey))
		}
	}
	return nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
