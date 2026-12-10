# qtcloud-media-provider

量潮媒体云 provider：**render / publish / 账号 / 主题**四动词薄服务。商业化架构里的收费层——CLI 与 studio 永远免费；provider 做多账号托管、批量发布、发布记录审计。

## 定位

- **持久化两界**：provider 私有数据（账号、发布记录）只经 `store`——本地 `file` 驱动落 `data/`（gitignore），生产 `oss` 驱动落桶 `qtcloud-media-provider`（凭证缺了启动失败，不静默降级）；与 CLI 共用的草稿接力 meta、主题留 XDG，服务挂了用户资产不受影响
- **复用单源**：直接依赖 `qtcloud-media-cli`，排版引擎与微信客户端与 CLI 同一份实现（家族 provider 为 Go；此处不重写第三份排版实现，单源优先于语言惯例）
- **默认本机**：监听 `127.0.0.1:8787`，无鉴权层（自用阶段）；对外暴露前必须加鉴权——那是部署到公网时的事

## 接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/health` | 状态、版本、store 驱动与 XDG 路径 |
| POST | `/render` | `{markdown, theme?}` → `{html}` |
| POST | `/publish` | `{account, markdown, title, digest?, author?, source_url?, thumb_media_id?/thumb_data_b64?/thumb_url?, theme?, draft?}` → `{media_id, action}`；带 `draft` 走接力（带 media_id 更新同一篇） |
| GET | `/accounts` | 账号名列表（不回显密钥） |
| PUT | `/accounts/{name}` | `{app_id, app_secret}`，落 store（file 驱动 600 权限） |
| GET | `/themes`、`GET/PUT /themes/{name}` | 主题 TOML，与 CLI 共用 XDG 目录 |
| GET | `/records` | 发布记录（store：`data/records.jsonl` / OSS 同名对象） |
| GET | `/articles`、`GET /articles/{id}` | 历史文章（draft 草稿箱 / publish 已发布） |

错误一律 `{"error":{"code","message"}}`：4xx 请求问题、5xx 服务端或存储问题。字段与状态码逐篇见 `docs/api-references/`。

## 目录结构

```text
src/provider/
├── src/
│   ├── main.rs       装配：配置 → 日志 → store → 路由 → 监听 → 优雅关闭
│   ├── lib.rs        路由、处理函数、错误适配、账号与记录读写
│   ├── config.rs     三段式配置（默认值 → CONFIG_PATH JSON → 环境变量）
│   ├── store.rs      持久化唯一入口：file / oss 两个驱动
│   └── version.rs    版本单一事实源（Cargo.toml）
├── docs/             user-guide、api-references（一资源一篇）、dev-guide
├── Dockerfile        多阶段构建（上下文是仓库根，路径依赖 ../cli）
├── Cargo.toml        版本号在这里改
└── CHANGELOG.md      一节对一个 provider/v* 标签
```

## 启动

```bash
cargo run                                     # file 驱动，数据落 data/（gitignore）
QTCLOUD_MEDIA_STORE_DRIVER=oss cargo run      # 生产同款（需 QTCLOUD_OSS_* 凭证，缺了启动失败）
```

配置三段式，变量表与驱动选择见 `docs/user-guide.md`；常用变量：`QTCLOUD_MEDIA_ADDR`（缺省 `127.0.0.1:8787`）、`QTCLOUD_MEDIA_STORE_DRIVER`、`QTCLOUD_MEDIA_STORE_PATH`、`QTCLOUD_MEDIA_LOG_FORMAT`、`QTCLOUD_MEDIA_SECRET_KEY`（账号表加密，64 位 hex，`openssl rand -hex 32` 生成，空 = 不加密）。

## 验证

```bash
cargo test                                    # store 双驱动、配置三段式、路由与错误形状
curl -s localhost:8787/health                 # version 与 store 驱动
curl -s localhost:8787/accounts               # 账号名列表
curl -s localhost:8787/records                # 发布记录
```

## 现状（自用阶段）

- 已用真实公众号端到端首验：推入草稿箱 → 二次 publish 走 draft/update 更新同一篇 → 发布记录落 store
- 部署链已就绪：Dockerfile、数据桶与 FC 的 terraform、流水线（质量门禁 → 镜像推 ACR → terraform 部署）；ACR 仓 `quanttide/qtcloud-media-provider` 与 FC 开通属前置资源，待手工备齐
- 未做（商业化部署时补）：鉴权、多租户、收款
