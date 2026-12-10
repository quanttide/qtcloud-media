//! qtcloud-media provider：render / publish / 账号 / 主题 四动词薄服务。
//!
//! 定位（商业化架构，2026-10-31 拍板）：CLI 与 studio 永远免费、本地资产
//! 永远在 XDG；provider 是可收费的薄云服务——多账号托管、批量发布、
//! 发布记录审计。
//!
//! 持久化分两界：
//!   - **provider 私有持久化**（账号、发布记录）只经 [`store`]：`file` 给
//!     本地开发（各 scope 的 `data/`，已 gitignore），`oss` 给生产（桶
//!     `qtcloud-media-provider`，凭证缺了启动即失败，不静默降级）
//!   - **与 CLI 共用的本地正本**（草稿接力 meta、主题）留 XDG 目录——
//!     CLI 直接读写同一份，挪走就断了接力
//!
//! 本 crate 直接依赖 qtcloud-media-cli 复用其排版引擎与微信客户端
//! （家族 provider 为 Go；此处不重写第三份排版实现，单源优先于语言惯例）。

pub mod config;
pub mod crypto;
pub mod store;
pub mod version;

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::Arc;

use anyhow::Context;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use axum::response::{IntoResponse, Response};
use axum::routing::{get, post, put};
use axum::{Json, Router};
use qtcloud_media_cli::{drafts, paths};
use serde::{Deserialize, Serialize};

/// 发布记录的对象键（file：`<path>/records.jsonl`；oss：桶内同名对象）。
const RECORDS_KEY: &str = "records.jsonl";
/// 账号表的对象键（单对象整份覆盖，file 下 600 权限）。
const ACCOUNTS_KEY: &str = "accounts.json";

#[derive(Clone)]
pub struct AppState {
    /// XDG state 根：`~/.local/state/qtcloud-media`（旧正本迁移来源）
    pub state: PathBuf,
    /// XDG data 根：`~/.local/share/qtcloud-media`（themes 与 CLI 共用）
    pub data: PathBuf,
    records: store::Store,
    accounts: store::Store,
    lock: store::StoreLock,
    /// 账号表加密密钥：Some = 落盘密文，None = 明文（兼容旧存储）
    secret_key: Option<crypto::SecretKey>,
}

impl AppState {
    pub fn from_config(cfg: config::Config) -> Result<Self, store::StoreError> {
        let state = Self::build(paths::state_dir(), paths::data_dir(), cfg)?;
        // 启动封存：密文没钥匙 / 钥匙不对 → 拒绝启动；有钥匙还有明文 → 就地转密文
        state.seal_accounts()?;
        Ok(state)
    }

    /// 构造两个数据集的 store。驱动不合法 / oss 凭证缺失在此报错，启动即失败。
    pub fn build(
        state: PathBuf,
        data: PathBuf,
        cfg: config::Config,
    ) -> Result<Self, store::StoreError> {
        let oss = store::OssCreds {
            endpoint: cfg.oss_endpoint.clone(),
            access_key_id: cfg.oss_access_key_id.clone(),
            access_key_secret: cfg.oss_access_key_secret.clone(),
        };
        let base = store::StoreConfig {
            driver: cfg.store_driver.clone(),
            path: cfg.store_path.clone(),
            key: String::new(),
        };
        // 密钥：配置期已校验过格式（config::load），这里只解析成键对象
        let secret_key = if cfg.secret_key.is_empty() {
            None
        } else {
            Some(crypto::SecretKey::from_hex(&cfg.secret_key).map_err(store::StoreError::Config)?)
        };
        Ok(Self {
            state,
            records: store::Store::new(base.with_key(RECORDS_KEY), &oss)?,
            accounts: store::Store::new(base.with_key(ACCOUNTS_KEY), &oss)?,
            lock: store::StoreLock::default(),
            data,
            secret_key,
        })
    }

