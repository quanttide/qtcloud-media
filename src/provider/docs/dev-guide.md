# 开发指南

## 目录落位

```text
src/provider/
├── cmd/qtcloud-media-provider/main.go   装配顺序：配置 → 日志 → state → 路由 → 监听
├── internal/
│   ├── api/           路由、处理函数、错误适配、账号与记录读写、草稿接力 meta
│   ├── config/        三段式配置（默认值 → CONFIG_PATH JSON → 环境变量）
│   ├── store/         持久化唯一入口：Store 接口 + file / oss 驱动
│   ├── secret/        账号表信封加密（AES-256-GCM，enc:v1 格式）
│   ├── wechat/        微信接口客户端（令牌、封面、草稿箱、发布能力）
│   └── component/     第三方平台（服务商）扫码授权托管
├── docs/              user-guide / api-references / dev-guide
├── Dockerfile         多阶段构建（golang:1.26-alpine，产物静态二进制）
└── CHANGELOG.md       一节对一个 provider/v* 标签
```

## 持久化两界（先分清再动手）

| 界 | 数据 | 去处 |
|----|------|------|
| provider 私有 | 账号、发布记录、第三方平台运行态 | 只经 `internal/store`：`file` 给本地开发（`data/`，gitignore），`oss` 给生产 |
| 与 CLI 共用 | 草稿接力 meta | 留 XDG 目录（`~/.local/state/qtcloud-media/drafts/`）——CLI 直接读写同一份，挪走就断了接力 |

判据：CLI 要直接读的不动；只有 provider 自己写、自己读的才进 store。

## 服务边界

- 上游只有微信公众号 API（`internal/wechat` 与 `internal/component`）；不依赖其他云服务
- **不做排版**：html 来自 CLI / studio 本地渲染。新增排版相关需求时先问「这份规则该活在 CLI 还是 studio」，不要在 provider 再写一份
- 密钥只经环境变量注入，不写进代码、文档或提交历史

## 加一个资源

1. `internal/api/router.go` 加路由，处理函数返回 `error`（`*api.Error`）——校验错 `BadRequest`、资源缺失 `NotFound`、其余 `Internal`，不要自己拼响应体
2. 新数据集：`internal/api/state.go` 定对象键常量，读写走 `Load → 改 → Save` 同款，外面套 `s.mu`
3. `docs/api-references/` 补一篇：路由、字段、状态码
4. 补测试：路由断言 + store 驱动行为（file 往返、密文落盘不带明文）

## 发版

```bash
qtcloud-devops release publish -v provider/vX.Y.Z -y
```

打 `provider/v*` 标签后流水线依次：质量门禁（gofmt 无差异 + go vet + go test）→ 版本校验（CHANGELOG 有小节）→ 构建镜像推 ACR（版本经 `-X main.version` 注入）→ terraform 部署（数据桶 + FC 函数）→ Linux 二进制挂 GH Release。镜像仓、状态桶是前置资源，流水线只推不建。

版本号只活在 `CHANGELOG.md` 与 tag（Go module 不带版本号字段）；`/healthz` 的 `version` 由构建期注入，源码跑出来是 `dev`。
