# AGENTS

面向在本仓工作的编码 agent 的指令。动手前先读「关键文件」一节。

## 仓库是什么

量潮媒体云：`src/provider`（数据面服务，Rust/axum——render / publish / 账号 / 主题四动词薄服务）、`src/cli`（Rust——排版引擎与微信客户端，provider 直接复用同一份实现）、`src/studio`（Flutter 工作台）、`docs/`（工作台设计说明）、`manifests/`（terraform：studio 站、CDN、provider 数据桶与 FC 函数）、`examples/`（rednote 图集生成器）。

## 关键文件（按优先级阅读）

| 文件 | 作用 | 何时必读 |
|------|------|----------|
| `CONTRIBUTING.md` | 数据纪律四条（必须用 OSS、禁 `tmp/`、禁 profile 等仓作事实源、`data/` 不入库）、运行测试与发布命令 | 每次提交前 |
| `README.md` | 仓库结构与导航 | 每次工作前 |
| `src/provider/README.md` | provider 路由表、目录结构、启动与验证 | 改 provider 前 |
| `src/provider/docs/` | user-guide（怎么起、怎么配）、api-references（一资源一篇）、dev-guide（目录落位、加资源、服务边界） | 改 provider 前 |
| `src/provider/CHANGELOG.md` | 发版记录，一节对一个 `provider/v*` 标签 | 改动或发版时 |

## 工作纪律

- 构建与测试：`cd src/provider && go build ./... && go test ./...`；本地检查从严——`gofmt -l ./cmd ./internal` 无输出、`go vet ./...` 干净、`go test ./...` 全绿，三绿约等于 CI 绿
- provider 不做排版：html 由 CLI（Rust 引擎）与 studio（Dart 同规则）本地渲染后提交，Go 侧不写第三份排版实现
- 持久化只经 `src/provider/internal/store`（file / oss 两驱动）；与 CLI 共用的草稿接力 meta 留 XDG，不进 store——两界划分见 CONTRIBUTING 数据纪律与 `src/provider/docs/dev-guide.md`
- 密钥只经环境变量注入（`QTCLOUD_OSS_*`、`QTCLOUD_MEDIA_*`），不写进代码、文档或提交历史
- 发布走 `qtcloud-devops release publish -v provider/vX.Y.Z -y`，不手动打标签；workflow 不得手动触发
- 各 scope 的 `data/` 是本地开发目录，已被 `.gitignore` 过滤，不提交

## 提交纪律

- Conventional Commits 中文描述（如 `feat(provider): 账号与发布记录经 store 持久化`）
- 代码改动同步 `src/provider/CHANGELOG.md`，未发版的进 `[Unreleased]`
- 本仓独立提交与推送；父仓库（quanttide-media）随后更新子模块指针
