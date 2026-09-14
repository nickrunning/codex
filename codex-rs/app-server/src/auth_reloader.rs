//! Apply external credential changes at a shared idle boundary.

use crate::auth_mode::auth_mode_to_api;
use crate::config_manager::ConfigManager;
use crate::outgoing_message::OutgoingMessageSender;
use codex_app_server_protocol::AccountUpdatedNotification;
use codex_app_server_protocol::ServerNotification;
use codex_core::config::Config;
use codex_login::AuthManager;
use codex_login::CodexAuth;
use std::sync::Arc;
use std::time::Duration;
use tokio_util::sync::CancellationToken;

#[cfg(test)]
#[path = "auth_reloader_tests.rs"]
mod tests;

pub(crate) struct AuthReloader {
    auth: Arc<AuthManager>,
    config: Arc<Config>,
    config_manager: ConfigManager,
    outgoing: Arc<OutgoingMessageSender>,
    thread_manager: Option<Arc<codex_core::ThreadManager>>,
    shutdown: CancellationToken,
}

impl AuthReloader {
    pub(crate) fn start(
        auth: Arc<AuthManager>,
        config: Arc<Config>,
        config_manager: ConfigManager,
        outgoing: Arc<OutgoingMessageSender>,
        thread_manager: Option<Arc<codex_core::ThreadManager>>,
    ) -> Arc<Self> {
        let shutdown = CancellationToken::new();
        let reloader = Arc::new(Self {
            auth,
            config,
            config_manager,
            outgoing,
            thread_manager,
            shutdown: shutdown.clone(),
        });
        let weak = Arc::downgrade(&reloader);
        let auth_path = reloader.config.codex_home.join("auth.json");
        tokio::spawn(async move {
            let mut previous = None;
            let mut applied = None;
            loop {
                tokio::select! {
                    _ = shutdown.cancelled() => break,
                    _ = tokio::time::sleep(Duration::from_millis(/*millis*/ 250)) => {}
                }
                let state = match tokio::fs::metadata(&auth_path).await {
                    Ok(metadata) => Some((metadata.len(), metadata.modified().ok())),
                    Err(error) if error.kind() == std::io::ErrorKind::NotFound => None,
                    Err(_) => continue,
                };
                // Require two stable observations to debounce replacement/partial writes.
                // Busy turns and failed reads leave the change pending for another attempt.
                if previous.as_ref() == Some(&state) && applied.as_ref() != Some(&state) {
                    let Some(reloader) = weak.upgrade() else {
                        break;
                    };
                    if reloader.reload().await {
                        applied = Some(state);
                    }
                }
                previous = Some(state);
            }
        });
        reloader
    }

    pub(crate) async fn reload(&self) -> bool {
        let guard = match self.auth.try_reload_from_storage().await {
            Ok(Some(guard)) => guard,
            Ok(None) => return false,
            Err(error) => {
                tracing::debug!(%error, "auth reload failed; retaining cached credentials");
                return false;
            }
        };
        if guard.changed {
            // Keep the exclusive guard until new turns can see consistent account state.
            self.config_manager.replace_cloud_config_bundle_loader(
                Arc::clone(&self.auth),
                self.config.chatgpt_base_url.clone(),
                self.config.http_client_factory(),
            );
            self.config_manager
                .sync_default_client_residency_requirement()
                .await;
            if let Some(thread_manager) = &self.thread_manager {
                thread_manager.reset_all_cached_websocket_sessions().await;
            }
            let auth = self.auth.auth_cached();
            self.outgoing
                .send_server_notification(ServerNotification::AccountUpdated(
                    AccountUpdatedNotification {
                        auth_mode: auth
                            .as_ref()
                            .map(CodexAuth::api_auth_mode)
                            .map(auth_mode_to_api),
                        plan_type: auth.as_ref().and_then(CodexAuth::account_plan_type),
                    },
                ))
                .await;
        }
        true
    }

    pub(crate) fn shutdown(&self) {
        self.shutdown.cancel();
    }
}

impl Drop for AuthReloader {
    fn drop(&mut self) {
        self.shutdown();
    }
}