    /// 当前存储驱动（health 展示用）。
    pub fn driver(&self) -> &'static str {
        self.records.driver()
    }

    /// 账号表是否加密（health 与启动日志展示用）。
    pub fn secrets(&self) -> &'static str {
        if self.secret_key.is_some() {
            "encrypted"
        } else {
            "plaintext"
        }
    }

    /// 启动封存：store 里已有密文而 key 缺失/不对 → 拒绝启动（带病不跑）；
    /// key 在且表里还有明文 → 就地转密文（一次写，幂等）。
    /// 空存储起步时不写——首次读的旧正本迁移会自然走加密写入。
    fn seal_accounts(&self) -> Result<(), store::StoreError> {
        let Some(bytes) = self.accounts.load()? else {
            return Ok(());
        };
        let raw: BTreeMap<String, serde_json::Value> = serde_json::from_slice(&bytes)
            .map_err(|e| store::StoreError::Config(format!("账号表解析失败: {e}")))?;
        let mut has_plaintext = false;
        for (name, v) in &raw {
            match v {
                serde_json::Value::String(s) if crypto::is_encrypted(s) => {
                    let key = self.secret_key.as_ref().ok_or_else(|| {
                        store::StoreError::Config(
                            "账号表已加密但未配置 QTCLOUD_MEDIA_SECRET_KEY，拒绝启动".into(),
                        )
                    })?;
                    crypto::decrypt(key, s).map_err(|e| {
                        store::StoreError::Config(format!("账号「{name}」解密失败：{e}"))
                    })?;
                }
                serde_json::Value::String(s) => {
                    return Err(store::StoreError::Config(format!(
                        "账号「{name}」值格式不明（非 v1 密文）：{}…",
                        &s[..s.len().min(8)]
                    )));
                }
                _ => has_plaintext = true,
            }
        }
        if has_plaintext && self.secret_key.is_some() {
            let mut map = BTreeMap::new();
            for (name, v) in &raw {
                if v.is_object() {
                    let acc: Account = serde_json::from_value(v.clone()).map_err(|e| {
                        store::StoreError::Config(format!("账号「{name}」解析失败: {e}"))
                    })?;
                    map.insert(name.clone(), acc);
                }
            }
            let count = map.len();
            let sealed = self.encode_accounts(&map)?;
            self.accounts.save(&sealed)?;
            tracing::info!(count, "账号表含明文，已就地转密文");
        }
        Ok(())
    }

    fn legacy_records_path(&self) -> PathBuf {
        self.state.join("provider/records.jsonl")
    }

    fn legacy_accounts_dir(&self) -> PathBuf {
        self.state.join("provider/accounts")
    }

    // ── 发布记录 ────────────────────────────────────────────────

    /// 读全部记录。store 为空时把 XDG 旧正本一次性迁入（迁移只认 store 一次）。
    fn records_read(&self) -> Result<Vec<serde_json::Value>, ApiError> {
        match self.records.load()? {
            Some(bytes) => Ok(parse_record_lines(&bytes)),
            None => {
                let legacy =
                    std::fs::read_to_string(self.legacy_records_path()).unwrap_or_default();
                let rows = parse_record_lines(legacy.as_bytes());
                if !rows.is_empty() {
                    self.records_save(&rows)?;
                }
                Ok(rows)
            }
        }
    }

    fn records_save(&self, rows: &[serde_json::Value]) -> Result<(), ApiError> {
        let mut out = String::new();
        for row in rows {
            out.push_str(&row.to_string());
            out.push('\n');
        }
        self.records.save(out.as_bytes())?;
        Ok(())
    }

    // ── 账号 ────────────────────────────────────────────────────

    /// 读账号表。store 为空时把 XDG 旧账号目录（一账号一文件）迁入。
    /// 值分流：`enc:v1:` 密文解密（无 key / key 不对在此报错），对象明文直读
    ///（兼容旧存储；配了 key 后由保存路径或启动封存转密文）。
    fn accounts_read(&self) -> Result<BTreeMap<String, Account>, ApiError> {
        match self.accounts.load()? {
            Some(bytes) => {
                let raw: BTreeMap<String, serde_json::Value> = serde_json::from_slice(&bytes)
                    .map_err(|e| ApiError::internal(format!("账号表解析失败: {e}")))?;
                let mut out = BTreeMap::new();
                for (name, v) in raw {
                    let account = match v {
                        serde_json::Value::String(s) if crypto::is_encrypted(&s) => {
                            let key = self.secret_key.as_ref().ok_or_else(|| {
                                ApiError::internal(
                                    "账号表已加密但未配置 QTCLOUD_MEDIA_SECRET_KEY，无法解密",
                                )
                            })?;
                            let plain = crypto::decrypt(key, &s).map_err(|e| {
                                ApiError::internal(format!("账号「{name}」解密失败: {e}"))
                            })?;
                            serde_json::from_slice(&plain).map_err(|e| {
                                ApiError::internal(format!("账号「{name}」明文解析失败: {e}"))
                            })?
                        }
                        v => serde_json::from_value(v).map_err(|e| {
                            ApiError::internal(format!("账号「{name}」解析失败: {e}"))
                        })?,
                    };
                    out.insert(name, account);
                }
                Ok(out)
            }
            None => {
                let migrated = self.accounts_import_legacy()?;
                if !migrated.is_empty() {
                    self.accounts_save(&migrated)?;
                }
                Ok(migrated)
            }
        }
    }

    fn accounts_save(&self, map: &BTreeMap<String, Account>) -> Result<(), ApiError> {
        let bytes = self.encode_accounts(map)?;
        self.accounts.save(&bytes)?;
        Ok(())
    }

    /// 序列化账号表：配了 key 一律密文；没 key 明文落盘并警告（诚实降级，
    /// 不静默——没钥匙时把数据锁起来只会把自己锁外面）。
    fn encode_accounts(
        &self,
        map: &BTreeMap<String, Account>,
    ) -> Result<Vec<u8>, store::StoreError> {
        let mut out = BTreeMap::new();
        for (name, acc) in map {
            let value = match &self.secret_key {
                Some(key) => {
                    let plain = serde_json::to_vec(acc).map_err(|e| {
                        store::StoreError::Config(format!("账号「{name}」序列化失败: {e}"))
                    })?;
                    serde_json::Value::String(crypto::encrypt(key, &plain))
                }
                None => serde_json::to_value(acc).map_err(|e| {
                    store::StoreError::Config(format!("账号「{name}」序列化失败: {e}"))
                })?,
            };
            out.insert(name.clone(), value);
        }
        if self.secret_key.is_none() && !map.is_empty() {
            tracing::warn!("未配置 QTCLOUD_MEDIA_SECRET_KEY，账号以明文写入 store");
        }
        serde_json::to_vec_pretty(&out)
            .map_err(|e| store::StoreError::Config(format!("账号表序列化失败: {e}")))
    }

    fn accounts_import_legacy(&self) -> Result<BTreeMap<String, Account>, ApiError> {
        let dir = self.legacy_accounts_dir();
        let mut map = BTreeMap::new();
        if !dir.is_dir() {
            return Ok(map);
        }
        for entry in std::fs::read_dir(&dir)? {
            let path = entry?.path();
            let Some(stem) = path.file_stem().and_then(|s| s.to_str()) else {
                continue;
            };
            let Some(name) = path.extension().and_then(|s| s.to_str()) else {
                continue;
            };
            if name != "json" {
                continue;
            }
            let raw = std::fs::read_to_string(&path)?;
            let account: Account = serde_json::from_str(&raw)
                .map_err(|e| ApiError::internal(format!("旧账号 {stem} 解析失败: {e}")))?;
            map.insert(stem.to_string(), account);
        }
        Ok(map)
    }

    /// 取一个账号；不存在报 404，不伪装成别的错。
    fn load_account(&self, name: &str) -> Result<Account, ApiError> {
        check_name(name)?;
        let _guard = self.lock.lock()?;
        let map = self.accounts_read()?;
        map.get(name).cloned().ok_or_else(|| {
            ApiError::not_found(
                "account_not_found",
                format!("账号「{name}」不存在，先 PUT /accounts/{name}"),
            )
        })
    }
}

