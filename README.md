# 量潮媒体云

新媒体内容的排版引擎与发布通道：内容进、成品出、样式零手调。

## 结构

| 路径 | 说明 |
|------|------|
| `src/cli` | 命令行工具（Rust）：Markdown → 公众号排版 → 草稿箱直出 |
| `src/provider` | 数据面服务（Go）：账号托管（含扫码授权）/ 发布 / 记录 / 历史文章，持久化经 store（file 本地 / oss 生产）；排版在 CLI 与 studio 本地做 |
| `src/studio` | 工作台（Flutter），初始化骨架 |
| `docs/dev-guide` | 工作台交互设计说明（归属原则、工具带规矩） |
| `examples/rednote` | 小红书图集生成器（模板 → HTML → PNG） |

## 许可

[Apache 2.0](LICENSE)
