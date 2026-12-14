# component（第三方平台扫码授权）

公众号管理员在手机端点授权，AppSecret 不经过本服务。本服务只保存刷新令牌。

官方文档：`developers.weixin.qq.com/doc/oplatform` 第三方平台（授权流程技术说明、消息加解密、authorizer_access_token 生成说明、公众号权限集说明）。

## 落地前提（微信开放平台侧，属手工准备）

| 项 | 要求 |
|---|---|
| 开放平台账号 | 企业主体完成开发者资质认证（300 元认证费）；一个认证账号可建 5 个平台型第三方平台 |
| 第三方平台账号 | 平台型；填写官网、图标，提交审核（审核本身不收费） |
| 权限集 | 草稿箱接口属 **11 素材管理**，发布接口属 **7 群发与通知**；两项都要申请 |
| 开发资料 | 授权发起页域名、授权事件接收 URL（填本服务 `/component/event`）、消息与事件接收 URL（填 `/component/message`）、白名单 IP（本服务出网 IP） |
| 测试期 | 未全网发布时，只有「授权测试公众号列表」里的公众号能授权；把自用公众号加进去即可 |
| 全网发布 | 面向所有公众号提供服务前需申请全网发布并通过接入检测 |

## 本服务的路由

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/oauth/authorize/{name}` | 302 到微信授权页（PC 版，`auth_type=1` 只列公众号） |
| GET | `/oauth/callback/{name}` | 授权回调：`auth_code` 换刷新令牌，按 `{name}` 落库，返回一张成功页 |
| POST | `/component/event` | 授权事件接收 URL：收 `component_verify_ticket`（每 10 分钟）与授权变更推送 |
| POST | `/component/message` | 公众号消息与事件接收 URL：暂不处理用户消息，直接回 `success` |

授权事件与消息事件都必须回字符串 `success`（官方要求），本服务按此实现。

## 配置

五项环境变量要么全配、要么全不配；配一半拒绝启动。变量见 [user-guide](../user-guide.md)。

## 状态与错误

- `/healthz` 的 `component.configured` 表示五项配置是否齐；`component.ticket` 表示是否已收到过 ticket
- 未收到 ticket 时调授权入口会报 500：`尚未收到 component_verify_ticket`——第三方平台审核通过后微信才开始每 10 分钟推送，本地要在公网可达的地址上等它
- 账号缺 `app_secret` 也没有 `refresh_token`，或托管账号但本服务未配第三方平台 → 500，错误信息会点明缺哪一项

## 令牌链路

1. ticket → `component_access_token`（2h，内存缓存，过期前 5 分钟刷新）
2. `component_access_token` → `pre_auth_code`（30min）→ 授权链接
3. 授权码 → `authorizer_refresh_token`（长期有效）+ `authorizer_access_token`（2h）
4. `authorizer_access_token` 按 appid 缓存，过期前 5 分钟用刷新令牌换新；微信轮换刷新令牌时自动写回账号表（仍走信封加密）
5. 管理员取消授权 → 清空该账号的刷新令牌并记时间，账号记录保留，便于重新授权
