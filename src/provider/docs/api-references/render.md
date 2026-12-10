# render

把 Markdown 排版成公众号 HTML，不落盘、不发版。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/render` | 排版一段 Markdown |

## 请求体

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `markdown` | string | 是 | 原文 |
| `theme` | string | 否 | 主题名（与 CLI 共用 XDG `themes/`，缺省内置主题） |

```json
{"markdown": "# 标题\n\n正文", "theme": "brand"}
```

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `{"html": "..."}` | 成功 |
| 400 | `{"error":{"code":"theme_not_found","message":...}}` | 主题名查不到 |
| 400 | `{"error":{"code":"invalid_theme","message":...}}` | 主题文件不是合法 TOML |
| 422 | axum 默认 | 请求体不是合法 JSON |

首段 H1 不进正文（公众号规则），排版引擎与 CLI 同一份实现。
