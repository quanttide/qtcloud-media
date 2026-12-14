package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quanttide/qtcloud-media-provider/internal/component"
	"github.com/quanttide/qtcloud-media-provider/internal/wechat"
)

// Version 由构建期注入（-X main.version=...），未注入时为 dev。
var Version = "dev"

// ── health ──────────────────────────────────────────────────

func (s *State) handleHealth(w http.ResponseWriter, _ *http.Request) {
	body := map[string]any{
		"status":             "ok",
		"service":            "qtcloud-media-provider",
		"version":            Version,
		"store":              s.Records.Driver(),
		"accounts_encrypted": s.Key != nil,
		"features": map[string]any{
			"wechat": s.Cfg.FeatureWechat,
		},
		"component": map[string]any{
			"configured": s.Comp != nil,
			"ticket":     s.ticket() != "",
		},
	}
	writeJSON(w, http.StatusOK, body)
}

// requireWechat 微信公众号功能开关闸门：关着时一律 503，不区分具体动作。
func (s *State) requireWechat() error {
	if s.Cfg.FeatureWechat {
		return nil
	}
	return &Error{
		Status:  http.StatusServiceUnavailable,
		Code:    "feature_disabled",
		Message: "微信公众号功能已关闭（需 QTCLOUD_MEDIA_FEATURE_WECHAT=on 才启用）；账号存取不受影响",
	}
}

// ── accounts ────────────────────────────────────────────────

func (s *State) handleListAccounts(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.accountsRead()
	if err != nil {
		writeError(w, err)
		return
	}
	names := make([]string, 0, len(accounts))
	for name := range accounts {
		names = append(names, name)
	}
	writeJSON(w, http.StatusOK, names)
}

func (s *State) handlePutAccount(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := checkName(name); err != nil {
		writeError(w, err)
		return
	}
	var account Account
	if err := json.NewDecoder(r.Body).Decode(&account); err != nil {
		writeError(w, BadRequest("invalid_json", err.Error()))
		return
	}
	if account.AppID == "" {
		writeError(w, BadRequest("missing_app_id", "缺 app_id"))
		return
	}
	if account.AppSecret == "" && account.RefreshToken == "" {
		writeError(w, BadRequest("missing_credential",
			"缺 app_secret（手动录入）或 refresh_token（第三方平台托管）"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.saveAccount(name, account); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"message": fmt.Sprintf("账号「%s」已保存（store 驱动：%s）", name, s.Accounts.Driver()),
	})
}

// ── publish ─────────────────────────────────────────────────

type publishReq struct {
	Account string `json:"account"`
	// HTML 已渲染正文：排版在 CLI / studio 本地完成，provider 不做排版
	HTML string `json:"html"`
	// Markdown 旧字段：收到即报错，提示改用 html（不给静默降级）
	Markdown     string `json:"markdown"`
	Title        string `json:"title"`
	Digest       string `json:"digest"`
	Author       string `json:"author"`
	SourceURL    string `json:"source_url"`
	ThumbMediaID string `json:"thumb_media_id"`
	ThumbDataB64 string `json:"thumb_data_b64"`
	ThumbURL     string `json:"thumb_url"`
	Draft        string `json:"draft"`
}

func (s *State) handlePublish(w http.ResponseWriter, r *http.Request) {
	if err := s.requireWechat(); err != nil {
		writeError(w, err)
		return
	}
	var req publishReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, BadRequest("invalid_json", err.Error()))
		return
	}
	if req.Markdown != "" && req.HTML == "" {
		writeError(w, BadRequest("markdown_not_supported",
			"provider 不再做排版：请先本地渲染（CLI `qtcloud-media render` / studio 预览），再以 html 字段提交"))
		return
	}
	if req.Account == "" || req.Title == "" || strings.TrimSpace(req.HTML) == "" {
		writeError(w, BadRequest("missing_field", "account / title / html 三项必填"))
		return
	}
	result, err := s.publish(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *State) publish(req publishReq) (map[string]string, error) {
	account, err := s.loadAccount(req.Account)
	if err != nil {
		return nil, err
	}
	client, err := s.wechatFor(account)
	if err != nil {
		return nil, err
	}

	// 封面：media_id 直用；base64 / URL 现场上传；草稿接力时沿用旧 meta
	thumbMediaID := req.ThumbMediaID
	switch {
	case thumbMediaID != "":
	case req.ThumbDataB64 != "":
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.ThumbDataB64))
		if err != nil {
			return nil, BadRequest("invalid_thumb_base64", "thumb_data_b64 解码失败："+err.Error())
		}
		ext, mime := sniffImage(data)
		thumbMediaID, err = client.UploadThumbBytes(data, "cover."+ext, mime)
		if err != nil {
			return nil, Internal(err.Error())
		}
	case req.ThumbURL != "":
		data, name, err := download(req.ThumbURL)
		if err != nil {
			return nil, Internal(err.Error())
		}
		thumbMediaID, err = client.UploadThumbBytes(data, name, mimeByName(name))
		if err != nil {
			return nil, Internal(err.Error())
		}
	case req.Draft != "":
		thumbMediaID = s.loadDraftMeta(req.Draft).Thumb
	default:
		return nil, BadRequest("missing_cover",
			"缺少封面：thumb_media_id / thumb_data_b64 / thumb_url 三选一")
	}

	existing := draftMeta{}
	if req.Draft != "" {
		existing = s.loadDraftMeta(req.Draft)
	}

	article := wechat.Article{
		Title:            req.Title,
		Author:           req.Author,
		Digest:           req.Digest,
		Content:          req.HTML,
		ContentSourceURL: req.SourceURL,
		ThumbMediaID:     thumbMediaID,
	}
	action := "已推入"
	mediaID := existing.MediaID
	if mediaID == "" {
		mediaID, err = client.AddDraft(article)
		if err != nil {
			return nil, Internal(err.Error())
		}
	} else {
		if err := client.UpdateDraft(mediaID, article); err != nil {
			return nil, Internal(err.Error())
		}
		action = "已更新"
	}

	if req.Draft != "" {
		if err := s.saveDraftMeta(req.Draft, draftMeta{
			Title:   req.Title,
			Digest:  req.Digest,
			Thumb:   thumbMediaID,
			Theme:   existing.Theme,
			MediaID: mediaID,
		}); err != nil {
			return nil, err
		}
	}
	if err := s.appendRecord(req.Account, req.Title, mediaID, action); err != nil {
		return nil, err
	}
	return map[string]string{"media_id": mediaID, "action": action}, nil
}

