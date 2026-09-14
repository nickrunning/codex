use super::*;
use crate::AuthCredentialsStoreMode;
use crate::AuthKeyringBackendKind;
use crate::CodexAuth;
use crate::auth::login_with_api_key;
use pretty_assertions::assert_eq;

#[tokio::test]
#[serial_test::serial(codex_auth_env)]
async fn reload_applies_immediately_without_waiting_for_turns() {
    let home = tempfile::tempdir().unwrap();
    let old = CodexAuth::from_api_key("old");
    let manager = AuthManager::from_auth_for_testing_with_home(old.clone(), home.path().into());
    login_with_api_key(
        home.path(),
        "new",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )
    .unwrap();
    manager.retain_auth_for_turn().await;
    let reload = manager.try_reload_from_storage().await.unwrap().unwrap();
    assert!(reload.changed);
    assert_eq!(manager.auth_cached(), Some(CodexAuth::from_api_key("new")));
    drop(reload);
}

#[tokio::test]
#[serial_test::serial(codex_auth_env)]
async fn reload_preserves_auth_on_partial_write_but_applies_deletion() {
    let home = tempfile::tempdir().unwrap();
    let old = CodexAuth::from_api_key("old");
    let manager = AuthManager::from_auth_for_testing_with_home(old.clone(), home.path().into());
    let path = home.path().join("auth.json");
    std::fs::write(&path, "{").unwrap();
    assert!(manager.try_reload_from_storage().await.is_err());
    assert_eq!(manager.auth_cached(), Some(old));
    std::fs::remove_file(path).unwrap();
    let reload = manager.try_reload_from_storage().await.unwrap().unwrap();
    assert!(reload.changed);
    assert_eq!(manager.auth_cached(), None);
}
