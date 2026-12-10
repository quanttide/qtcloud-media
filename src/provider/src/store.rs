//! 持久化唯一入口：`Store` 接口 + `Config{Driver, Path, Key}` + 按驱动分发。
//!
//! 两个驱动同一轮写完：
//!   - `file`：本地 JSON/JSONL 文件（默认，本地开发用——目录是各 scope 的
//!     `data/`，已 gitignore；生产不用，FC 容器只有 `/tmp` 可写、实例回收即失）
//!   - `oss`：阿里云 OSS 整对象读写（生产——桶名 `<应用>-provider`、私有，
//!     凭证 `QTCLOUD_OSS_*` 缺了启动即失败，不静默降级到 `file`）
//!
//! 读契约：对象/文件不存在返回 `Ok(None)`（空存储起步）；其余错误一律 `Err`——
//! 「读不到」不能伪装成「0 条」。

use std::io::ErrorKind;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::SystemTime;

use hmac::{Hmac, Mac};
use sha1::Sha1;

/// 存储错误。启动期的配置错误与运行期的读写失败分开表达，都不得吞掉。
#[derive(Debug)]
pub enum StoreError {
    /// 配置不合法（未知驱动、桶名为空、oss 凭证缺失等）——启动即失败
    Config(String),
    /// 本地文件读写失败
    Io(std::io::Error),
    /// OSS 请求失败（网络、非 2xx）
    Oss(String),
}

impl std::fmt::Display for StoreError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            StoreError::Config(m) => write!(f, "store 配置错误: {m}"),
            StoreError::Io(e) => write!(f, "store 本地读写失败: {e}"),
            StoreError::Oss(m) => write!(f, "store OSS 失败: {m}"),
        }
    }
}
impl std::error::Error for StoreError {}

impl From<std::io::Error> for StoreError {
    fn from(e: std::io::Error) -> Self {
        StoreError::Io(e)
    }
}

/// OSS 凭证（endpoint 无密文，凭证两件套 + 端点）。
#[derive(Debug, Clone)]
pub struct OssCreds {
    pub endpoint: String,
    pub access_key_id: String,
    pub access_key_secret: String,
}

impl OssCreds {
    pub fn is_configured(&self) -> bool {
        !self.access_key_id.is_empty() && !self.access_key_secret.is_empty()
    }
}

/// 驱动配置。`Path` 语义随驱动变：`file` 是本地目录，`oss` 是桶名；对象键在 `Key`。
#[derive(Debug, Clone)]
pub struct StoreConfig {
    pub driver: String,
    pub path: String,
    pub key: String,
}

impl StoreConfig {
    pub fn with_key(&self, key: &str) -> StoreConfig {
        StoreConfig {
            driver: self.driver.clone(),
            path: self.path.clone(),
            key: key.to_string(),
        }
    }
}

#[derive(Debug, Clone)]
pub enum Store {
    File {
        path: PathBuf,
    },
    Oss {
        endpoint: String,
        access_key_id: String,
        access_key_secret: String,
        bucket: String,
        key: String,
    },
}

impl Store {
    /// 按驱动分发。oss 的凭证缺失、未知驱动、空桶名都返回 `Config` 错误。
    pub fn new(cfg: StoreConfig, oss: &OssCreds) -> Result<Store, StoreError> {
        if cfg.key.is_empty() {
            return Err(StoreError::Config("对象键（key）不能为空".into()));
        }
        match cfg.driver.to_lowercase().as_str() {
            "" | "file" => {
                if cfg.path.is_empty() {
                    return Err(StoreError::Config("file 驱动的目录（path）不能为空".into()));
                }
                Ok(Store::File {
                    path: PathBuf::from(cfg.path).join(&cfg.key),
                })
            }
            "oss" => {
                if cfg.path.is_empty() {
                    return Err(StoreError::Config("oss 驱动的桶名（path）不能为空".into()));
                }
                if !oss.is_configured() {
                    // 启动即失败：宁可起不来，也不要带病上线后每条读写都 403
                    return Err(StoreError::Config(
                        "OSS 凭证未配置（QTCLOUD_OSS_ACCESS_KEY_ID / \
                         QTCLOUD_OSS_ACCESS_KEY_SECRET），拒绝启动"
                            .into(),
                    ));
                }
                Ok(Store::Oss {
                    endpoint: oss.endpoint.clone(),
                    access_key_id: oss.access_key_id.clone(),
                    access_key_secret: oss.access_key_secret.clone(),
                    bucket: cfg.path,
                    key: cfg.key,
                })
            }
            other => Err(StoreError::Config(format!(
                "未知的 store 驱动：{other}（只支持 file / oss）"
            ))),
        }
    }

