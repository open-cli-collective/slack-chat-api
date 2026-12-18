# slack-chat-api Development Guide

This is the repo-local guide for Slack-specific facts. Shared Open CLI
Collective standards and automation remain canonical in their own repositories.

## Project Overview

slack-chat-api builds the `slck` command-line interface for Slack. It supports
channel management, user lookup, messaging, reactions, pins, message history,
and workspace information.

## Quick Commands

```bash
make check      # go.mod tidiness, lint (also as Linux and Windows), then tests (what CI runs)
make build      # build binary to ./bin/slck
make test       # run tests with race detection
make test-cover # run tests with coverage output
make lint       # run golangci-lint
make clean      # remove build artifacts
make install    # install to /usr/local/bin
```

On macOS outside CI, `make build` signs `slck` with your Apple Development certificate as `org.open-cli-collective.slck`, so a rebuilt binary keeps its own Keychain access (native reads, writes and deletes) instead of asking again. Set `LOCAL_CODESIGN=0` to skip it or `LOCAL_CODESIGN_IDENTITY` to pick a certificate by name or SHA-1 when you have several. A signed build inherits the Keychain grant you gave earlier builds, so build a branch you have not reviewed with `go build -tags=keyring_no1password,keyring_nopassage -o bin/slck ./cmd/slck`, which uses the same keyring tags but never signs and takes no flags from the branch's Makefile (its version reads as the default); `LOCAL_CODESIGN=0 make build` also skips signing, but only a Makefile you trust honors it. See cli-common [distribution.md](https://github.com/open-cli-collective/cli-common/blob/main/docs/distribution.md).

## Repo Structure

