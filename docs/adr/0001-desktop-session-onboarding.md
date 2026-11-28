---
status: proposed
date: 2026-11-28
discussion: "https://github.com/ttak0422/slackbuf.nvim/pull/1"
---

# Prefer explicit Slack desktop session import on macOS

## Context and Problem Statement

SlackBuf initially required a registered Slack app and user OAuth credentials.
That setup asks users to configure an app before they can open a workspace
they already use. A text message sent with a user OAuth token was observed
with both user and app attribution. It appeared in Slack history but did not
trigger one downstream integration. The receiving integration's exact
filtering behavior was not established, and an upload with a comment is not
evidence for how plain text posting behaves.

The goal is to let users choose a workspace they have already signed into,
without requiring token entry in the normal flow or maintaining two
authentication implementations.

## Considered Options

- Keep public user OAuth, either as the default or as a migration fallback. It uses a documented API, but still
  requires a Slack app, and no documented posting option was found that
  removes app attribution in the observed case.
- Ask users to enter a browser session manually. This avoids app registration
  but exposes session credentials to manual handling and adds setup friction.
- Offer desktop session import after explicit workspace selection on macOS.
  It can reuse an existing session without showing credentials in Neovim.

## Decision Outcome

Proposed option: make explicit Slack desktop import the default onboarding
choice on macOS. The user requests discovery and selects a workspace; SlackBuf
verifies the selected identity before enabling use. Automatic desktop import
keeps the imported session in process memory and does not write a second
credential copy. Remove the registered-app OAuth flow rather than maintaining
a staged migration: it adds app setup and does not solve the observed app
attribution problem. Manual session entry remains explicit and memory-only.
Do not silently switch authentication modes after a failure.

### Consequences

- Positive: macOS users with an existing Slack desktop session can select a
  workspace without creating an app or entering credentials. There is no app
  manifest, callback listener, or token rotation path to maintain.
- Negative: desktop import relies on undocumented Slack behavior and the desktop
  client's local storage format. It can break after a client change, when the
  session expires, or when Keychain access is denied. The session is sensitive,
  and this mode does not guarantee event delivery or compatibility with any
  downstream integration. Non-macOS builds do not offer desktop import.
- Negative: existing registered-app logins no longer work. The new release
  does not read, migrate, or delete old configuration and credential entries;
  users reconnect by choosing a workspace again.

## Implementation Evidence

The [desktop adapter](../../cmd/slackbuf/desktop_session.go) and
[session transport](../../core/browser_session.go) own discovery and transport.
[Headless tests](../../tests/browser_session.lua) cover the selection flow
using synthetic data. This evidence does not make the proposal accepted or
establish cross-platform live compatibility.