    /// 驱动名（health 展示用，不含凭证）。
    pub fn driver(&self) -> &'static str {
        match self {
            Store::File { .. } => "file",
            Store::Oss { .. } => "oss",
        }
    }

    /// 整份读取。不存在（文件缺失 / OSS 404 / 空对象）返回 `Ok(None)`。
    pub fn load(&self) -> Result<Option<Vec<u8>>, StoreError> {
        match self {
            Store::File { path } => match std::fs::read(path) {
                Ok(bytes) if bytes.is_empty() => Ok(None),
                Ok(bytes) => Ok(Some(bytes)),
                Err(e) if e.kind() == ErrorKind::NotFound => Ok(None),
                Err(e) => Err(StoreError::Io(e)),
            },
            Store::Oss {
                endpoint,
                access_key_id,
                access_key_secret,
                bucket,
                key,
            } => {
                let url = format!("{endpoint}/{bucket}/{key}");
                let date = httpdate::fmt_http_date(SystemTime::now());
                let auth = authorization(access_key_secret, "GET", &date, bucket, key);
                let resp = reqwest::blocking::Client::new()
                    .get(&url)
                    .header("Date", &date)
                    .header("Authorization", format!("OSS {access_key_id}:{auth}"))
                    .send()
                    .map_err(|e| StoreError::Oss(format!("GET {url} 失败: {e}")))?;
                match resp.status().as_u16() {
                    200 => {
                        let body = resp
                            .bytes()
                            .map_err(|e| StoreError::Oss(format!("读取响应体失败: {e}")))?;
                        if body.is_empty() {
                            Ok(None)
                        } else {
                            Ok(Some(body.to_vec()))
                        }
                    }
                    404 => Ok(None),
                    code => Err(StoreError::Oss(format!(
                        "GET {url} → {code} {}",
                        truncate(resp.text().unwrap_or_default())
                    ))),
                }
            }
        }
    }

    /// 整份覆盖写。对象不存在则创建。
    pub fn save(&self, data: &[u8]) -> Result<(), StoreError> {
        match self {
            Store::File { path } => {
                if let Some(parent) = path.parent()
                    && !parent.as_os_str().is_empty()
                {
                    std::fs::create_dir_all(parent)?;
                }
                // 账号是凭据：文件一律 600；临时文件 + rename 原子替换，不留半截
                use std::io::Write;
                let tmp = path.with_extension("tmp");
                let mut f = std::fs::OpenOptions::new()
                    .write(true)
                    .create(true)
                    .truncate(true)
                    .open(&tmp)?;
                #[cfg(unix)]
                {
                    use std::os::unix::fs::PermissionsExt;
                    f.set_permissions(std::fs::Permissions::from_mode(0o600))?;
                }
                f.write_all(data)?;
                f.sync_all()?;
                std::fs::rename(&tmp, path)?;
                Ok(())
            }
            Store::Oss {
                endpoint,
                access_key_id,
                access_key_secret,
                bucket,
                key,
            } => {
                let url = format!("{endpoint}/{bucket}/{key}");
                let date = httpdate::fmt_http_date(SystemTime::now());
                let auth = authorization(access_key_secret, "PUT", &date, bucket, key);
                let resp = reqwest::blocking::Client::new()
                    .put(&url)
                    .header("Date", &date)
                    .header("Authorization", format!("OSS {access_key_id}:{auth}"))
                    .body(data.to_vec())
                    .send()
                    .map_err(|e| StoreError::Oss(format!("PUT {url} 失败: {e}")))?;
                let code = resp.status().as_u16();
                if (200..300).contains(&code) {
                    Ok(())
                } else {
                    Err(StoreError::Oss(format!(
                        "PUT {url} → {code} {}",
                        truncate(resp.text().unwrap_or_default())
                    )))
                }
            }
        }
    }
}

/// OSS V1 签名：`base64(HMAC-SHA1(sk, "VERB\n\n\nDate\n/bucket/key"))`。
fn authorization(secret: &str, verb: &str, date: &str, bucket: &str, key: &str) -> String {
    let mut mac = Hmac::<Sha1>::new_from_slice(secret.as_bytes()).expect("HMAC 接受任意长度 key");
    mac.update(format!("{verb}\n\n\n{date}\n/{bucket}/{key}").as_bytes());
    base64::Engine::encode(
        &base64::engine::general_purpose::STANDARD,
        mac.finalize().into_bytes(),
    )
}