```text
slack-chat-api/
├── cmd/slck/main.go
├── internal/
│   ├── authkey/    # auth-key/v1 document and check logic (`auth key`)
│   ├── cmd/        # Cobra command implementations
│   ├── client/     # Slack API client wrapper
│   ├── codesign/   # the running binary's code signature (macOS)
│   ├── config/     # config.yml: profiles, the retired-key handover, Edit's lock
│   ├── filelock/   # exclusive file lock across processes (flock, LockFileEx)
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
- A runtime error (anything `RunE` returns) prints once, with its hint and
  without the usage text: the root command wraps every `RunE` with
  `cmdutil.QuietRunErrors` as the last step of its `init`. Flag and argument
  errors still print usage. A test that runs a subcommand without the root
  calls `cmdutil.QuietRunErrors` on it first.

## Output Contract

Resource and mutation-success commands emit text or table output. JSON is
reserved for local control-plane carve-outs, currently `slck --profile work config show --json`
and `slck --profile work auth key --json` (the family auth-key/v1 document),
and for `slck --profile work apps get`, whose output is the app's manifest itself (the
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
`slck --profile <name> watch listen` reads it, to open the Socket Mode connection.

`slck` stores credentials in the OS keyring through `cli-common/credstore`.
Non-secret config (`profiles:`, each with its `workspace`, and
`keyring.backend`) lives in `config.yml` in slck's config directory. Secret
ingress is through `slck --profile <name> init` or `slck --profile <name>
set-credential`, using stdin or `--from-env` style inputs.

### Profiles (required, no default)

`--profile <name>` is required on every command that touches an account
(cli-common `scriptability.md` §6), through cli-common's `profile` and
`profile/profilecmd` packages:

- `profilecmd.Attach` adds `--profile` and the `profiles` command
  (`list|add|rename|remove`); `internal/cmd/root/profiles.go` is the host,
  editing `config.yml`'s `profiles:` (a `profile.Set`). The root registers
  `--profile` itself first, only so its help has no backquotes.
- `root.WireProfileSelection` calls `profilecmd.Check` first in the root's
  `PersistentPreRunE`, before any keyring work, and passes the accepted name
  to `keychain.SetProfile`. `Configured` reads `config.yml` only, never the
  keyring. `SLACK_CHAT_API_CREDENTIAL_REF` and `SLACK_CHAT_API_PROFILE` are
  refused by name. A missing or unknown profile is a `profile.UsageError`,
  exit 2, printed once.
- Exempt: the root's help, completion and `profiles` (cli-common's list), and
  `config set-token` (`profilecmd.NoProfile`), which only says what replaced
  it. Every other command, including `watch status` and `watch clicks`,
  which read local files, needs a profile: the guard fails closed.
- `keychain.Open` opens `slack-chat-api/<segment>`, the segment being the
  profile's credential segment (`config.Ref`, `profile.Set.Segment`): the
  name, or the old name after a rename. With no profile selected it refuses.
  Read and write credentials only through `internal/keychain`.
- Only `init` (`keychain.OpenForInit`) runs the one-time legacy migration
  (§1.8), into the profile it names.
- `config.yml`'s top-level `credential_ref` and `workspace` are retired. Load
  turns them into the profile the ref named (`default` when only `workspace`
  was set), with its workspace, unless a profile already keeps its credentials
  under that segment. They select nothing. Save writes `credential_ref` as
  `config.RetiredRefMarker`, which a release before 4.0 cannot parse, so a
  downgrade fails loudly instead of using `slack-chat-api/default`. A ref that
  cannot become a profile is written back unchanged and warned about once
  (`Config.Unadopted`).
- Every writer of `config.yml` goes through `config.Edit`, which holds
  `config.yml.lock` (`internal/filelock`) across load, edit and save, and
  gives up after 10 s rather than wait on a stopped holder. An edit callback
  only changes the config: keyring and other file work stays outside it.
- `profiles remove` checks first that the profile's listener is not running
  (`watch.CheckRemovable`, which changes nothing), then deletes its
  credentials (`keychain.DeleteBundle(cfg, segment)`), then its watch state
  (`watch.RemoveState`, which checks again), all without the config lock,
  then its entry under `config.Edit` with `Config.RemoveIfSegment`. That
  drops the entry only if it still keeps its credentials under the deleted
  segment: a profile removed meanwhile is done, and one renamed or
  re-pointed meanwhile is an error. A failed credential delete leaves the
  profile whole. Each step treats what is gone as done.
- `watch listen` holds `meta/listener.lock` in its store for its whole run
  (`Store.HoldListener`), connected or not. `CheckRemovable` and `RemoveState` treat a held lock,
  or a heartbeat under `LiveWithin`, as a running listener; a second listener
  is refused.
- A live heartbeat without a held `meta/listener.lock` is a listener from
  slck before 4.0, whose service may lack `--profile`
  (`Store.ListenerBefore4`). `Store.Earlier` reports what the legacy
  `watches/` holds that the profile's store does not read: an earlier slck's
  watches without an owner record, or the profile's own after
  `profiles/<segment>/watches` exists, and a listener still running there.
  `watch list` and `add` warn about both, `status` and `wait` name them in
  their errors, and `listen` refuses to start beside a live one. slck never
  moves those watches itself: an unowned store does not say which workspace
  it was for.
- `--profile` accepts only configured profiles. A profile that exists only as
  keyring items is registered with `slck profiles add <name>` (its items are
  used as they are); the unknown-profile error says so. slck never lists the
  keyring to find profiles: the guard reads no keyring item.
- A command that keeps per-machine state outside the keyring keeps it per
  profile, as `watch` does, under the profile's credential segment
  (`keychain.StateProfile`).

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
the listener's `listener.json` under `profiles/<segment>/watches/` in slck's
data directory, the segment being the profile's credential segment, so each
profile has its own listener. An earlier slck kept its default bundle's state
in `watches/`; `watch.Open` keeps using that directory for the profile its
`meta/owner.json` names until `profiles/<segment>/watches/` exists. Its other
files go in `meta/` there, because an earlier
slck reads every `.json` file beside `listener.json` as a watch and skips
directories; `List` reads only files named like a watch. `meta/clicks.json`
holds the button clicks the listener received, and `meta/owner.json` records
the profile the directory belongs to; `watch.Open` refuses a directory that
another profile's state is in, and the error says which directory to move.
Only the listener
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
(a locked keyring, an unreadable config) is returned, not passed over.

## Keychain reads that never ask

`slck --profile <name> auth key` (`internal/cmd/auth`, logic in
`internal/authkey`) is a port of the family Rust CLIs' `pk-cli-auth`
`key::check_item`: the same auth-key/v1 document, text block and exit codes.
It reads one item through `keychain.Store.ItemReader`.

Every read of the secret goes through credstore, the read every slck command
makes. Since cli-common v0.5 credstore reads a macOS Keychain secret by running
`/usr/bin/security find-generic-password -g` (`keychainStableReadBackend`), so
the grant that matters is `/usr/bin/security`'s, not this binary's: one Always
Allow per item covers every later slck build. A refusal is told apart from a
failure by `security`'s exit status, the low byte of the Security status.
Writes and deletes of an existing item (setting up or removing a profile's
token) still run as slck itself, so those are what the local signing in
`make build` keeps from asking again after each rebuild.

The quiet read (`itemread_darwin.go`, cgo) cannot ask `/usr/bin/security` to
stay silent, so it reads the item's access control instead, with
`SecKeychainSetUserInteractionAllowed(false)` around the lookup and without
reading the secret: the item's keychain must be unlocked, an ACL entry allowing
decryption must trust `/usr/bin/security` (or every application) without
requiring the keychain password, and the partition list, when present, must
hold `apple-tool:`. Anything unknown counts as needing a dialog
(`itemAccess.SecurityReadsSilently`). Only then does it read through credstore;
a read that is refused, or that does not answer within `QuietReadTimeout`
(10 s, a dialog the check missed), is reported as needing a dialog (exit 3).
That `security` process is left to credstore's own timeout.
After a dialog was answered the same check tells Always Allow (which adds
`/usr/bin/security` to the ACL) from Allow. A process-wide mutex keeps two
inspections from turning the interaction switch back on under each other. Any
other backend cannot be read quietly (Windows Credential Manager, which never
asks, reads normally), so `--no-dialog` there is a usage error.
`internal/codesign` reports the running binary's signature for the document.
Tests drive fakes of `ItemReader`, the access decision and the file backend;
nothing reads the real keychain.

`TestItemReaderMatchesCredstoresReadPath` pins the cli-common version
(v0.7.1), so a bump fails until credstore's Keychain get path is checked: if it
stops running `/usr/bin/security`, the access check must change with it (or be
replaced by a quiet read in credstore itself).

## Dependencies

- `github.com/open-cli-collective/cli-common` - shared credential storage.
- `github.com/spf13/cobra` - command framework.
- `golang.org/x/term` - no-echo prompt support.
- `github.com/coder/websocket` - the Socket Mode connection.

The Slack HTTP client is implemented in `internal/client`; this repo does not
use `slack-go` or `zalando`.