fn parse_record_lines(bytes: &[u8]) -> Vec<serde_json::Value> {
    std::str::from_utf8(bytes)
        .unwrap_or_default()
        .lines()
        .filter(|l| !l.trim().is_empty())
        .filter_map(|l| serde_json::from_str(l).ok())
        .collect()
}

pub fn router(state: AppState) -> Router {
    Router::new()
        .route("/health", get(health))
        .route("/render", post(render_md))
        .route("/publish", post(publish))
        .route("/accounts", get(list_accounts))
        .route("/accounts/{name}", put(put_account))
        .route("/themes", get(list_themes))
        .route("/themes/{name}", get(get_theme).put(put_theme))
        .route("/records", get(list_records))
        .route("/articles", get(list_articles))
        .route("/articles/{id}", get(get_article))
        .with_state(Arc::new(state))
}

// ── 错误：统一 {"error":{"code","message"}}，4xx/5xx 分开 ──────────

#[derive(Debug)]
pub struct ApiError {
    status: StatusCode,
    code: &'static str,
    message: String,
}

impl ApiError {
    pub fn bad_request(code: &'static str, message: impl Into<String>) -> Self {
        Self {
            status: StatusCode::BAD_REQUEST,
            code,
            message: message.into(),
        }
    }

    pub fn not_found(code: &'static str, message: impl Into<String>) -> Self {
        Self {
            status: StatusCode::NOT_FOUND,
            code,
            message: message.into(),
        }
    }

    pub fn internal(message: impl Into<String>) -> Self {
        Self {
            status: StatusCode::INTERNAL_SERVER_ERROR,
            code: "internal",
            message: message.into(),
        }
    }
}

impl From<serde_json::Error> for ApiError {
    fn from(e: serde_json::Error) -> Self {
        Self::bad_request("invalid_json", e.to_string())
    }
}

impl From<std::io::Error> for ApiError {
    fn from(e: std::io::Error) -> Self {
        if e.kind() == std::io::ErrorKind::NotFound {
            Self::not_found("not_found", e.to_string())
        } else {
            Self::internal(e.to_string())
        }
    }
}

impl From<anyhow::Error> for ApiError {
    fn from(e: anyhow::Error) -> Self {
        Self::internal(e.to_string())
    }
}

/// 存储失败一律报错（读不到 ≠ 0 条），不吞。
impl From<store::StoreError> for ApiError {
    fn from(e: store::StoreError) -> Self {
        Self::internal(e.to_string())
    }
}

impl IntoResponse for ApiError {
    fn into_response(self) -> Response {
        let body = Json(serde_json::json!({
            "error": { "code": self.code, "message": self.message }
        }));
        (self.status, body).into_response()
    }
}

// ── 账号 ────────────────────────────────────────────────────────

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Account {
    pub app_id: String,
    pub app_secret: String,
}

/// 名称只允许中英数字与连字符，防路径穿越。
fn check_name(name: &str) -> Result<(), ApiError> {
    if name.is_empty()
        || name.len() > 64
        || !name
            .chars()
            .all(|c| c.is_alphanumeric() || c == '-' || c == '_')
    {
        return Err(ApiError::bad_request(
            "invalid_name",
            format!("非法名称「{name}」：只允许中英文字母、数字、连字符、下划线，最长 64"),
        ));
    }
    Ok(())
}

async fn put_account(
    State(state): State<Arc<AppState>>,
    Path(name): Path<String>,
    Json(account): Json<Account>,
) -> Result<impl IntoResponse, ApiError> {
    check_name(&name)?;
    let st = (*state).clone();
    let task_name = name.clone();
    let driver = tokio::task::spawn_blocking(move || -> Result<String, ApiError> {
        let _guard = st.lock.lock()?;
        let mut map = st.accounts_read()?;
        map.insert(task_name, account);
        st.accounts_save(&map)?;
        Ok(st.accounts.driver().to_string())
    })
    .await
    .context("保存账号任务失败")??;
    Ok((
        StatusCode::CREATED,
        format!("账号「{name}」已保存（store 驱动：{driver}）"),
    ))
}