func (s *State) appendRecord(account, title, mediaID, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.recordsRead()
	if err != nil {
		return err
	}
	rows = append(rows, map[string]any{
		"ts":       time.Now().Unix(),
		"account":  account,
		"title":    title,
		"media_id": mediaID,
		"action":   action,
	})
	return s.recordsSave(rows)
}

func (s *State) handleListRecords(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.recordsRead()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// ── 历史文章 ────────────────────────────────────────────────

func (s *State) handleListArticles(w http.ResponseWriter, r *http.Request) {
	if err := s.requireWechat(); err != nil {
		writeError(w, err)
		return
	}
	q := r.URL.Query()
	account, err := s.loadAccount(q.Get("account"))
	if err != nil {
		writeError(w, err)
		return
	}
	client, err := s.wechatFor(account)
	if err != nil {
		writeError(w, err)
		return
	}
	offset := atoiOr(q.Get("offset"), 0)
	count := atoiOr(q.Get("count"), 10)
	var items []wechat.PubArticle
	var total int
	source := q.Get("source")
	if source == "publish" {
		items, total, err = client.FreePublishList(offset, count)
	} else {
		items, total, err = client.DraftList(offset, count)
	}
	if err != nil {
		writeError(w, Internal("拉取历史文章失败："+err.Error()))
		return
	}
	summaries := make([]map[string]any, 0, len(items))
	for _, it := range items {
		summaries = append(summaries, map[string]any{
			"article_id":   it.ArticleID,
			"title":        it.Title,
			"digest":       it.Digest,
			"publish_time": it.PublishTime,
			"url":          it.URL,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": summaries})
}

func (s *State) handleGetArticle(w http.ResponseWriter, r *http.Request) {
	if err := s.requireWechat(); err != nil {
		writeError(w, err)
		return
	}
	q := r.URL.Query()
	account, err := s.loadAccount(q.Get("account"))
	if err != nil {
		writeError(w, err)
		return
	}
	client, err := s.wechatFor(account)
	if err != nil {
		writeError(w, err)
		return
	}
	id := r.PathValue("id")
	var article *wechat.PubArticle
	if q.Get("source") == "publish" {
		article, err = client.FreePublishGet(id)
	} else {
		article, err = client.DraftGet(id)
	}
	if err != nil {
		writeError(w, Internal("拉取文章失败："+err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, article)
}

// ── 第三方平台：授权入口与回调 ──────────────────────────────

func (s *State) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := checkName(name); err != nil {
		writeError(w, err)
		return
	}
	if err := s.requireWechat(); err != nil {
		writeError(w, err)
		return
	}
	if s.Comp == nil {
		writeError(w, Internal("本服务未配置第三方平台（QTCLOUD_MEDIA_COMPONENT_*），只能用 account set 手动录入"))
		return
	}
	compToken, err := s.componentToken()
	if err != nil {
		writeError(w, Internal(err.Error()))
		return
	}
	preAuthCode, err := s.Comp.PreAuthCode(compToken)
	if err != nil {
		writeError(w, Internal(err.Error()))
		return
	}
	http.Redirect(w, r, s.Comp.AuthorizeURL(preAuthCode, name), http.StatusFound)
}

func (s *State) handleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	code := r.URL.Query().Get("auth_code")
	if err := s.requireWechat(); err != nil {
		writeError(w, err)
		return
	}
	if err := checkName(name); err != nil {
		writeError(w, err)
		return
	}
	if code == "" {
		writeError(w, BadRequest("missing_auth_code", "回调缺 auth_code（管理员取消授权？）"))
		return
	}
	if s.Comp == nil {
		writeError(w, Internal("本服务未配置第三方平台（QTCLOUD_MEDIA_COMPONENT_*）"))
		return
	}
	compToken, err := s.componentToken()
	if err != nil {
		writeError(w, Internal(err.Error()))
		return
	}
	info, err := s.Comp.QueryAuth(compToken, code)
	if err != nil {
		writeError(w, Internal("授权码换令牌失败："+err.Error()))
		return
	}
	if err := s.storeAuthorized(name, info); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<html lang="zh-CN"><meta charset="utf-8">
<title>授权成功</title>
<body style="font-family:system-ui;max-width:36em;margin:4em auto;line-height:1.7">
<h1 style="font-size:1.4em">授权成功</h1>
<p>账号「%s」已绑定公众号 %s，授权了 %d 个权限集。</p>
<p>本服务不再保存 AppSecret，只用刷新令牌换调用令牌。现在可以关闭本页，回到工作台继续。</p>
</body></html>`, name, info.AppID, len(info.FuncIDs))
}

// storeAuthorized 落库一个授权账号（refresh_token 随账号表信封加密）。
func (s *State) storeAuthorized(name string, info *component.AuthInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	account := Account{
		AppID:        info.AppID,
		RefreshToken: info.RefreshToken,
		AuthorizedAt: time.Now().Unix(),
	}
	return s.saveAccount(name, account)
}

// ── 第三方平台：推送接收 ────────────────────────────────────

func (s *State) handleComponentEvent(w http.ResponseWriter, r *http.Request) {
	if s.Comp == nil {
		_, _ = w.Write([]byte("success"))
		return
	}
	if r.Method == http.MethodGet {
		// 配置校验阶段可能带 echostr；无需解密，原样回显即可
		_, _ = w.Write([]byte(r.URL.Query().Get("echostr")))
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, Internal(err.Error()))
		return
	}
	q := r.URL.Query()
	event, err := s.Comp.ParsePush(q.Get("msg_signature"), q.Get("timestamp"), q.Get("nonce"), string(body))
	if err != nil {
		logWarn("第三方平台推送校验失败", "err", err)
		writeError(w, BadRequest("invalid_push", err.Error()))
		return
	}
	switch event.InfoType {
	case "component_verify_ticket":
		if err := s.saveTicket(event.VerifyTicket); err != nil {
			writeError(w, err)
			return
		}
		logInfo("收到 component_verify_ticket", "len", len(event.VerifyTicket))
	case "authorized", "updateauthorized":
		s.handleAuthorizedPush(event)
	case "unauthorized":
		logInfo("公众号取消授权", "appid", event.AuthorizerAppID)
		s.markUnauthorized(event.AuthorizerAppID)
	}
	// 官方要求：收到即回字符串 success
	_, _ = w.Write([]byte("success"))
}

// handleAuthorizedPush 推送里带授权码：换令牌并按 appid 找已有账号名落库。
func (s *State) handleAuthorizedPush(event *component.Event) {
	if event.AuthorizationCode == "" {
		logWarn("授权推送缺 authorization_code", "appid", event.AuthorizerAppID)
		return
	}
	compToken, err := s.componentToken()
	if err != nil {
		logWarn("换令牌失败：component_access_token 不可用", "err", err)
		return
	}
	info, err := s.Comp.QueryAuth(compToken, event.AuthorizationCode)
	if err != nil {
		logWarn("授权码换令牌失败", "appid", event.AuthorizerAppID, "err", err)
		return
	}
	name := s.nameByAppID(info.AppID)
	if err := s.storeAuthorized(name, info); err != nil {
		logWarn("授权账号落库失败", "name", name, "err", err)
		return
	}
	logInfo("公众号授权落库", "name", name, "appid", info.AppID, "funcs", len(info.FuncIDs))
}

// nameByAppID 已有账号用原名更新；新账号以 appid 为名（可在设置页改名）。
func (s *State) nameByAppID(appID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if accounts, err := s.accountsRead(); err == nil {
		for name, account := range accounts {
			if account.AppID == appID {
				return name
			}
		}
	}
	return appID
}

// markUnauthorized 取消授权：清掉刷新令牌并标记时间（账号留在表里，便于重新授权）。
func (s *State) markUnauthorized(appID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.accountsRead()
	if err != nil {
		return
	}
	for name, account := range accounts {
		if account.AppID == appID {
			account.RefreshToken = ""
			account.AuthorizedAt = 0
			accounts[name] = account
			if err := s.accountsSave(accounts); err != nil {
				logWarn("清刷新令牌失败", "name", name, "err", err)
			}
			return
		}
	}
}

// handleComponentMessage 公众号消息与事件接收 URL：本服务不处理用户消息。
func (s *State) handleComponentMessage(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte("success"))
}

// ── 第三方平台：ticket 与 token 缓存 ────────────────────────

func (s *State) saveTicket(ticket string) error {
	raw, err := json.Marshal(map[string]any{
		"verify_ticket": ticket,
		"updated_at":    time.Now().Unix(),
	})
	if err != nil {
		return Internal("ticket 序列化失败：" + err.Error())
	}
	payload := raw
	if s.Key != nil {
		cipherText, err := s.Key.Encrypt(raw)
		if err != nil {
			return Internal("ticket 加密失败：" + err.Error())
		}
		payload, _ = json.Marshal(map[string]string{"ticket": cipherText})
	}
	if err := s.Runtime.Save(componentKey, payload); err != nil {
		return Internal(err.Error())
	}
	return nil
}

// ticket 读最近的 component_verify_ticket（12h 有效，每 10 分钟刷新一次）。
func (s *State) ticket() string {
	raw, ok, err := s.Runtime.Load(componentKey)
	if err != nil || !ok {
		return ""
	}
	var envelope struct {
		VerifyTicket string `json:"verify_ticket"`
		Ticket       string `json:"ticket"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ""
	}
	if envelope.Ticket != "" {
		if s.Key == nil {
			return ""
		}
		plain, err := s.Key.Decrypt(envelope.Ticket)
		if err != nil {
			return ""
		}
		var inner struct {
			VerifyTicket string `json:"verify_ticket"`
		}
		if err := json.Unmarshal(plain, &inner); err != nil {
			return ""
		}
		return inner.VerifyTicket
	}
	return envelope.VerifyTicket
}

// componentToken 取 component_access_token（2h 缓存；ticket 缺失直接报错）。
func (s *State) componentToken() (string, error) {
	if s.Comp == nil {
		return "", fmt.Errorf("本服务未配置第三方平台（QTCLOUD_MEDIA_COMPONENT_*）")
	}
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	now := time.Now().Unix()
	if s.compToken != "" && s.compExp > now+300 {
		return s.compToken, nil
	}
	ticket := s.ticket()
	if ticket == "" {
		return "", fmt.Errorf("尚未收到 component_verify_ticket（第三方平台审核通过后微信每 10 分钟推送一次；本地调试可先看 /healthz 的 component.ticket）")
	}
	token, err := s.Comp.ComponentAccessToken(ticket)
	if err != nil {
		return "", fmt.Errorf("换 component_access_token 失败：%w", err)
	}
	s.compToken = token
	s.compExp = now + 7200
	return token, nil
}

// wechatFor 按账号形态选令牌来源：托管走 authorizer_access_token，手动走 AppSecret。
func (s *State) wechatFor(account Account) (*wechat.Client, error) {
	if account.RefreshToken != "" {
		if s.Comp == nil {
			return nil, Internal("账号由第三方平台授权托管，但本服务未配置 QTCLOUD_MEDIA_COMPONENT_*，无法换调用令牌")
		}
		token, err := s.authorizerToken(account)
		if err != nil {
			return nil, Internal(err.Error())
		}
		return wechat.WithToken(token), nil
	}
	if account.AppSecret == "" {
		return nil, Internal("账号既无 app_secret 也无 refresh_token；先 PUT /accounts/{name} 或走扫码授权")
	}
	client, err := wechat.Authorize(account.AppID, account.AppSecret)
	if err != nil {
		return nil, Internal(err.Error())
	}
	return client, nil
}

// authorizerToken 取授权账号的调用令牌（2h 缓存；刷新令牌可能被轮换，变了就写回）。
func (s *State) authorizerToken(account Account) (string, error) {
	now := time.Now().Unix()
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if entry, ok := s.authToken[account.AppID]; ok && entry.exp > now+300 {
		return entry.token, nil
	}
	compToken, err := s.componentToken()
	if err != nil {
		return "", err
	}
	token, expiresIn, newRefresh, err := s.Comp.AuthorizerToken(compToken, account.AppID, account.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("换 authorizer_access_token 失败：%w", err)
	}
	if expiresIn <= 0 {
		expiresIn = 7200
	}
	s.authToken[account.AppID] = tokenEntry{token: token, exp: now + expiresIn}
	if newRefresh != "" && newRefresh != account.RefreshToken {
		account.RefreshToken = newRefresh
		if err := s.persistRefreshToken(account); err != nil {
			logWarn("刷新令牌写回失败", "appid", account.AppID, "err", err)
		}
	}
	return token, nil
}

// persistRefreshToken 令牌轮换后写回账号表（按 appid 定位，账号表信封加密不变）。
func (s *State) persistRefreshToken(account Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.accountsRead()
	if err != nil {
		return err
	}
	for name, existing := range accounts {
		if existing.AppID == account.AppID {
			existing.RefreshToken = account.RefreshToken
			accounts[name] = existing
			return s.accountsSave(accounts)
		}
	}
	return nil
}

// ── 小工具 ─────────────────────────────────────────────────

func atoiOr(s string, fallback int) int {
	if s == "" {
		return fallback
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return v
}

// sniffImage 按魔数字节嗅探图片类型（base64 封面没有文件名可依）。
func sniffImage(data []byte) (string, string) {
	switch {
	case len(data) > 8 && string(data[:4]) == "\x89PNG":
		return "png", "image/png"
	case len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpg", "image/jpeg"
	case len(data) > 6 && string(data[:4]) == "GIF8":
		return "gif", "image/gif"
	case len(data) > 12 && string(data[8:12]) == "WEBP":
		return "webp", "image/webp"
	default:
		return "jpg", "image/jpeg"
	}
}

func mimeByName(name string) string {
	switch strings.ToLower(name[strings.LastIndex(name, ".")+1:]) {
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

// download 取远程封面（10s 超时），文件名取 URL 末段。
func download(url string) ([]byte, string, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, "", fmt.Errorf("下载封面失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("下载封面失败：%s → %d", url, resp.StatusCode)
	}
	data, err := readAll(resp)
	if err != nil {
		return nil, "", err
	}
	name := url[strings.LastIndex(url, "/")+1:]
	if i := strings.Index(name, "?"); i >= 0 {
		name = name[:i]
	}
	if name == "" {
		name = "cover.jpg"
	}
	return data, name, nil
}
