//! qtcloud-media provider 入口。
//!
//! 启动顺序固定：配置（三段式，不合法即退出）→ 日志 → store（驱动与凭证
//! 在此校验，oss 缺凭证启动失败）→ 路由 → 监听 → 信号优雅关闭。
//! 默认监听 127.0.0.1:8787（自用阶段无鉴权层，对外暴露前必须加鉴权）。
//! 监听地址用 `QTCLOUD_MEDIA_ADDR` 覆盖；容器/FC 里设 `0.0.0.0:8787`。

use qtcloud_media_provider::{AppState, config, router, version};

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    // 段一到段三：默认值 → CONFIG_PATH JSON → 环境变量；不合法直接退出
    let cfg = config::Config::load().map_err(|e| anyhow::anyhow!("配置错误: {e}"))?;
    init_log(&cfg.log_format)?;

    // store 驱动与 OSS 凭证校验：起不来就别起，不带病跑
    let state = AppState::from_config(cfg.clone()).map_err(|e| anyhow::anyhow!("{e}"))?;

    let listener = tokio::net::TcpListener::bind(&cfg.addr).await?;
    tracing::info!(
        version = version::VERSION,
        store = state.driver(),
        secrets = state.secrets(),
        addr = %cfg.addr,
        "qtcloud-media-provider 启动"
    );

    // 优雅关闭：信号后停接新连接、排空在途请求，10 秒上限后强制退出
    let serve = axum::serve(listener, router(state))
        .with_graceful_shutdown(wait_signal())
        .into_future();
    tokio::pin!(serve);
    tokio::select! {
        res = &mut serve => {
            res?;
            tracing::info!("已退出");
        }
        _ = async {
            wait_signal().await;
            tracing::info!("收到退出信号，优雅关闭（10 秒排空上限）");
            tokio::time::sleep(std::time::Duration::from_secs(10)).await;
        } => {
            tracing::error!("在途请求 10 秒未排空，强制退出");
            std::process::exit(1);
        }
    }
    Ok(())
}

/// 日志格式 text / json 可选（容器里用 json），级别走 `RUST_LOG`，缺省 info。
fn init_log(format: &str) -> anyhow::Result<()> {
    use tracing_subscriber::EnvFilter;
    let filter = EnvFilter::try_from_default_env().unwrap_or_else(|_| EnvFilter::new("info"));
    let builder = tracing_subscriber::fmt().with_env_filter(filter);
    if format == "json" {
        builder
            .json()
            .try_init()
            .map_err(|e| anyhow::anyhow!("日志初始化失败: {e}"))?;
    } else {
        builder
            .try_init()
            .map_err(|e| anyhow::anyhow!("日志初始化失败: {e}"))?;
    }
    Ok(())
}

/// Ctrl-C 或 SIGTERM。两处各持一个监听器：serve 的排空与 10 秒上限的计时。
async fn wait_signal() {
    let ctrl_c = async {
        tokio::signal::ctrl_c().await.expect("注册 Ctrl-C 处理失败");
    };
    #[cfg(unix)]
    let terminate = async {
        tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate())
            .expect("注册 SIGTERM 处理失败")
            .recv()
            .await;
    };
    #[cfg(not(unix))]
    let terminate = std::future::pending::<()>();

    tokio::select! {
        _ = ctrl_c => {},
        _ = terminate => {},
    }
}
