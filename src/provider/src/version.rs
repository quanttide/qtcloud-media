//! 版本单一事实源：`Cargo.toml` 的 `version`（发版时改）。
//!
//! CI 在 `provider/v*` 标签上校验它与 `CHANGELOG.md` 小节同号，
//! 与 tag 不一致则流水线直接失败——版本号不由 agent 决定。

/// 当前版本（编译期取自 `CARGO_PKG_VERSION`）。
pub const VERSION: &str = env!("CARGO_PKG_VERSION");
