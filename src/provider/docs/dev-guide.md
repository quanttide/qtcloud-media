# 开发指南

## 目录落位

```text
src/provider/
├── src/
│   ├── main.rs          装配顺序：配置 → 日志 → store → 路由 → 监听 → 优雅关闭
│   ├── lib.rs           路由、处理函数、错误适配、账号与记录读写
│   ├── config.rs        三段式配置（默认值 → CONFIG_PATH JSON → 环境变量）
│   ├── store.rs         持久化唯一入口：Store + Config{Driver,Path,Key} + file/oss 驱动
│   └── version.rs       版本单一事实源（取自 Cargo.toml）
├── docs/                user-guide / api-references / dev-guide
├── Dockerfile           多阶段构建（上下文是仓库根，路径依赖 ../cli）
├── Cargo.toml           版本号在这里改，发版时同步 CHANGELOG
└── CHANGELOG.md         一节对一个 provider/v* 标签
```

## 持久化两界（先分清再动手）

| 界 | 数据 | 去处 |
|----|------|------|
| provider 私有 | 账号、发布记录 | 只经 `store`：`file` 给本地开发（`data/`，gitignore），`oss` 给生产 |
| 与 CLI 共用 | 草稿接力 meta、主题 | 留 XDG 目录（`~/.local/share/qtcloud-media`、`~/.local/state/.../drafts`）——CLI 直接读写同一份，挪走就断了接力 |

判据：CLI 要直接读的不动；只有 provider 自己写、自己读的才进 store。

## 加一个资源

1. `lib.rs` 的 `router` 加路由，处理函数返回 `Result<_, ApiError>`——校验错 `bad_request`、资源缺失 `not_found`、其余 `internal`，不要自己拼响应体
2. 新数据集：`store.rs` 定对象键常量，在 `AppState::build` 里 `Store::new(base.with_key(...))`，读写走 `records_read/save` 同款的「load → 改 → save」，外面套 `lock`
3. `docs/api-references/` 补一篇：路由、字段、状态码
4. 补测试：路由断言 + store 驱动行为（file 往返、oss 打本地假服务）

## 服务边界

- 上游只有微信公众号 API（经 `qtcloud-media-cli` 的 `wechat` 模块）；不依赖其他云服务
- 排版引擎与微信客户端复用 `qtcloud-media-cli`，不在本 crate 重写第三份实现
- 密钥只经环境变量注入，不写进代码、文档或提交历史

## 发布链

```bash
qtcloud-devops release publish -v provider/vX.Y.Z -y
```

打 `provider/v*` 标签后流水线依次：质量门禁（fmt + clippy -D warnings + test）→ 版本校验（Cargo.toml 与 CHANGELOG 同号）→ 构建镜像推 ACR → terraform 部署（数据桶 + FC 函数）→ Linux 二进制挂 GH Release。镜像仓、状态桶是前置资源，流水线只推不建。

版本号只活在 `Cargo.toml`（`version.rs` 编译期取值），CI 校验它与标签、CHANGELOG 三者一致，不一致直接失败。
