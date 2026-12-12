# Changelog

## [4.0]

### Changed (breaking)
- `--profile <name>` is required on every command that touches an account or its credentials. There is no default profile: a command run without it exits 2, listing the configured profiles and how to pass one, before any keyring work. `--help`, `--version`, `completion`, `profiles` and `config set-token` need none.
- Profiles are recorded in `config.yml` under `profiles:` (each with its `workspace`). `--profile` accepts only a recorded profile; one whose credentials exist only in the keyring is registered with `slck profiles add <name>` (its credentials are used as they are).
- The top-level `credential_ref` and `workspace` in `config.yml` no longer select anything. They are read as the profile the ref named (`default` when only `workspace` was set). When `config.yml` is next written, `credential_ref` becomes a marker a release before 4.0 cannot parse, so a downgraded slck fails ("invalid credential_ref") instead of using `slack-chat-api/default`; set `credential_ref` by hand to downgrade. A ref that cannot become a profile is kept as it is, with a warning.
- `SLACK_CHAT_API_CREDENTIAL_REF` and `SLACK_CHAT_API_PROFILE`, set without `--profile`, are refused by name (exit 2).
- `set-credential --ref` is retired (exit 2); pass `--profile <name>`.
- `init --profile <name>` stores the workspace on that profile. Only `init` runs the one-time migration of pre-keyring credentials, into the profile it names.
- `config clear --all` is allowed with any profile (it removes `config.yml`, which holds every profile). `config show` prints and emits (`"profile"`) the profile name.
- `slck watch` keeps every profile's state under `profiles/<segment>/watches`. The `watches/` directory an earlier slck used for its default profile stays that profile's until it has a directory of its own.
- cli-common v0.7.1: on macOS a Keychain secret is read through `/usr/bin/security`, so its grant survives slck upgrades. Each existing item asks once (choose Always Allow for `security`). `auth key` now answers for that read: its quiet check reads the item's access control for `/usr/bin/security`, and a read the check judged silent that is refused or does not answer within 10 s reports `needs_dialog` (exit 3).

### Added
- `slck profiles list|add|rename|remove` (`list --json` prints profile-list/v1). `remove` is refused while the profile's listener runs; otherwise it deletes the credentials, then the watch state, then the entry, so a failed credential delete leaves the profile whole. Writers of `config.yml` take a lock (`config.yml.lock`) only while they read and write it, and fail after 10 s instead of waiting on another slck. A second `watch listen` for a profile is refused. An unknown `profiles` subcommand (the retired `profiles use`) exits 2. A rename records `credential_profile` so keychain items keep their names; a release before 4.0 does not read it, so rename a profile back to its segment before downgrading.

## [3.2.0]

