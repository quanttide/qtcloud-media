# CONTRIBUTING

qtcloud-media 的贡献约定。数据纪律是硬约束，提交前对照；其余按需。

## 数据纪律

1. **必须用 OSS**：provider 的生产持久化只走对象存储驱动（`QTCLOUD_MEDIA_STORE_DRIVER=oss`，桶 `qtcloud-media-provider`，私有）；`file` 只给本地开发与测试。改数据 = 传对象，不发镜像版本
2. **禁止 `tmp/`**：store 路径、seed 落盘、日志一律不进 `tmp/`——FC 容器只有 `/tmp` 可写，写进去实例回收即清空，等于没有持久化
3. **禁止依赖 profile 等仓作为事实源**：事实只活在本仓与本仓的 OSS 桶；不写「事实源在 profile 仓」「改内容去别的仓改」这类约定，也不把其他仓的文件路径引进本仓文档
4. **`data/` 是本地开发目录**：各 scope（`src/provider/data/`、`src/cli/data/` 等）的 `data/` 只放 `file` 驱动落盘的本地数据与临时数据，已在 `.gitignore` 过滤，不入库

判据：同一份数据只活在一处——数据改了只动存储，代码改了才动镜像。

## 运行与测试

```bash
cd src/provider
go run ./cmd/qtcloud-media-provider   # 本地起服务（file 驱动，数据落 data/）
go test ./...                        # 信封加密、配置三段式、第三方平台加解密与路由形状

# 本地检查从严，三绿约等于 CI 绿
test -z "$(gofmt -l ./cmd ./internal)"
go vet ./...

cd ../cli && cargo test
```

## 发布规则

三条定死的规矩，任何组件的 tag 都按这个走：

1. **1.0 之前只升 patch**：版本号 `0.x.y` 里 `x` 不动，改动一律 `y+1`；只有**破坏性变更外部 API**（别人写的代码或调用方要跟着改才算）才考虑升 minor
2. **正式版本必须先由人类验证**：没有人工跑过、确认可用之前，只发预发布（`-alpha.N` / `-beta.N`），不出现无后缀的正式版本号
3. **预发布也要完整发布**：tag、CHANGELOG 小节、产物（GH Release 资产 / 镜像 / 包仓）齐备，不许只打 tag 或跳过产物

## 发布

版本号写在 `src/provider/CHANGELOG.md` 的 `## [x.y.z]` 小节（Go module 无版本字段；版本号不由 agent 决定），然后：

```bash
qtcloud-devops release publish -v provider/vX.Y.Z -y
```

打 `provider/v*` 标签后流水线依次执行：质量门禁（gofmt 无差异 + go vet + go test）→ 版本校验（CHANGELOG 有小节）→ 镜像推 ACR（版本经 `-X main.version` 注入）→ terraform 部署（数据桶 + FC）→ Linux 二进制挂 GH Release。
