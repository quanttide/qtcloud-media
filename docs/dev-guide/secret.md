# 账号密钥加密方案

provider 托管公众号账号，`app_secret` 是全系统最敏感的一份数据。本文明账它在存储层怎么加密、密钥放哪、什么时候拒绝启动，以及这层加密防不了什么。

## 防什么，不防什么

这层加密防的是**介质单独失守**：本机磁盘被拆、备份被拷走、桶对象被单独拿到时，没有 `QTCLOUD_MEDIA_SECRET_KEY` 就读不出 `app_secret`。

它防不了两件事，如实记下：

- 运行中的服务被攻破——调微信接口时明文必须在内存里，任何应用层加密都一样；
- 密钥被打印进日志或终端——补救永远只有一条，见「泄露应对」。

## 方案：信封加密

账号表写入 store 前经 AES-256-GCM 加密，密文格式：

```text
enc:v1:<nonce_b64>:<ciphertext_b64>
```

`v1` 是格式版本，换算法时起 `v2` 并保留 `v1` 解密路径。AES-GCM 是认证加密：密钥不对或密文被改动，解密一律失败，不吐半真半假的明文。

读写按前缀分流：`enc:v1:` 开头走解密，其余按明文对象直读——旧存储不加任何处理即可读，配了密钥后由写入路径或启动封存转成密文。

实现位置：加解密与格式在 `src/provider/internal/secret/secret.go`，读写分流与启动封存在 `src/provider/internal/api/state.go` 的 `accountsRead`、`accountsSave`、`sealAccounts`。

## 密钥管理

密钥来自环境变量 `QTCLOUD_MEDIA_SECRET_KEY`，值为 64 位 hex，生成方式：

```bash
openssl rand -hex 32
```

分居原则：钥匙与锁不同居——密钥不进 git、不写进与数据同盘的文件、**不走 terraform**（tfstate 会存明文）。本机放 shell 启动环境，FC 放函数控制台的环境变量。三段式配置虽然也接受 `secret_key` 字段，但把密钥写进 `CONFIG_PATH` 文件等于与数据同盘，不要这么做。

格式在配置期校验：非空就必须是 64 位 hex，否则拒绝启动，不等到加密时才炸。

## 读写与启动行为

1. 写入：配了密钥一律落密文；没配则明文落盘并打警告——诚实降级，没钥匙时把数据锁起来只会把自己锁外面；
2. 读取：密文解密，明文直读；store 有密文而密钥缺失或不对，报错直说原因；
3. 启动封存：store 里还有明文且密钥在场，就地转密文（一次写，幂等）；store 里是密文而密钥缺失或不对，拒绝启动——带病不跑。

## 核验

`GET /healthz` 返回 `accounts_encrypted`（true 为密文存储），启动日志有 `secrets` 字段（`encrypted` / `plaintext`）。回归用 `go test ./...`（`internal/secret` 与 `internal/api`），覆盖加解密回环、篡改必失败、无钥拒启、错钥拒启、明文转密文与旧正本迁移加密。

## 部署配置

本机在启动命令前 `export QTCLOUD_MEDIA_SECRET_KEY=...`；FC 在函数配置的环境变量里设，不经过 terraform。OSS 桶已开桶级 SSE（托管密钥）作为介质层兜底，与本方案是两层，互不替代。

已知未完的一处：`QTCLOUD_OSS_*` 凭证目前经 terraform 注入函数环境变量，明文落 tfstate（`provider-bucket.tf` 注释已标），待换 FC 角色注入后消除——那是部署凭证，与账号表加密是两件事。

## 泄露应对

密钥防介质，防不住已经打印出去的值。任何 `app_secret` 出现在日志、终端或对话里，都当作已泄露处理：到公众号后台「设置与开发 → 基本配置」重置 AppSecret，再用 `qtcloud-media account set <账号名> --app-id ... --app-secret <新值>` 存回。重置前讨论加密方案没有意义，重置后日志里的旧值自然作废。
