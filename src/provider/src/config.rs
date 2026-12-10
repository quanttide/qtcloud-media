//! 三段式配置：默认值 → 可选 JSON 文件（`CONFIG_PATH`）→ 环境变量逐项覆盖。
//!
//! 环境变量前缀 `QTCLOUD_MEDIA_`（与二进制同名的 `<应用>` 短名），对象存储凭证
//! 走组织统一前缀 `QTCLOUD_OSS_*`。每项都有默认值，只有「不给就起不来」的
//! 必需项例外：`store_driver=oss` 时 OSS 凭证缺了直接启动失败，不给空默认、
//! 不静默降级到 `file`。

use std::path::Path;

/// 对象存储默认桶名（命名表：数据桶 `<应用>-provider`，私有）。
pub const DEFAULT_OSS_BUCKET: &str = "qtcloud-media-provider";

#[derive(Debug, Clone)]
pub struct Config {
    /// 监听地址（`QTCLOUD_MEDIA_ADDR`）
    pub addr: String,
    /// 存储驱动（`QTCLOUD_MEDIA_STORE_DRIVER`）：file（默认）/ oss
    pub store_driver: String,
    /// 存储位置（`QTCLOUD_MEDIA_STORE_PATH`）：file 为目录、oss 为桶名；
    /// 缺省时按驱动解析——file 用 `data`（各 scope 的本地开发目录），oss 用默认桶名
    pub store_path: String,
    /// 对象存储端点（`QTCLOUD_OSS_ENDPOINT`）
    pub oss_endpoint: String,
    /// 对象存储凭证（`QTCLOUD_OSS_ACCESS_KEY_ID` / `QTCLOUD_OSS_ACCESS_KEY_SECRET`）
    pub oss_access_key_id: String,
    pub oss_access_key_secret: String,
    /// 账号表加密密钥（`QTCLOUD_MEDIA_SECRET_KEY`）：64 位 hex（`openssl rand -hex 32`）。
    /// 空 = 不加密（兼容旧存储）；非空必须格式合法，否则拒绝启动。
    /// 注意：钥匙与锁要分居——别把它写进与数据同盘的 CONFIG_PATH 文件，
    /// 本机放 shell 环境变量、FC 放控制台环境变量（不走 terraform，tfstate 会存明文）。
    pub secret_key: String,
    /// 日志格式（`QTCLOUD_MEDIA_LOG_FORMAT`）：text（默认）/ json；容器里用 json
    pub log_format: String,
}

/// 文件与环境变量都只出现可缺省字段，覆盖顺序在 [`Config::load`] 里定。
#[derive(Debug, Default, serde::Deserialize)]
#[serde(default)]
struct Partial {
    addr: Option<String>,
    store_driver: Option<String>,
    store_path: Option<String>,
    oss_endpoint: Option<String>,
    oss_access_key_id: Option<String>,
    oss_access_key_secret: Option<String>,
    secret_key: Option<String>,
    log_format: Option<String>,
}

impl Partial {
    fn overlay(&mut self, next: Partial) {
        macro_rules! take {
            ($($f:ident),*) => { $( if next.$f.is_some() { self.$f = next.$f; } )* };
        }
        take!(
            addr,
            store_driver,
            store_path,
            oss_endpoint,
            oss_access_key_id,
            oss_access_key_secret,
            secret_key,
            log_format
        );
    }

    fn from_env() -> Partial {
        fn var(key: &str) -> Option<String> {
            std::env::var(key).ok().filter(|v| !v.is_empty())
        }
        Partial {
            addr: var("QTCLOUD_MEDIA_ADDR"),
            store_driver: var("QTCLOUD_MEDIA_STORE_DRIVER"),
            store_path: var("QTCLOUD_MEDIA_STORE_PATH"),
            oss_endpoint: var("QTCLOUD_OSS_ENDPOINT"),
            oss_access_key_id: var("QTCLOUD_OSS_ACCESS_KEY_ID"),
            oss_access_key_secret: var("QTCLOUD_OSS_ACCESS_KEY_SECRET"),
            secret_key: var("QTCLOUD_MEDIA_SECRET_KEY"),
            log_format: var("QTCLOUD_MEDIA_LOG_FORMAT"),
        }
    }
}