### Added
- `canvas` command group: create, edit, and delete Slack Canvases (#137)
- `--since` flag for `messages thread` to filter replies by timestamp (#135)
- `edited` metadata field on messages with `[edited]` text indicator (#136)
- Idempotent handling for react, unreact, archive, unarchive, and invite commands (#130)
- Pre-send message length validation — errors with helpful alternatives when text exceeds Slack's 40,000 character limit (#139)
- `messages thread` and `messages history` now surface file attachments in text output as `[file] <name> (<type>, <size>) — slck files download <id>` hints, giving readers a valid download command inline (#141)
- `messages thread` and `messages history` now render Slack rich-text blocks (previously dropped), so messages pasted as tables, lists, or formatted content are visible in the default text output (#141)

### Changed
- Renamed the `whoami` command to `me` for consistency with sibling CLIs; `whoami` has been removed with no backwards-compatible alias (#159)

### Fixed
- `messages thread` text output no longer truncates at 80 characters (#134)
- `messages thread` / `messages history` no longer silently drop file attachments or rich-text block content (#141)

## [3.1.35]

### Added
- `--channel` flag for `messages send` as alternative to positional argument (#126)
- `emoji list` command for listing custom workspace emoji (#125)
- `files download` command for downloading files by ID or URL (#122)
- Files field in message JSON output (#120)
- `whoami` command for quick identity check (#101)
- Channel name resolution - accept channel names in addition to IDs (#102)
- File upload support in `messages send` command (#96)
- User ID to display name resolution in message output (#98)
- `config init` wizard for guided setup (#95)
- `config clear` command to remove credentials (#95)
- `--include-bots` flag for search commands (#94)
- Slack URL format support for thread timestamps (#89)
- Linux distribution support via Snap, APT, and RPM packages (#82)
- Block Kit ergonomics improvements for message formatting (#50)
- `--no-unfurl` flag for `messages send` and `messages update` commands to prevent link previews ([#74](https://github.com/open-cli-collective/slack-chat-api/pull/74))
- Enhanced search capabilities: user search, scope filters, query builder flags ([#48](https://github.com/open-cli-collective/slack-chat-api/pull/48))

### Changed

* **Binary renamed to `slck`** - The CLI binary is now `slck` (short for slack-chat-cli). Install via `brew install slack-chat-cli`, run with `slck`. ([#78](https://github.com/open-cli-collective/slack-chat-api/pull/78))
* Module path migrated to `github.com/open-cli-collective/slack-chat-api` ([#76](https://github.com/open-cli-collective/slack-chat-api/pull/76))

### Fixed
- Split Block Kit sections exceeding 3000-char limit (#123)
- Chocolatey install script GitHub releases URL (#88)
- Unescape shell-escaped exclamation marks in message text ([#47](https://github.com/open-cli-collective/slack-chat-api/pull/47))

## [3.0.1](https://github.com/open-cli-collective/slack-chat-api/compare/v3.0.0...v3.0.1) (2026-01-12)


### Bug Fixes

* Add ldflags to release builds and auto-merge release PRs ([#39](https://github.com/open-cli-collective/slack-chat-api/issues/39)) ([352a3f1](https://github.com/open-cli-collective/slack-chat-api/commit/352a3f1c42e889f0a1957948fa9c44d6c414b3d0))
* Extract PR number from JSON output for auto-merge ([#41](https://github.com/open-cli-collective/slack-chat-api/issues/41)) ([95fce10](https://github.com/open-cli-collective/slack-chat-api/commit/95fce10aed7c8618040e51409a66b48a3bfc2281))

## [3.0.0](https://github.com/open-cli-collective/slack-chat-api/compare/v2.1.0...v3.0.0) (2026-01-12)


### ⚠ BREAKING CHANGES

* Renamed project from `slack-chat-api` to `slack-chat-api`
* Binary renamed from `slack-chat-api` to `slack-chat-api`
* Config directory changed from `~/.config/slack-chat-api` to `~/.config/slack-chat-api`
* Keychain service name changed


### Features

* Rename project from slack-chat-api to slack-chat-api ([#37](https://github.com/open-cli-collective/slack-chat-api/issues/37)) ([b03b09e](https://github.com/open-cli-collective/slack-chat-api/commit/b03b09e794f0a41c6f2b1dc1ceed316cebde3b50))

## [2.1.0](https://github.com/open-cli-collective/slack-chat-api/compare/v2.0.0...v2.1.0) (2026-01-12)


### Features

* Add Slack search functionality with dual token support ([#31](https://github.com/open-cli-collective/slack-chat-api/issues/31)) ([00c28f9](https://github.com/open-cli-collective/slack-chat-api/commit/00c28f9f50127b072cec2dfec8044ff31d05dc8f))

## [2.0.0](https://github.com/open-cli-collective/slack-chat-api/compare/v1.2.0...v2.0.0) (2026-01-12)


### ⚠ BREAKING CHANGES

* Replace --json flag with --output flag

### Features

* Add --output flag and consistent output formatting (Phase 4) ([#15](https://github.com/open-cli-collective/slack-chat-api/issues/15)) ([574008b](https://github.com/open-cli-collective/slack-chat-api/commit/574008b5ee5a87abd39af0bd6d8108474421b151))
* Add Claude Code AI agent configuration ([#18](https://github.com/open-cli-collective/slack-chat-api/issues/18)) ([eb05acb](https://github.com/open-cli-collective/slack-chat-api/commit/eb05acb9052d89455252bf37e042e2a8c139f3f3)), closes [#7](https://github.com/open-cli-collective/slack-chat-api/issues/7)
* Add config test command and document 1Password integration ([#22](https://github.com/open-cli-collective/slack-chat-api/issues/22)) ([#23](https://github.com/open-cli-collective/slack-chat-api/issues/23)) ([72fd833](https://github.com/open-cli-collective/slack-chat-api/commit/72fd833bd44cfbb9b86092900ac082d814aac705))
* Add input validation, stdin support, and --force flag ([#19](https://github.com/open-cli-collective/slack-chat-api/issues/19)) ([413865a](https://github.com/open-cli-collective/slack-chat-api/commit/413865aa2612be0b5138bb3b891e190d59672767)), closes [#8](https://github.com/open-cli-collective/slack-chat-api/issues/8)
* Add internal/version package for build-time version info ([cf5613e](https://github.com/open-cli-collective/slack-chat-api/commit/cf5613ec682bd16ae79aaba6c76e3d5e9a46008b))
* Update root command to use version package ([90b6d95](https://github.com/open-cli-collective/slack-chat-api/commit/90b6d9546eb0e15c21213ed7b5df448b8f01661e))


### Bug Fixes

* Add helpful error for unarchive limitation ([#26](https://github.com/open-cli-collective/slack-chat-api/issues/26)) ([#29](https://github.com/open-cli-collective/slack-chat-api/issues/29)) ([e904f11](https://github.com/open-cli-collective/slack-chat-api/commit/e904f112037a91074aa06b5276d6e2ce4ae885ca))
* Handle token source correctly in config commands ([#25](https://github.com/open-cli-collective/slack-chat-api/issues/25)) ([#28](https://github.com/open-cli-collective/slack-chat-api/issues/28)) ([90fb754](https://github.com/open-cli-collective/slack-chat-api/commit/90fb75456c1955d5c3c68d6335c6c4db480e6014))
* Respect --limit flag in channels/users list ([#24](https://github.com/open-cli-collective/slack-chat-api/issues/24)) ([#27](https://github.com/open-cli-collective/slack-chat-api/issues/27)) ([2168989](https://github.com/open-cli-collective/slack-chat-api/commit/21689893d65bfd10ec8488e0dc3432cfae70da71))
