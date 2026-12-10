# Changelog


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
## [Unreleased]

### 新增

- 持久化抽象 `store`：`file`（本地 `data/`，gitignore，600 权限）与 `oss`（桶 `qtcloud-media-provider`，凭证缺了启动失败、不静默降级）两个驱动同一轮落地；账号与发布记录只经 store，XDG 旧正本首次读取自动一次性迁入，读失败报错不伪装成 0 条
- 三段式配置（默认值 → `CONFIG_PATH` JSON → 环境变量），前缀 `QTCLOUD_MEDIA_*`、凭证 `QTCLOUD_OSS_*`，未知驱动/格式拒绝启动
- 部署链：Dockerfile 多阶段镜像、terraform 数据桶与 FC 函数（provider-bucket.tf / provider-fc.tf）、流水线质量门禁（fmt + clippy -D warnings + test）→ 版本校验 → 镜像推 ACR → terraform 部署
- 特殊文件：CONTRIBUTING（数据纪律四条：必须用 OSS、禁 `tmp/`、禁 profile 等仓作事实源、`data/` 不入库）、AGENTS（关键文件与工作纪律）、docs 三处（user-guide、api-references 六篇、dev-guide）
- `/health` 返回 `version` 与 store 驱动；结构化日志 tracing（text / json 可选，容器里 json）

### 变更

- 错误响应统一 `{"error":{"code","message"}}`，4xx/5xx 分开：校验失败 400、资源缺失 404、服务端与存储 500
- 监听地址环境变量 `QTCP_PROVIDER_LISTEN` 改名 `QTCLOUD_MEDIA_ADDR`（前缀对齐命名表），默认值仍 `127.0.0.1:8787`
- 优雅关闭：SIGINT/SIGTERM 后排空在途请求，10 秒上限强制退出
- 本地持久化目录改各 scope 的 `data/`（仓库根 `.gitignore` 过滤 `data/`），XDG 只留与 CLI 共用的正本（草稿、主题）
- base64 封面按魔数字节嗅探类型（png/jpg/gif/webp），不再假定 png
- 新增 GET /articles 与 GET /articles/{id}（历史文章，query：account、source=draft|publish；draft 缺省走草稿箱，publish 走发布能力）

## [0.1.0] - 2026-10-31

### 新增

- provider MVP：四动词薄服务（render / publish / 账号 / 主题）+ 发布记录；复用 qtcloud-media-cli 排版与微信客户端（upload_thumb_bytes 新增）；草稿接力与 CLI 共用 XDG drafts/meta；默认监听 127.0.0.1:8787，账号文件 chmod 600；6 个测试（账号/主题/记录/render 端点/路径穿越拒绝）；真实公众号端到端首验通过（推入→更新同一篇）
