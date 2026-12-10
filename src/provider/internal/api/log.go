package api

import "log/slog"

// logInfo / logWarn 保持调用点短；日志后端在 main 里按 QTCLOUD_MEDIA_LOG_FORMAT 选。
func logInfo(msg string, args ...any) { slog.Info(msg, args...) }
func logWarn(msg string, args ...any) { slog.Warn(msg, args...) }