fn truncate(s: String) -> String {
    let mut s: String = s.trim().chars().take(200).collect();
    if s.chars().count() == 200 {
        s.push('…');
    }
    s
}

/// 进程内互斥：file 驱动的读改写、oss 驱动的整对象覆盖都要串行，
/// 否则两个并发 publish 会丢一条记录。
#[derive(Clone, Default)]
pub struct StoreLock(Arc<Mutex<()>>);

impl StoreLock {
    pub fn lock(&self) -> Result<std::sync::MutexGuard<'_, ()>, StoreError> {
        self.0
            .lock()
            .map_err(|_| StoreError::Config("存储锁被污染（前一次持锁线程 panic）".into()))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashMap;

    fn file_store(dir: &std::path::Path, key: &str) -> Store {
        Store::new(
            StoreConfig {
                driver: "file".into(),
                path: dir.display().to_string(),
                key: key.into(),
            },
            &unconfigured(),
        )
        .unwrap()
    }

    fn unconfigured() -> OssCreds {
        OssCreds {
            endpoint: "https://oss-cn-hangzhou.aliyuncs.com".into(),
            access_key_id: String::new(),
            access_key_secret: String::new(),
        }
    }

    #[test]
    fn file_roundtrip_and_missing_is_none() {
        let dir = tempfile::tempdir().unwrap();
        let s = file_store(dir.path(), "records.jsonl");
        assert!(s.load().unwrap().is_none(), "不存在 → 空存储起步");
        s.save(b"a\nb\n").unwrap();
        assert_eq!(s.load().unwrap(), Some(b"a\nb\n".to_vec()));
        // 原子写不留临时文件
        assert_eq!(
            std::fs::read_dir(dir.path()).unwrap().count(),
            1,
            "只应有目标文件"
        );
    }

    #[test]
    fn unknown_driver_rejected() {
        let err = Store::new(
            StoreConfig {
                driver: "redis".into(),
                path: "x".into(),
                key: "k".into(),
            },
            &unconfigured(),
        )
        .unwrap_err();
        assert!(err.to_string().contains("未知的 store 驱动"));
    }

    #[test]
    fn oss_without_credentials_fails_fast() {
        let err = Store::new(
            StoreConfig {
                driver: "oss".into(),
                path: "bucket".into(),
                key: "k".into(),
            },
            &unconfigured(),
        )
        .unwrap_err();
        assert!(err.to_string().contains("凭证未配置"));
    }

    #[test]
    fn oss_rejects_empty_bucket() {
        let creds = OssCreds {
            endpoint: "http://127.0.0.1:1".into(),
            access_key_id: "ak".into(),
            access_key_secret: "sk".into(),
        };
        let err = Store::new(
            StoreConfig {
                driver: "oss".into(),
                path: String::new(),
                key: "k".into(),
            },
            &creds,
        )
        .unwrap_err();
        assert!(err.to_string().contains("桶名"));
    }

    // ── OSS 假服务（HEAD / GET / PUT）────────────────────────────

    /// 极简 HTTP 服务：按路径存对象，支持 PUT/GET/HEAD；`fail` 打开时一律 500。
    struct FakeOss {
        base: String,
        objects: Arc<Mutex<HashMap<String, Vec<u8>>>>,
        fail: Arc<Mutex<bool>>,
    }

    impl FakeOss {
        fn start() -> FakeOss {
            let objects: Arc<Mutex<HashMap<String, Vec<u8>>>> = Default::default();
            let fail: Arc<Mutex<bool>> = Default::default();
            let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
            let base = format!("http://{}", listener.local_addr().unwrap());
            let (objects_h, fail_h) = (objects.clone(), fail.clone());
            std::thread::spawn(move || {
                for stream in listener.incoming() {
                    let Ok(mut stream) = stream else { continue };
                    let objects = objects_h.clone();
                    let fail = fail_h.clone();
                    std::thread::spawn(move || {
                        let _ = handle(&mut stream, &objects, &fail);
                    });
                }
            });
            FakeOss {
                base,
                objects,
                fail,
            }
        }
    }

