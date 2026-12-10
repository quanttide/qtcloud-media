# themes

主题是与 CLI 共用的本地正本（XDG `themes/`），不在 store——CLI 直接读同一份目录。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/themes` | 主题名列表 |
| GET | `/themes/{name}` | 主题原文（TOML 文本） |
| PUT | `/themes/{name}` | 新建或覆盖主题 |

`{name}` 字符集同账号名。请求体是扁平 TOML，字段集与 CLI 主题一致，先按 CLI 的解析器校验再落盘。

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `["brand", ...]`（GET 列表）/ TOML 文本（GET 单个） | 成功 |
| 200 | 文本「主题「name」已保存（与 CLI 共用 ...）」 | PUT 成功 |
| 400 | `code=invalid_name` | 名字非法 |
| 400 | `code=invalid_theme` | 不是合法 TOML |
| 404 | `code=theme_not_found` | 主题不存在 |
