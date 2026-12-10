// qtcloud-media provider：媒体云数据面服务（账号托管 / 发布 / 记录 / 历史文章 /
// 第三方平台扫码授权）。
//
// 定位：CLI 与 studio 永远免费、本地资产永远在 XDG；provider 是可收费的薄云服务。
// 排版不在本服务——CLI（Rust）与 studio（Dart）各自本地渲染后提交 html，
// 单一事实源不因语言选择而分叉。
//
// 持久化只经 internal/store：file 给本地开发（data/，已 gitignore），
// oss 给生产（桶 qtcloud-media-provider，桶级 SSE + 应用层信封加密两层）。
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/quanttide/qtcloud-media-provider/internal/api"
	"github.com/quanttide/qtcloud-media-provider/internal/config"
)

// version 由构建期注入：-ldflags "-X main.version=<tag>"。
var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("配置不合法，拒绝启动", "err", err)
		os.Exit(1)
	}
	initLogging(cfg.LogFormat)
	api.Version = version

	state, err := api.NewState(cfg)
	if err != nil {
		slog.Error("初始化失败，拒绝启动", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Router(state),
		ReadHeaderTimeout: 10 * time.Second,
	}
	slog.Info("qtcloud-media-provider 启动",
		"version", version,
		"addr", cfg.Addr,
		"store", state.Records.Driver(),
		"secrets", state.Secrets(),
		"component", state.Comp != nil,
	)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("服务退出", "err", err)
		os.Exit(1)
	}
}

func initLogging(format string) {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	var handler slog.Handler = slog.NewTextHandler(os.Stdout, opts)
	if format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))
}
