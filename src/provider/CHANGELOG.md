# Changelog


## [0.1.1-alpha.3] - 2026-12-14

### 变更

- 健康检查路径统一为 `GET /healthz`（原 `/health`），并从 JWT 中间件豁免名单同步改名。

## [0.1.1-alpha.2] - 2026-12-10

### 变更

- **语言推翻重写**：provider 由 Rust/axum 改为 Go（标准库 `net/http`），与家族 provider 一致；目录变为 `cmd/qtcloud-media-provider` + `internal/{api,config,store,secret,wechat,component}`；构建门禁改 gofmt / go vet / go test，镜像改 `golang:1.26-alpine` 静态编译
- **接口变更（破坏性）**：`/publish` 不再接收 `markdown`，改收 `html`——排版归 CLI 与 studio 本地，Go 侧不写第三份排版引擎；收到 `markdown` 直接 400 `code=markdown_not_supported`（不静默降级）。相应删除 `/render` 与 `/themes` 路由（主题仍由 CLI / studio 共用 XDG 下的 TOML）
- 版本单一事实源改为 `CHANGELOG` 小节 + tag（Go module 无版本字段），二进制版本经 `-X main.version` 注入；`/health` 的 `version` 源码运行为 `dev`

### 新增

- 微信公众号功能开关 `QTCLOUD_MEDIA_FEATURE_WECHAT`（默认关）：关着时 `/publish`、`/articles`、`/articles/{id}`、`/oauth/*` 一律 503 `feature_disabled`，账号存取与发布记录不受影响；`/health` 新增 `features.wechat` 报状态；第三方平台推送仍回 `success` 避免微信侧重试堆积
- 账号表信封加密：AES-256-GCM，密钥走 `QTCLOUD_MEDIA_SECRET_KEY`（64 位 hex），store 落 `enc:v1:` 密文——盘/备份/桶对象单独失守拿不到 AppSecret；无 key 保持明文并警告（兼容旧存储），配 key 后启动即把残留明文就地转密文，密文无 key 或 key 不对拒绝启动；`/health` 新增 `accounts_encrypted`、启动日志新增 `secrets` 字段可核验；方案说明见 `docs/dev-guide/secret.md`
- 第三方平台（服务商）扫码授权托管：`GET /oauth/authorize/{name}` 跳授权页、`GET /oauth/callback/{name}` 授权码换刷新令牌落库、`POST /component/event` 收 `component_verify_ticket` 与授权变更推送（签名校验 + AES-256-CBC 解密）；账号只存 `authorizer_refresh_token`，每 2h 换 `authorizer_access_token` 并缓存，刷新令牌被轮换时自动写回；`/health` 的 `component.configured` / `component.ticket` 可核验；前提与权限集（7 群发与通知 + 11 素材管理）见 `docs/api-references/component.md`
- 账号录入两条路：`PUT /accounts/{name}` 接受 `app_secret`（手动）或 `refresh_token`（托管），两者都没给报 400
- CLI 新增 `qtcloud-media account authorize <名>`（打印授权链接）；`article push --remote` 改为本机渲染后提交 html；studio「推到公众号」同样改提 html

## [0.1.1-alpha.1] - 2026-12-10

**Added**
- 新增 provider 初始化对齐方案，涵盖 store 双驱动、三段式配置、JSON 错误处理与优雅关闭、部署链，以及特殊文件与 data/ 目录过滤

**Changed**
- 统一 CI Release 标题为 tag 名，与 studio、cli 命名规范对齐
- 使用 dart format 格式化 studio 相关文件，并通过格式检查门禁
- 刷新 provider 的 Cargo.lock 锁文件

**Fixed**
- 修复 release-cli 产物名重复携带 `qtcloud-media-` 前缀的问题
- 补全 release-cli 的 GitHub Release 步骤，挂载三平台二进制产物，解决历史版本缺失 Release 的问题

## [0.1.0] - 2026-10-31

### 新增

- provider MVP：四动词薄服务（render / publish / 账号 / 主题）+ 发布记录；复用 qtcloud-media-cli 排版与微信客户端（upload_thumb_bytes 新增）；草稿接力与 CLI 共用 XDG drafts/meta；默认监听 127.0.0.1:8787，账号文件 chmod 600；6 个测试（账号/主题/记录/render 端点/路径穿越拒绝）；真实公众号端到端首验通过（推入→更新同一篇）
