# 媒体云工作台（studio）交互设计说明

工作台界面只回答一个问题：**每个动作归哪一栏**。本文记录定稿的设计逻辑，新增界面前先读它。

## 三栏骨架

```
导航栏 → 草稿清单（列表面板）→ 详情区（工具带 + 编辑器 + 预览）
```

- **无顶栏**：没有横跨全窗的标题栏，应用名与操作都在侧边；详情区通高直达窗口底
- **等高**：草稿清单与导航栏等高通栏
- **设置沉底**：设置入口在导航栏底部、与内容分区（文章/图文/视频）拉开间距——设置不是内容分区

## 归属原则：动作作用于谁，就住哪一栏

| 栏 | 作用域 | 动作 |
|------|------|------|
| 导航栏 | 应用 | 分区切换、设置 |
| 草稿清单 | 集合（这一批草稿） | ＋存为新草稿、保存当前草稿、点项打开 |
| 详情工具带 | 详情（当前这篇） | 复制到公众号、推到公众号；未来的主题切换、字号、导出等编辑工具 |

判断一个新按钮放哪：问它动的是谁。动「当前这篇」的进工具带，动「整份草稿集合」的进清单，动「应用」的进导航栏。清单底部不放交付按钮——交付不是集合动作。

## 详情工具带的规矩

工具带是**工具带，不是标题栏**，守住两条：

1. **安静**：背景比详情区浅一档，按钮次要样式起步，不抢编辑器的视觉焦点
2. **主行动唯一**：只有「复制到公众号」是主按钮；配好服务端后才出现「推到公众号」（次要样式），没配连接就不给第二个按钮
3. **靠右**：按钮放工具带右端——写作流程从左侧编辑、经预览，交付是流程的终点，与成品（预览）同侧

## 标题规则

「一级标题」是公众号文章的标题，不是正文。唯一判据，编辑/预览/推送三处同源：

1. YAML front matter 的 `title:` 优先于正文 `#`
2. 无 YAML 标题且正文恰好一个 H1 → 该 H1 是标题，不进正文
3. 多个 H1 → 都不是标题，都留正文

配套行为：front matter 本身是配置永远不进正文；预览把解析出的标题渲染在顶部；推送用标题做 title 参数，没标题拦下提示先定标题；「存为新草稿」默认拿标题当草稿名。

已统一：CLI（`render.rs` 的 `split_title`）与 studio（`md.dart` 的 `parseArticle`）是同一条判据；provider 不做排版，只收已渲染的 html，排版口径只在 CLI 与 studio 两处且规则同源。CLI `article push --title` 可缺省（按规则从正文解析，解析不出才报错）。

## 命令结构（CLI）

管理单位 × 动作：单位是名词，动作是动词，格式与平台是动作的参数——**导出某种格式，或连接某个具体平台**。

- `article`（文章）：`render`（导出 html）、`push --platform wechat`（连接平台，原 publish）、`pull list|get`（从平台取回，原 history）、`draft list|new|show|delete`（工作区）
- `note`（图文）：`export`（导出 png 图集，原 rednote）
- `config`：`set account|provider`、`show`——连接配一次各命令共用（优先级：flag > 环境变量 > 配置文件）
- 账号托管在 provider 侧，`app_secret` 落盘前经信封加密，方案见 [secret.md](./secret.md)
- `skills`：技能管理
- 平台轴目前只接 wechat，格式轴只接 html/png——轴已留好，未来平台（如 xiaohongshu）与新格式在对应动词下扩展

## 历史文章

CLI `article pull`（原 history），经 provider 取公众号文章：

- `qtcloud-media article pull list`：列出文章（时间、标题、id）——账号先 `config set account <名>` 配一次，不再每次带 `--account`
- `qtcloud-media article pull get <id> -o xx.md`：取回一篇转成 Markdown，标题写入 YAML front matter——改完直接 push，标题规则第 1 条天然生效
- 双通道：`--source draft`（缺省）走草稿箱——发布过的文章正本都留在草稿箱；`--source publish` 走发布能力（freepublish），需账号有该权限，未授权报 48001
- provider 侧：GET /articles、GET /articles/{id}（query：account、source）
- 注意：取回的文中图片仍是原文链接，重新发布前需重传（`pull get` 会提示）

## 小红书图集

文章的图集出口，与公众号推送同源（同一份 Markdown）：

- **CLI 单源**：`qtcloud-media note export <文件|草稿名> [-o 目录]`（原 rednote）——确定性分页（无浏览器、无 LLM）：Markdown → 块 → 分页 → SVG → resvg 渲染 PNG；输出到正文旁 `<名称>-rednote/`
- **studio 只做入口**：详情工具带「生成小红书图集」按钮（需先保存草稿），内部调本机 CLI；生成逻辑不在 studio 重写第二份
- **版式**：1080×1440（3:4），左右边距 90，正文 34/行距 1.65，小节标题 46（品牌绿），封面＝品牌条+品牌名+大标题，页脚＝品牌+页码 N/M；字体用系统中文字体（WenQuanYi）
- **配图**：正文图片就近抓取嵌入（10s 超时），抓不到渲染占位块「配图见原文」
- 与 `examples/rednote` 的关系：那边是探索原型（LLM 结构化 + 浏览器截图），CLI 是产品形态，两条路同一目的地

## 预留分区

「图文」「视频」是占位分区：导航位置现在就定下，开发时直接往里填，不再动骨架。

## 档案

理想体验与跨应用复用的设计语言记在交互设计档案（quanttide-profile-of-interaction-design）：应用档案 `qtcloud-media-studio/index.md`、通用骨架 `quanttide/index.md`。本文记实现层的设计逻辑，两处不重复定义。
