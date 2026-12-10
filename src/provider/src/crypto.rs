//! 账号信封加密：AES-256-GCM，密文进 store、密钥住 `QTCLOUD_MEDIA_SECRET_KEY`。
//!
//! 分居原则：钥匙与锁不同居——密钥只从配置来（本机 shell / FC 控制台环境变量），
//! 不写进数据文件、不进 git、不进 terraform（tfstate 会存明文）。这样盘、备份、
//! 桶对象单独失守时拿不到 `app_secret`；运行时服务被攻破则任何应用层加密都
//! 无意义（明文必须在内存里才能调微信接口），不在本模块防护范围。
//!
//! 密文格式：`enc:v1:<nonce_b64>:<ciphertext_b64>`——前缀识别，store 里
//! 与明文值并存（迁移兼容：读识别、写加密，配了 key 后首次写入自动转密文）。

use aes_gcm::aead::{Aead, KeyInit, OsRng};
use aes_gcm::{Aes256Gcm, Key, Nonce};
use rand_core::RngCore;

/// 密文前缀。v1 是格式版本，换算法或参数时起 v2 并保留 v1 解密路径。
const PREFIX: &str = "enc:v1:";
const NONCE_LEN: usize = 12;

/// 32 字节加密密钥。不实现 Debug——防止配置结构体被打印时把钥匙带进日志。
#[derive(Clone)]
pub struct SecretKey([u8; 32]);

impl std::fmt::Debug for SecretKey {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("SecretKey([redacted])")
    }
}

impl SecretKey {
    /// 64 字符 hex（`openssl rand -hex 32` 生成）。格式不对直接报错——
    /// 配置期失败，不等到加密时才炸。
    pub fn from_hex(s: &str) -> Result<Self, String> {
        let t = s.trim();
        if t.len() != 64 {
            return Err(format!("必须是 64 位 hex（32 字节），当前 {} 位", t.len()));
        }
        let bytes = t.as_bytes();
        let mut out = [0u8; 32];
        for (i, pair) in bytes.chunks_exact(2).enumerate() {
            let hex = std::str::from_utf8(pair).map_err(|_| "含非 ASCII 字符".to_string())?;
            out[i] = u8::from_str_radix(hex, 16).map_err(|_| format!("非法 hex 字符对：{hex}"))?;
        }
        Ok(Self(out))
    }
}

/// 值是否已是密文（读路径分流：密文解、明文直读）。
pub fn is_encrypted(value: &str) -> bool {
    value.starts_with(PREFIX)
}

/// 加密一段字节，返回 `enc:v1:...` 形式的字符串。AES-GCM 认证加密：
/// 密钥不对或密文被改动，解密一律失败（不吐半真半假的明文）。
pub fn encrypt(key: &SecretKey, plain: &[u8]) -> String {
    let cipher = Aes256Gcm::new(Key::<Aes256Gcm>::from_slice(&key.0));
    let mut nonce = [0u8; NONCE_LEN];
    OsRng.fill_bytes(&mut nonce);
    let ct = cipher
        .encrypt(Nonce::from_slice(&nonce), plain)
        .expect("AES-GCM 加密只在明文超长时失败，账号 JSON 远达不到");
    format!("{PREFIX}{}:{}", b64(&nonce), b64(&ct))
}

/// 解密 `enc:v1:...` 字符串。格式坏、密钥不对、被篡改都归为一类明确错误。
pub fn decrypt(key: &SecretKey, value: &str) -> Result<Vec<u8>, String> {
    let rest = value
        .strip_prefix(PREFIX)
        .ok_or_else(|| "不是 v1 密文格式".to_string())?;
    let (n, c) = rest
        .split_once(':')
        .ok_or_else(|| "密文缺 nonce 段".to_string())?;
    let nonce = b64dec(n)?;
    if nonce.len() != NONCE_LEN {
        return Err(format!("nonce 长度 {}，应为 {NONCE_LEN}", nonce.len()));
    }
    let ct = b64dec(c)?;
    let cipher = Aes256Gcm::new(Key::<Aes256Gcm>::from_slice(&key.0));
    cipher
        .decrypt(Nonce::from_slice(&nonce), ct.as_slice())
        .map_err(|_| "解密失败：密钥不对或密文被改动".to_string())
}

fn b64(bytes: &[u8]) -> String {
    use base64::Engine as _;
    base64::engine::general_purpose::STANDARD.encode(bytes)
}

fn b64dec(s: &str) -> Result<Vec<u8>, String> {
    use base64::Engine as _;
    base64::engine::general_purpose::STANDARD
        .decode(s)
        .map_err(|e| format!("base64 解码失败：{e}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn key() -> SecretKey {
        SecretKey::from_hex(&"ab".repeat(32)).unwrap()
    }

    #[test]
    fn from_hex_rejects_bad_input() {
        assert!(SecretKey::from_hex("short").is_err(), "长度不对要报错");
        assert!(
            SecretKey::from_hex(&"zz".repeat(32)).is_err(),
            "非 hex 字符要报错"
        );
        assert!(SecretKey::from_hex(&"ab".repeat(32)).is_ok());
        assert!(
            SecretKey::from_hex(&format!(" {} ", "ab".repeat(32))).is_ok(),
            "允许首尾空白"
        );
    }

    #[test]
    fn roundtrip_and_prefix() {
        let plain = r#"{"app_id":"wx123","app_secret":"s3cret"}"#;
        let enc = encrypt(&key(), plain.as_bytes());
        assert!(is_encrypted(&enc));
        assert!(!enc.contains("s3cret"), "密文里不能出现明文");
        let back = decrypt(&key(), &enc).unwrap();
        assert_eq!(String::from_utf8(back).unwrap(), plain);
    }

    #[test]
    fn wrong_key_or_tamper_fails() {
        let enc = encrypt(&key(), b"secret-bytes");
        let other = SecretKey::from_hex(&"cd".repeat(32)).unwrap();
        assert!(decrypt(&other, &enc).is_err(), "换 key 必须失败");

        // 改动密文最后一段的一个字符 → 认证失败
        let mut tampered = enc.clone();
        let last = tampered.pop().unwrap();
        tampered.push(if last == 'A' { 'B' } else { 'A' });
        assert!(decrypt(&key(), &tampered).is_err(), "篡改必须失败");

        assert!(decrypt(&key(), "plaintext").is_err(), "非密文走解密要报错");
    }

    #[test]
    fn debug_never_leaks_key() {
        let k = key();
        assert!(!format!("{k:?}").contains("ab"), "Debug 必须打码");
    }
}
