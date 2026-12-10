package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/quanttide/qtcloud-media-provider/internal/component"
	"github.com/quanttide/qtcloud-media-provider/internal/config"
	"github.com/quanttide/qtcloud-media-provider/internal/secret"
	"github.com/quanttide/qtcloud-media-provider/internal/store"
)

// 存储对象键：账号表单对象整份覆盖，记录 JSON Lines，第三方平台运行态一份。
const (
	recordsKey   = "records.jsonl"
	accountsKey  = "accounts.json"
	componentKey = "component.json"
)

// Account 一个公众号账号。
//
// 两条录入路径共用同一份结构：手动录入带 AppSecret；第三方平台托管只带
// refresh_token（长期有效，解除授权才失效），AppSecret 从不进入本服务。
type Account struct {
	AppID        string `json:"app_id"`
	AppSecret    string `json:"app_secret,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	AuthorizedAt int64  `json:"authorized_at,omitempty"`
}

// State 服务运行态：存储、密钥、第三方平台客户端与令牌缓存。
type State struct {
	Cfg      *config.Config
	Key      *secret.Key // nil = 不加密（兼容旧存储）
	Records  store.Store
	Accounts store.Store
	Runtime  store.Store // component_verify_ticket 落点

	Comp *component.Client // nil = 未启用第三方平台托管

	mu        sync.Mutex // 串行化 store 读写
	tokenMu   sync.Mutex
	compToken string // component_access_token 缓存
	compExp   int64
	authToken map[string]tokenEntry // appid → authorizer_access_token
}

type tokenEntry struct {
	token string
	exp   int64
}

// NewState 构造运行态（存储驱动不合法 / OSS 凭证缺失在此失败，启动即失败）。
func NewState(cfg *config.Config) (*State, error) {
	var (
		records, accounts, runtime store.Store
		err                        error
	)
	switch cfg.StoreDriver {
	case "oss":
		ossStore, ossErr := store.NewOSS(cfg.StorePath, cfg.OSSEndpoint,
			cfg.OSSAccessKeyID, cfg.OSSAccessSecret)
		if ossErr != nil {
			return nil, ossErr
		}
		records, accounts, runtime = ossStore, ossStore, ossStore
	default:
		fileStore, fileErr := store.NewFile(cfg.StorePath)
		if fileErr != nil {
			return nil, fileErr
		}
		records, accounts, runtime = fileStore, fileStore, fileStore
	}
	if err != nil {
		return nil, err
	}

	var key *secret.Key
	if cfg.SecretKey != "" {
		key, err = secret.FromHex(cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("%w：QTCLOUD_MEDIA_SECRET_KEY 不合法：%v", store.ErrConfig, err)
		}
	}

	st := &State{
		Cfg:      cfg,
		Key:      key,
		Records:  records,
		Accounts: accounts,
		Runtime:  runtime,
		Comp: component.New(component.Config{
			AppID:       cfg.ComponentAppID,
			AppSecret:   cfg.ComponentAppSecret,
			Token:       cfg.ComponentToken,
			AESKey:      cfg.ComponentAESKey,
			RedirectURI: cfg.AuthRedirectURI,
		}),
		authToken: map[string]tokenEntry{},
	}
	if err := st.sealAccounts(); err != nil {
		return nil, err
	}
	return st, nil
}

// Secrets 账号表加密状态（health 与启动日志展示）。
func (s *State) Secrets() string {
	if s.Key != nil {
		return "encrypted"
	}
	return "plaintext"
}

// ── 账号表读写 ───────────────────────────────────────────────

// accountsRead 读账号表。store 为空时把 XDG 旧账号目录（一账号一文件）迁入。
func (s *State) accountsRead() (map[string]Account, error) {
	raw, ok, err := s.Accounts.Load(accountsKey)
	if err != nil {
		return nil, Internal(err.Error())
	}
	if !ok {
		migrated, migrateErr := s.importLegacyAccounts()
		if migrateErr != nil {
			return nil, migrateErr
		}
		if len(migrated) > 0 {
			if err := s.accountsSave(migrated); err != nil {
				return nil, err
			}
		}
		return migrated, nil
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, Internal("账号表解析失败：" + err.Error())
	}
	out := make(map[string]Account, len(stored))
	for name, value := range stored {
		var cipherText string
		if err := json.Unmarshal(value, &cipherText); err == nil && secret.IsEncrypted(cipherText) {
			if s.Key == nil {
				return nil, Internal("账号表已加密但未配置 QTCLOUD_MEDIA_SECRET_KEY，无法解密")
			}
			plain, err := s.Key.Decrypt(cipherText)
			if err != nil {
				return nil, Internal(fmt.Sprintf("账号「%s」解密失败：%v", name, err))
			}
			var account Account
			if err := json.Unmarshal(plain, &account); err != nil {
				return nil, Internal(fmt.Sprintf("账号「%s」明文解析失败：%v", name, err))
			}
			out[name] = account
			continue
		}
		var account Account
		if err := json.Unmarshal(value, &account); err != nil {
			return nil, Internal(fmt.Sprintf("账号「%s」解析失败：%v", name, err))
		}
		out[name] = account
	}
	return out, nil
}

func (s *State) accountsSave(accounts map[string]Account) error {
	stored := make(map[string]any, len(accounts))
	for name, account := range accounts {
		if s.Key != nil {
			plain, err := json.Marshal(account)
			if err != nil {
				return Internal(fmt.Sprintf("账号「%s」序列化失败：%v", name, err))
			}
			cipherText, err := s.Key.Encrypt(plain)
			if err != nil {
				return Internal(fmt.Sprintf("账号「%s」加密失败：%v", name, err))
			}
			stored[name] = cipherText
			continue
		}
		stored[name] = account
	}
	if s.Key == nil && len(accounts) > 0 {
		logWarn("未配置 QTCLOUD_MEDIA_SECRET_KEY，账号以明文写入 store")
	}
	raw, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return Internal("账号表序列化失败：" + err.Error())
	}
	if err := s.Accounts.Save(accountsKey, raw); err != nil {
		return Internal(err.Error())
	}
	return nil
}

// sealAccounts 启动封存：store 里已有密文而密钥缺失/不对 → 拒绝启动；
// 密钥在且表里还有明文 → 就地转密文（一次写，幂等）。
func (s *State) sealAccounts() error {
	raw, ok, err := s.Accounts.Load(accountsKey)
	if err != nil || !ok {
		return err
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		return fmt.Errorf("%w：账号表解析失败：%v", store.ErrConfig, err)
	}
	hasPlaintext := false
	for name, value := range stored {
		var cipherText string
		if err := json.Unmarshal(value, &cipherText); err == nil && secret.IsEncrypted(cipherText) {
			if s.Key == nil {
				return fmt.Errorf("%w：账号表已加密但未配置 QTCLOUD_MEDIA_SECRET_KEY，拒绝启动", store.ErrConfig)
			}
			if _, err := s.Key.Decrypt(cipherText); err != nil {
				return fmt.Errorf("%w：账号「%s」解密失败：%v", store.ErrConfig, name, err)
			}
			continue
		}
		hasPlaintext = true
	}
	if hasPlaintext && s.Key != nil {
		accounts, err := s.accountsRead()
		if err != nil {
			return fmt.Errorf("%w：%v", store.ErrConfig, err)
		}
		if err := s.accountsSave(accounts); err != nil {
			return fmt.Errorf("%w：%v", store.ErrConfig, err)
		}
		logInfo("账号表含明文，已就地转密文", "count", len(accounts))
	}
	return nil
}

// importLegacyAccounts 把 XDG 旧账号目录（一账号一 JSON）一次性迁入 store。
func (s *State) importLegacyAccounts() (map[string]Account, error) {
	dir := filepath.Join(s.Cfg.StateDir, "provider", "accounts")
	out := map[string]Account{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, Internal("读旧账号目录失败：" + err.Error())
	}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if name == entry.Name() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, Internal(fmt.Sprintf("读旧账号 %s 失败：%v", name, err))
		}
		var account Account
		if err := json.Unmarshal(raw, &account); err != nil {
			return nil, Internal(fmt.Sprintf("旧账号 %s 解析失败：%v", name, err))
		}
		out[name] = account
	}
	return out, nil
}

// loadAccount 取一个账号；不存在报 404。
func (s *State) loadAccount(name string) (Account, error) {
	if err := checkName(name); err != nil {
		return Account{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.accountsRead()
	if err != nil {
		return Account{}, err
	}
	account, ok := accounts[name]
	if !ok {
		return Account{}, NotFound("account_not_found",
			fmt.Sprintf("账号「%s」不存在，先 PUT /accounts/%s", name, name))
	}
	return account, nil
}

// saveAccount 写入/更新一个账号（调用方需持锁或用 putAccount）。
func (s *State) saveAccount(name string, account Account) error {
	accounts, err := s.accountsRead()
	if err != nil {
		return err
	}
	accounts[name] = account
	return s.accountsSave(accounts)
}

// checkName 名称只允许中英数字与连字符，防路径穿越。
func checkName(name string) error {
	if name == "" || len(name) > 64 {
		return BadRequest("invalid_name", "账号名长度需在 1..64")
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		case r == '\u4e00' || (r >= 0x4e00 && r <= 0x9fff):
		default:
			return BadRequest("invalid_name", "账号名只允许中英数字、连字符与下划线")
		}
	}
	return nil
}

// ── 发布记录 ─────────────────────────────────────────────────

func (s *State) recordsRead() ([]map[string]any, error) {
	raw, ok, err := s.Records.Load(recordsKey)
	if err != nil {
		return nil, Internal(err.Error())
	}
	if !ok {
		legacy := filepath.Join(s.Cfg.StateDir, "provider", "records.jsonl")
		raw, err = os.ReadFile(legacy)
		if err != nil {
			if os.IsNotExist(err) {
				return []map[string]any{}, nil
			}
			return nil, Internal("读旧发布记录失败：" + err.Error())
		}
		if rows := parseRecords(raw); len(rows) > 0 {
			if err := s.recordsSave(rows); err != nil {
				return nil, err
			}
			return rows, nil
		}
		return []map[string]any{}, nil
	}
	return parseRecords(raw), nil
}

func (s *State) recordsSave(rows []map[string]any) error {
	var buf strings.Builder
	for _, row := range rows {
		line, err := json.Marshal(row)
		if err != nil {
			return Internal("发布记录序列化失败：" + err.Error())
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := s.Records.Save(recordsKey, []byte(buf.String())); err != nil {
		return Internal(err.Error())
	}
	return nil
}

func parseRecords(raw []byte) []map[string]any {
	rows := make([]map[string]any, 0, 8)
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err == nil {
			rows = append(rows, row)
		}
	}
	return rows
}
