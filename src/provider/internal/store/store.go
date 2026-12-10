// Package store provider 私有持久化抽象：单对象整份读写。
//
// file 驱动给本地开发（各 scope 的 data/，已 gitignore，600 权限）；
// oss 驱动给生产（桶 qtcloud-media-provider，凭证缺了启动即失败，不静默降级）。
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrConfig 配置类错误（调用方据此判定启动失败而非瞬时故障）。
var ErrConfig = errors.New("store 配置错误")

// Store 单对象存储：Load 不存在返回 (nil, false, nil)。
type Store interface {
	Load(key string) ([]byte, bool, error)
	Save(key string, data []byte) error
	Driver() string
}

// FileStore 本地目录实现（一个 key 一个文件）。
type FileStore struct {
	dir string
}

// NewFile 创建本地目录存储（目录不存在则创建）。
func NewFile(dir string) (*FileStore, error) {
	if dir == "" {
		return nil, fmt.Errorf("%w：file 驱动缺目录", ErrConfig)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("%w：建目录 %s 失败：%v", ErrConfig, dir, err)
	}
	return &FileStore{dir: dir}, nil
}

// Load 读一个对象。
func (s *FileStore) Load(key string) ([]byte, bool, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("读 %s 失败：%w", key, err)
	}
	return raw, true, nil
}

// Save 写一个对象（先写临时文件再改名，避免半截文件）。
func (s *FileStore) Save(key string, data []byte) error {
	final := filepath.Join(s.dir, key)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("写 %s 失败：%w", key, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("落盘 %s 失败：%w", key, err)
	}
	return nil
}

// Driver 驱动名（health 展示）。
func (s *FileStore) Driver() string { return "file" }
