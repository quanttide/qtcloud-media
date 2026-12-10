// Package component 第三方平台（服务商）授权托管：管理员扫码授权，AppSecret 不经过本服务。
//
// 官方文档链路（developers.weixin.qq.com/doc/oplatform 第三方平台）：
//  1. 微信每 10 分钟向「授权事件接收 URL」推 component_verify_ticket（AES 加密 XML）；
//  2. 拿 ticket 换 component_access_token（2h），再换 pre_auth_code（30min）；
//  3. 拼 PC 版授权链接，公众号管理员扫码 → 回跳 redirect_uri 带 auth_code；
//  4. auth_code 换 authorizer_refresh_token（长期有效）+ authorizer_access_token（2h）；
//  5. 之后所有公众号接口都用 authorizer_access_token 代调，过期用 refresh_token 换新。
//
// 本服务只存 refresh_token（随账号表信封加密落盘），存的不是 AppSecret。
package component

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const api = "https://api.weixin.qq.com"

// Config 第三方平台五项配置（齐全才算启用）。
type Config struct {
	AppID       string
	AppSecret   string
	Token       string // 授权事件接收 URL 的消息校验 Token
	AESKey      string // EncodingAESKey（43 字符）
	RedirectURI string // 授权回调 URI 前缀，如 https://host/oauth/callback
}

// Enabled 五项齐全且 AESKey 长度正确。
func (c Config) Enabled() bool {
	return c.AppID != "" && c.AppSecret != "" && c.Token != "" &&
		len(c.AESKey) == 43 && c.RedirectURI != ""
}

// Event 推送解析结果：ticket 与授权变更共用一条通道。
type Event struct {
	InfoType          string `json:"info_type"`
	AuthorizerAppID   string `json:"authorizer_appid,omitempty"`
	AuthorizationCode string `json:"authorization_code,omitempty"`
	VerifyTicket      string `json:"verify_ticket,omitempty"`
}

// AuthInfo 授权码换取的结果。
type AuthInfo struct {
	AppID        string
	RefreshToken string
	AccessToken  string
	ExpiresIn    int64
	FuncIDs      []int64 // 管理员实际授权的权限集
}

// Client 第三方平台客户端。
type Client struct {
	Cfg  Config
	HTTP *http.Client
}

// New 配置齐全才返回非 nil。
func New(cfg Config) *Client {
	if !cfg.Enabled() {
		return nil
	}
	return &Client{Cfg: cfg, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// AuthorizeURL PC 版授权链接：管理员扫码后选择公众号完成授权。
func (c *Client) AuthorizeURL(preAuthCode, name string) string {
	redirect := strings.TrimRight(c.Cfg.RedirectURI, "/") + "/" + name
	q := url.Values{
		"component_appid": {c.Cfg.AppID},
		"pre_auth_code":   {preAuthCode},
		// 官方要求 redirect_uri 整体 UrlEncode（url.Values.Encode 会做）
		"redirect_uri": {redirect},
		"auth_type":    {"1"}, // 1 = 仅展示公众号
	}
	return "https://mp.weixin.qq.com/cgi-bin/componentloginpage?" + q.Encode()
}

// Verify 推送签名校验：sha1(sort(token, timestamp, nonce, encrypt))。
func (c *Client) Verify(signature, timestamp, nonce, encrypt string) bool {
	parts := []string{c.Cfg.Token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:]) == signature
}

// Decrypt 解密推送正文：AES-256-CBC + PKCS#7，明文 = random(16) + len(4) + msg + appid。
func (c *Client) Decrypt(encrypt string) (string, error) {
	key, err := decodeAESKey(c.Cfg.AESKey)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encrypt)
	if err != nil {
		return "", fmt.Errorf("密文 base64 解码失败：%w", err)
	}
	if len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return "", fmt.Errorf("密文长度 %d 不是 16 的整数倍", len(raw))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("构造 AES 失败：%w", err)
	}
	plain := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key[:aes.BlockSize]).CryptBlocks(plain, raw)
	plain, err = unpad(plain)
	if err != nil {
		return "", err
	}
	msg, err := splitPlaintext(plain, c.Cfg.AppID)
	if err != nil {
		return "", err
	}
	return string(msg), nil
}

