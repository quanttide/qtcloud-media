# accounts

多账号托管：公众号账号的存取。只回名字，不回显密钥。

两条录入路径共用同一份结构：手动录入带 `app_secret`；第三方平台托管只带 `refresh_token`（AppSecret 从不进入本服务）。

## 路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/accounts` | 账号名列表 |
| PUT | `/accounts/{name}` | 新建或覆盖一个账号 |

`{name}` 只允许中英文字母、数字、连字符、下划线与中文，最长 64（防路径穿越）。

## 请求体（PUT）

手动录入：

```json
{"app_id": "wx...", "app_secret": "..."}
```

托管录入（一般由 `/oauth/callback/{name}` 自动写入，不手填）：

```json
{"app_id": "wx...", "refresh_token": "..."}
```

`app_secret` 与 `refresh_token` 至少给一个，否则 400。

## 响应

| 状态码 | 形状 | 触发 |
|--------|------|------|
| 200 | `["main", ...]`（GET） | 列表 |
| 201 | `{"message":"账号「name」已保存（store 驱动：file/oss）"}` | PUT 成功 |
| 400 | `code=invalid_name` | 名字非法 |
| 400 | `code=invalid_json` | 请求体不是 JSON |
| 400 | `code=missing_app_id` / `missing_credential` | 缺 app_id 或两种凭据都没给 |
| 500 | `code=internal` | store 读写失败、解密失败 |

存储经 `store`：本地 `file` 驱动落 `data/accounts.json`（权限 600），生产 `oss` 驱动落桶 `qtcloud-media-provider`。配了 `QTCLOUD_MEDIA_SECRET_KEY` 时落盘为 `enc:v1:` 密文（见 [user-guide](../user-guide.md) 的「账号表加密」）。XDG 旧账号目录在首次读取时一次性迁入，迁入即加密。
