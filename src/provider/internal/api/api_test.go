package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quanttide/qtcloud-media-provider/internal/config"
)

func testConfig(t *testing.T, secretKey string) *config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := config.Defaults()
	cfg.StorePath = filepath.Join(root, "store")
	cfg.StateDir = filepath.Join(root, "state")
	cfg.DataDir = filepath.Join(root, "data")
	cfg.SecretKey = secretKey
	return cfg
}

// newWechatState 开关打开的 state（校验类用例用；默认关的闸门另有专门用例）。
func newWechatState(t *testing.T, secretKey string) *State {
	t.Helper()
	cfg := testConfig(t, secretKey)
	cfg.FeatureWechat = true
	state, err := NewState(cfg)
	if err != nil {
		t.Fatalf("建 state 失败：%v", err)
	}
	return state
}

func newTestState(t *testing.T, secretKey string) *State {
	t.Helper()
	state, err := NewState(testConfig(t, secretKey))
	if err != nil {
		t.Fatalf("建 state 失败：%v", err)
	}
	return state
}

const hexKey = "abababababababababababababababababababababababababababababababab"

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthReportsStoreAndEncryption(t *testing.T) {
	for _, tc := range []struct {
		key       string
		encrypted bool
	}{
		{"", false},
		{hexKey, true},
	} {
		state := newTestState(t, tc.key)
		rec := do(t, Router(state), http.MethodGet, "/healthz", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("health 状态码 %d", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("health 响应不是 JSON：%v", err)
		}
		if body["store"] != "file" {
			t.Fatalf("store 驱动应为 file：%v", body["store"])
		}
		if body["accounts_encrypted"] != tc.encrypted {
			t.Fatalf("accounts_encrypted 应为 %v：%v", tc.encrypted, body["accounts_encrypted"])
		}
	}
}

func TestAccountPutThenListAndEncryptedOnDisk(t *testing.T) {
	state := newTestState(t, hexKey)
	h := Router(state)
	rec := do(t, h, http.MethodPut, "/accounts/main",
		`{"app_id":"wx64afc7b20ab719ec","app_secret":"top-secret-value"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("PUT 账号状态码 %d：%s", rec.Code, rec.Body)
	}
	rec = do(t, h, http.MethodGet, "/accounts", "")
	if !strings.Contains(rec.Body.String(), "main") {
		t.Fatalf("列表应含 main：%s", rec.Body)
	}

	raw, err := os.ReadFile(filepath.Join(state.Cfg.StorePath, accountsKey))
	if err != nil {
		t.Fatalf("读账号表失败：%v", err)
	}
	if !strings.Contains(string(raw), "enc:v1:") {
		t.Fatalf("落盘必须是密文：%s", raw)
	}
	if strings.Contains(string(raw), "top-secret-value") || strings.Contains(string(raw), "wx64afc7b20ab719ec") {
		t.Fatalf("明文值不能落盘：%s", raw)
	}
	if _, err := state.loadAccount("main"); err != nil {
		t.Fatalf("解密读回失败：%v", err)
	}
}

func TestCiphertextWithoutKeyRefusesToStart(t *testing.T) {
	cfg := testConfig(t, hexKey)
	state, err := NewState(cfg)
	if err != nil {
		t.Fatalf("建 state 失败：%v", err)
	}
	if err := state.saveAccount("main", Account{AppID: "wx1", AppSecret: "s"}); err != nil {
		t.Fatalf("写账号失败：%v", err)
	}

	noKey := testConfig(t, "")
	noKey.StorePath = cfg.StorePath
	noKey.StateDir = cfg.StateDir
	if _, err := NewState(noKey); err == nil {
		t.Fatal("密文无密钥必须拒绝启动")
	} else if !strings.Contains(err.Error(), "QTCLOUD_MEDIA_SECRET_KEY") {
		t.Fatalf("错误要指明缺钥匙：%v", err)
	}
}

func TestWrongKeyRefusesToStart(t *testing.T) {
	cfg := testConfig(t, hexKey)
	state, _ := NewState(cfg)
	if err := state.saveAccount("main", Account{AppID: "wx1", AppSecret: "s"}); err != nil {
		t.Fatalf("写账号失败：%v", err)
	}

	wrong := testConfig(t, strings.Repeat("cd", 32))
	wrong.StorePath = cfg.StorePath
	wrong.StateDir = cfg.StateDir
	if _, err := NewState(wrong); err == nil || !strings.Contains(err.Error(), "解密失败") {
		t.Fatalf("错密钥必须报解密失败：%v", err)
	}
}

func TestPlaintextGetsSealedWhenKeyAppears(t *testing.T) {
	// 阶段一：没密钥，明文写入
	plainCfg := testConfig(t, "")
	plainState, _ := NewState(plainCfg)
	if err := plainState.saveAccount("main", Account{AppID: "wx1", AppSecret: "s"}); err != nil {
		t.Fatalf("写账号失败：%v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(plainCfg.StorePath, accountsKey))
	if !strings.Contains(string(raw), `"app_secret"`) {
		t.Fatalf("没钥匙时应保持明文：%s", raw)
	}

	// 阶段二：配了密钥重启 → 就地转密文
	sealedCfg := testConfig(t, hexKey)
	sealedCfg.StorePath = plainCfg.StorePath
	sealedCfg.StateDir = plainCfg.StateDir
	sealedState, err := NewState(sealedCfg)
	if err != nil {
		t.Fatalf("配钥匙后应能启动：%v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(sealedCfg.StorePath, accountsKey))
	if !strings.Contains(string(raw), "enc:v1:") || strings.Contains(string(raw), "app_secret") {
		t.Fatalf("应已转密文：%s", raw)
	}
	account, err := sealedState.loadAccount("main")
	if err != nil || account.AppSecret != "s" {
		t.Fatalf("转密文后读回不一致：%+v %v", account, err)
	}
}

func TestLegacyAccountsMigrateIntoStore(t *testing.T) {
	cfg := testConfig(t, hexKey)
	legacyDir := filepath.Join(cfg.StateDir, "provider", "accounts")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "main.json"),
		[]byte(`{"app_id":"wx1","app_secret":"s"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := NewState(cfg)
	if err != nil {
		t.Fatalf("建 state 失败：%v", err)
	}
	account, err := state.loadAccount("main")
	if err != nil || account.AppID != "wx1" {
		t.Fatalf("旧账号应被迁入：%+v %v", account, err)
	}
	raw, _ := os.ReadFile(filepath.Join(cfg.StorePath, accountsKey))
	if !strings.Contains(string(raw), "enc:v1:") {
		t.Fatalf("迁移进 store 就该是密文：%s", raw)
	}
}

func TestPublishRejectsMarkdown(t *testing.T) {
	state := newWechatState(t, hexKey)
	rec := do(t, Router(state), http.MethodPost, "/publish",
		`{"account":"main","title":"t","markdown":"# hi"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("markdown 应被拒：%d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "markdown_not_supported") {
		t.Fatalf("错误码不对：%s", rec.Body)
	}
}

func TestPublishRequiresHtml(t *testing.T) {
	state := newWechatState(t, hexKey)
	rec := do(t, Router(state), http.MethodPost, "/publish", `{"account":"main","title":"t"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "missing_field") {
		t.Fatalf("缺 html 应 400：%d %s", rec.Code, rec.Body)
	}
}

func TestAccountNameValidation(t *testing.T) {
	for _, bad := range []string{"", "a/b", "a b", strings.Repeat("x", 65)} {
		if checkName(bad) == nil {
			t.Fatalf("「%s」应判非法", bad)
		}
	}
	for _, ok := range []string{"main", "liangchao-2", "量潮", "a_b"} {
		if err := checkName(ok); err != nil {
			t.Fatalf("「%s」应合法：%v", ok, err)
		}
	}
}

func TestAppendRecordAndList(t *testing.T) {
	state := newTestState(t, "")
	if err := state.appendRecord("main", "标题", "M1", "已推入"); err != nil {
		t.Fatalf("追加记录失败：%v", err)
	}
	rows, err := state.recordsRead()
	if err != nil || len(rows) != 1 {
		t.Fatalf("记录应为 1 条：%v %v", rows, err)
	}
	if rows[0]["media_id"] != "M1" {
		t.Fatalf("记录内容不对：%v", rows[0])
	}
}

func TestComponentEventWithoutConfigReturnsSuccess(t *testing.T) {
	state := newTestState(t, "")
	rec := do(t, Router(state), http.MethodPost, "/component/event?msg_signature=x&timestamp=1&nonce=2",
		"<xml><Encrypt>abc</Encrypt></xml>")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "success" {
		t.Fatalf("未配置第三方平台时应直接回 success：%d %s", rec.Code, rec.Body)
	}
}
