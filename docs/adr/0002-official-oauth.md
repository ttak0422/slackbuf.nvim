# Offer official OAuth independently of desktop sessions

- Status: proposed
- Date: 2026-11-29

## Context

Desktop session import is convenient but is not an official third-party
authentication flow. An approved installation needs access limited to
Slack-issued OAuth user scopes and must not depend on desktop state.

## Decision

Add a separate official Authorization Code flow with PKCE and a loopback
callback. The Go CLI owns the access and refresh tokens and does not persist
them. The editor receives only the authorization URL and verified identity.
An OAuth-only process disables all desktop and browser-session RPCs. There
is no fallback from a failed OAuth exchange to another credential source.

Do not restore the previous credential persistence, embed a client secret,
or require a hosted callback. Keep desktop workspace selection and legacy
saved profiles, but remove manual session entry at both the editor and RPC
boundaries so users do not have to copy a browser token or cookie.

## Consequences

The workspace may require administrator approval, and Slack may limit the
app's API access. A local callback port must be available. Reauthorize on
Neovim restart. Slack's app attribution may differ from a desktop message.