async fn list_accounts(State(state): State<Arc<AppState>>) -> Result<Json<Vec<String>>, ApiError> {
    let st = (*state).clone();
    let names = tokio::task::spawn_blocking(move || -> Result<Vec<String>, ApiError> {
        let _guard = st.lock.lock()?;
        Ok(st.accounts_read()?.keys().cloned().collect())
    })
    .await
    .context("读取账号列表失败")??;
    Ok(Json(names))
}

// ── 主题（与 CLI 共用 XDG data 目录）────────────────────────────

async fn list_themes(State(state): State<Arc<AppState>>) -> Result<Json<Vec<String>>, ApiError> {
    let dir = state.themes_dir();
    if !dir.is_dir() {
        return Ok(Json(vec![]));
    }
    let mut names: Vec<String> = std::fs::read_dir(&dir)?
        .filter_map(|e| e.ok())
        .filter_map(|e| e.file_name().to_str().map(str::to_owned))
        .filter(|f| f.ends_with(".toml"))
        .map(|f| f.trim_end_matches(".toml").to_string())
        .collect();
    names.sort();
    Ok(Json(names))
}

async fn get_theme(
    State(state): State<Arc<AppState>>,
    Path(name): Path<String>,
) -> Result<Response, ApiError> {
    check_name(&name)?;
    let path = state.themes_dir().join(format!("{name}.toml"));
    match std::fs::read_to_string(&path) {
        Ok(raw) => Ok(raw.into_response()),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Err(ApiError::not_found(
            "theme_not_found",
            format!("主题不存在：{}", path.display()),
        )),
        Err(e) => Err(e.into()),
    }
}

async fn put_theme(
    State(state): State<Arc<AppState>>,
    Path(name): Path<String>,
    body: String,
) -> Result<impl IntoResponse, ApiError> {
    check_name(&name)?;
    // 与 CLI 同一字段集的扁平 TOML；先按 CLI 的解析器校验再落盘
    toml::from_str::<toml::Table>(&body)
        .map_err(|e| ApiError::bad_request("invalid_theme", format!("主题不是合法 TOML: {e}")))?;
    let dir = state.themes_dir();
    std::fs::create_dir_all(&dir)?;
    let path = dir.join(format!("{name}.toml"));
    std::fs::write(&path, &body)?;
    Ok(format!(
        "主题「{name}」已保存（与 CLI 共用 {}）",
        path.display()
    ))
}

// ── render ─────────────────────────────────────────────────────

#[derive(Deserialize)]
pub struct RenderReq {
    pub markdown: String,
    #[serde(default)]
    pub theme: Option<String>,
}

async fn render_md(Json(req): Json<RenderReq>) -> Result<Json<serde_json::Value>, ApiError> {
    let html = tokio::task::spawn_blocking(move || -> Result<String, ApiError> {
        let theme_file = match &req.theme {
            Some(spec) => Some(paths::resolve_theme(spec).ok_or_else(|| {
                ApiError::bad_request(
                    "theme_not_found",
                    format!(
                        "找不到主题「{spec}」（查 {} 与 {} 下的 themes/）",
                        paths::data_dir().display(),
                        paths::config_dir().display()
                    ),
                )
            })?),
            None => None,
        };
        let theme = match &theme_file {
            Some(p) => qtcloud_media_cli::theme::Theme::load(p)
                .map_err(|e| ApiError::bad_request("invalid_theme", format!("{e}")))?,
            None => qtcloud_media_cli::theme::Theme::default(),
        };
        Ok(qtcloud_media_cli::render::render(&req.markdown, &theme))
    })
    .await
    .context("render 任务失败")??;
    Ok(Json(serde_json::json!({ "html": html })))
}

// ── publish ────────────────────────────────────────────────────

#[derive(Deserialize)]
pub struct PublishReq {
    /// 账号名（GET /accounts 列出的名字）
    pub account: String,
    pub markdown: String,
    #[serde(default)]
    pub theme: Option<String>,
    pub title: String,
    #[serde(default)]
    pub digest: String,
    #[serde(default)]
    pub author: String,
    #[serde(default)]
    pub source_url: String,
    /// 封面三选一：已有 media_id / base64 图片数据 / 图片 URL；都空则要求 draft 元数据已有封面
    #[serde(default)]
    pub thumb_media_id: Option<String>,
    #[serde(default)]
    pub thumb_data_b64: Option<String>,
    #[serde(default)]
    pub thumb_url: Option<String>,
    /// 草稿名（可选）：给定则走 XDG 草稿接力——带 media_id 更新同一篇
    #[serde(default)]
    pub draft: Option<String>,
}

#[derive(Serialize)]
pub struct PublishResult {
    pub media_id: String,
    /// "已推入"（新建）或"已更新"（接力）
    pub action: String,
}

async fn publish(
    State(state): State<Arc<AppState>>,
    Json(req): Json<PublishReq>,
) -> Result<Json<PublishResult>, ApiError> {
    let st = (*state).clone();
    let result = tokio::task::spawn_blocking(move || publish_blocking(st, req))
        .await
        .context("publish 任务失败")??;
    Ok(Json(result))
}