// Encrypt 加密推送正文。仅用于本地自测与未来回包，不参与接收主链路。
func (c *Client) Encrypt(msg string) (string, error) {
	key, err := decodeAESKey(c.Cfg.AESKey)
	if err != nil {
		return "", err
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("随机前缀生成失败：%w", err)
	}
	plain := make([]byte, 0, 20+len(msg)+len(c.Cfg.AppID))
	plain = append(plain, random...)
	plain = append(plain, byte(len(msg)>>24), byte(len(msg)>>16), byte(len(msg)>>8), byte(len(msg)))
	plain = append(plain, msg...)
	plain = append(plain, c.Cfg.AppID...)
	plain = pad(plain)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("构造 AES 失败：%w", err)
	}
	enc := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(enc, plain)
	return base64.StdEncoding.EncodeToString(enc), nil
}

// ParsePush 验证签名 → 解密 → 解析字段。
func (c *Client) ParsePush(signature, timestamp, nonce, body string) (*Event, error) {
	encrypt, ok := XMLField(body, "Encrypt")
	if !ok {
		return nil, fmt.Errorf("推送正文缺 Encrypt 字段")
	}
	if !c.Verify(signature, timestamp, nonce, encrypt) {
		return nil, fmt.Errorf("推送签名校验失败（消息校验 Token 与开放平台配置不一致？）")
	}
	plain, err := c.Decrypt(encrypt)
	if err != nil {
		return nil, err
	}
	ev := &Event{InfoType: XMLFieldOr(plain, "InfoType")}
	ev.AuthorizerAppID = XMLFieldOr(plain, "AuthorizerAppid")
	ev.AuthorizationCode = XMLFieldOr(plain, "AuthorizationCode")
	ev.VerifyTicket = XMLFieldOr(plain, "ComponentVerifyTicket")
	return ev, nil
}

// ComponentAccessToken 用 ticket 换 component_access_token（2h）。
func (c *Client) ComponentAccessToken(ticket string) (string, error) {
	var resp struct {
		Token   string `json:"component_access_token"`
		Expires int64  `json:"expires_in"`
	}
	if err := c.post("/cgi-bin/component/api_component_token", "", map[string]string{
		"component_appid":         c.Cfg.AppID,
		"component_appsecret":     c.Cfg.AppSecret,
		"component_verify_ticket": ticket,
	}, &resp); err != nil {
		return "", err
	}
	if resp.Token == "" {
		return "", fmt.Errorf("响应缺 component_access_token")
	}
	return resp.Token, nil
}

// PreAuthCode 换预授权码（30min）。
func (c *Client) PreAuthCode(componentToken string) (string, error) {
	var resp struct {
		Code string `json:"pre_auth_code"`
	}
	if err := c.post("/cgi-bin/component/api_create_preauthcode", componentToken,
		map[string]string{"component_appid": c.Cfg.AppID}, &resp); err != nil {
		return "", err
	}
	if resp.Code == "" {
		return "", fmt.Errorf("响应缺 pre_auth_code")
	}
	return resp.Code, nil
}

// QueryAuth 授权码换刷新令牌与调用令牌。
func (c *Client) QueryAuth(componentToken, code string) (*AuthInfo, error) {
	var resp struct {
		Info struct {
			AppID        string `json:"authorizer_appid"`
			AccessToken  string `json:"authorizer_access_token"`
			ExpiresIn    int64  `json:"expires_in"`
			RefreshToken string `json:"authorizer_refresh_token"`
			FuncInfo     []struct {
				Category struct {
					ID int64 `json:"id"`
				} `json:"funcscope_category"`
			} `json:"func_info"`
		} `json:"authorization_info"`
	}
	if err := c.post("/cgi-bin/component/api_query_auth", componentToken, map[string]string{
		"component_appid":    c.Cfg.AppID,
		"authorization_code": code,
	}, &resp); err != nil {
		return nil, err
	}
	if resp.Info.AppID == "" {
		return nil, fmt.Errorf("响应缺 authorizer_appid")
	}
	ids := make([]int64, 0, len(resp.Info.FuncInfo))
	for _, f := range resp.Info.FuncInfo {
		ids = append(ids, f.Category.ID)
	}
	return &AuthInfo{
		AppID:        resp.Info.AppID,
		RefreshToken: resp.Info.RefreshToken,
		AccessToken:  resp.Info.AccessToken,
		ExpiresIn:    resp.Info.ExpiresIn,
		FuncIDs:      ids,
	}, nil
}

