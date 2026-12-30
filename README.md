# slack-chat-cli

A lightweight command-line interface for interacting with the Slack Web API.

## Not the Official Slack CLI

This project is **not** affiliated with Slack or Salesforce. If you're looking to build Slack apps with workflows, triggers, and datastores, check out the [official Slack CLI](https://api.slack.com/automation/cli).

**What's the difference?**

| Feature | slck (this project) | Official Slack CLI |
|---------|-------------------------------|-------------------|
| **Purpose** | Direct API access for automation & scripting | Build and deploy Slack apps |
| **Use cases** | Send messages, manage channels, search, CI/CD integration | Workflows, triggers, datastores, app development |
| **Authentication** | Bot/User OAuth tokens | Slack app credentials |
| **Complexity** | Simple, single binary | Full development framework |

**When to use slck:**
- Sending notifications from CI/CD pipelines
- Automating channel management
- Scripting message operations
- Quick API interactions from the terminal
- Integrating Slack into shell scripts or automation tools

## Installation

### macOS

**Homebrew (recommended)**

```bash
brew install open-cli-collective/tap/slack-chat-cli
```

> Note: This installs from our third-party tap.

---

### Windows

**Chocolatey**

```powershell
choco install slack-chat-cli
```

**Winget**

```powershell
winget install OpenCLICollective.slack-chat-cli
```

---

### Linux

**APT (Debian/Ubuntu)**

```bash
# Add the GPG key
curl -fsSL https://open-cli-collective.github.io/linux-packages/keys/gpg.asc | sudo gpg --dearmor -o /usr/share/keyrings/open-cli-collective.gpg

# Add the repository
echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/open-cli-collective.gpg] https://open-cli-collective.github.io/linux-packages/apt stable main" | sudo tee /etc/apt/sources.list.d/open-cli-collective.list

# Install
sudo apt update
sudo apt install slck
```

> Note: This is our third-party APT repository, not official Debian/Ubuntu repos.

**DNF/YUM (Fedora/RHEL/CentOS)**

```bash
# Add the repository
sudo tee /etc/yum.repos.d/open-cli-collective.repo << 'EOF'
[open-cli-collective]
name=Open CLI Collective
baseurl=https://open-cli-collective.github.io/linux-packages/rpm
enabled=1
gpgcheck=1
gpgkey=https://open-cli-collective.github.io/linux-packages/keys/gpg.asc
EOF

# Install
sudo dnf install slck
```

> Note: This is our third-party RPM repository, not official Fedora/RHEL repos.

**Binary download**