fn publish_blocking(state: AppState, req: PublishReq) -> Result<PublishResult, ApiError> {
    use qtcloud_media_cli::wechat::{Article, Wechat};

    let account = state.load_account(&req.account)?;
    let wechat = Wechat::authorize(&account.app_id, &account.app_secret)?;

    // 封面：media_id 直用；base64/URL 现场上传
    let thumb_media_id = if let Some(id) = req.thumb_media_id.filter(|s| !s.is_empty()) {
        id
    } else if let Some(b64) = req.thumb_data_b64.filter(|s| !s.is_empty()) {
        let bytes = base64::Engine::decode(
            &base64::engine::general_purpose::STANDARD,
            b64.trim_end_matches('\n'),
        )
        .map_err(|e| {
            ApiError::bad_request(
                "invalid_thumb_base64",
                format!("thumb_data_b64 解码失败: {e}"),
            )
        })?;
        let (ext, mime) = sniff_image(&bytes);
        wechat.upload_thumb_bytes(&bytes, &format!("cover.{ext}"), mime)?
    } else if let Some(url) = req.thumb_url.filter(|s| !s.is_empty()) {
        let bytes = reqwest_get_bytes(&url)?;
        let name = url
            .rsplit('/')
            .next()
            .unwrap_or("cover.jpg")
            .split('?')
            .next()
            .unwrap_or("cover.jpg");
        let mime = match name
            .rsplit('.')
            .next()
            .unwrap_or("")
            .to_ascii_lowercase()
            .as_str()
        {
            "png" => "image/png",
            "gif" => "image/gif",
            "webp" => "image/webp",
            _ => "image/jpeg",
        };
        wechat.upload_thumb_bytes(&bytes, name, mime)?
    } else if let Some(name) = &req.draft {
        drafts::load_meta(name).thumb
    } else {
        return Err(ApiError::bad_request(
            "missing_cover",
            "缺少封面：thumb_media_id / thumb_data_b64 / thumb_url 三选一",
        ));
    };

    // 草稿接力时先读旧 meta（可能带 media_id）
    let existing = req
        .draft
        .as_deref()
        .map(drafts::load_meta)
        .unwrap_or_default();

    let theme_file = match &req.theme {
        Some(spec) => Some(paths::resolve_theme(spec).ok_or_else(|| {
            ApiError::bad_request(
                "theme_not_found",
                format!(
                    "找不到主题「{spec}」（查 {} 与 {} 下的 themes/）",
                    paths::data_dir().display(),
                    paths::config_dir().display()
                ),
            )
        })?),
        None => None,
    };
    let theme = match &theme_file {
        Some(p) => qtcloud_media_cli::theme::Theme::load(p)
            .map_err(|e| ApiError::bad_request("invalid_theme", format!("{e}")))?,
        None => qtcloud_media_cli::theme::Theme::default(),
    };
    let html = qtcloud_media_cli::render::render(&req.markdown, &theme);

    let article = Article {
        title: req.title.clone(),
        author: req.author,
        digest: req.digest.clone(),
        content: html,
        content_source_url: req.source_url,
        thumb_media_id: thumb_media_id.clone(),
        need_open_comment: 0,
        only_fans_can_comment: 0,
    };
    let (media_id, action) = if existing.media_id.is_empty() {
        (wechat.add_draft(article)?, "已推入")
    } else {
        (wechat.update_draft(&existing.media_id, article)?, "已更新")
    };

    // 接力 meta 与发布记录（本地正本）
    if let Some(name) = &req.draft {
        drafts::save_meta(
            name,
            &drafts::DraftMeta {
                title: req.title.clone(),
                digest: req.digest.clone(),
                thumb: thumb_media_id.clone(),
                theme: req.theme.clone().unwrap_or_default(),
                media_id: media_id.clone(),
            },
        )?;
    }
    append_record(&state, &req.account, &req.title, &media_id, action)?;

    Ok(PublishResult {
        media_id,
        action: action.to_string(),
    })
}

fn reqwest_get_bytes(url: &str) -> anyhow::Result<Vec<u8>> {
    let resp = reqwest::blocking::get(url).with_context(|| format!("下载封面失败：{url}"))?;
    if !resp.status().is_success() {
        anyhow::bail!("下载封面失败：{url} → {}", resp.status());
    }
    Ok(resp.bytes()?.to_vec())
}

/// 按魔数字节嗅探图片类型（base64 封面没有文件名可依）。
fn sniff_image(bytes: &[u8]) -> (&'static str, &'static str) {
    match bytes {
        [0x89, b'P', b'N', b'G', ..] => ("png", "image/png"),
        [0xFF, 0xD8, 0xFF, ..] => ("jpg", "image/jpeg"),
        [b'G', b'I', b'F', b'8', ..] => ("gif", "image/gif"),
        [b'R', b'I', b'F', b'F', .., b'W', b'E', b'B', b'P'] => ("webp", "image/webp"),
        _ => ("jpg", "image/jpeg"),
    }
}

fn append_record(
    state: &AppState,
    account: &str,
    title: &str,
    media_id: &str,
    action: &str,
) -> Result<(), ApiError> {
    let _guard = state.lock.lock()?;
    let record = serde_json::json!({
        "ts": std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_secs())
            .unwrap_or(0),
        "account": account,
        "title": title,
        "media_id": media_id,
        "action": action,
    });
    let mut rows = state.records_read()?;
    rows.push(record);
    state.records_save(&rows)
}

async fn list_records(
    State(state): State<Arc<AppState>>,
) -> Result<Json<Vec<serde_json::Value>>, ApiError> {
    let st = (*state).clone();
    let rows = tokio::task::spawn_blocking(move || -> Result<Vec<serde_json::Value>, ApiError> {
        let _guard = st.lock.lock()?;
        st.records_read()
    })
    .await
    .context("读取发布记录失败")??;
    Ok(Json(rows))
}

// ── 历史文章（微信 freepublish 发布能力）──────────────────────────

