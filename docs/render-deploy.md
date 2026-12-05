# Deploy CLIProxyAPI v8 on Render

This guide prepares the project for [Render](https://render.com) with persistent
storage and headless OAuth login for **Antigravity** and **Codex**. Nothing needs
to be installed locally; you only need a Render account and (for persistence) a
Postgres database.

## 1. Why you need a database on Render

Render services have an **ephemeral filesystem** by default: everything written
to disk is lost on redeploy/restart (Render *Persistent Disks*, paid plans, can
preserve a mount path, but do not scale, disable zero-downtime deploys, and are
not a replacement for a database).

CLIProxyAPI persists **config + OAuth credentials**. By default it uses files
(`config.yaml`, `auths/*.json`). On Render you must use a remote store:

| Backend | How to enable | Notes |
| --- | --- | --- |
| **Supabase (managed Postgres)** | `PGSTORE_DSN=...` | Real Postgres; **works with no code changes**. Recommended per this request. |
| **Render Postgres (managed)** | `PGSTORE_DSN=<render internal connection string>` | Simplest on Render; private network. |
| **Git store** | `GITSTORE_GIT_URL`, `GITSTORE_GIT_TOKEN`, `GITSTORE_GIT_USERNAME`, `GITSTORE_GIT_BRANCH`, `GITSTORE_LOCAL_PATH` | `internal/store`. |
| **Object store (S3/MinIO)** | `OBJECTSTORE_ENDPOINT`, `OBJECTSTORE_BUCKET`, `OBJECTSTORE_ACCESS_KEY`, `OBJECTSTORE_SECRET_KEY`, `OBJECTSTORE_LOCAL_PATH` | `internal/store`. |
| **Render persistent disk** | paid plan, mount path | Keeps local files across restarts; **not** a DB; no scaling. |

### Turso vs Supabase

- **Supabase: supported.** It is managed Postgres. No adapter needed.
- **Render Postgres: supported.** Same reason.
- **Turso: NOT supported.** There is no SQLite/LibSQL driver. The store is
  `database/sql` + **pgx** Postgres and emits Postgres-only SQL (`JSONB`,
  `TIMESTAMPTZ`, `CREATE SCHEMA`, `pg_advisory_xact_lock`, `BOOLEAN`). Adding
  Turso would require a new backend implementing
  `sdk/cliproxy/auth.Store` (`List`/`Save`/`Delete`), config persistence,
  `CooldownStateStore` (`internal/store`), adding a LibSQL driver, and wiring it
  in `cmd/server/main.go`. Choose Supabase/Render Postgres instead.

## 2. Postgres persistence (`PGSTORE_*`)

Setting `PGSTORE_DSN` activates `internal/store.PostgresStore`. On boot it:

- connects with `pgx`, creates the schema and tables **automatically**
  (`CREATE TABLE IF NOT EXISTS`, advisory lock, `ensureRefreshSchema`);
- tables: `config_store`, `auth_store`, `cooldown_store`, plus refresh tables
  (default schema `public`, override with `PGSTORE_SCHEMA`);
- **bootstraps** config + auth from Postgres, then **mirrors** everything to a
  local spool dir (`PGSTORE_LOCAL_PATH`, default `<cwd>/pgstore`); Postgres is
  the source of truth, the local copy can be ephemeral.

Variables (`cmd/server/main.go`, `.env.example`):

```bash
PGSTORE_DSN=...            # required; presence switches on Postgres mode
PGSTORE_SCHEMA=public      # optional
PGSTORE_LOCAL_PATH=/tmp/cliproxy   # optional writable spool; ephemeral is fine
```

On Render set these as **secret environment variables**; do not commit the DSN.

### Supabase connection string

Supabase project -> **Connect**. Render is a **persistent backend**; many networks
are **IPv4**. Use **Shared pooler, session mode** (IPv4, port **5432**,
prepared statements + advisory locks supported). Require SSL.

```bash
PGSTORE_DSN=postgresql://postgres.<PROJECT-REF>:<DB-PASSWORD>@aws-0-<REGION>.pooler.supabase.com:5432/postgres?sslmode=require
```

- username for shared pooler is `postgres.<PROJECT-REF>`;
- `sslmode=require` (optionally `verify-full` + `sslrootcert=<supabase CA>`);
- **percent-encode** reserved characters in the password (`& # ? space` etc.);
- **Transaction pooler (port 6543) is not recommended**: it disables prepared
  statements. If forced, add `default_query_exec_mode=simple_protocol` (pgx).
  `pg_advisory_xact_lock` inside a transaction still works, but session-level
  features are limited; prefer session mode;
- **Direct connection** (`db.<PROJECT-REF>.supabase.co:5432`) needs IPv6 or the
  Supabase IPv4 add-on; prefer session pooler on Render;
- do **not** use Supabase's REST/Data API; this needs the Postgres wire string.

### Render Postgres connection string

Render dashboard -> your Postgres -> copy the **internal** connection string and
use it as `PGSTORE_DSN`. No Supabase needed.

## 3. Port: `$PORT`

Render injects `PORT` (default **10000**) and routes web traffic to it; the app
must listen on `0.0.0.0:$PORT`. CLIProxyAPI reads `server.port` (default 8317,
`server.host` default `""` = all interfaces).

**Built-in support:** a valid integer `PORT` (1-65535) **overrides**
`server.port` (`internal/config.ApplyPortEnvOverride`). It is applied after
config load and re-applied on every config reload, so reloads cannot reset it,
and derived callbacks (management OAuth forwarder) use the correct port. An
unset/empty/invalid `PORT` changes nothing.

On Render: **do not pin `server.port`** and do not put a conflicting `port` in
the persisted config; leave `PORT` to Render. (Alternative without relying on
this feature: set `PORT=8317` in Render and keep `server.port: 8317`.)

## 4. Deploy on Render

### Blueprint
Use the included `render.yaml` (Render Blueprints). Or manually:

1. **New -> Web Service -> your repo.**
2. **Language/Runtime = Docker**; Dockerfile path `./Dockerfile`.
3. The existing `Dockerfile` already builds a static-ish Go binary, adds
   `ca-certificates` + `tzdata`, `EXPOSE 8317`, and `CMD ["./CLIProxyAPI"]`.
   (Build args `VERSION/COMMIT/BUILD_DATE`; `CGO_ENABLED=1`.) Render will pass
   env vars at runtime.
4. **Health check path:** `/healthz`.
5. **Environment variables** (secrets via dashboard):
   - `DEPLOY=cloud` (optional; config optional/standby until valid config is
     present/uploaded; `cmd/server` `isCloudDeploy`);
   - `PGSTORE_DSN`, `PGSTORE_SCHEMA`, `PGSTORE_LOCAL_PATH=/tmp/cliproxy`;
   - `MANAGEMENT_PASSWORD` (enables management routes; or `management.secret-key`);
   - `WRITABLE_PATH=/tmp/cliproxy`;
   - leave `PORT` to Render.
6. No local install; nothing to install on your PC to deploy.

`DEPLOY=cloud`, `WRITABLE_PATH`, `MANAGEMENT_PASSWORD`, `.env` auto-loading from
CWD, `GITSTORE_*`, `OBJECTSTORE_*`, `HOME_JWT` are available. `RENDER`,
`RENDER_EXTERNAL_URL`, `RENDER_EXTERNAL_HOSTNAME`, `RENDER_SERVICE_NAME` are
injected by Render. Do **not** enable the local mDNS `discovery` on Render.

### Persistent disk (optional, paid)
With `PGSTORE_DSN` you do not need it. If you use local-file mode instead, attach
a disk (mount e.g. `/var/data`, set `WRITABLE_PATH=/var/data` and/or
`PGSTORE_LOCAL_PATH`/`auths` accordingly). Disks: single instance, no scaling,
no zero-downtime, not available during build/pre-deploy.

## 5. Log in to Antigravity and Codex from Render (headless)

No browser exists on Render. Three supported paths; credentials then persist in
Postgres when `PGSTORE_DSN` is set.

### CLI in the Render shell (or a one-off job)

```bash
# Codex — device code flow, NO localhost callback needed (recommended)
CLIProxyAPI --codex-device-login
#   1) it prints a user code + https://auth.openai.com/codex/device
#   2) open that URL in your local browser, sign in, approve
#   3) it polls https://auth.openai.com/api/accounts/deviceauth/token (15 min)
# token saved to auths/ (or Postgres)

# Codex — classic OAuth + manual paste fallback
CLIProxyAPI --codex-login --no-browser
#   redirect_uri http://localhost:1455/auth/callback will FAIL in your browser;
#   copy the FULL URL you were redirected to and paste it into the shell
#   (after ~15s it asks: "Paste the Codex callback URL..."); --oauth-callback-port N
#   changes the local port, not the hardcoded localhost redirect_uri.

# Antigravity — OAuth + manual paste fallback
CLIProxyAPI --antigravity-login --no-browser
#   Google OAuth; redirect_uri http://localhost:51121/oauth-callback (CallbackPort=51121)
#   will FAIL in your browser; copy the FULL callback URL and paste it into the
#   shell (after ~15s it asks: "Paste the antigravity callback URL...");
#   --oauth-callback-port N; --login-proxy <url>; `state` validated; 5-min timeout.
```

Useful flags: `--no-browser`, `--oauth-callback-port`, `--login-proxy`,
`--codex-device-login`, `--codex-login`, `--antigravity-login`, `--config`.
Internally PKCE + `state` are generated; `misc.ParseOAuthCallback` parses pasted
URLs; `sdk/auth.CompleteAntigravityOAuth[WithPKCE]`; Codex SIWC also exists.

### Management API v8 / web UI (from your browser)

`/management.html`, base `/v8/management`, auth `MANAGEMENT_PASSWORD` or
`management.secret-key`. See `docs/management-api-v8.md`.

- `POST /v8/management/oauth/auth-url?provider=antigravity|codex`
  (`name`, `auth_index`, `verify`, `is_webui`, `proxy_url` in body; provider
  normalized). Returns the provider authorization URL + `state`.
- `GET /v8/management/oauth/callback` or `POST /v8/management/oauth/callback`
  with `{ "provider": ..., "redirect_url": "<full callback URL>" }` **or**
  `{ "code": ..., "state": ... }`. `redirect_url` is parsed to extract
  `state/code`; `state` validated; session must be pending; provider must match.
  **On Render, prefer pasting `redirect_url` / `code+state`** rather than relying
  on a `localhost` redirect.
- `GET /v8/management/oauth/status`, `DELETE /v8/management/oauth/session`,
  `POST /v8/management/oauth/import`, `POST /v8/management/oauth/siwc/bind`.
- Provider callbacks on the main server: `/antigravity/callback`,
  `/codex/callback`, `/anthropic/callback`, `/callback`.
- `startCallbackForwarder` starts a localhost forwarder on the **container**
  (ports `1455`, `54545`, `51121`) relaying to `/codex|anthropic|antigravity/callback`.
  It cannot receive your browser's `localhost` redirect on Render; use the paste
  endpoint above.
- `POST /v8/management/oauth/import` or auth-file upload to import an existing
  credential JSON without re-doing OAuth.

### Skipping OAuth entirely
If you already have Antigravity/Codex credential JSON, import it via
`POST /v8/management/oauth/import`, auth-files upload, or place it in `auths/`
(local mode) / `auth_store` (Postgres).

## 6. API key for callers

Protect the proxy itself: `access.api-keys` (the old root `api-keys` key is
deprecated; `request-retry` moved to `routing.retry.request-retry`). Clients send
the key per your config. Management uses `MANAGEMENT_PASSWORD` /
`management.secret-key`. Auth is always on for `/v1` and `/v1beta`.

## 7. Secrets & storage hygiene

- Never commit `PGSTORE_DSN`, `MANAGEMENT_PASSWORD`, OAuth tokens, API keys;
  use Render secret env vars. `.env` is auto-loaded but should not be committed.
- No secrets are logged by this app; avoid printing them in your shell.
- OAuth tokens are stored as JSON auth records (file mode: `auths/*.json`;
  Postgres mode: `auth_store`). `server-id` is persisted; reuse across restarts.

## 8. Build & verify locally (no installs required on top of Go)

```bash
gofmt -w .
go build ./...                                  # type-check
go build -o test-output ./cmd/server && rm test-output   # required verify
go test ./internal/config/... ./internal/api/... ./cmd/server/...
go test ./...                                   # full suite
```

Render builds the `Dockerfile` itself; you do not need to build locally to deploy.

## 9. Render-specific caveats

- Ephemeral FS unless a persistent disk is attached; use `PGSTORE_*`.
- `PORT` injected; app binds `0.0.0.0`. Do not hardcode `8317` if you rely on
  Render routing (or set `PORT=8317` explicitly).
- `DEPLOY=cloud` semantics: with no valid config the server **stands by** until
  config is provided/uploaded; `PGSTORE` bootstraps config from Postgres.
- Free tier sleeps; OAuth callback windows are short — use `--codex-device-login`
  or paste promptly; keep the service awake during login.
- `server.trusted-proxies` / `RENDER` proxy: configure trusted proxies if you
  rely on forwarded client IPs; restart after changing (per config docs).
- `server.shutdown-timeout` for graceful drain; WebSockets not drained.
- CLIProxyAPIHome (`internal/home`, `HOME_JWT`) is optional and separate; if you
  modify Home features, check the CLIProxyAPIHome repo (per `AGENTS.md`).

## 10. Contribution rules that apply to any code changes (AGENTS.md)

- `gofmt -w .`; comments in English; no non-English in code.
- Do **not** use `encoding/json`, `gjson`, `sjson`, `encoding/base64`,
  `regexp`. Use `github.com/MoeForge/moego/json`, `moego/ojson`,
  `moego/base64`, `moego/regexp`; all JSON mutation on `*ojson.Doc`, serialize
  once. No `log.Fatal`; logrus. No shadowing. No `panic` in handlers.
- No timeouts after upstream connection (documented exceptions only).
- `internal/translator/` not modified standalone; `/v0/management` not touched;
  `internal/runtime/executor/` helpers under `helps/`.
- Payload ordering: translation/normalization/injection first, apply user payload
  rules once on the final payload, with regression tests.
- `go build -o test-output ./cmd/server && rm test-output`; `go test ./...`.
