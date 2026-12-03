# Proposal

## Why

The platform currently authenticates all administrative API calls with one static `AP_ADMIN_TOKEN`. That token must be distributed to every operator and automation caller, cannot be attributed to a person, and gives no first-run account experience. There is no real setup console: operators use environment variables, `curl` and a loopback model page. Dogfooding needs a first boot that creates an administrator, a session-based UI for setup and project/model management, and a clear separation between human administration and automation credentials.

## What Changes

- Add first-boot administrator creation. When no administrator exists, the control plane exposes a one-time setup flow that creates the first administrator. The flow is loopback-only by default and, when exposed remotely, requires a one-time bootstrap secret.
- Support default administrator provisioning similar to the PostgreSQL Docker image: optional `AP_ADMIN_USER` and `AP_ADMIN_PASSWORD` create the first administrator on startup. If no password is supplied, generate one and print it once. Never overwrite an existing administrator.
- Replace static administrator tokens for the UI and administrative API with administrator sessions (HTTP-only cookie, CSRF protection, secure defaults) and require re-authentication for sensitive changes. Automation identities get scoped API keys through the project-bot change instead of the administrator token.
- Build a proper admin console for first-run setup, project registration, provider/model catalog management, project model mappings, worker registration and credential status.
- Keep the existing key-safety behavior: distinct credential purposes, no key overwrite, import must unlock every stored connection, and status responses never disclose secrets.
- Document the bootstrap/recovery path for a locked-out installation.

This proposal is planning only. The current static admin token and loopback model page are implemented; first-boot administrator creation, sessions and the full console are newly proposed.

## Capabilities

### New Capabilities

- `admin-console`: first-boot administrator creation, session authentication, setup status, ordered configuration and project/model management UI.

### Modified Capabilities

None. Existing model-catalog behavior remains valid; the console is a new operator surface over it.

## Impact

Affected areas are control-plane configuration and storage, authentication middleware, embedded web assets, setup routes, PostgreSQL tests, operator documentation and deployment modules. It requires human Git review because it changes the administrative trust boundary and removes the static admin token from the normal path. Source targets: `docs/product/roadmap.yaml` M2, `docs/architecture/api.md`, `docs/governance/policy.yaml` GOV-013, and the accepted `model-catalog` and `worker-registration` specs.
