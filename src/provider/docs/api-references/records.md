# records

发布记录：谁、什么时候、把哪篇推去了哪。审计用，只增不改。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/records` | 全部记录，按写入顺序 |

## 响应

| 状态码 | 形状 |
|--------|------|
| 200 | `[{"ts":1730000000,"account":"main","title":"...","media_id":"...","action":"已推入"}, ...]` |
| 500 | `{"error":{"code":"internal","message":...}}` —— store 读失败时报错，不伪装成 0 条 |

| 字段 | 说明 |
|------|------|
| `ts` | Unix 秒 |
| `account` | 账号名 |
| `title` | 文章标题 |
| `media_id` | 微信素材 id |
| `action` | `已推入`（新建）或 `已更新`（接力） |

存储经 `store`：本地 `file` 驱动落 `data/records.jsonl`（JSON Lines），生产 `oss` 驱动落桶 `qtcloud-media-provider` 的同名对象；XDG 旧记录首次读取时一次性迁入。
