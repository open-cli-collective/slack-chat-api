# slack-chat-api Development Guide

This is the repo-local guide for Slack-specific facts. Shared Open CLI
Collective standards and automation remain canonical in their own repositories.

## Project Overview

slack-chat-api builds the `slck` command-line interface for Slack. It supports
channel management, user lookup, messaging, reactions, pins, message history,
and workspace information.

## Quick Commands

```bash
make build      # build binary to ./bin/slck
make test       # run tests with race detection
make test-cover # run tests with coverage output
make lint       # run golangci-lint
make clean      # remove build artifacts
make install    # install to /usr/local/bin
```

## Repo Structure

```text
slack-chat-api/
├── cmd/slck/main.go
├── internal/
│   ├── authkey/    # auth-key/v1 document and check logic (`auth key`)
│   ├── cmd/        # Cobra command implementations
│   ├── client/     # Slack API client wrapper
│   ├── codesign/   # the running binary's code signature (macOS)
│   ├── keychain/   # cli-common credstore adapter, and the quiet item reader
│   ├── output/     # text/table rendering helpers
│   ├── render/     # message lines shared by messages and watch
│   ├── watch/      # watch store, event application, Socket Mode listener
│   └── version/    # build-time version injection
├── ARCHITECTURE.md # project-level JSON-vs-text contract
├── .golangci.yml
└── Makefile
```

## Command Patterns

- Commands use small options structs with injectable clients for testability.
- New commands live under the appropriate `internal/cmd/<resource>/` package.
- Register new commands from the resource root command.
- Add tests around the command runner with a mock or injectable client.
- Call `cmdutil.Quiet(cmd)` first in `RunE`, so a runtime error prints once,
  with its hint and without the usage text. Argument errors still print usage.

## Output Contract

Resource and mutation-success commands emit text or table output. JSON is
reserved for local control-plane carve-outs, currently `slck config show --json`
and `slck auth key --json` (the family auth-key/v1 document),
and for `slck apps get`, whose output is the app's manifest itself (the
document `apps validate`, `diff`, `create` and `update` read back), not a
rendering of it.
The project-level JSON-vs-text contract lives in `ARCHITECTURE.md`.

Source of truth: https://github.com/open-cli-collective/slack-chat-api/blob/main/ARCHITECTURE.md
Local convenience copy, if present: `ARCHITECTURE.md`

Shared output policy:

```md
Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/output-and-rendering.md
Local convenience copy, if present: `../cli-common/docs/output-and-rendering.md`
```

## Credentials And Config

`app_token` holds an app-level token (xapp-) with `connections:write`; only
`slck watch listen` reads it, to open the Socket Mode connection.

`slck` stores credentials in the OS keyring through `cli-common/credstore`.
Non-secret config such as `credential_ref`, `workspace`, and `keyring.backend`
lives in `~/.config/slack-chat-api/config.yml`. Secret ingress is through
`slck init` or `slck set-credential`, using stdin or `--from-env` style inputs.

`--profile <name>` selects another bundle for the run: `keychain.SetProfile`
replaces the profile segment of `credential_ref`, with no fallback to the
configured bundle, and a name equal to the configured profile is the same as no
flag. Rules that keep a profile from touching the default bundle:

- Read and write credentials only through `internal/keychain`'s `Open*`
  functions, which apply the profile. A direct `credstore` open does not.
- `config.yml` and its `workspace` describe the default bundle only. A command
  that reads or writes `config.yml` asks the store it opened
  (`Store.Profiled`), and the one-time legacy migration never runs into a
  profile.
