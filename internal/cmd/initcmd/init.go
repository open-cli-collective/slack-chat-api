package initcmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

// initOptions: tokens are NOT accepted as flag/positional values (§1.5/§1.12).
// They arrive only via a named env var, single-secret stdin, or an
// interactive prompt — all valid *ingress* mechanisms during setup.
type initOptions struct {
	botEnv    string // --bot-token-from-env NAME
	userEnv   string // --user-token-from-env NAME
	botStdin  bool   // --bot-token-stdin (single-secret stdin)
	noVerify  bool
	overwrite bool // --overwrite: resolve a §1.8 legacy/keyring conflict

	stdin     io.Reader                                  // test seam (prompts / --bot-token-stdin)
	newClient func(baseURL, token string) *client.Client // test seam
}

// NewCmd creates the init command.
func NewCmd() *cobra.Command {
	opts := &initOptions{}

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Interactive setup wizard",
		Long: `Set up slck.

Tokens are read from a named environment variable, single-secret stdin, or
an interactive prompt — never from a flag value (which would leak via shell
history / process listings, §1.5/§1.12). Examples:

  slck init --bot-token-from-env SLACK_BOT_TOKEN --user-token-from-env SLACK_USER_TOKEN
  op read 'op://Vault/Slack/bot' | slck init --bot-token-stdin
  slck init                       # interactive`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(opts)
		},
	}

	cmd.Flags().StringVar(&opts.botEnv, "bot-token-from-env", "", "Read the bot token from this env var")
	cmd.Flags().StringVar(&opts.userEnv, "user-token-from-env", "", "Read the user token from this env var")
	cmd.Flags().BoolVar(&opts.botStdin, "bot-token-stdin", false, "Read the bot token from stdin")
	cmd.Flags().BoolVar(&opts.noVerify, "no-verify", false, "Skip token verification")
	cmd.Flags().BoolVar(&opts.overwrite, "overwrite", false, "Resolve a legacy/keyring migration conflict by forcing the legacy value")
	return cmd
}

func (o *initOptions) reader() io.Reader {
	if o.stdin != nil {
		return o.stdin
	}
	return os.Stdin
}

func (o *initOptions) makeClient(token string) *client.Client {
	if o.newClient != nil {
		return o.newClient("", token)
	}
	return client.NewWithConfig("https://slack.com/api", token, nil)
}

func runInit(opts *initOptions) error {
	output.Println("Slack CLI Setup")
	output.Println()

	// Step -1 (must precede the §1.8 keyring migration): the MON-5372
	// config-dir relocation gate. If the old hand-rolled dir and the new
	// statedir-resolved dir both exist with divergent settings, abort
	// BEFORE any token migration / config write — otherwise we'd soft-read
	// one side, migrate, then SaveConfig, papering over the conflict. On
	// only-old we copy old→new (atomic, idempotent).
	if reloc, err := appconfig.DetectConfigRelocation(); err != nil {
		return fmt.Errorf("detecting config relocation: %w", err)
	} else if reloc.CopyNeeded {
		if err := appconfig.ApplyConfigRelocation(reloc); err != nil {
			return fmt.Errorf("relocating config from %s to %s: %w", reloc.OldPath, reloc.NewPath, err)
		}
	}

	// Opening the store runs the one-time legacy migration (§1.8). With
	// --overwrite a legacy/keyring conflict is resolved by forcing legacy.
	open := keychain.Open
	if opts.overwrite {
		open = keychain.OpenForMigrationOverwrite
	}
	st, err := open()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if (st.HasBotToken() || st.HasUserToken()) && !opts.overwrite && opts.interactive() {
		if !promptYesNo(opts.reader(), "Credentials already exist. Overwrite?", false) {
			output.Println("Setup cancelled.")
			return nil
		}
	} else if (st.HasBotToken() || st.HasUserToken()) && !opts.interactive() {
		// Non-interactive ingress (env/stdin) cannot prompt, so an
		// accidental CI re-run of `slck init` would silently replace a
		// stored credential. Emit a stderr notice first — the ref is not
		// secret and the value is never printed (§1.12).
		fmt.Fprintf(os.Stderr, "Notice: overwriting existing credential(s) at %s\n", st.Ref())
	}

	botToken, err := opts.resolveBot()
	if err != nil {
		return err
	}
	userToken, err := opts.resolveUser()
	if err != nil {
		return err
	}
	if botToken == "" && userToken == "" {
		output.Println("No tokens provided. Setup cancelled.")
		return nil
	}

	// workspace stores info.TeamID — the stable machine identifier (e.g.
	// T04AB1234), not the human-readable info.Team display name shown by
	// verify(). The ID is durable across workspace renames; config show
	// reports it as a non-secret correlation field, not for display polish.
	workspace := ""

	if botToken != "" {
		if t := keychain.DetectTokenType(botToken); t != "bot" {
			return fmt.Errorf("expected bot token (xoxb-*), got %s token", t)
		}
		if !opts.noVerify {
			info, err := opts.verify(botToken, "Bot")
			if err != nil {
				return fmt.Errorf("bot token verification failed: %w", err)
			}
			workspace = info.TeamID
		}
		if err := st.SetBotToken(botToken); err != nil {
			return err
		}
		output.Println("Bot token saved.")
	}

	if userToken != "" {
		if t := keychain.DetectTokenType(userToken); t != "user" {
			return fmt.Errorf("expected user token (xoxp-*), got %s token", t)
		}
		if !opts.noVerify {
			info, err := opts.verify(userToken, "User")
			if err != nil {
				return fmt.Errorf("user token verification failed: %w", err)
			}
			if workspace == "" {
				workspace = info.TeamID
			}
		}
		if err := st.SetUserToken(userToken); err != nil {
			return err
		}
		output.Println("User token saved.")
	}

	// Persist non-secret config (credential_ref + workspace, §1.2/§2.4).
	// Use LoadForRuntime even here so the dual-return-on-conflict contract
	// is never exposed to a `if err != nil` callsite: by this point the
	// init relocation gate above has reconciled or aborted, so soft-degrade
	// is moot — but routing through LoadForRuntime keeps the read pattern
	// uniform and the contract harder to misuse.
	// config.yml describes the default credentials, so a --profile run
	// stores its tokens and leaves the file alone.
	profileFlag := ""
	if st.Profiled() {
		profileFlag = " --profile " + keychain.Profile()
	} else {
		cfg, err := appconfig.LoadForRuntime()
		if err != nil {
			return err
		}
		if workspace != "" {
			cfg.Workspace = workspace
		}
		if err := cfg.Save(); err != nil {
			return err
		}
	}

	output.Println()
	if profileFlag != "" {
		output.Printf("Profile %s saved. Try it out:\n", keychain.Profile())
	} else {
		output.Println("Configuration saved. Try it out:")
	}
	if botToken != "" {
		output.Printf("  slck%s channels list\n", profileFlag)
	}
	if userToken != "" {
		output.Printf("  slck%s search messages \"hello\"\n", profileFlag)
	}
	return nil
}

