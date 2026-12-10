# articles

历史文章查询：草稿箱（正本）与已发布通道。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/articles` | 分页列表 |
| GET | `/articles/{id}` | 单篇详情 |

## 查询参数

| 参数 | 必填 | 说明 |
|------|------|------|
| `account` | 是 | 账号名 |
| `source` | 否 | `draft`（缺省，草稿箱）/ `publish`（已发布，需账号有发布能力） |
| `offset` / `count` | 否 | 分页，`count` 缺省 10（仅列表） |

`{id}` 在 `source=draft` 时是 `media_id`，`source=publish` 时是 `article_id`。

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `{"total":N,"items":[{"article_id","title","digest","publish_time","url"},...]}`（列表） | 成功 |
| 200 | 单篇文章对象（详情） | 成功 |
| 404 | `code=account_not_found` | 账号不存在 |
| 400 | `code=invalid_name` | 账号名非法 |
| 500 | `code=internal` | 微信 API 失败（含未授权账号的 48001） |
