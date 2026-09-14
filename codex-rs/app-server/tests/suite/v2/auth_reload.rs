use anyhow::Result;
use app_test_support::MockResponsesConfig;
use app_test_support::TestAppServer;
use codex_app_server_protocol::AccountUpdatedNotification;
use codex_app_server_protocol::ClientRequest;
use codex_app_server_protocol::ThreadStartParams;
use codex_app_server_protocol::TurnCompletedNotification;
use codex_app_server_protocol::TurnStartParams;
use codex_app_server_protocol::TurnStartResponse;
use codex_app_server_protocol::UserInput;
use codex_login::AuthCredentialsStoreMode;
use codex_login::AuthKeyringBackendKind;
use codex_login::login_with_api_key;
use core_test_support::responses;
use core_test_support::streaming_sse::StreamingSseChunk;
use core_test_support::streaming_sse::start_streaming_sse_server;
use pretty_assertions::assert_eq;
use std::time::Duration;
use tempfile::TempDir;
use tokio::sync::oneshot;
use tokio::time::timeout;

const TIMEOUT: Duration = Duration::from_secs(/*secs*/ 30);

#[tokio::test]
async fn auth_reload_waits_for_other_thread_then_updates_without_new_input() -> Result<()> {
    let (release, gate) = oneshot::channel();
    let final_chunk = || StreamingSseChunk {
        gate: None,
        body: responses::sse(vec![
            responses::ev_response_created("response"),
            responses::ev_completed("response"),
        ]),
    };
    let (server, _) = start_streaming_sse_server(vec![
        vec![StreamingSseChunk {
            gate: Some(gate),
            ..final_chunk()
        }],
        vec![final_chunk()],
        vec![final_chunk()],
    ])
    .await;
    let home = TempDir::new()?;
    MockResponsesConfig::new(server.uri())
        .with_provider_name("OpenAI")
        .with_provider_config("requires_openai_auth = true\nsupports_websockets = false")
        .with_root_config("cli_auth_credentials_store = \"file\"")
        .write(home.path())?;
    login_with_api_key(
        home.path(),
        "old",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )?;
    let mut app = TestAppServer::builder()
        .with_codex_home(home.path())
        .build_initialized()
        .await?;
    let first = app.start_thread(ThreadStartParams::default()).await?.thread;
    let _: TurnStartResponse = app
        .request(|request_id| ClientRequest::TurnStart {
            request_id,
            params: TurnStartParams {
                thread_id: first.id,
                input: vec![UserInput::Text {
                    text: "wait".into(),
                    text_elements: vec![],
                }],
                ..Default::default()
            },
        })
        .await?;
    timeout(TIMEOUT, server.wait_for_request_count(/*count*/ 1)).await?;
    login_with_api_key(
        home.path(),
        "new",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )?;
    // A new thread and turn must not switch the credentials of the running first thread.
    let second = app.start_thread(ThreadStartParams::default()).await?.thread;
    let _: TurnStartResponse = app
        .request(|request_id| ClientRequest::TurnStart {
            request_id,
            params: TurnStartParams {
                thread_id: second.id.clone(),
                input: vec![UserInput::Text {
                    text: "still old".into(),
                    text_elements: vec![],
                }],
                ..Default::default()
            },
        })
        .await?;
    let _: TurnCompletedNotification =
        timeout(TIMEOUT, app.read_notification("turn/completed")).await??;
    // Also give the file poller a chance to observe the change while the first turn is active.
    assert!(
        timeout(
            Duration::from_secs(/*secs*/ 1),
            app.read_notification::<AccountUpdatedNotification>("account/updated")
        )
        .await
        .is_err()
    );
    release.send(()).unwrap();
    let _: AccountUpdatedNotification =
        timeout(TIMEOUT, app.read_notification("account/updated")).await??;
    let _: TurnStartResponse = app
        .request(|request_id| ClientRequest::TurnStart {
            request_id,
            params: TurnStartParams {
                thread_id: second.id,
                input: vec![UserInput::Text {
                    text: "now new".into(),
                    text_elements: vec![],
                }],
                ..Default::default()
            },
        })
        .await?;
    timeout(TIMEOUT, server.wait_for_request_count(/*count*/ 3)).await?;
    let requests = server.request_headers().await;
    let auth_headers: Vec<_> = requests
        .iter()
        .map(|request| {
            request
                .lines()
                .find(|line| line.to_ascii_lowercase().starts_with("authorization:"))
                .unwrap()
                .to_ascii_lowercase()
        })
        .collect();
    assert_eq!(
        auth_headers,
        vec![
            "authorization: bearer old",
            "authorization: bearer old",
            "authorization: bearer new"
        ]
    );
    server.shutdown().await;
    Ok(())
}

#[tokio::test]
async fn auth_reload_recovers_partial_write_and_notifies_logout_while_idle() -> Result<()> {
    let home = TempDir::new()?;
    std::fs::write(
        home.path().join("config.toml"),
        "cli_auth_credentials_store = \"file\"\n",
    )?;
    login_with_api_key(
        home.path(),
        "old",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )?;
    let mut app = TestAppServer::builder()
        .with_codex_home(home.path())
        .build_initialized()
        .await?;
    std::fs::write(home.path().join("auth.json"), "{")?;
    assert!(
        timeout(
            Duration::from_secs(/*secs*/ 1),
            app.read_notification::<AccountUpdatedNotification>("account/updated")
        )
        .await
        .is_err()
    );
    login_with_api_key(
        home.path(),
        "new",
        AuthCredentialsStoreMode::File,
        AuthKeyringBackendKind::default(),
    )?;
    let notification: AccountUpdatedNotification =
        timeout(TIMEOUT, app.read_notification("account/updated")).await??;
    assert_eq!(
        notification,
        AccountUpdatedNotification {
            auth_mode: Some(codex_app_server_protocol::AuthMode::ApiKey),
            plan_type: None,
        }
    );
    std::fs::remove_file(home.path().join("auth.json"))?;
    let notification: AccountUpdatedNotification =
        timeout(TIMEOUT, app.read_notification("account/updated")).await??;
    assert_eq!(
        notification,
        AccountUpdatedNotification {
            auth_mode: None,
            plan_type: None
        }
    );
    Ok(())
}