// AuthorizerToken 用刷新令牌换调用令牌（2h），可能同时返回轮换后的新刷新令牌。
func (c *Client) AuthorizerToken(componentToken, appID, refreshToken string) (token string, expiresIn int64, newRefresh string, err error) {
	var resp struct {
		AccessToken  string `json:"authorizer_access_token"`
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"authorizer_refresh_token"`
	}
	if err = c.post("/cgi-bin/component/api_authorizer_token", componentToken, map[string]string{
		"component_appid":          c.Cfg.AppID,
		"authorizer_appid":         appID,
		"authorizer_refresh_token": refreshToken,
	}, &resp); err != nil {
		return "", 0, "", err
	}
	if resp.AccessToken == "" {
		return "", 0, "", fmt.Errorf("响应缺 authorizer_access_token")
	}
	return resp.AccessToken, resp.ExpiresIn, resp.RefreshToken, nil
}

// post 发 JSON 并解析；componentToken 为空则不带 query（换 component token 的接口）。
func (c *Client) post(path, componentToken string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	u := api + path
	if componentToken != "" {
		u += "?access_token=" + componentToken
	}
	resp, err := c.HTTP.Post(u, "application/json", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("请求 %s 失败（网络错误）：%w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取 %s 响应失败：%w", path, err)
	}
	var probe struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil && probe.ErrCode != 0 {
		return fmt.Errorf("%s 失败：%d %s", path, probe.ErrCode, probe.ErrMsg)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析 %s 响应失败：%w", path, err)
	}
	return nil
}

// XMLField 从微信推送 XML 里取一个字段（兼容 CDATA）。
func XMLField(xml, name string) (string, bool) {
	open, close := "<"+name+">", "</"+name+">"
	start := strings.Index(xml, open)
	if start < 0 {
		return "", false
	}
	start += len(open)
	end := strings.Index(xml[start:], close)
	if end < 0 {
		return "", false
	}
	raw := strings.TrimSpace(xml[start : start+end])
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "<![CDATA["), "]]>")
	return strings.TrimSpace(raw), true
}

// XMLFieldOr 取字段，缺失返回空串。
func XMLFieldOr(xml, name string) string {
	v, _ := XMLField(xml, name)
	return v
}

func decodeAESKey(aesKey string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(aesKey + "=")
	if err != nil {
		return nil, fmt.Errorf("EncodingAESKey 不是合法 base64：%w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("EncodingAESKey 解出 %d 字节，应为 32", len(key))
	}
	return key, nil
}

func splitPlaintext(plain []byte, expectAppID string) ([]byte, error) {
	if len(plain) < 20 {
		return nil, fmt.Errorf("明文长度不足")
	}
	length := int(uint32(plain[16])<<24 | uint32(plain[17])<<16 | uint32(plain[18])<<8 | uint32(plain[19]))
	if length < 0 || len(plain) < 20+length {
		return nil, fmt.Errorf("明文长度字段越界")
	}
	appID := string(plain[20+length:])
	if appID != "" && appID != expectAppID {
		return nil, fmt.Errorf("明文尾部 appid「%s」与第三方平台 appid 不一致", appID)
	}
	return plain[20 : 20+length], nil
}

func pad(plain []byte) []byte {
	rem := len(plain) % aes.BlockSize
	n := aes.BlockSize - rem
	return append(plain, bytes.Repeat([]byte{byte(n)}, n)...)
}

func unpad(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, fmt.Errorf("解密失败：明文为空")
	}
	n := int(plain[len(plain)-1])
	if n == 0 || n > aes.BlockSize || n > len(plain) {
		return nil, fmt.Errorf("解密失败：AES-256-CBC 填充不合法（AESKey 不对？）")
	}
	for _, b := range plain[len(plain)-n:] {
		if int(b) != n {
			return nil, fmt.Errorf("解密失败：AES-256-CBC 填充不合法（AESKey 不对？）")
		}
	}
	return plain[:len(plain)-n], nil
}
