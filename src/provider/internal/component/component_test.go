package component

import (
	"crypto/sha1"
	"encoding/hex"
	"sort"
	"strings"
	"testing"
)

const aesKey = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"

func testClient() *Client {
	return New(Config{
		AppID:       "wxtestappid",
		AppSecret:   "secret",
		Token:       "msgtoken",
		AESKey:      aesKey,
		RedirectURI: "https://media.example.com/oauth/callback",
	})
}

func sign(token, ts, nonce, encrypt string) string {
	parts := []string{token, ts, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

func TestConfigNeedsAllFive(t *testing.T) {
	cfg := Config{AppID: "a", AppSecret: "b", Token: "c", AESKey: aesKey, RedirectURI: "https://x/cb"}
	if !cfg.Enabled() {
		t.Fatal("五项齐全应启用")
	}
	cfg.AESKey = "short"
	if cfg.Enabled() {
		t.Fatal("AESKey 长度不对按未配置")
	}
	if New(cfg) != nil {
		t.Fatal("未启用必须返回 nil")
	}
}

func TestEncryptDecryptRoundtrip(t *testing.T) {
	c := testClient()
	msg := "<xml><InfoType>component_verify_ticket</InfoType></xml>"
	enc, err := c.Encrypt(msg)
	if err != nil {
		t.Fatalf("加密失败：%v", err)
	}
	back, err := c.Decrypt(enc)
	if err != nil {
		t.Fatalf("解密失败：%v", err)
	}
	if back != msg {
		t.Fatalf("回环不一致：%s", back)
	}
}

func TestDecryptRejectsForeignAppID(t *testing.T) {
	c := testClient()
	enc, _ := c.Encrypt("<xml/>")
	other := New(Config{
		AppID: "wxother", AppSecret: "s", Token: "t",
		AESKey: aesKey, RedirectURI: "https://x/cb",
	})
	if _, err := other.Decrypt(enc); err == nil || !strings.Contains(err.Error(), "appid") {
		t.Fatalf("尾部 appid 不一致必须报错，得到：%v", err)
	}
}

func TestVerifySignature(t *testing.T) {
	c := testClient()
	ts, nonce, enc := "1700000000", "12345", "CIPHERTEXT"
	sig := sign("msgtoken", ts, nonce, enc)
	if !c.Verify(sig, ts, nonce, enc) {
		t.Fatal("签名应成立")
	}
	if c.Verify(sig, "1700000001", nonce, enc) {
		t.Fatal("时间戳变了签名不应成立")
	}
}

func TestParsePushExtractsTicket(t *testing.T) {
	c := testClient()
	plain := "<xml><AppId>wxtestappid</AppId><InfoType>component_verify_ticket</InfoType>" +
		"<ComponentVerifyTicket>ticket-1</ComponentVerifyTicket></xml>"
	enc, _ := c.Encrypt(plain)
	body := "<xml><Encrypt><![CDATA[" + enc + "]]></Encrypt></xml>"
	ts, nonce := "1700000000", "999"
	ev, err := c.ParsePush(sign("msgtoken", ts, nonce, enc), ts, nonce, body)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if ev.InfoType != "component_verify_ticket" || ev.VerifyTicket != "ticket-1" {
		t.Fatalf("解析结果不对：%+v", ev)
	}
}

func TestParsePushRejectsBadSignature(t *testing.T) {
	c := testClient()
	enc, _ := c.Encrypt("<xml/>")
	body := "<xml><Encrypt>" + enc + "</Encrypt></xml>"
	if _, err := c.ParsePush("deadbeef", "1", "2", body); err == nil ||
		!strings.Contains(err.Error(), "签名校验失败") {
		t.Fatalf("坏签名必须拒绝，得到：%v", err)
	}
}

func TestAuthorizeURLEncodesRedirect(t *testing.T) {
	c := testClient()
	u := c.AuthorizeURL("pre-1", "liangchao")
	for _, want := range []string{
		"component_appid=wxtestappid",
		"pre_auth_code=pre-1",
		"auth_type=1",
		"redirect_uri=https%3A%2F%2Fmedia.example.com%2Foauth%2Fcallback%2Fliangchao",
	} {
		if !strings.Contains(u, want) {
			t.Fatalf("授权链接缺 %q：%s", want, u)
		}
	}
}