#[derive(Deserialize)]
pub struct AccountQuery {
    pub account: String,
}

#[derive(Deserialize)]
pub struct ArticleQuery {
    pub account: String,
    /// 通道：draft（缺省）/ publish；draft 时 id 为 media_id，publish 时为 article_id
    #[serde(default)]
    pub source: Option<String>,
}

#[derive(Deserialize)]
pub struct ArticlesQuery {
    pub account: String,
    /// 通道：draft＝草稿箱（缺省，历史文章的草稿正本），publish＝已发布（需账号有发布能力）
    #[serde(default)]
    pub source: Option<String>,
    #[serde(default)]
    pub offset: u32,
    #[serde(default = "default_count")]
    pub count: u32,
}

fn default_count() -> u32 {
    10
}

/// 按通道取历史文章：draft 走草稿箱，publish 走 freepublish（未授权账号报 48001）。
fn fetch_history(
    account: &Account,
    source: Option<&str>,
    offset: u32,
    count: u32,
) -> anyhow::Result<(Vec<qtcloud_media_cli::wechat::PubArticle>, u64)> {
    use qtcloud_media_cli::wechat::Wechat;

    let wechat = Wechat::authorize(&account.app_id, &account.app_secret)?;
    match source.unwrap_or("draft") {
        "publish" => wechat.freepublish_list(offset, count),
        _ => wechat.draft_list(offset, count),
    }
}

#[derive(Serialize)]
pub struct ArticleSummary {
    pub article_id: String,
    pub title: String,
    pub digest: String,
    pub publish_time: u64,
    pub url: String,
}

async fn list_articles(
    State(state): State<Arc<AppState>>,
    Query(q): Query<ArticlesQuery>,
) -> Result<Json<serde_json::Value>, ApiError> {
    let st = (*state).clone();
    let (items, total) = tokio::task::spawn_blocking(
        move || -> Result<(Vec<qtcloud_media_cli::wechat::PubArticle>, u64), ApiError> {
            let account = st.load_account(&q.account)?;
            let source = q.source.clone();
            fetch_history(&account, source.as_deref(), q.offset, q.count)
                .map_err(|e| ApiError::internal(format!("拉取历史文章失败: {e}")))
        },
    )
    .await
    .context("history 任务失败")??;
    let items: Vec<ArticleSummary> = items
        .into_iter()
        .map(|a| ArticleSummary {
            article_id: a.article_id,
            title: a.title,
            digest: a.digest,
            publish_time: a.publish_time,
            url: a.url,
        })
        .collect();
    Ok(Json(serde_json::json!({ "total": total, "items": items })))
}

async fn get_article(
    State(state): State<Arc<AppState>>,
    Path(id): Path<String>,
    Query(q): Query<ArticleQuery>,
) -> Result<Json<serde_json::Value>, ApiError> {
    let st = (*state).clone();
    let article = tokio::task::spawn_blocking(move || {
        let account = st.load_account(&q.account)?;
        use qtcloud_media_cli::wechat::Wechat;

        let wechat = Wechat::authorize(&account.app_id, &account.app_secret)?;
        match q.source.as_deref().unwrap_or("draft") {
            "publish" => wechat.freepublish_get(&id),
            _ => wechat.draft_get(&id),
        }
        .map_err(|e| ApiError::internal(format!("拉取文章失败: {e}")))
    })
    .await
    .context("history 任务失败")??;
    Ok(Json(serde_json::to_value(article)?))
}

impl AppState {
    fn themes_dir(&self) -> PathBuf {
        self.data.join("themes")
    }
}

async fn health(State(state): State<Arc<AppState>>) -> Json<serde_json::Value> {
    Json(serde_json::json!({
        "status": "ok",
        "service": "qtcloud-media-provider",
        "version": version::VERSION,
        "store": state.driver(),
        "accounts_encrypted": state.secrets() == "encrypted",
        "xdg": {
            "state": paths::state_dir().display().to_string(),
            "data": paths::data_dir().display().to_string(),
        }
    }))
}

#[cfg(test)]
mod tests {
    use super::*;
    use axum::body::Body;
    use axum::http::Request;
    use tempfile::TempDir;
    use tower::ServiceExt;

    fn setup() -> (TempDir, AppState) {
        let tmp = tempfile::tempdir().unwrap();
        let mut cfg = config::Config::defaults();
        // 测试的 store 落临时目录，绝不碰 CWD 下的 data/ 与真实 XDG
        cfg.store_path = tmp.path().join("store").display().to_string();
        let state =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        (tmp, state)
    }

    async fn send_json(app: &Router, method: &str, uri: &str, body: &str) -> Response {
        let req = Request::builder()
            .method(method)
            .uri(uri)
            .header("content-type", "application/json")
            .body(Body::from(body.to_string()))
            .unwrap();
        app.clone().oneshot(req).await.unwrap()
    }

    async fn body_json(resp: Response) -> serde_json::Value {
        let bytes = axum::body::to_bytes(resp.into_body(), 65536).await.unwrap();
        serde_json::from_slice(&bytes).unwrap()
    }