Download `.deb`, `.rpm`, or `.tar.gz` from the [Releases page](https://github.com/open-cli-collective/slack-chat-api/releases) - available for x64 and ARM64.

```bash
# Direct .deb install
curl -LO https://github.com/open-cli-collective/slack-chat-api/releases/latest/download/slck_VERSION_linux_amd64.deb
sudo dpkg -i slck_VERSION_linux_amd64.deb

# Direct .rpm install
curl -LO https://github.com/open-cli-collective/slack-chat-api/releases/latest/download/slck-VERSION.x86_64.rpm
sudo rpm -i slck-VERSION.x86_64.rpm
```

---

### From Source

```bash
go install github.com/open-cli-collective/slack-chat-api/cmd/slck@latest
```

### Manual Build

```bash
git clone https://github.com/open-cli-collective/slack-chat-api.git
cd slack-chat-api
make build
```

### Arch Linux / Omarchy

Add the signed [Open CLI Collective pacman repository](https://github.com/open-cli-collective/linux-packages#arch-linux-pacman) once. Native Arch packages are published with new releases and updated by `sudo pacman -Syu`. Install with `sudo pacman -Syu slck`; executable names remain unchanged.

## Platform Support

Credentials are stored in the OS keyring via the shared `cli-common/credstore`
library:

| Platform | Credential Storage |
|----------|-------------------|
| macOS | Keychain |
| Windows | Credential Manager |
| Linux | Secret Service (D-Bus); fails closed if a working keyring is locked. Encrypted-file backend only when there is no keyring at all, or by explicit opt-in via `--backend file`, `SLACK_CHAT_API_KEYRING_BACKEND=file`, or `keyring.backend: file` in `config.yml`. |

Tokens are **never** written to a plaintext file. Non-secret config (the
profiles, each with its `workspace`, and `keyring.backend`) lives in
`config.yml` in slck's config directory (`~/.config/slack-chat-api/` on Linux,
`~/Library/Application Support/slack-chat-api/` on macOS).

The backend can be selected by three user-configurable knobs that fall back
to auto-detect, in precedence order:

1. `--backend <name>` persistent flag (highest)
2. `SLACK_CHAT_API_KEYRING_BACKEND=<name>` environment variable
3. `keyring.backend: <name>` in `config.yml`
4. OS default (auto)

Supported names: `keychain`, `wincred`, `secret-service`, `file`, `memory`.
`slck --profile work config show` reports the selected backend, its source, and the
`keyring.backend` value from `config.yml` when set.

### Credential Resolution

At runtime the **only** source of a token is the OS keyring. Environment
variables are **not** read as credentials at runtime (per the Open CLI
Collective Secret-Handling Standard §1.11) — they are accepted only as
*ingress* during setup, e.g. `slck --profile work init --bot-token-from-env SLACK_BOT_TOKEN`
or `op read ... | slck --profile work set-credential --key bot_token --stdin`.

> **Migrating from an older slck?** `slck --profile <name> init` moves any
> tokens from a previous version (old macOS Keychain items under service
> `slck`/`slack-chat-api`, or the legacy `~/.config/slack-chat-api/credentials`
> file) into that profile's bundle, once, then removes the originals. A
> one-line notice is printed to stderr. No other command moves them.

## Authentication

### Quick Setup (2 minutes)

1. Go to [api.slack.com/apps](https://api.slack.com/apps) → **Create New App** → **From an app manifest**
2. Select your workspace
3. Paste this manifest (JSON tab recommended):
   ```json
   {
     "display_information": {
       "name": "Slack Chat API"
     },
     "features": {
       "bot_user": {
         "display_name": "Slack Chat API",
         "always_online": false
       }
     },
     "oauth_config": {
       "scopes": {
         "bot": [
           "channels:history",
           "channels:manage",
           "channels:read",
           "chat:write",
           "emoji:read",
           "files:read",
           "groups:history",
           "groups:read",
           "reactions:write",
           "team:read",
           "users:read"
         ],
         "user": [
           "channels:history",
           "channels:read",
           "groups:history",
           "groups:read",
           "im:history",
           "im:read",
           "mpim:history",
           "mpim:read",
           "search:read",
           "users:read"
         ]
       }
     },
     "settings": {
       "org_deploy_enabled": false,
       "socket_mode_enabled": false
     }
   }
   ```

   <details>
   <summary>YAML alternative (if you prefer)</summary>

   ```yaml
   display_information:
     name: Slack Chat API
   features:
     bot_user:
       display_name: Slack Chat API
       always_online: false
   oauth_config:
     scopes:
       bot:
         - "channels:history"
         - "channels:manage"
         - "channels:read"
         - "chat:write"
         - "emoji:read"
         - "files:read"
         - "groups:history"
         - "groups:read"
         - "reactions:write"
         - "team:read"
         - "users:read"
       user:
         - "channels:history"
         - "channels:read"
         - "groups:history"
         - "groups:read"
         - "im:history"
         - "im:read"
         - "mpim:history"
         - "mpim:read"
         - "search:read"
         - "users:read"
   settings:
     org_deploy_enabled: false
     socket_mode_enabled: false
   ```
   </details>

   <details>
   <summary><strong>Extended manifest</strong> — every read scope slck can use, plus all writes (DMs, group DMs, file uploads, canvas CRUD, etc.)</summary>

   Use this if you want maximum capability out of the box — writing to DMs and group DMs, uploading file attachments to any channel/DM/group-DM, creating/editing/deleting canvases, resolving `@subteam` mentions, extended user profile data, etc. Every scope here is either needed by an existing slck command or unlocks a capability that commonly extends one (e.g. `im:write` to send DMs, `files:write` for `slck messages send --file` and `slck files upload`, `canvases:write` for `slck canvas create`).

   ```json
   {
     "display_information": {
       "name": "Slack Chat API"
     },
     "features": {
       "bot_user": {
         "display_name": "Slack Chat API",
         "always_online": false
       }
     },
     "oauth_config": {
       "scopes": {
         "bot": [
           "app_mentions:read",
           "bookmarks:read",
           "calls:read",
           "canvases:read",
           "canvases:write",
           "channels:history",
           "channels:manage",
           "channels:read",
           "chat:write",
           "chat:write.public",
           "dnd:read",
           "emoji:read",
           "files:read",
           "files:write",
           "groups:history",
           "groups:read",
           "groups:write",
           "im:history",
           "im:read",
           "im:write",
           "links:read",
           "lists:read",
           "metadata.message:read",
           "mpim:history",
           "mpim:read",
           "mpim:write",
           "pins:read",
           "pins:write",
           "reactions:read",
           "reactions:write",
           "reminders:read",
           "remote_files:read",
           "search:read.files",
           "search:read.mpim",
           "search:read.public",
           "search:read.users",
           "team:read",
           "usergroups:read",
           "users.profile:read",
           "users:read",
           "users:read.email"
         ],
         "user": [
           "bookmarks:read",
           "calls:read",
           "canvases:read",
           "canvases:write",
           "channels:history",
           "channels:read",
           "channels:write",
           "channels:write.invites",
           "channels:write.topic",
           "chat:write",
           "dnd:read",
           "emoji:read",
           "files:read",
           "files:write",
           "groups:history",
           "groups:read",
           "groups:write",
           "im:history",
           "im:read",
           "im:write",
           "links:read",
           "lists:read",
           "mpim:history",
           "mpim:read",
           "mpim:write",
           "pins:read",
           "pins:write",
           "reactions:read",
           "reactions:write",
           "reminders:read",
           "remote_files:read",
           "search:read",
           "search:read.files",
           "search:read.im",
           "search:read.mpim",
           "search:read.private",
           "search:read.public",
           "search:read.users",
           "team:read",
           "usergroups:read",
           "users.profile:read",
           "users:read",
           "users:read.email"
         ]
       },
       "pkce_enabled": false
     },
     "settings": {
       "org_deploy_enabled": false,
       "socket_mode_enabled": false,
       "token_rotation_enabled": false,
       "is_mcp_enabled": false
     }
   }
   ```

   **Upgrading an existing install?** Paste the full manifest above into your app's **Features → App Manifest** tab (replacing the previous manifest), click **Save Changes**, then click **Install App → Reinstall to Workspace** to grant the new scopes. Copy both refreshed tokens and run `slck --profile work init`, or store them separately with `slck --profile work set-credential --key bot_token --stdin` and `slck --profile work set-credential --key user_token --stdin`.
   </details>
4. Click **Create** → **Install to Workspace** → **Allow**
5. Copy the **Bot User OAuth Token** (starts with `xoxb-`)
6. Add a profile and run the interactive setup for it:
   ```bash
   slck profiles add work
   slck --profile work init
   # Paste your token when prompted (input is not echoed back)
   ```

Your token is stored in the OS keyring (Keychain / Credential Manager /
Secret Service). It is never written to a plaintext file.

**NOTE:** The default manifest gives the user token search access plus the conversation, history, and user read scopes required by `slck --profile work unreads`. To run write commands or other commands with `--as-user`, use the extended manifest above; it includes the supported user equivalents for every current `slck` operation.

### Scripted / non-interactive setup

The token is read only from stdin or a named env var — never a flag or
positional value (so it can't leak via shell history or `ps`):

```bash
# From a pipe (preferred for automation):
op read 'op://Personal/slck/bot_token' | slck --profile work set-credential --key bot_token --stdin

# Or, during full init, from a named env var (the env var is consumed at
# setup time only; it is NOT read on subsequent runs):
slck --profile work init --bot-token-from-env SLACK_BOT_TOKEN --user-token-from-env SLACK_USER_TOKEN
```

### 1Password integration

Because the token lives in the keyring after setup, you do **not** wrap every
invocation in `op`. Stage it once:

```bash
op read 'op://Personal/slck/bot_token'  | slck --profile work set-credential --key bot_token  --stdin
op read 'op://Personal/slck/user_token' | slck --profile work set-credential --key user_token --stdin
```

Replace the `op://…` references with your own 1Password secret references.
Re-run only when the token rotates.

### Profiles: `--profile` is required

Every account is a profile, and every command that touches an account or its
credentials needs `--profile <name>`. There is no default profile and no
"current" one: nothing picks a profile for you, not even when only one exists,
so a command can never act on an account you did not name.

```bash
slck profiles add work                      # record the profile in config.yml
slck --profile work init                    # store its tokens in the keyring
op read 'op://Team/release-bot/bot_token' | slck --profile home set-credential --key bot_token --stdin
slck --profile work me
slck --profile home messages send C1234567890 "Release cut"

slck profiles list                          # names only; --json prints profile-list/v1
slck profiles rename work office            # keychain items keep their names
slck profiles remove office                 # asks first; --force to skip
```

A command run without `--profile` exits 2 before touching the keyring, listing
the configured profiles and how to pass one. `--help`, `--version`,
`completion` and `profiles` need no profile. `SLACK_CHAT_API_CREDENTIAL_REF`
and `SLACK_CHAT_API_PROFILE` are not read; set without `--profile`, they are
refused by name (exit 2).

Each profile is an entry under `profiles:` in `config.yml` and a bundle in the
keyring, `slack-chat-api/<name>`, holding its own `bot_token`, `user_token`,
`app_config_token` and `app_token`. A renamed profile records the old name as
`credential_profile`, so its keychain items keep their names and macOS asks for
no new grant. `profiles remove` is refused while the profile's `watch listen`
runs, connected or reconnecting. Otherwise it deletes the profile's
credentials, then its watch state, then its entry, so a credential delete that
fails (a locked keychain, a denied dialog) leaves the profile whole. Anything
already gone counts as deleted, so a remove that stopped part way finishes
when run again. Commands that change
`config.yml` (`profiles`, `init`) hold a lock on `config.yml.lock` beside it
only while they read and write the file, so several run at once lose nothing.
One that cannot get the lock within 10 s fails instead of waiting. A second
`watch listen` for the same profile is refused. A profile name uses letters, digits, `_` and `-`.

`--profile` accepts only profiles in `config.yml`; slck never reads the keyring
to find them. A profile whose credentials are already in the keyring but which
is not in `config.yml` (one used with `--profile` before profiles were
recorded) is registered with `slck profiles add <name>`: its stored
credentials are used as they are, nothing is re-entered. The error for an
unknown profile names that command.

An older `config.yml` with a top-level `credential_ref` (and `workspace`) is
read as the profile that ref named, `default` unless it said otherwise. It is
used only when passed (`--profile default`). The next time slck writes
`config.yml` it replaces them with `credential_ref: 'retired: slck 4 names a
profile with --profile'`, which slck 4 ignores and a release before 4.0 cannot
parse: a downgraded slck stops with "invalid credential_ref" instead of acting
on its default bundle. To go back to 3.x, set `credential_ref` to the bundle
you want (`slack-chat-api/<name>`). A `credential_ref` that cannot become a
profile (another keyring service, or a name that is not a valid profile name)
is kept as it is, selects nothing, and slck warns about it on stderr.

`slck watch` keeps each profile's followed messages, clicks and listener
apart, under `profiles/<name>/watches` in slck's data directory, so one
listener runs per profile (`slck --profile work watch listen`). The watches an
earlier slck kept in `watches/` for its default profile stay that profile's
until it has a directory of its own.

### Required Scopes

The manifest above includes these scopes:

| Scope | Purpose |
|-------|---------|
| `channels:read` | List public channels, get channel info |
| `channels:history` | Read message history from public channels |
| `channels:manage` | Create, archive, set topic/purpose, invite users |
| `chat:write` | Send, update, delete messages |
| `emoji:read` | List custom workspace emoji |
| `files:read` | Download files, get file info |
| `groups:read` | List private channels |
| `groups:history` | Read message history from private channels |
| `im:read` / `im:history` | List and read direct messages (user token) |
| `mpim:read` / `mpim:history` | List and read multi-person direct messages (user token) |
| `reactions:write` | Add/remove reactions |
| `team:read` | Get workspace info |
| `users:read` | List users, get user info |
| `search:read` | Search messages and files (user token only) |

The **extended manifest** (see the collapsible section above) adds these capabilities on top of the default:

| Scope | Unlocks |
|-------|---------|
| `im:write` | Open new DMs to post to |
| `mpim:write` | Open new multi-person DMs (group DMs) to post to |
| `files:write` | Upload files — `slck --profile work files upload` (shared nowhere) and `slck --profile work messages send --file` in any channel/DM/group-DM |
| `canvases:write` | Create, edit, delete canvases — `slck --profile work canvas create/edit/delete` |
| `groups:write` | Create/archive private channels |
| `chat:write.public` | Post to public channels the bot isn't a member of |
| `users.profile:read` | Extended user profile (status, timezone, custom fields) |
| `users:read.email` | Include email addresses in user lookup output |
| `usergroups:read` | Resolve `@subteam` / user-group mentions |
| `app_mentions:read` | Receive @-mention events (needed for event subscriptions) |
| `reactions:read` | List who reacted to a message: `slck --profile work messages reactions` |
| `pins:read` / `pins:write` | List, add and remove pinned messages: `slck --profile work pins list/add/remove` |
| Other `*:read` scopes (`bookmarks`, `reminders`, `links`, `lists`, `calls`, `dnd`, `metadata.message`, `remote_files`) | Read-only access to those domains; mostly forward-compat for commands that may use them |

### Token Types

This CLI supports two types of Slack tokens:

| Token Type | Prefix | Commands | How to Get |
|------------|--------|----------|------------|
| Bot token | `xoxb-` | channels, users, messages, workspace | OAuth & Permissions → Bot User OAuth Token |
| User token | `xoxp-` | search, unreads; any command run with `--as-user` when the matching user scopes are granted | OAuth & Permissions → User OAuth Token |

Most commands use the **bot token**. Search and unreads commands require a **user token**.

**Setting up both tokens:**

```bash
# Bot token (for channels, users, messages, workspace)
op read 'op://Personal/slck/bot_token'  | slck --profile work set-credential --key bot_token  --stdin

# User token (for search and unreads)
op read 'op://Personal/slck/user_token' | slck --profile work set-credential --key user_token --stdin
```

Or run `slck --profile work init` for a guided, interactive setup of both.

**Getting a user token:**

1. Go to [api.slack.com/apps](https://api.slack.com/apps) → Your app
2. OAuth & Permissions → User Token Scopes → add the user scopes from the manifest above
3. Reinstall app to workspace (if already installed)
4. Copy the **User OAuth Token** (starts with `xoxp-`)

For broad `--as-user` access beyond search and unreads, apply the extended manifest above before reinstalling.

**Setup-time env-var ingress** (read once during `slck --profile work init`, never at runtime):

| Flag | Description |
|------|-------------|
| `slck --profile work init --bot-token-from-env NAME` | Read the bot token from env var `NAME` at setup |
| `slck --profile work init --user-token-from-env NAME` | Read the user token from env var `NAME` at setup |

## Global Flags

These flags are available on all commands:

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--output` | `-o` | `text` | Output format: `text`, `json`, or `table` |
| `--no-color` | | `false` | Disable colored output |
| `--as-user` | | `false` | Use user token |
| `--as-bot` | | `false` | Use bot token |
| `--profile` | | | **Required** on every command that touches an account: the profile it acts on; see [Profiles](#profiles---profile-is-required) |
| `--version` | `-v` | | Show version information |
| `--help` | `-h` | | Show help for any command |

### Choosing Between Bot and User Tokens

By default, all commands other than search and unreads use your bot token. You can set the `SLCK_AS_USER` env var to `true` to make your user token the default. You can also use flags to specify which token to use for any specific command (and this will override the default behavior set by your env var).

```bash
# Send a message as yourself (using user token)
slck --profile work messages send --as-user C1234567890 "Hey team!"

# Set default to user token via environment variable
export SLCK_AS_USER=true
slck --profile work messages send C1234567890 "Uses user token by default"

# If the default is user token, you can override back to bot token for a specific command
export SLCK_AS_USER=true
slck --profile work messages send --as-bot C1234567890 "Uses bot token"
```

## Usage

### Unreads

```bash
# Unread channels and human DMs
slck --profile work unreads list

# Include DMs with agents and apps, even with --exclude-dms
slck --profile work unreads list --include-apps

# Show only one conversation class
slck --profile work unreads list --exclude-dms
slck --profile work unreads list --exclude-channels
```

This command reconstructs unread conversations from Slack's conversation membership and read state through supported APIs. Large workspaces may take a few minutes because Slack requires per-conversation checks. Slack does not expose custom sidebar sections, exact sidebar ordering, or channel badge counts.

| Command | Flags | Description |
|---------|-------|-------------|
| `list` | `--include-apps`, `--exclude-channels`, `--exclude-dms` | List unread conversations |

### Channels

```bash
# List all channels
slck --profile work channels list

# List with options
slck --profile work channels list --types public_channel,private_channel  # Include private channels
slck --profile work channels list --limit 50                              # Limit results
slck --profile work channels list --exclude-archived=false                # Include archived channels

# Get channel info
slck --profile work channels get C1234567890

# Create a channel
slck --profile work channels create my-new-channel
slck --profile work channels create private-channel --private

# Archive/unarchive
slck --profile work channels archive C1234567890
slck --profile work channels unarchive C1234567890

# Set topic/purpose
slck --profile work channels set-topic C1234567890 "New topic"
slck --profile work channels set-purpose C1234567890 "Channel purpose"

# Invite users
slck --profile work channels invite C1234567890 U1111111111 U2222222222

# Join or leave a channel yourself (to invite others to a channel you are not in, join it first)
slck --profile work channels join C1234567890 --as-user
slck --profile work channels leave C1234567890 --as-user
```

#### Channels Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `list` | `--types`, `--limit`, `--exclude-archived` | List channels |
| `get <id>` | | Get channel details |
| `create <name>` | `--private` | Create a channel |
| `archive <id>` | `--force` | Archive a channel (prompts for confirmation) |
| `unarchive <id>` | | Unarchive a channel |
| `set-topic <id> <topic>` | | Set channel topic |
| `set-purpose <id> <purpose>` | | Set channel purpose |
| `invite <id> <user>...` | | Invite users to channel |
| `join <id>` | | Join a public channel as the token's identity (idempotent) |
| `leave <id>` | | Leave a channel as the token's identity (idempotent) |

### Users

```bash
# List all users
slck --profile work users list
slck --profile work users list --limit 50

# Get user info
slck --profile work users get U1234567890

# Search users
slck --profile work users search "john"
slck --profile work users search "john@example.com" --field email
slck --profile work users search "John Smith" --field display_name
slck --profile work users search "bot" --include-bots
```

#### Users Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `list` | `--limit` | List all users |
| `get <id>` | | Get user details |
| `search <query>` | `--limit`, `--field`, `--include-bots` | Search users by name, email, or display name |

#### Users Search Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--limit` | `1000` | Maximum users to search through |
| `--field` | `all` | Search field: `all`, `name`, `email`, `display_name` |
| `--include-bots` | `false` | Include bot users in results |

### Messages

```bash
# Send a message (uses Block Kit formatting by default)
slck --profile work messages send C1234567890 "Hello, *world*!"

# Send using --channel flag (alternative to positional arg)
slck --profile work messages send --channel general "Hello team"

# Send a direct message to a user (by user ID or @handle; requires im:write scope)
slck --profile work messages send U1234567890 "Hey, got a minute?"
slck --profile work messages send @alice "Hey, got a minute?"

# Send from stdin (use "-" as text argument)
echo "Hello from stdin" | slck --profile work messages send C1234567890 -
cat message.txt | slck --profile work messages send C1234567890 -

# Send plain text (no formatting)
slck --profile work messages send C1234567890 "Plain text" --simple

# Send with custom Block Kit blocks
slck --profile work messages send C1234567890 "Fallback" --blocks '[{"type":"section","text":{"type":"mrkdwn","text":"*Bold*"}}]'

# Reply in a thread
slck --profile work messages send C1234567890 "Thread reply" --thread 1234567890.123456

# Reply in a thread and also send it to the channel
slck --profile work messages send C1234567890 "Thread reply" --thread 1234567890.123456 --broadcast

# Upload files with a message
slck --profile work messages send C1234567890 "Here's the report" --file ./report.csv
slck --profile work messages send C1234567890 --file ./a.csv --file ./b.csv

# Update a message
slck --profile work messages update C1234567890 1234567890.123456 "Updated text"
slck --profile work messages update C1234567890 1234567890.123456 "Plain update" --simple

# Delete a message
slck --profile work messages delete C1234567890 1234567890.123456

# Get channel history
slck --profile work messages history C1234567890
slck --profile work messages history C1234567890 --limit 50
slck --profile work messages history C1234567890 --oldest 1234567890.000000  # After this time
slck --profile work messages history C1234567890 --latest 1234567890.000000  # Before this time
slck --profile work messages history C1234567890 --limit 5 --full  # Whole text, not cut to 80 characters
slck --profile work messages history C1234567890 --oldest 1234567890.000000 -o table  # TS | USER_ID | USER | TEXT, newest first

# Get thread replies
slck --profile work messages thread C1234567890 1234567890.123456
slck --profile work messages thread C1234567890 1234567890.123456 --limit 50
slck --profile work messages thread C1234567890 1234567890.123456 --since 1234567890.000000  # Only newer replies
slck --profile work messages thread C1234567890 1234567890.123456 -o table  # TS | USER_ID | USER | TEXT, one row per message

# Read the thread for a message ref (as printed by search)
slck --profile work messages read C1234567890/1234567890.123456
slck --profile work messages read C1234567890/1234567890.123456 -o table  # TS | USER_ID | USER | TEXT

# Add/remove reactions
slck --profile work messages react C1234567890 1234567890.123456 thumbsup
slck --profile work messages unreact C1234567890 1234567890.123456 thumbsup

# List who reacted, one row per reaction and user, with user ids
slck --profile work messages reactions C1234567890 1234567890.123456
```

#### Messages Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `send <channel> <text>` | `--thread`, `--broadcast`, `--blocks`, `--simple`, `--channel`, `--file` | Send a message (use `-` for stdin) |
| `update <channel> <ts> <text>` | `--blocks`, `--simple` | Update a message |
| `delete <channel> <ts>` | `--force` | Delete a message (prompts for confirmation) |
| `history <channel>` | `--limit`, `--oldest`, `--latest`, `--full` | Get channel history; with `-o table`, one row per message, newest first: `TS \| USER_ID \| USER \| TEXT`, without the channel's join, leave, topic, purpose and name notices (`--limit` counts them before they are left out) |
| `thread <channel> <ts>` | `--limit`, `--since` | Get thread replies; with `-o table`, one row per message: `TS \| USER_ID \| USER \| TEXT` |
| `read <message-ref>` | `--limit` | Read the thread for a message ref; `-o table` as for `thread` |
| `react <channel> <ts> <emoji>` | | Add reaction |
| `unreact <channel> <ts> <emoji>` | | Remove reaction |
| `reactions <channel> <ts>` | | List who reacted, by user id (`REACTION \| COUNT \| USER_ID \| USER`) |

In their default transcript, `history`, `thread` and `read` print each message's reactions on an indented line under it, with each emoji's count and the names of the users who reacted:

```text
[2025-01-15 09:30] alice: Ready to ship?
	reactions: :+1: 2 (alice, bob), :eyes: 1 (carol)
```

### Pins

```bash
# Pin a message (the timestamp can also be p-prefixed or the message's Slack URL)
slck --profile work pins add C1234567890 1234567890.123456

# List what is pinned in a channel, most recently pinned first
slck --profile work pins list C1234567890

# Unpin a message
slck --profile work pins remove C1234567890 1234567890.123456
```

`add` and `remove` need the `pins:write` scope and `list` needs `pins:read`, on the bot token, or on the user token with `--as-user`. Neither scope is in the default manifest; the extended manifest has both. Adding a pin that exists, or removing one that does not, succeeds and says so.

`list` prints one row per pin; `remove` takes the `TS` value. A pinned file has `-` for `TS` and `AUTHOR`.

```text
TS | PINNED | PINNED_BY | AUTHOR | TEXT
1699999000.000200 | 2023-11-14 22:16 | bob | alice | On call this week: @bob
```

#### Pins Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `add <channel> <ts>` | | Pin a message (idempotent) |
| `remove <channel> <ts>` | | Unpin a message (idempotent) |
| `list <channel>` | | List pinned items |

### Search

> **Note:** Search requires a user token (`xoxp-*`). See [Token Types](#token-types).

```bash
# Search messages
slck --profile work search messages "quarterly report"
slck --profile work search messages "in:#general bug fix"
slck --profile work search messages "from:@alice project update"

# Search files
slck --profile work search files "budget spreadsheet"
slck --profile work search files "type:pdf report"

# Search all (messages + files)
slck --profile work search all "project proposal"
slck --profile work search all "quarterly" --sort timestamp

# With pagination
slck --profile work search messages "error" --count 50 --page 2

# Full message text instead of the truncated one-line table
slck --profile work search messages "release notes" --full --count 5
# Full text is unbounded per result, so keep --count small: a page of full
# messages can be long to read and costly to feed to an agent. slck prints a
# note to stderr when --full prints more than 10 results.

# Using query builder flags (alternative to modifiers in query string)
slck --profile work search messages "meeting" --in "#general"
slck --profile work search messages "update" --from "@alice"
slck --profile work search messages "report" --scope public
slck --profile work search messages "project" --after 2025-01-01 --before 2025-12-31
slck --profile work search messages "link" --has-link
slck --profile work search files "document" --type pdf
```

#### Search Modifiers

| Modifier | Example | Description |
|----------|---------|-------------|
| `in:` | `in:#channel` or `in:@user` | Search in specific channel or DM |
| `from:` | `from:@username` | Content from specific user |
| `before:` | `before:2025-01-01` | Before date |
| `after:` | `after:2025-01-01` | After date |
| `has:link` | | Messages containing links |
| `has:reaction` | | Messages with reactions |
| `type:` | `type:pdf` | Files of specific type |

#### Search Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `messages <query>` | `--count`, `--page`, `--sort`, `--sort-dir`, `--highlight`, `--full`, `--scope`, `--in`, `--from`, `--after`, `--before`, `--has-link`, `--has-reaction` | Search messages |
| `files <query>` | `--count`, `--page`, `--sort`, `--sort-dir`, `--highlight`, `--full`, `--scope`, `--in`, `--from`, `--after`, `--before`, `--type`, `--has-pin` | Search files |
| `all <query>` | `--count`, `--page`, `--sort`, `--sort-dir`, `--highlight`, `--full`, `--scope`, `--in`, `--from`, `--after`, `--before`, `--has-link`, `--has-reaction` | Search messages and files |

#### Search Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--count` | `-c` | `20` | Results per page (max 100) |
| `--page` | `-p` | `1` | Page number (max 100) |
| `--sort` | `-s` | `score` | Sort by: `score` or `timestamp` |
| `--sort-dir` | | `desc` | Sort direction: `asc` or `desc` |
| `--highlight` | | `false` | Highlight matching terms |
| `--full` | | `false` | Print each result's complete text (messages) or name and title (files), one block per result, instead of the one-line table that cuts the last column at 60 characters |

#### Query Builder Flags

These flags provide an alternative to using modifiers in the query string:

| Flag | Description |
|------|-------------|
| `--scope` | Search scope: `all`, `public`, `private`, `dm`, `mpim` |
| `--in` | Filter by channel (e.g., `#general` or `general`) |
| `--from` | Filter by user (e.g., `@alice` or `alice`) |
| `--after` | Content after date (YYYY-MM-DD) |
| `--before` | Content before date (YYYY-MM-DD) |
| `--has-link` | Messages containing links |
| `--has-reaction` | Messages with reactions |
| `--type` | File type filter (files only, e.g., `pdf`, `image`) |
| `--has-pin` | Files that are pinned (files only) |

### Workspace

```bash
# Get workspace info
slck --profile work workspace info
```

### Emoji

```bash
# List custom workspace emoji
slck --profile work emoji list

# Include aliases
slck --profile work emoji list --include-aliases
```

#### Emoji Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `list` | `--include-aliases` | List custom workspace emoji |

### Files

```bash
# Download a file by ID
slck --profile work files download F0123ABCD45

# Download to a specific path
slck --profile work files download F0123ABCD45 --output report.pdf

# Download using a Slack file URL
slck --profile work files download "https://files.slack.com/files-pri/T.../F0123ABCD45/file.csv"

# Upload a picture without posting it, to show it in a Block Kit message
slck --profile work files upload poster.png
# ID: F0POSTER1
slck --profile work messages send C1234567890 "Poster" --blocks '[{"type":"image","slack_file":{"id":"F0POSTER1"},"alt_text":"Poster"}]'
```

`files upload` shares the file nowhere: it stays private to whoever uploaded it
until a message refers to it, as an `image` block's `slack_file` does, which
shows the picture in that message instead of as a reply of its own. Slack shows
PNG, JPEG and GIF files that way. Use `messages send --file` to post a file as a
message.

#### Files Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `download <file-id-or-url>` | `--output`, `-O` | Download a Slack file |
| `get <file-id-or-url>` | | Show a file's metadata |
| `upload <path>` | `--title` (also `--file-title`) | Upload a file without posting it, and print its ID |

### Canvas

```bash
# Create a standalone canvas
slck --profile work canvas create --title "Sprint Review" --text "# Sprint Review\n\nContent here"
slck --profile work canvas create --title "Report" --file report.md
echo "# Report" | slck --profile work canvas create --title "Report" --file -

# Create a channel canvas (pinned to channel tab)
slck --profile work canvas create --channel C1234567890 --file runbook.md

# Edit a canvas
slck --profile work canvas edit F12345ABC --text "# Updated content"
slck --profile work canvas edit F12345ABC --file updated.md

# Delete a canvas
slck --profile work canvas delete F12345ABC
```

#### Canvas Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `create` | `--title`, `--text`, `--file`, `--channel` | Create a standalone or channel canvas |
| `edit <canvas-id>` | `--text`, `--file` | Replace canvas content |
| `delete <canvas-id>` | | Delete a canvas |

> **Note:** Canvas commands require additional Slack app scopes not included in the default manifest. See [Slack Canvas API docs](https://docs.slack.dev/surfaces/canvases/) for required scopes.

### Apps

Manage Slack apps through their manifests, so an app's configuration can live in version control and be reviewed like code.

```bash
# Store an app configuration token pair (generate one at api.slack.com/apps,
# "Your App Configuration Tokens"); the JSON is
# {"token": "xoxe.xoxp-...", "refresh_token": "xoxe-...", "exp": <unix seconds>}
<command that prints the pair> | slck --profile work set-credential --key app_config_token --stdin

# Export an app's manifest
slck --profile work apps get A0123456789 > app-manifest.json

# Check a manifest, optionally as an update to an existing app
slck --profile work apps validate --file app-manifest.json --app A0123456789

# See what an update would change (exit 0 same, 1 different, 2 could not compare)
slck --profile work apps diff A0123456789 --file app-manifest.json

# Apply it
slck --profile work apps update A0123456789 --file app-manifest.json

# Create an app; its secrets go only to a new 0600 file
slck --profile work apps create --file app-manifest.json --credentials-file app-credentials.json

# Permanently delete an app (prompts; --force skips the prompt)
slck --profile work apps delete A0123456789
```

#### Apps Command Reference

| Command | Flags | Description |
|---------|-------|-------------|
| `get <app-id>` | `--to-file` | Print an app's manifest as indented JSON with sorted keys |
| `validate` | `--file`, `--app` | Check a manifest with `apps.manifest.validate` |
| `diff <app-id>` | `--file` | Compare the live manifest with a file, one line per difference; settings Slack fills in with false or empty defaults are not differences |
| `create` | `--file`, `--credentials-file` | Create an app; prints its ID and install URL |
| `update <app-id>` | `--file` | Replace an app's manifest; says when a reinstall is needed |
| `delete <app-id>` | `--force` | Permanently delete an app |

Manifest files are JSON, or YAML when the name ends in `.yaml` or `.yml`.

The apps commands authenticate with the app configuration token, not the bot or user token. slck rotates the pair with `tooling.tokens.rotate` when the access token is within five minutes of expiry or Slack rejects it, and saves the new pair to the keyring before using it. `slck --profile work config show` shows when the access token expires and which team it belongs to, never the tokens.

Installing an app to a workspace and reading its bot token need a person in a browser; these commands do neither.

### Watch

Follow messages for replies and reactions as Slack pushes them, instead of polling. One listener holds a Socket Mode connection and keeps each watched thread in a local file; `status` and `wait` read those files and never call Slack.

```bash
# Follow a message (a ref or a permalink): replies in its thread, reactions, edits
slck --profile work watch add C0123ABCD45/1790000000.123456

# Block until it changes, then print the thread and exit 0 (run it in the background)
slck --profile work watch wait C0123ABCD45/1790000000.123456

# Print the thread as the listener last saw it; output changes only when the thread does
slck --profile work watch status C0123ABCD45/1790000000.123456

slck --profile work watch list
slck --profile work watch remove C0123ABCD45/1790000000.123456

# Button clicks in the app's messages, as the listener received them
slck --profile work watch clicks --since 1790000000.000000 -o table

# The listener; keep it running as a launchd agent or systemd user service
slck --profile work watch listen

# Another workspace: its own watches, clicks and listener
slck --profile brand watch listen
```

`status` and `wait` fail when the listener is not connected, so nothing waits on a connection that is gone. Each time the listener connects after being away it reads each watched thread once to catch up. Watches expire after 14 days (`add --days`).

Upgrading from slck before 4.0: a listener service must now run `slck --profile <name> watch listen`; without `--profile` it is refused the next time it starts. Watches an earlier slck kept in `watches/` with no owner record belong to no profile. `list`, `add`, `status`, `wait` and `listen` say where they are, warn about a listener from before 4.0 that is still running, and `listen` will not start beside one. slck does not move those watches, because an unowned store does not record which workspace it was for. To keep them, stop the old listener, move the `<channel>_<ts>.json` files from `watches/` into `profiles/<name>/watches/` in slck's data directory, and start the listener again with `--profile`.

Setup, once per app (the app the user token belongs to):

1. In the app's manifest set `settings.socket_mode_enabled: true` and `settings.event_subscriptions.user_events` to `message.channels`, `message.groups`, `message.im`, `message.mpim`, `reaction_added` and `reaction_removed`, and add the user scopes `channels:history`, `groups:history`, `im:history`, `mpim:history` and `reactions:read`. Apply it with `slck --profile work apps update` and reinstall the app.
2. Generate an app-level token with the `connections:write` scope on the app's Basic Information page and store it: `<command that prints the token> | slck --profile work set-credential --key app_token --stdin`.

Slack then sends the listener every message and reaction in the conversations the user is in; it keeps the ones on watched threads and drops the rest.

For buttons, also set `settings.interactivity.is_enabled: true`, with no request URL: clicks arrive over the same connection. The listener keeps every `block_actions` click for 30 days. `slck --profile work watch clicks` lists them, with `ACTION_TS | CHANNEL | MESSAGE_TS | USER_ID | ACTION_ID | VALUE` under `-o table`, and a watched message's status lists its own. Like `status`, `clicks` fails while the listener is not connected, because Slack does not send a click again. An app that only posts and takes clicks needs no event subscriptions or user token: without a user token, `add` and the listener read threads with the bot token.

### Identity

```bash
# Show authenticated identity (bot, user, workspace)
slck --profile work me
```

### Config

```bash
# Guided interactive setup (bot + optional user token)
slck --profile work init

# Set one credential from stdin (scriptable; no value on the command line)
op read 'op://Personal/slck/bot_token' | slck --profile work set-credential --key bot_token --stdin

# Show current config status (backend, ref, which keys present — never values)
slck --profile work config show

# Delete stored token(s)
slck --profile work config delete-token
```

#### Config Command Reference

Ingress is at the top level, not under `config`:

| Command | Flags | Description |
|---------|-------|-------------|
| `slck --profile work init` | `--bot-token-from-env`, `--user-token-from-env`, `--bot-token-stdin`, `--overwrite`, `--no-verify` | Guided setup; stores into the keyring |
| `slck --profile work set-credential` | `--key`, `--stdin`, `--from-env` | Set one credential of the profile (stdin/env only): `bot_token`, `user_token`, `app_config_token` or `app_token` |

`config` subcommands (none accept a secret value):

| Command | Flags | Description |
|---------|-------|-------------|
| `set-token` | | Removed — errors out, points to `set-credential` |
| `show` | `--json` | Show the profile, its ref, backend, which keys are present (never values) |
| `clear` | `--all` | Remove the profile's credentials; `--all` also removes `config.yml` (every profile) |
| `delete-token` | `--force`, `--type` | Delete stored token(s) |
| `test` | | Test authentication for configured tokens |

The `delete-token` command accepts a `--type` flag:
- `--type bot` - Delete only the bot token
- `--type user` - Delete only the user token
- `--type all` - Delete both tokens (default)

### Keychain access for unattended jobs

`slck --profile work auth key` reads the token from the keychain once, past every cache, and
says whether macOS had to ask. It is the first command to run after an install
or `brew upgrade`: a new build may need someone to answer the keychain's dialog
once. It reads the bot token, or the user token with `--as-user`, of the
profile `--profile` names, and never prints the token.

```bash
# Right after an upgrade: answer the dialog with Always Allow
slck --profile release auth key

# In a scheduled job: never raise a dialog, exit 3 when one would be needed
slck --profile release auth key --no-dialog --json
```

```json
{"schema": "auth-key/v1", "read": true, "source": "keychain", "outcome": "read",
 "service": "slack-chat-api", "account": "release/bot_token",
 "dialog_needed": false, "grant": "always", "elapsed_ms": 12, "signing": {...}}
```

| Field | Values |
|-------|--------|
| `outcome` | `read`, `absent`, `needs_dialog`, `refused`, `no_answer`, `failed` |
| `grant` | `always` when this build reads without a dialog; `once` when the dialog was answered Allow (the next read asks again) |
| `dialog_needed` | whether reading needed a dialog; absent when the platform does not say |

Exit codes: 0 when the token was read or none is stored, 3 when a person is
needed (`needs_dialog`, `refused`, `no_answer`, with an `error` object), 1 when
the keychain failed or the configuration could not be read, 2 on a usage error. `--wait <SECONDS>` bounds how long the
read waits for the dialog. `--no-dialog` reads the item's access control without
reading the secret. It reads the token only when `/usr/bin/security` is trusted
to read it silently, and it reports `needs_dialog` (exit 3) when it is not, or
when the read is refused or has not answered within 10 s. Windows Credential
Manager never asks, so there `--no-dialog` reads normally; on any other store
it is a usage error. The document is the family
CLIs' `auth key` contract.

### Output Formats

All commands support multiple output formats via the `--output` (or `-o`) flag:

```bash
# Default text output
slck --profile work channels list

# Table output (aligned columns)
slck --profile work channels list --output table
```

**Breaking change (#173):** resource `-o json` has been removed. JSON is reserved for control-plane envelopes per cli-common `docs/output-and-rendering.md` §2. The surviving JSON surfaces are `slck --profile work config show --json` (diagnostic; emits the credential/backend status as a JSON envelope) and `slck --profile work auth key --json` (the auth-key/v1 keychain read).

### Shell Completion

```bash
# Bash
slck completion bash > /etc/bash_completion.d/slck

# Zsh
slck completion zsh > "${fpath[1]}/_slck"

# Fish
slck completion fish > ~/.config/fish/completions/slck.fish

# PowerShell
slck completion powershell > slck.ps1
```

## Aliases

Commands have convenient aliases:

| Command | Aliases |
|---------|---------|
| `canvas` | `cv` |
| `channels` | `ch` |
| `users` | `u` |
| `messages` | `msg`, `m` |
| `pins` | `pin` |
| `search` | `s` |
| `emoji` | `e` |
| `workspace` | `ws`, `team` |

## Environment Variables

| Variable | Description |
|----------|-------------|
| `SLCK_AS_USER` | Set to `true` or `1` to default to user token instead of bot token |
| `SLACK_CHAT_API_KEYRING_BACKEND` | Select the keyring backend. Accepts `keychain`, `wincred`, `secret-service`, `file`, `memory`. Precedence: `--backend` flag > this env var > `keyring.backend` in `config.yml` > OS auto-detect (§1.4) |
| `SLACK_CHAT_API_KEYRING_PASSPHRASE` | Passphrase for the encrypted-file backend (the one runtime secret-env exception, §1.4) |
| `NO_COLOR` | Disable colored output when set |
| `XDG_CONFIG_HOME` | Custom config directory (default: `~/.config`) |

> `SLACK_API_TOKEN` / `SLACK_USER_TOKEN` are **no longer read at runtime**
> (§1.11). Use `slck --profile work init --bot-token-from-env` / `slck --profile work set-credential` to
> stage a token into the keyring instead.

## Known Limitations

### Message Length Limits

Slack silently truncates messages exceeding 40,000 characters. `slck` validates message length before sending and returns an error with suggestions:

- Upload as a file: `slck --profile work messages send C123 --file ./content.txt`
- Create a canvas: `slck --profile work canvas create --title "Title" --file ./content.md`

### Unarchiving Channels

Bot tokens (`xoxb-`) cannot unarchive channels due to a [Slack API limitation](https://api.slack.com/methods/conversations.unarchive). When a channel is archived, the bot is automatically removed from it, and bot tokens require membership to unarchive.

**Workarounds:**
- Unarchive channels via the Slack UI
- Use a user token (`xoxp-`) instead of a bot token

## License

MIT