impl Config {
    /// 无环境读取的默认配置（测试与 `build` 用）。
    pub fn defaults() -> Config {
        Config {
            addr: "127.0.0.1:8787".into(),
            store_driver: "file".into(),
            store_path: "data".into(),
            oss_endpoint: "https://oss-cn-hangzhou.aliyuncs.com".into(),
            oss_access_key_id: String::new(),
            oss_access_key_secret: String::new(),
            secret_key: String::new(),
            log_format: "text".into(),
        }
    }

    /// 三段式加载并校验。任何一段不合法都返回错误——启动即失败，不带病跑。
    pub fn load() -> Result<Config, String> {
        let mut merged = Partial::default();

        // 段二：可选 JSON 文件
        if let Some(path) = std::env::var("CONFIG_PATH").ok().filter(|p| !p.is_empty()) {
            let raw = std::fs::read_to_string(Path::new(&path))
                .map_err(|e| format!("读取配置文件 {path} 失败: {e}"))?;
            let from_file: Partial = serde_json::from_str(&raw)
                .map_err(|e| format!("配置文件 {path} 不是合法 JSON: {e}"))?;
            merged.overlay(from_file);
        }

        // 段三：环境变量逐项覆盖
        merged.overlay(Partial::from_env());

        let defaults = Self::defaults();
        let store_driver = merged
            .store_driver
            .unwrap_or(defaults.store_driver)
            .to_lowercase();
        if store_driver != "file" && store_driver != "oss" {
            return Err(format!(
                "未知的 store 驱动：{store_driver}（只支持 file / oss）"
            ));
        }
        // store_path 缺省按驱动解析：file 用本地开发目录，oss 用命名表的默认桶名
        let store_path = merged
            .store_path
            .unwrap_or_else(|| match store_driver.as_str() {
                "oss" => DEFAULT_OSS_BUCKET.to_string(),
                _ => defaults.store_path,
            });
        if store_path.is_empty() {
            return Err("store_path 不能为空".into());
        }

        let cfg = Config {
            addr: merged.addr.unwrap_or(defaults.addr),
            store_driver,
            store_path,
            oss_endpoint: merged
                .oss_endpoint
                .unwrap_or(defaults.oss_endpoint)
                .trim_end_matches('/')
                .to_string(),
            oss_access_key_id: merged.oss_access_key_id.unwrap_or_default(),
            oss_access_key_secret: merged.oss_access_key_secret.unwrap_or_default(),
            secret_key: merged.secret_key.unwrap_or_default(),
            log_format: merged
                .log_format
                .unwrap_or(defaults.log_format)
                .to_lowercase(),
        };
        if cfg.log_format != "text" && cfg.log_format != "json" {
            return Err(format!(
                "未知的日志格式：{}（只支持 text / json）",
                cfg.log_format
            ));
        }

        // 密钥格式校验：非空就必须是 64 位 hex——配置期失败，不等到加密时才
        if !cfg.secret_key.is_empty() {
            crate::crypto::SecretKey::from_hex(&cfg.secret_key).map_err(|e| {
                format!("QTCLOUD_MEDIA_SECRET_KEY 不合法：{e}（生成：openssl rand -hex 32）")
            })?;
        }

        // 必需项：oss 驱动的凭证缺了让进程启动失败，不给空默认
        if cfg.store_driver == "oss"
            && (cfg.oss_access_key_id.is_empty() || cfg.oss_access_key_secret.is_empty())
        {
            return Err(
                "store_driver=oss 但 OSS 凭证未配置（QTCLOUD_OSS_ACCESS_KEY_ID / \
                 QTCLOUD_OSS_ACCESS_KEY_SECRET），拒绝启动"
                    .into(),
            );
        }
        Ok(cfg)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{Mutex, OnceLock};

    /// 环境变量是进程级共享的：读配置的测试全部持同一把锁，避免互相踩。
    fn env_lock() -> &'static Mutex<()> {
        static LOCK: OnceLock<Mutex<()>> = OnceLock::new();
        LOCK.get_or_init(|| Mutex::new(()))
    }