    fn handle(
        stream: &mut std::net::TcpStream,
        objects: &Mutex<HashMap<String, Vec<u8>>>,
        fail: &Mutex<bool>,
    ) -> std::io::Result<()> {
        use std::io::{Read, Write};
        let mut buf = Vec::new();
        let mut chunk = [0u8; 4096];
        // 读到头部结束
        let header_end = loop {
            let n = stream.read(&mut chunk)?;
            if n == 0 {
                return Ok(());
            }
            buf.extend_from_slice(&chunk[..n]);
            if let Some(pos) = find_subsequence(&buf, b"\r\n\r\n") {
                break pos + 4;
            }
        };
        let head = String::from_utf8_lossy(&buf[..header_end]).to_string();
        let mut lines = head.lines();
        let request_line = lines.next().unwrap_or_default().to_string();
        let mut parts = request_line.split_whitespace();
        let method = parts.next().unwrap_or_default().to_string();
        let path = parts.next().unwrap_or_default().to_string();
        let mut content_len = 0usize;
        for line in lines {
            if let Some(v) = line.to_ascii_lowercase().strip_prefix("content-length:") {
                content_len = v.trim().parse().unwrap_or(0);
            }
        }
        let mut body = buf[header_end..].to_vec();
        while body.len() < content_len {
            let n = stream.read(&mut chunk)?;
            if n == 0 {
                break;
            }
            body.extend_from_slice(&chunk[..n]);
        }

        // 假服务必须见到签名头（不校验算法，只断言签了）
        if !head.to_ascii_lowercase().contains("authorization: oss ") {
            let resp = b"HTTP/1.1 403 Forbidden\r\nContent-Length: 3\r\n\r\nno";
            stream.write_all(resp)?;
            return Ok(());
        }

        if *fail.lock().unwrap() {
            let resp = b"HTTP/1.1 500 Internal Server Error\r\nContent-Length: 5\r\n\r\nboom!";
            stream.write_all(resp)?;
            return Ok(());
        }

        let status_line = match method.as_str() {
            "PUT" => {
                objects.lock().unwrap().insert(path.clone(), body);
                "HTTP/1.1 200 OK"
            }
            "GET" => match objects.lock().unwrap().get(&path) {
                Some(_) => "HTTP/1.1 200 OK",
                None => "HTTP/1.1 404 Not Found",
            },
            "HEAD" => {
                if objects.lock().unwrap().contains_key(&path) {
                    "HTTP/1.1 200 OK"
                } else {
                    "HTTP/1.1 404 Not Found"
                }
            }
            _ => "HTTP/1.1 405 Method Not Allowed",
        };
        let payload = match method.as_str() {
            "GET" => objects
                .lock()
                .unwrap()
                .get(&path)
                .cloned()
                .unwrap_or_default(),
            _ => Vec::new(),
        };
        let resp = format!(
            "{status_line}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
            payload.len()
        );
        stream.write_all(resp.as_bytes())?;
        stream.write_all(&payload)?;
        Ok(())
    }

    fn find_subsequence(haystack: &[u8], needle: &[u8]) -> Option<usize> {
        haystack.windows(needle.len()).position(|w| w == needle)
    }

    #[test]
    fn oss_write_then_read_roundtrip() {
        let fake = FakeOss::start();
        let creds = OssCreds {
            endpoint: fake.base.clone(),
            access_key_id: "ak".into(),
            access_key_secret: "sk".into(),
        };
        let s = Store::new(
            StoreConfig {
                driver: "oss".into(),
                path: "qtcloud-media-provider".into(),
                key: "records.jsonl".into(),
            },
            &creds,
        )
        .unwrap();
        assert!(s.load().unwrap().is_none(), "对象不存在 → 空存储起步");
        s.save(b"[1,2,3]").unwrap();
        assert_eq!(s.load().unwrap(), Some(b"[1,2,3]".to_vec()));
        assert!(
            fake.objects
                .lock()
                .unwrap()
                .contains_key("/qtcloud-media-provider/records.jsonl")
        );
    }

    #[test]
    fn oss_read_failure_is_error_not_empty() {
        let fake = FakeOss::start();
        let creds = OssCreds {
            endpoint: fake.base,
            access_key_id: "ak".into(),
            access_key_secret: "sk".into(),
        };
        let s = Store::new(
            StoreConfig {
                driver: "oss".into(),
                path: "qtcloud-media-provider".into(),
                key: "records.jsonl".into(),
            },
            &creds,
        )
        .unwrap();
        s.save(b"x").unwrap();
        *fake.fail.lock().unwrap() = true;
        let err = s.load().unwrap_err();
        assert!(err.to_string().contains("500"), "err = {err}");
    }
}
