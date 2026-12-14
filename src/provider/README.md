# qtcloud-media-provider

量潮媒体云 provider：**账号托管 / 发布 / 记录 / 历史文章**的瘦数据面服务（Go）。商业化架构里的收费层——CLI 与 studio 永远免费；provider 做多账号托管、批量发布、发布记录审计。

## 定位

- **不做排版**：html 由 CLI（Rust 排版引擎）与 studio（Dart 同一套规则）各自本地渲染后提交。单一事实源不因语言选择分叉——Go 里不出现第三份排版实现
- **持久化两界**：provider 私有数据（账号、发布记录、第三方平台运行态）只经 `internal/store`——本地 `file` 驱动落 `data/`（gitignore），生产 `oss` 驱动落桶 `qtcloud-media-provider`（凭证缺了启动失败，不静默降级）；与 CLI 共用的草稿接力 meta 留 XDG，服务挂了用户资产不受影响
- **账号两条路**：手动录入 `app_id + app_secret`，或第三方平台扫码授权（只存刷新令牌，AppSecret 从不进入本服务）
- **默认本机**：监听 `127.0.0.1:8787`，无鉴权层（自用阶段）；对外暴露前必须加鉴权——那是部署到公网时的事

## 接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/healthz` | 状态、版本、store 驱动、账号表是否加密、第三方平台是否就绪 |
| POST | `/publish` | `{account, html, title, digest?, author?, source_url?, thumb_media_id?/thumb_data_b64?/thumb_url?, draft?}` → `{media_id, action}`；带 `draft` 走接力（有 media_id 时更新同一篇） |
| GET | `/accounts` | 账号名列表（不回显密钥） |
| PUT | `/accounts/{name}` | `{app_id, app_secret}` 手动录入，或 `{app_id, refresh_token}` 托管录入 |
| GET | `/records` | 发布记录（store：`data/records.jsonl` / OSS 同名对象） |
| GET | `/articles`、`GET /articles/{id}` | 历史文章（draft 草稿箱 / publish 已发布） |
| GET | `/oauth/authorize/{name}` | 302 到微信授权页，公众号管理员扫码授权（需配第三方平台） |
| GET | `/oauth/callback/{name}` | 授权回调：授权码换刷新令牌并落库 |
| POST | `/component/event` | 第三方平台授权事件接收 URL（ticket 与授权变更推送） |
| POST | `/component/message` | 公众号消息与事件接收 URL（本服务暂不处理用户消息，直接回 success） |

微信公众号相关路由（`/publish`、`/articles*`、`/oauth/*`）由 feature flag 控制：默认关闭，`QTCLOUD_MEDIA_FEATURE_WECHAT=on` 才启用；关着时返回 503 `feature_disabled`，账号存取与发布记录照常。

错误一律 `{"error":{"code","message"}}`：4xx 请求问题、5xx 服务端或存储问题。字段与状态码逐篇见 `docs/api-references/`。

## 目录结构

```text
src/provider/
├── cmd/qtcloud-media-provider/main.go   装配：配置 → 日志 → state → 路由 → 监听
├── internal/
│   ├── api/          路由、处理函数、账号与记录读写、草稿接力 meta
│   ├── config/       三段式配置（默认值 → CONFIG_PATH JSON → 环境变量）
│   ├── store/        持久化唯一入口：file / oss 两个驱动
│   ├── secret/       账号表信封加密（AES-256-GCM，enc:v1 格式）
│   ├── wechat/       微信接口客户端（令牌、封面、草稿箱、发布能力）
│   └── component/    第三方平台（服务商）扫码授权托管
├── docs/             user-guide、api-references（一资源一篇）、dev-guide
├── Dockerfile        多阶段构建（golang:1.26-alpine）
└── CHANGELOG.md      一节对一个 provider/v* 标签
```

## 启动

```bash
go run ./cmd/qtcloud-media-provider                     # file 驱动，数据落 data/（gitignore）
QTCLOUD_MEDIA_SECRET_KEY=$(openssl rand -hex 32) \
  go run ./cmd/qtcloud-media-provider                   # 账号表信封加密（推荐）
QTCLOUD_MEDIA_STORE_DRIVER=oss go run ./cmd/qtcloud-media-provider   # 生产同款（需 QTCLOUD_OSS_* 凭证，缺了启动失败）
```

配置三段式，变量表与驱动选择见 `docs/user-guide.md`；常用变量：`QTCLOUD_MEDIA_ADDR`（缺省 `127.0.0.1:8787`）、`QTCLOUD_MEDIA_STORE_DRIVER`、`QTCLOUD_MEDIA_STORE_PATH`、`QTCLOUD_MEDIA_LOG_FORMAT`、`QTCLOUD_MEDIA_SECRET_KEY`（账号表加密，64 位 hex，空 = 不加密）。

## 验证

```bash
gofmt -l ./cmd ./internal      # 应为空
go vet ./... && go test ./...  # 门禁三件套
curl -s localhost:8787/healthz  # version / store / accounts_encrypted
curl -s localhost:8787/accounts
curl -s localhost:8787/records
```

## 现状（自用阶段）

- 已用真实公众号端到端首验（Rust 版本时期）：推入草稿箱 → 二次 publish 走 draft/update 更新同一篇 → 发布记录落 store；Go 重写后行为对齐，待真实公众号复验
- 部署链已就绪：Dockerfile、数据桶与 FC 的 terraform、流水线（质量门禁 → 镜像推 ACR → terraform 部署）；ACR 仓 `quanttide/qtcloud-media-provider` 与 FC 开通属前置资源，待手工备齐
- 第三方平台扫码授权已实现（ticket 接收、授权链接、授权码换令牌、令牌刷新与轮换写回），落地前提是微信开放平台侧的第三方平台账号与四项配置
- 未做（商业化部署时补）：鉴权、多租户、收款
