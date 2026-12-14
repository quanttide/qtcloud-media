# Provider 使用指南

## 运行

```bash
cd src/provider
go run ./cmd/qtcloud-media-provider   # 默认监听 127.0.0.1:8787（自用阶段，无鉴权层）
go test ./...                         # 信封加密、配置三段式、第三方平台加解密与路由形状
```

对外暴露前必须先加鉴权——那是部署到公网时的事。

## 配置

三段式，逐段覆盖：默认值 → 可选 JSON 文件（`CONFIG_PATH`）→ 环境变量。任何一段不合法都直接启动失败，不带病跑。

| 环境变量 | 默认 | 说明 |
|----------|------|------|
| `QTCLOUD_MEDIA_ADDR` | `127.0.0.1:8787` | 监听地址；容器 / FC 里设 `0.0.0.0:8787` |
| `QTCLOUD_MEDIA_STORE_DRIVER` | `file` | 存储驱动：`file` / `oss`，未知值拒绝启动 |
| `QTCLOUD_MEDIA_STORE_PATH` | 按驱动解析 | `file` 为目录（缺省 `data`，相对进程工作目录）；`oss` 为桶名（缺省 `qtcloud-media-provider`） |
| `QTCLOUD_OSS_ENDPOINT` | `https://oss-cn-hangzhou.aliyuncs.com` | 对象存储端点 |
| `QTCLOUD_OSS_ACCESS_KEY_ID` | — | 对象存储凭证，`oss` 驱动下缺了启动即失败 |
| `QTCLOUD_OSS_ACCESS_KEY_SECRET` | — | 同上 |
| `QTCLOUD_MEDIA_LOG_FORMAT` | `text` | 日志格式：`text` / `json`（容器里用 `json`） |
| `QTCLOUD_MEDIA_SECRET_KEY` | —（不加密） | 账号表加密密钥：64 位 hex（`openssl rand -hex 32`）。配置则账号落盘为 `enc:v1:` 密文；密文在而 key 缺失/不对则拒绝启动 |
| `QTCLOUD_MEDIA_FEATURE_WECHAT` | 关 | 微信公众号功能开关：`on`/`1`/`true` 才启用；关着时 `/publish`、`/articles`、`/oauth/*` 一律 503 `feature_disabled`，账号存取不受影响 |
| `QTCLOUD_MEDIA_COMPONENT_APPID` | — | 第三方平台 appid；与下面四项**要么全配、要么全不配** |
| `QTCLOUD_MEDIA_COMPONENT_APPSECRET` | — | 第三方平台 appsecret |
| `QTCLOUD_MEDIA_COMPONENT_TOKEN` | — | 授权事件接收 URL 的消息校验 Token |
| `QTCLOUD_MEDIA_COMPONENT_AES_KEY` | — | 消息加解密 EncodingAESKey（固定 43 字符） |
| `QTCLOUD_MEDIA_AUTH_REDIRECT_URI` | — | 授权回调 URI 前缀，如 `https://media.example.com/oauth/callback`（域名须与「授权发起页域名」一致） |
| `QTCLOUD_MEDIA_STATE_DIR` | `~/.local/state/qtcloud-media` | 与 CLI 共用的本地正本目录（草稿接力 meta、旧账号迁移来源） |
| `QTCLOUD_MEDIA_DATA_DIR` | `~/.local/share/qtcloud-media` | 与 CLI 共用的数据目录 |
| `CONFIG_PATH` | — | JSON 配置文件，字段名与上表一致（小写下划线） |

## 功能开关

微信公众号相关能力默认**关闭**：`/publish`、`GET /articles`、`/articles/{id}`、`/oauth/authorize/{name}`、`/oauth/callback/{name}` 一律返回 503 `feature_disabled`。账号存取（`/accounts`）、发布记录（`/records`）、`/healthz` 不受影响，`/healthz` 的 `features.wechat` 报当前状态。

启用：

```bash
QTCLOUD_MEDIA_FEATURE_WECHAT=on go run ./cmd/qtcloud-media-provider
```

关着的时候第三方平台推送仍回 `success`（`/component/event` 不参与开关），避免微信侧重试堆积。

## 账号表加密

账号（AppSecret 与刷新令牌）默认明文落 store（`file` 600 权限 / `oss` 私有桶 + 桶级 SSE）。配 `QTCLOUD_MEDIA_SECRET_KEY` 后升级为信封加密：AES-256-GCM 写入 `enc:v1:<nonce>:<密文>`，读时解密，启动时把残留明文就地转密文（幂等）；`/healthz` 的 `accounts_encrypted` 与启动日志的 `secrets` 字段可核验状态。方案细则见仓库 `docs/dev-guide/secret.md`。

钥匙与锁必须分居：key 不写进与数据同盘的 `CONFIG_PATH` 文件、不进 git、**不走 terraform**（tfstate 会存明文）——本机放 shell 启动环境，FC 放控制台环境变量。边界要诚实：它防盘/备份/桶对象单独失守，防不了运行时服务被攻破（调微信接口时明文必须在内存里）；泄露后的补救永远是公众号后台轮换 AppSecret。

## 账号两条录入路径

手动录入（自己知道自己有 AppSecret 时才用它）：

```bash
qtcloud-media account set main --app-id wx... --app-secret ...
```

扫码授权（推荐：管理员点授权，AppSecret 不经过任何人）——先在微信开放平台把第三方平台配好，再：

```bash
qtcloud-media account authorize main      # 打印授权链接
# 浏览器打开 → 公众号管理员扫码确认 → 回跳 /oauth/callback/main 显示「授权成功」
```

授权成功后 provider 只存 `authorizer_refresh_token`（长期有效，解除授权才失效），每两小时用它换 `authorizer_access_token` 调接口；令牌被微信轮换时自动写回。第三方平台侧必须准备的东西（开放平台企业认证、平台型第三方平台、权限集 7 群发与通知 + 11 素材管理、授权事件接收 URL、白名单 IP）见 `docs/api-references/component.md`。

## 驱动怎么选

- **本地开发**：`file`。数据落各 scope 的 `data/`（已 gitignore，不入库），`accounts.json` 权限 600
- **生产（FC / 自托管）**：`oss`。桶 `qtcloud-media-provider`（私有），凭证注入缺了启动失败，**不静默降级到 `file`**——线上降级成本地临时盘是最坏的失败方式

首次读取时，XDG 里的旧正本（`~/.local/state/qtcloud-media/provider/` 下的 `records.jsonl` 与 `accounts/*.json`）会一次性迁入当前驱动，之后只认 store。

## 验证

```bash
curl -s localhost:8787/healthz
# {"status":"ok","service":"qtcloud-media-provider","version":"dev","store":"file","accounts_encrypted":true,...}

curl -s -X PUT localhost:8787/accounts/main \
  -H 'content-type: application/json' \
  -d '{"app_id":"wx...","app_secret":"..."}'
# 201 {"message":"账号「main」已保存（store 驱动：file）"}

curl -s localhost:8787/accounts          # ["main"]
curl -s localhost:8787/records           # 发布记录列表
```

错误一律是 `{"error":{"code","message"}}`，4xx 是请求问题、5xx 是服务端或存储问题。

## 停止

收到 `Ctrl-C` 或 `SIGTERM` 即停止监听；在途请求由 Go 的 `http.Server` 关闭流程处理。
