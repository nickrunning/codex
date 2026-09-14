//! Idle-only storage reloads, coordinated with every task sharing this manager.

use super::AuthManager;
use super::load_auth;
use super::validate_auth_restrictions;
use std::sync::Arc;
use tokio::sync::OwnedRwLockReadGuard;
use tokio::sync::OwnedRwLockWriteGuard;

#[cfg(test)]
#[path = "reload_tests.rs"]
mod tests;

/// Keeps new turns out until the caller has synchronized account-dependent state.
pub struct AuthReloadGuard {
    _guard: OwnedRwLockWriteGuard<()>,
    pub changed: bool,
}

impl AuthManager {
    /// Prevent automatic storage reloads for the lifetime of a running turn.
    /// Token refresh and explicit login/logout retain their existing behavior.
    pub async fn retain_auth_for_turn(&self) -> OwnedRwLockReadGuard<()> {
        Arc::clone(&self.auth_turn_lock).read_owned().await
    }

    /// Reload stored credentials only when all turns are idle. Read/parse failures
    /// leave cached credentials untouched; host-owned external auth is not replaced.
    /// Keep the returned guard alive while applying account-dependent side effects.
    pub async fn try_reload_from_storage(&self) -> std::io::Result<Option<AuthReloadGuard>> {
        let Ok(guard) = Arc::clone(&self.auth_turn_lock).try_write_owned() else {
            return Ok(None);
        };
        let mut result = AuthReloadGuard {
            _guard: guard,
            changed: false,
        };
        if self.external_auth_provider().is_some() {
            return Ok(Some(result));
        }
        let allowed_login_methods = self.allowed_login_methods();
        let workspaces = self.effective_chatgpt_workspaces();
        let auth = load_auth(
            &self.codex_home,
            self.enable_codex_api_key_env,
            self.auth_credentials_store_mode,
            Some(&allowed_login_methods),
            workspaces.as_deref(),
            self.chatgpt_base_url.as_deref(),
            self.keyring_backend_kind,
            self.agent_identity_authapi_base_url.as_deref(),
            &self.auth_route_config,
        )
        .await?;
        if let Some(auth) = &auth {
            validate_auth_restrictions(Some(&allowed_login_methods), workspaces.as_deref(), auth)
                .map_err(std::io::Error::other)?;
        }
        result.changed = !Self::auths_equal_for_refresh(self.auth_cached().as_ref(), auth.as_ref());
        self.set_cached_auth(auth);
        Ok(Some(result))
    }
}
