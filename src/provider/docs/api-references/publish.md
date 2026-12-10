# publish

把已渲染的 HTML 推入公众号草稿箱；带 `draft` 走接力（同一 media_id 更新）。

排版不在 provider：html 由 CLI（`qtcloud-media render`）或 studio 预览本地渲染后提交。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/publish` | 推入 / 更新草稿 |

## 请求体

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `account` | string | 是 | 账号名（`GET /accounts` 列出的名字） |
| `html` | string | 是 | 已排版正文（内联样式的 HTML） |
| `title` | string | 是 | 标题 |
| `digest` / `author` / `source_url` | string | 否 | 摘要 / 作者 / 原文链接 |
| `thumb_media_id` | string | 否 | 封面三选一：已有素材 id |
| `thumb_data_b64` | string | 否 | 封面三选一：base64 图片（按魔数嗅探类型） |
| `thumb_url` | string | 否 | 封面三选一：图片 URL |
| `draft` | string | 否 | 草稿名；给定则带 meta 接力（省封面时取 meta 里的封面） |

封面三选一与 `draft` meta 都没有时拒绝——公众号草稿必须有封面。

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `{"media_id":"...","action":"已推入\|已更新"}` | 成功 |
| 400 | `code=markdown_not_supported` | 传了 `markdown`：本服务不排版，先在本地渲染 |
| 400 | `code=missing_field` | 缺 `account` / `title` / `html` |
| 400 | `code=missing_cover` | 没有任何封面来源 |
| 400 | `code=invalid_thumb_base64` | base64 解不开 |
| 404 | `code=account_not_found` | 账号不存在 |
| 500 | `code=internal` | 微信 API 失败、存储写入失败等 |

成功后追加一条发布记录（见 [records](records.md)）；`draft` 存在时同步更新 XDG 里的接力 meta。