- A command that keeps per-machine state outside the keyring keeps it per
  profile, as `watch` does: `keychain.StateProfile` names the profile ("" for
  config.yml's own bundle, including `--profile` naming it), and the state of
  another profile goes under `profiles/<name>/` in the command's directory.
  Since the unnamed directory belongs to whichever profile `credential_ref`
  names, the state records the profile it belongs to (`StateProfile`'s
  owner) and refuses another, so a changed `credential_ref` is reported
  rather than mixing two workspaces' state.

Shared credential and state policy:

```md
Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/working-with-secrets.md
Local convenience copy, if present: `../cli-common/docs/working-with-secrets.md`

Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/working-with-state.md
Local convenience copy, if present: `../cli-common/docs/working-with-state.md`
```

## Shared Repo Standards

Use these sources for shared repository policy. Do not copy their mechanics into
this guide.

```md
Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/command-surface.md
Local convenience copy, if present: `../cli-common/docs/command-surface.md`

Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/repo-layout.md
Local convenience copy, if present: `../cli-common/docs/repo-layout.md`

Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/ci.md
Local convenience copy, if present: `../cli-common/docs/ci.md`

Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/release.md
Local convenience copy, if present: `../cli-common/docs/release.md`

Source of truth: https://github.com/open-cli-collective/cli-common/blob/main/docs/distribution.md
Local convenience copy, if present: `../cli-common/docs/distribution.md`
```

## Shared Automation

Use `open-cli-collective/.github` for shared action and reusable workflow
implementations.

```md
Source of truth: https://github.com/open-cli-collective/.github
Local convenience copy, if present: `../.github`
```

## Watch

`slck watch` keeps one file per watched message (`<channel>_<ts>.json`) and
the listener's `listener.json` under `watches/` in slck's data directory, or
under `profiles/<name>/watches/` for `--profile <name>`, so each profile has
its own listener. Its other files go in `meta/` there, because an earlier
slck reads every `.json` file beside `listener.json` as a watch and skips
directories; `List` reads only files named like a watch. `meta/clicks.json`
holds the button clicks the listener received, and `meta/owner.json` records
the profile the directory belongs to; `watch.Open` refuses a directory that
another profile's state is in, which happens to `watches/` when config.yml's
`credential_ref` moves to another profile, and the error says which
directories to move. Only the listener
(through `watch.Syncer`) changes a watch's messages, so a file's `activity`
always matches them; writers across processes serialize on an OS file lock
(flock, LockFileEx) on `.lock` in that directory, held only for file reads and
writes (names are resolved before it is taken). `status` and `wait` read the
files and never call Slack. They trust them only while the listener confirmed
its connection within `LiveWithin` (75s; it pings every `PingEvery`, 20s) and
fail otherwise. After a gap longer than `CatchUpAfter` the listener rereads
every watched thread off the read loop and applies again the events that
arrived meanwhile.

The listener also passes each `interactive` envelope to `Syncer.Interaction`.
A `block_actions` payload's clicks (who, which message, the button's
`action_id` and `value`) are kept in `meta/clicks.json` for `KeepClicks` (30
days, at most `MaxClicks`) and listed under a watched message's thread (the
newest `MaxWatchClicks`), so its status changes on a click. The envelope is acknowledged before it is handled,
as every envelope is, which is all Slack needs for a button. Slack sends an
envelope again when its acknowledgement was lost, so a click is kept once,
by its `action_ts`, message, user and `action_id`. A click that cannot be
saved (a full disk) is recorded in `listener.json` (`clicks_lost`,
`clicks_lost_at`), since Slack will not send it again; a later listener keeps
that record for `KeepClicks`. `watch clicks` reads the file and, like
`status`, fails while the listener is not connected, and fails as well when
a click was lost after its `--since` (without `--since` it warns). Plain
output and a watch's status keep each click's fields to one line without
control characters, as the table output does. A bundle without a user token
reads threads with its bot token; any other failure to read the user token
(a locked keyring, a bad `credential_ref`) is returned, not passed over.

## Keychain reads that never ask

`slck auth key` (`internal/cmd/auth`, logic in `internal/authkey`) is a port
of the family Rust CLIs' `pk-cli-auth` `key::check_item`: the same
auth-key/v1 document, text block and exit codes. It reads one item through
`keychain.Store.ItemReader`, never through the Store getters. On macOS with
the Keychain backend (`itemread_darwin.go`, cgo) the reader makes the read
byteness/keyring makes (`SecItemCopyMatching` over the default search list),
once with `SecKeychainSetUserInteractionAllowed(false)` around it (a quiet
read, refused in milliseconds where a dialog would be needed) and once
allowed to ask. A process-wide mutex keeps two quiet reads from turning the
switch back on under each other. Any other backend cannot be read quietly
(Windows Credential Manager, which never asks, reads normally), so
`--no-dialog` there is a usage error. `internal/codesign` reports the running
binary's signature for the document. Tests drive fakes of `ItemReader` and
the file backend; nothing reads the real keychain.

The native read is a deliberate local fork of credstore's Keychain read, and
holds only while the two read the same way: the answer is about the read slck
makes. cli-common v0.4.1's Keychain backend reads in process through
byteness/keyring, as the fork does. Later credstore versions read through
`/usr/bin/security` (`keychainStableReadBackend`), whose grant the fork would
not see. `TestItemReaderMatchesCredstoresReadPath` pins the cli-common
version, so a bump fails until the fork is checked against the new read path
(and changed, or replaced by a quiet read in credstore itself).

## Dependencies

- `github.com/open-cli-collective/cli-common` - shared credential storage.
- `github.com/spf13/cobra` - command framework.
- `golang.org/x/term` - no-echo prompt support.
- `github.com/coder/websocket` - the Socket Mode connection.

The Slack HTTP client is implemented in `internal/client`; this repo does not
use `slack-go` or `zalando`.
