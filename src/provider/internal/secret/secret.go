// Package secret 账号表单对象信封加密：AES-256-GCM + enc:v1 格式。
//
// 密钥只从配置来（QTCLOUD_MEDIA_SECRET_KEY，64 位 hex），与数据分居：
// 不进 git、不进与数据同盘的 CONFIG_PATH、不走 terraform（tfstate 存明文）。
//
// 边界：防盘被拆 / 备份被拷 / 桶对象被单独拿到；防不了运行时服务被攻破
// （调微信接口时明文必须在内存里）。打印出去的 secret 只能靠轮换补救。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const prefix = "enc:v1:"

// Key 账号表加密密钥。
type Key struct {
	raw []byte
}

// FromHex 解析 64 位 hex 密钥。
func FromHex(s string) (*Key, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("不是合法 hex：%w", err)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("解出 %d 字节，应为 32（64 位 hex）", len(raw))
	}
	return &Key{raw: raw}, nil
}

// IsEncrypted 判断存量值是否已是 v1 密文。
func IsEncrypted(s string) bool { return strings.HasPrefix(s, prefix) }

// Encrypt 加密明文，产出 enc:v1:<nonce_b64>:<ciphertext_b64>。
func (k *Key) Encrypt(plain []byte) (string, error) {
	gcm, err := k.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("随机 nonce 生成失败：%w", err)
	}
	ct := gcm.Seal(nil, nonce, plain, nil)
	return prefix +
		base64.StdEncoding.EncodeToString(nonce) + ":" +
		base64.StdEncoding.EncodeToString(ct), nil
}

// Decrypt 解密密文；密钥不对或密文被改动一律失败，不吐半真半假的明文。
func (k *Key) Decrypt(s string) ([]byte, error) {
	if !IsEncrypted(s) {
		return nil, errors.New("不是 v1 密文")
	}
	parts := strings.SplitN(strings.TrimPrefix(s, prefix), ":", 2)
	if len(parts) != 2 {
		return nil, errors.New("密文格式不合法")
	}
	nonce, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("nonce 解码失败：%w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("密文解码失败：%w", err)
	}
	gcm, err := k.gcm()
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("nonce 长度不对")
	}
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, errors.New("解密失败：密钥不对或密文被改动")
	}
	return plain, nil
}

func (k *Key) gcm() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.raw)
	if err != nil {
		return nil, fmt.Errorf("构造 AES 失败：%w", err)
	}
	return cipher.NewGCM(block)
}