    // edition 2024 里 set_var/remove_var 是 unsafe：环境变量是进程级状态。
    // 这里安全的前提是上面那把锁——测试进程内所有 Config::load 读环境也持它。
    fn set_var(key: &str, value: &str) {
        unsafe { std::env::set_var(key, value) }
    }
    fn remove_var(key: &str) {
        unsafe { std::env::remove_var(key) }
    }

    #[test]
    fn defaults_are_file_driver() {
        let cfg = Config::defaults();
        assert_eq!(cfg.store_driver, "file");
        assert_eq!(cfg.store_path, "data");
        assert_eq!(cfg.log_format, "text");
    }

    #[test]
    fn load_rejects_unknown_driver() {
        let _g = env_lock().lock().unwrap();
        set_var("QTCLOUD_MEDIA_STORE_DRIVER", "redis");
        let err = Config::load().unwrap_err();
        remove_var("QTCLOUD_MEDIA_STORE_DRIVER");
        assert!(err.contains("未知的 store 驱动"), "err = {err}");
    }

    #[test]
    fn load_rejects_oss_without_credentials() {
        let _g = env_lock().lock().unwrap();
        set_var("QTCLOUD_MEDIA_STORE_DRIVER", "oss");
        remove_var("QTCLOUD_OSS_ACCESS_KEY_ID");
        remove_var("QTCLOUD_OSS_ACCESS_KEY_SECRET");
        let err = Config::load().unwrap_err();
        remove_var("QTCLOUD_MEDIA_STORE_DRIVER");
        assert!(err.contains("凭证未配置"), "err = {err}");
    }

    #[test]
    fn file_overrides_default_and_env_overrides_file() {
        let _g = env_lock().lock().unwrap();
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("config.json");
        std::fs::write(&path, r#"{"addr":"127.0.0.1:9999","log_format":"json"}"#).unwrap();

        set_var("CONFIG_PATH", path.to_str().unwrap());
        remove_var("QTCLOUD_MEDIA_ADDR");
        let cfg = Config::load().unwrap();
        assert_eq!(cfg.addr, "127.0.0.1:9999", "文件段覆盖默认值");
        assert_eq!(cfg.log_format, "json");

        // 环境变量覆盖文件
        set_var("QTCLOUD_MEDIA_ADDR", "127.0.0.1:7777");
        let cfg = Config::load().unwrap();
        assert_eq!(cfg.addr, "127.0.0.1:7777", "环境段覆盖文件段");
        remove_var("CONFIG_PATH");
        remove_var("QTCLOUD_MEDIA_ADDR");
    }

    #[test]
    fn load_rejects_bad_secret_key() {
        let _g = env_lock().lock().unwrap();
        set_var("QTCLOUD_MEDIA_SECRET_KEY", "not-a-64-hex");
        let err = Config::load().unwrap_err();
        remove_var("QTCLOUD_MEDIA_SECRET_KEY");
        assert!(err.contains("SECRET_KEY 不合法"), "err = {err}");
    }

    #[test]
    fn load_accepts_empty_secret_key() {
        let _g = env_lock().lock().unwrap();
        remove_var("QTCLOUD_MEDIA_SECRET_KEY");
        let cfg = Config::load().unwrap();
        assert_eq!(cfg.secret_key, "", "空 = 不加密，兼容旧存储");
    }

    #[test]
    fn oss_default_bucket_when_path_unset() {
        let _g = env_lock().lock().unwrap();
        set_var("QTCLOUD_MEDIA_STORE_DRIVER", "oss");
        set_var("QTCLOUD_OSS_ACCESS_KEY_ID", "ak");
        set_var("QTCLOUD_OSS_ACCESS_KEY_SECRET", "sk");
        let cfg = Config::load().unwrap();
        assert_eq!(cfg.store_path, DEFAULT_OSS_BUCKET, "oss 缺省桶名按命名表");
        remove_var("QTCLOUD_MEDIA_STORE_DRIVER");
        remove_var("QTCLOUD_OSS_ACCESS_KEY_ID");
        remove_var("QTCLOUD_OSS_ACCESS_KEY_SECRET");
    }
}
