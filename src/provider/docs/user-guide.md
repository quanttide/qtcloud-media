# Provider 使用指南

## 运行

```bash
cd src/provider
cargo run                    # 默认监听 127.0.0.1:8787（自用阶段，无鉴权层）
cargo test                   # 22 个测试：store 双驱动、配置三段式、路由与错误形状
```

对外暴露前必须先加鉴权——那是部署到公网时的事。

## 配置

三段式，逐段覆盖：默认值 → 可选 JSON 文件（`CONFIG_PATH`）→ 环境变量。任何一段不合法都直接启动失败，不带病跑。

| 环境变量 | 默认 | 说明 |
|----------|------|------|
| `QTCLOUD_MEDIA_ADDR` | `127.0.0.1:8787` | 监听地址；容器 / FC 里设 `0.0.0.0:8787` |
| `QTCLOUD_MEDIA_STORE_DRIVER` | `file` | 存储驱动：`file` / `oss`，未知值拒绝启动 |
| `QTCLOUD_MEDIA_STORE_PATH` | 按驱动解析 | `file` 为目录（缺省 `data`，相对进程工作目录）；`oss` 为桶名（缺省 `qtcloud-media-provider`） |
| `QTCLOUD_OSS_ENDPOINT` | `https://oss-cn-hangzhou.aliyuncs.com` | 对象存储端点 |
| `QTCLOUD_OSS_ACCESS_KEY_ID` | — | 对象存储凭证，`oss` 驱动下缺了启动即失败 |
| `QTCLOUD_OSS_ACCESS_KEY_SECRET` | — | 同上 |
| `QTCLOUD_MEDIA_LOG_FORMAT` | `text` | 日志格式：`text` / `json`（容器里用 `json`） |
| `CONFIG_PATH` | — | JSON 配置文件，字段名与上表一致（小写下划线） |

级别走 `RUST_LOG`，缺省 `info`。

## 驱动怎么选

- **本地开发**：`file`。数据落各 scope 的 `data/`（已 gitignore，不入库），`accounts.json` 权限 600
- **生产（FC / 自托管）**：`oss`。桶 `qtcloud-media-provider`（私有），凭证注入缺了启动失败，**不静默降级到 `file`**——线上降级成本地临时盘是最坏的失败方式

首次读取时，XDG 里的旧正本（`~/.local/state/qtcloud-media/provider/` 下的 `records.jsonl` 与 `accounts/*.json`）会一次性迁入当前驱动，之后只认 store。

## 验证

```bash
curl -s localhost:8787/health
# {"status":"ok","service":"qtcloud-media-provider","version":"0.1.0","store":"file",...}

curl -s -X PUT localhost:8787/accounts/main \
  -H 'content-type: application/json' \
  -d '{"app_id":"wx...","app_secret":"..."}'
# 201 账号「main」已保存（store 驱动：file）

curl -s localhost:8787/accounts          # ["main"]
curl -s localhost:8787/records           # 发布记录列表
```

错误一律是 `{"error":{"code","message"}}`，4xx 是请求问题、5xx 是服务端或存储问题。

## 优雅关闭

收到 `Ctrl-C` 或 `SIGTERM` 后停止接新连接、等在途请求跑完再退出（10 秒内）。
