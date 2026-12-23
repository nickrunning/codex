# Codex Response Hooks for Linux x64

Based on upstream rust-v0.180.0. No TUI modifications. Launch with CODEX_RESPONSE_METADATA=1 to include response_metadata on completed PostModelRequest events. Omitted by default. All trusted handlers for that event can receive it.

Fields include version, transport, server_model, top_p, temperature, stream_ms (reader duration, not total request latency), headers_available and headers. Only x-codex-safety-buffering-enabled and x-codex-safety-buffering-faster-model are eligible for export. No request headers, cookies or response text are added. Missing values may be null. WebSocket only uses metadata for this response, never handshake headers. A missing header pair cannot prove a model change. Failed and cancelled attempts keep the upstream payload.

Each push changing codex-rs or this build workflow on mod/response-hooks publishes a separate hooks-v0.180.0-rN package. Existing default branch, Latest, and Health r2 remain independent.
