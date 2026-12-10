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

- 账号表信封加密：AES-256-GCM，密钥走 `QTCLOUD_MEDIA_SECRET_KEY`（64 位 hex），store 落 `enc:v1:` 密文——盘/备份/桶对象单独失守拿不到 AppSecret；无 key 保持明文并警告（兼容旧存储），配 key 后启动即把残留明文就地转密文，密文无 key 或 key 不对拒绝启动；`/health` 新增 `accounts_encrypted`、启动日志新增 `secrets` 字段可核验；方案说明见 `docs/dev-guide/secret.md`

## [0.1.0] - 2026-10-31

### 新增

- provider MVP：四动词薄服务（render / publish / 账号 / 主题）+ 发布记录；复用 qtcloud-media-cli 排版与微信客户端（upload_thumb_bytes 新增）；草稿接力与 CLI 共用 XDG drafts/meta；默认监听 127.0.0.1:8787，账号文件 chmod 600；6 个测试（账号/主题/记录/render 端点/路径穿越拒绝）；真实公众号端到端首验通过（推入→更新同一篇）