    #[tokio::test]
    async fn health_reports_version_and_store() {
        let (_tmp, state) = setup();
        let resp = router(state)
            .oneshot(
                Request::builder()
                    .uri("/health")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert_eq!(resp.status(), StatusCode::OK);
        let v = body_json(resp).await;
        assert_eq!(v["version"], version::VERSION);
        assert_eq!(v["store"], "file");
    }

    #[tokio::test]
    async fn account_put_then_list() {
        let (_tmp, state) = setup();
        let app = router(state);
        let resp = send_json(
            &app,
            "PUT",
            "/accounts/main",
            r#"{"app_id":"wx123","app_secret":"s"}"#,
        )
        .await;
        assert_eq!(resp.status(), StatusCode::CREATED);
        let resp = app
            .oneshot(
                Request::builder()
                    .uri("/accounts")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        let bytes = axum::body::to_bytes(resp.into_body(), 1024).await.unwrap();
        assert_eq!(
            serde_json::from_slice::<Vec<String>>(&bytes).unwrap(),
            vec!["main"]
        );
    }

    #[tokio::test]
    async fn account_rejects_path_traversal_with_error_shape() {
        let (_tmp, state) = setup();
        let app = router(state);
        let resp = send_json(
            &app,
            "PUT",
            "/accounts/..%2Fetc",
            r#"{"app_id":"a","app_secret":"b"}"#,
        )
        .await;
        assert_eq!(resp.status(), StatusCode::BAD_REQUEST);
        // 统一错误形状：{"error":{"code","message"}}
        let v = body_json(resp).await;
        assert_eq!(v["error"]["code"], "invalid_name");
        assert!(v["error"]["message"].is_string());
    }

    #[tokio::test]
    async fn theme_put_get_list() {
        let (_tmp, state) = setup();
        let app = router(state);
        let req = Request::builder()
            .method("PUT")
            .uri("/themes/brand")
            .body(Body::from("body_color = \"#333333\"\n"))
            .unwrap();
        let resp = app.clone().oneshot(req).await.unwrap();
        assert_eq!(resp.status(), StatusCode::OK);
        let resp = app
            .oneshot(
                Request::builder()
                    .uri("/themes/brand")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert_eq!(resp.status(), StatusCode::OK);
    }

    #[tokio::test]
    async fn theme_missing_is_404() {
        let (_tmp, state) = setup();
        let app = router(state);
        let resp = app
            .oneshot(
                Request::builder()
                    .uri("/themes/nope")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert_eq!(resp.status(), StatusCode::NOT_FOUND);
        let v = body_json(resp).await;
        assert_eq!(v["error"]["code"], "theme_not_found");
    }

    #[tokio::test]
    async fn render_endpoint_produces_html() {
        let (_tmp, state) = setup();
        let app = router(state);
        let resp = send_json(
            &app,
            "POST",
            "/render",
            r##"{"markdown":"# 标题\n\n正文段落"}"##,
        )
        .await;
        assert_eq!(resp.status(), StatusCode::OK);
        let v = body_json(resp).await;
        let html = v["html"].as_str().unwrap();
        assert!(html.contains("正文段落"));
        assert!(!html.contains("<h1"), "首段 H1 不应进正文（公众号规则）");
    }

    #[tokio::test]
    async fn articles_require_account() {
        let (_tmp, state) = setup();
        let app = router(state);
        let resp = app
            .oneshot(
                Request::builder()
                    .uri("/articles?account=missing")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert_eq!(resp.status(), StatusCode::NOT_FOUND);
        let v = body_json(resp).await;
        assert_eq!(v["error"]["code"], "account_not_found");
    }

    #[tokio::test]
    async fn records_append_then_list() {
        let (_tmp, state) = setup();
        append_record(&state, "main", "标题", "MID1", "已推入").unwrap();
        append_record(&state, "main", "标题2", "MID2", "已更新").unwrap();
        let app = router(state);
        let resp = app
            .oneshot(
                Request::builder()
                    .uri("/records")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        let v: Vec<serde_json::Value> = serde_json::from_value(body_json(resp).await).unwrap();
        assert_eq!(v.len(), 2);
        assert_eq!(v[1]["action"], "已更新");
    }

    #[tokio::test]
    async fn legacy_records_migrate_into_store() {
        let (tmp, state) = setup();
        // 旧正本在 XDG state 的 provider/ 下
        let legacy_dir = tmp.path().join("state/provider");
        std::fs::create_dir_all(&legacy_dir).unwrap();
        std::fs::write(
            legacy_dir.join("records.jsonl"),
            "{\"ts\":1,\"account\":\"main\",\"title\":\"旧\",\"media_id\":\"M1\",\"action\":\"已推入\"}\n",
        )
        .unwrap();
        let rows = state.records_read().unwrap();
        assert_eq!(rows.len(), 1, "旧正本应被读出");
        // 迁移后 store 里已有正本
        assert!(state.records.load().unwrap().is_some());
        // 再读走 store，不再依赖旧文件
        std::fs::remove_file(legacy_dir.join("records.jsonl")).unwrap();
        assert_eq!(state.records_read().unwrap().len(), 1);
    }

    #[tokio::test]
    async fn legacy_accounts_migrate_into_store() {
        let (tmp, state) = setup();
        let legacy_dir = tmp.path().join("state/provider/accounts");
        std::fs::create_dir_all(&legacy_dir).unwrap();
        std::fs::write(
            legacy_dir.join("main.json"),
            r#"{"app_id":"wx1","app_secret":"s"}"#,
        )
        .unwrap();
        let map = state.accounts_read().unwrap();
        assert_eq!(map.get("main").unwrap().app_id, "wx1");
        assert!(state.accounts.load().unwrap().is_some(), "迁移后落 store");
    }

    // ── 账号信封加密 ──────────────────────────────────────────

    fn setup_with_key(key_hex: &str) -> (TempDir, AppState) {
        let tmp = tempfile::tempdir().unwrap();
        let mut cfg = config::Config::defaults();
        cfg.store_path = tmp.path().join("store").display().to_string();
        cfg.secret_key = key_hex.to_string();
        let state =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        (tmp, state)
    }

    fn sample_account() -> BTreeMap<String, Account> {
        let mut map = BTreeMap::new();
        map.insert(
            "main".to_string(),
            Account {
                app_id: "wx64afc7b20ab719ec".into(),
                app_secret: "top-secret-value".into(),
            },
        );
        map
    }

    #[test]
    fn accounts_saved_encrypted_and_read_back() {
        let (tmp, state) = setup_with_key(&"ab".repeat(32));
        state.accounts_save(&sample_account()).unwrap();

        let raw = std::fs::read_to_string(tmp.path().join("store/accounts.json")).unwrap();
        assert!(raw.contains("enc:v1:"), "落盘必须是密文：{raw}");
        assert!(!raw.contains("top-secret-value"), "明文不能落盘");
        assert!(!raw.contains("wx64afc7b20ab719ec"), "账号值整体加密");

        let back = state.accounts_read().unwrap();
        assert_eq!(back.get("main").unwrap().app_secret, "top-secret-value");
        assert_eq!(state.secrets(), "encrypted");
    }

    #[test]
    fn ciphertext_without_key_refuses_to_start() {
        let (tmp, _with_key) = setup_with_key(&"ab".repeat(32));
        _with_key.accounts_save(&sample_account()).unwrap();

        // 同一个 store，换无 key 的进程打开 → 拒绝启动
        let mut cfg = config::Config::defaults();
        cfg.store_path = tmp.path().join("store").display().to_string();
        let no_key =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        let err = no_key.seal_accounts().unwrap_err();
        assert!(
            format!("{err}").contains("QTCLOUD_MEDIA_SECRET_KEY"),
            "错误要指明缺钥匙：{err}"
        );
        assert_eq!(no_key.secrets(), "plaintext");
    }

    #[test]
    fn wrong_key_refuses_to_start() {
        let (tmp, _a) = setup_with_key(&"ab".repeat(32));
        _a.accounts_save(&sample_account()).unwrap();

        let mut cfg = config::Config::defaults();
        cfg.store_path = tmp.path().join("store").display().to_string();
        cfg.secret_key = "cd".repeat(32);
        let wrong =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        let err = wrong.seal_accounts().unwrap_err();
        assert!(
            format!("{err}").contains("解密失败"),
            "key 不对要报解密失败：{err}"
        );
    }

    #[test]
    fn plaintext_gets_sealed_when_key_appears() {
        // 阶段一：没 key，明文写入（现状兼容）
        let (tmp, plain_state) = setup();
        plain_state.accounts_save(&sample_account()).unwrap();
        let raw = std::fs::read_to_string(tmp.path().join("store/accounts.json")).unwrap();
        assert!(raw.contains("top-secret-value"), "没钥匙时保持明文");

        // 阶段二：配了 key 重启 → 启动封存就地转密文，读回一致
        let mut cfg = config::Config::defaults();
        cfg.store_path = tmp.path().join("store").display().to_string();
        cfg.secret_key = "ab".repeat(32);
        let sealed =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        sealed.seal_accounts().unwrap();
        let raw = std::fs::read_to_string(tmp.path().join("store/accounts.json")).unwrap();
        assert!(raw.contains("enc:v1:"), "配钥匙后应转密文");
        assert!(!raw.contains("top-secret-value"));
        let back = sealed.accounts_read().unwrap();
        assert_eq!(back.get("main").unwrap().app_secret, "top-secret-value");
    }

    #[tokio::test]
    async fn legacy_migration_encrypts_when_key_set() {
        let tmp = tempfile::tempdir().unwrap();
        let legacy_dir = tmp.path().join("state/provider/accounts");
        std::fs::create_dir_all(&legacy_dir).unwrap();
        std::fs::write(
            legacy_dir.join("main.json"),
            r#"{"app_id":"wx1","app_secret":"s"}"#,
        )
        .unwrap();
        let mut cfg = config::Config::defaults();
        cfg.store_path = tmp.path().join("store").display().to_string();
        cfg.secret_key = "ab".repeat(32);
        let state =
            AppState::build(tmp.path().join("state"), tmp.path().join("data"), cfg).unwrap();
        let map = state.accounts_read().unwrap();
        assert_eq!(map.get("main").unwrap().app_secret, "s");
        let raw = std::fs::read_to_string(tmp.path().join("store/accounts.json")).unwrap();
        assert!(raw.contains("enc:v1:"), "迁移进 store 就该是密文");
        assert!(!raw.contains("\"app_secret\""), "值不能是明文对象");
    }

    #[test]
    fn sniffs_image_magic_bytes() {
        assert_eq!(
            sniff_image(&[0x89, b'P', b'N', b'G', 0, 0]),
            ("png", "image/png")
        );
        assert_eq!(
            sniff_image(&[0xFF, 0xD8, 0xFF, 0xE0]),
            ("jpg", "image/jpeg")
        );
        assert_eq!(sniff_image(b"GIF89a.."), ("gif", "image/gif"));
        assert_eq!(sniff_image(b"RIFF\0\0\0\0WEBP"), ("webp", "image/webp"));
        assert_eq!(sniff_image(b"unknown"), ("jpg", "image/jpeg"));
    }
}