// interactive reports whether init will prompt (no ingress flags given).
func (o *initOptions) interactive() bool {
	return o.botEnv == "" && o.userEnv == "" && !o.botStdin
}

func (o *initOptions) verify(token, label string) (*client.AuthTestResponse, error) {
	output.Printf("Verifying %s token...\n", label)
	info, err := o.makeClient(token).AuthTest()
	if err != nil {
		return nil, err
	}
	output.Printf("  Connected to workspace: %s\n", info.Team)
	return info, nil
}

func (o *initOptions) resolveBot() (string, error) {
	switch {
	case o.botEnv != "":
		// Explicit env ingress must fail closed: an unset/empty var is an
		// error, not a silent "no bot token" that reports setup success
		// while storing nothing.
		v := os.Getenv(o.botEnv)
		if v == "" {
			return "", fmt.Errorf("--bot-token-from-env %s is empty or unset", o.botEnv)
		}
		return v, nil
	case o.botStdin:
		b, err := io.ReadAll(o.reader())
		if err != nil {
			return "", fmt.Errorf("read bot token from stdin: %w", err)
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	default:
		return promptToken(o.reader(), "Bot Token (xoxb-...)")
	}
}

func (o *initOptions) resolveUser() (string, error) {
	if o.userEnv != "" {
		v := os.Getenv(o.userEnv)
		if v == "" {
			return "", fmt.Errorf("--user-token-from-env %s is empty or unset", o.userEnv)
		}
		return v, nil
	}
	if !o.interactive() {
		return "", nil // non-interactive run only sets what was supplied
	}
	if !promptYesNo(o.reader(), "Add a user token as well? (needed for search)", false) {
		return "", nil
	}
	return promptToken(o.reader(), "User Token (xoxp-...)")
}

// promptToken reads a token interactively. When stdin is a real terminal it
// is read WITHOUT echo (§1.12 — a typed token must not be displayed); the
// test seam (an injected non-terminal reader) falls back to a line read.
func promptToken(reader io.Reader, prompt string) (string, error) {
	fmt.Printf("%s: ", prompt)
	if f, ok := reader.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Println()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	scanner := bufio.NewScanner(reader)
	if scanner.Scan() {
		return strings.TrimSpace(scanner.Text()), nil
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", nil
}

func promptYesNo(reader io.Reader, prompt string, defaultYes bool) bool {
	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	fmt.Printf("%s%s", prompt, suffix)

	scanner := bufio.NewScanner(reader)
	if scanner.Scan() {
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer == "" {
			return defaultYes
		}
		return answer == "y" || answer == "yes"
	}
	return defaultYes
}
