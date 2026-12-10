# accounts

多账号托管：公众号 app_id / app_secret 的存取。只回名字，不回显密钥。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/accounts` | 账号名列表 |
| PUT | `/accounts/{name}` | 新建或覆盖一个账号 |

`{name}` 只允许中英文字母、数字、连字符、下划线，最长 64（防路径穿越）。

## 请求体（PUT）

```json
{"app_id": "wx...", "app_secret": "..."}
```

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `["main", ...]`（GET） | 列表 |
| 201 | 文本「账号「name」已保存（store 驱动：file/oss）」 | PUT 成功 |
| 400 | `code=invalid_name` | 名字非法；请求体不是 JSON 时 422 |
| 500 | `code=internal` | store 读写失败 |

存储经 `store`：本地 `file` 驱动落 `data/accounts.json`（权限 600），生产 `oss` 驱动落桶 `qtcloud-media-provider`。XDG 旧账号目录在首次读取时一次性迁入。
