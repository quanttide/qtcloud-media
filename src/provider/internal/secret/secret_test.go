package secret

import (
	"strings"
	"testing"
)

func TestFromHex(t *testing.T) {
	if _, err := FromHex("not-hex"); err == nil {
		t.Fatal("非 hex 必须报错")
	}
	if _, err := FromHex(strings.Repeat("ab", 31)); err == nil {
		t.Fatal("31 字节必须报错")
	}
	key, err := FromHex(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatalf("64 位 hex 应能解析：%v", err)
	}
	if key == nil {
		t.Fatal("key 为 nil")
	}
}

func TestEncryptDecryptRoundtrip(t *testing.T) {
	key, _ := FromHex(strings.Repeat("ab", 32))
	plain := []byte(`{"app_id":"wx1","app_secret":"top-secret"}`)
	cipherText, err := key.Encrypt(plain)
	if err != nil {
		t.Fatalf("加密失败：%v", err)
	}
	if !IsEncrypted(cipherText) || !strings.HasPrefix(cipherText, "enc:v1:") {
		t.Fatalf("密文格式不对：%s", cipherText)
	}
	if strings.Contains(cipherText, "top-secret") {
		t.Fatal("密文里不许出现明文")
	}
	back, err := key.Decrypt(cipherText)
	if err != nil {
		t.Fatalf("解密失败：%v", err)
	}
	if string(back) != string(plain) {
		t.Fatalf("回环不一致：%s", back)
	}
}

func TestDecryptWithWrongKeyFails(t *testing.T) {
	keyA, _ := FromHex(strings.Repeat("ab", 32))
	keyB, _ := FromHex(strings.Repeat("cd", 32))
	cipherText, _ := keyA.Encrypt([]byte("hello"))
	if _, err := keyB.Decrypt(cipherText); err == nil {
		t.Fatal("错密钥必须解密失败")
	}
}

func TestTamperedCiphertextFails(t *testing.T) {
	key, _ := FromHex(strings.Repeat("ab", 32))
	cipherText, _ := key.Encrypt([]byte("hello"))
	tampered := cipherText[:len(cipherText)-2] + "AA"
	if _, err := key.Decrypt(tampered); err == nil {
		t.Fatal("密文被改动必须解密失败（GCM 认证）")
	}
}

func TestDecryptRejectsPlaintext(t *testing.T) {
	key, _ := FromHex(strings.Repeat("ab", 32))
	if _, err := key.Decrypt(`{"app_id":"wx1"}`); err == nil {
		t.Fatal("非密文必须拒绝")
	}
}
