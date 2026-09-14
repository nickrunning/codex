use super::*;
use codex_config::LoaderOverrides;
use codex_config::test_support::CloudConfigBundleFixture;
use codex_login::AuthCredentialsStoreMode;
use codex_login::AuthKeyringBackendKind;
use codex_login::login_with_api_key;
use pretty_assertions::assert_eq;

#[tokio::test]
async fn reload_replaces_previous_accounts_cloud_requirements() -> anyhow::Result<()> {
    let home = tempfile::tempdir()?;
    let config_manager = ConfigManager::new_for_tests(
        home.path().into(),
        Vec::new(),
        LoaderOverrides::without_managed_config_for_tests(),
        CloudConfigBundleFixture::loader_with_enterprise_requirement("model_provider = 'openai'"),
    );
    let config = Arc::new(
        config_manager
            .load_latest_config(/*fallback_cwd*/ None)
            .await?,
    );
    assert!(
        config_manager
            .current_cloud_config_bundle()
            .get()
            .await?
            .is_some()
    );
    let auth = AuthManager::from_auth_for_testing_with_home(
        CodexAuth::from_api_key("old"),
        home.path().into(),
    );
    login_with_api_key(
        home.path(),
        "new",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )?;
    let (tx, mut rx) = tokio::sync::mpsc::channel(/*buffer*/ 16);
    let reloader = AuthReloader {
        auth,
        config,
        config_manager: config_manager.clone(),
        outgoing: Arc::new(OutgoingMessageSender::new(
            tx,
            codex_analytics::AnalyticsEventsClient::disabled(),
        )),
        thread_manager: None,
        shutdown: CancellationToken::new(),
    };
    assert!(reloader.reload().await);
    assert_eq!(
        config_manager.current_cloud_config_bundle().get().await?,
        None
    );
    assert!(rx.try_recv().is_ok());
    Ok(())
}
