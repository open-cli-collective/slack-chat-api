// Package authkey is `slck auth key`: read one credential once, past every
// cache, and say what the keychain did (auth-key/v1). It is a port of the
// family Rust CLIs' pk-cli-auth `key::check_item`, and its JSON document,
// text block and exit codes are theirs.
//
// The first run of a newly built or upgraded binary is the one macOS asks
// about. At most one read may raise a dialog, and it is never tried again.
// On macOS a read that may not ask (ItemReader.GetQuiet) comes before it,
// which says whether a dialog is needed, and another follows a dialog that
// was answered, which says whether the answer was Always Allow or Allow:
// macOS does not report the button, and lets this binary read again without
// asking only after Always Allow.
package authkey

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/open-cli-collective/slack-chat-api/internal/codesign"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

// Schema is the document's schema name.
const Schema = "auth-key/v1"

// Args are the `auth key` flags.
type Args struct {
	// NoDialog: raise no keychain dialog; fail with exit 3 if reading the
	// item would need one.
	NoDialog bool
	// Wait is how long to wait for the dialog to be answered; zero waits
	// until it is.
	Wait time.Duration
}

// Source is where the item came from.
type Source string

const (
	// SourceKeychain: read by this command. It has no cache, so an item that
	// was read is always this.
	SourceKeychain Source = "keychain"
	// SourceNone: nothing was read.
	SourceNone Source = "none"
)

// Outcome is what the keychain did.
type Outcome string

const (
	// OutcomeRead: it gave the item.
	OutcomeRead Outcome = "read"
	// OutcomeAbsent: it holds no such item. No dialog is raised for one.
	OutcomeAbsent Outcome = "absent"
	// OutcomeRefused: the person denied it, or it could not ask.
	OutcomeRefused Outcome = "refused"
	// OutcomeNeedsDialog: it would have had to ask, and --no-dialog said not
	// to.
	OutcomeNeedsDialog Outcome = "needs_dialog"
	// OutcomeNoAnswer: nobody answered its dialog within --wait.
	OutcomeNoAnswer Outcome = "no_answer"
	// OutcomeFailed: it failed otherwise.
	OutcomeFailed Outcome = "failed"
)

// Grant is what macOS lets this binary do next.
type Grant string

const (
	// GrantAlways: read the item without asking. No dialog was needed, or it
	// was answered Always Allow.
	GrantAlways Grant = "always"
	// GrantOnce: the dialog was answered Allow, which covered that one read.
	// The next asks again.
	GrantOnce Grant = "once"
)

// Code is the error class of a Failure, the family error contract's
// `error.code`. Only these four are used.
type Code string

const (
	// CodeAuth: a person is needed (exit 3).
	CodeAuth Code = "auth"
	// CodeKeychain: the keychain failed (exit 1).
	CodeKeychain Code = "keychain"
	// CodeUsage: a usage error, before anything was read (exit 2).
	CodeUsage Code = "usage"
	// CodeOther: anything else, such as an unreadable config.yml (exit 1).
	CodeOther Code = "other"
)

// Failure is why the command fails, in the family error contract: the
// `error` object of the JSON document, and the exit code.
type Failure struct {
	Code   Code   `json:"code"`
	Base   string `json:"-"`
	Reason string `json:"reason,omitempty"`
	Remedy string `json:"remedy,omitempty"`
}

// Error is the message, with the remedy after it.
func (f *Failure) Error() string {
	if f.Remedy == "" {
		return f.Base
	}
	return f.Base + " — " + f.Remedy
}

// ExitCode is the process exit status the failure ends with.
func (f *Failure) ExitCode() int {
	switch f.Code {
	case CodeAuth:
		return 3
	case CodeUsage:
		return 2
	}
	return 1
}

// JSONObject is the error object: code, message, reason, remedy.
func (f *Failure) JSONObject() map[string]string {
	o := map[string]string{"code": string(f.Code), "message": f.Error()}
	if f.Reason != "" {
		o["reason"] = f.Reason
	}
	if f.Remedy != "" {
		o["remedy"] = f.Remedy
	}
	return o
}

// Check is the `auth key --json` document (auth-key/v1). It never holds the
// item that was read.
type Check struct {
	Schema  string  `json:"schema"`
	Read    bool    `json:"read"`
	Source  Source  `json:"source"`
	Outcome Outcome `json:"outcome"`
	// Service is the keychain service read; absent when the store is not
	// the macOS Keychain.
	Service string `json:"service,omitempty"`
	Account string `json:"account"`
	// DialogNeeded says whether reading the item needed a dialog; absent
	// when the platform does not say.
	DialogNeeded *bool `json:"dialog_needed,omitempty"`
	// Grant is present when the item was read and the platform says.
	Grant     Grant             `json:"grant,omitempty"`
	ElapsedMS int64             `json:"elapsed_ms"`
	Signing   *codesign.Signing `json:"signing,omitempty"`
	// Error is the failure's object, present only on a failure.
	Error map[string]string `json:"error,omitempty"`

	failure *Failure
}

// Failure is why the command fails: nil when the item was read, or when
// there is nothing stored.
func (c *Check) Failure() *Failure { return c.failure }

// ExitCode is 0, or the failure's exit code.
func (c *Check) ExitCode() int {
	if c.failure == nil {
		return 0
	}
	return c.failure.ExitCode()
}

// Text is the standard `Key: value` block.
func (c *Check) Text() string {
	yesNo := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	item := c.Account
	if c.Service != "" {
		item = c.Service + ", " + c.Account
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Read:          %s\n", yesNo(c.Read))
	fmt.Fprintf(&b, "Source:        %s (%s)\n", c.Source, item)
	if c.Outcome == OutcomeAbsent && c.failure == nil {
		b.WriteString("Nothing stored: no token under this profile\n")
	}
	if c.DialogNeeded != nil {
		fmt.Fprintf(&b, "Dialog needed: %s\n", yesNo(*c.DialogNeeded))
	}
	switch c.Grant {
	case GrantAlways:
		b.WriteString("Grant:         always\n")
	case GrantOnce:
		b.WriteString("Grant:         once (the next read asks again; choose Always Allow then)\n")
	}
	fmt.Fprintf(&b, "Elapsed:       %d ms\n", c.ElapsedMS)
	if c.Signing != nil {
		fmt.Fprintf(&b, "Signed:        %s\n", c.Signing)
	}
	return b.String()
}

// ErrNoDialogUnsupported is the usage error for --no-dialog on a store that
// cannot be read without possibly asking. Nothing was read.
var ErrNoDialogUnsupported = &Failure{
	Code: CodeUsage,
	Base: "--no-dialog needs a keychain that can be read without possibly asking; this one cannot",
}

type end struct {
	outcome Outcome
	status  int
	err     error
}

// CheckItem reads the item once, as `auth key` does. signing is the running
// binary's signature (codesign.RunningBinary), passed in so tests need none.
//
// The error is a usage error (ErrNoDialogUnsupported), before anything is
// read. Every other failure is in the Check.
func CheckItem(r keychain.ItemReader, args Args, signing *codesign.Signing) (*Check, error) {
	started := time.Now()
	var e end
	var dialogNeeded *bool
	yes, no := true, false

	quiet, err := r.GetQuiet()
	switch {
	case err != nil:
		e = end{outcome: OutcomeFailed, err: err}
	case quiet.Outcome == keychain.QuietFound:
		e, dialogNeeded = end{outcome: OutcomeRead}, &no
	case quiet.Outcome == keychain.QuietAbsent, quiet.Outcome == keychain.QuietAbsentLocked:
		e, dialogNeeded = end{outcome: OutcomeAbsent}, &no
	case quiet.Outcome == keychain.QuietNeedsPerson && args.NoDialog:
		e, dialogNeeded = end{outcome: OutcomeNeedsDialog}, &yes
	case quiet.Outcome == keychain.QuietNeedsPerson:
		e, dialogNeeded = ask(r, args.Wait), &yes
	case args.NoDialog:
		return nil, ErrNoDialogUnsupported
	default:
		e = ask(r, args.Wait)
	}
	elapsed := time.Since(started)

	var grant Grant
	if e.outcome == OutcomeRead && dialogNeeded != nil {
		if !*dialogNeeded {
			grant = GrantAlways
		} else if again, err := r.GetQuiet(); err == nil {
			switch again.Outcome {
			case keychain.QuietFound:
				grant = GrantAlways
			case keychain.QuietNeedsPerson:
				grant = GrantOnce
			}
		}
	}

	var failure *Failure
	switch e.outcome {
	case OutcomeRefused:
		failure = unread(fmt.Sprintf("the keychain refused the read (status %d): its dialog was denied, or it could not ask (no login session, or a locked keychain)", e.status),
			"run this again at the screen and choose Always Allow")
	case OutcomeNeedsDialog:
		why := "this build may not read the token until someone answers the keychain's dialog; none was raised"
		if quiet.Status != 0 {
			why += fmt.Sprintf(" (the item's access control could not be read: status %d)", quiet.Status)
		}
		failure = unread(why,
			"run `slck --profile <name> auth key` at the screen without --no-dialog and choose Always Allow")
	case OutcomeNoAnswer:
		failure = unread(fmt.Sprintf("nobody answered the keychain's dialog within %d s", int(args.Wait.Seconds())),
			"run this again at the screen and choose Always Allow")
	case OutcomeFailed:
		failure = &Failure{Code: CodeKeychain, Base: "keychain error: " + e.err.Error()}
	}

	read := e.outcome == OutcomeRead
	c := &Check{
		Schema:       Schema,
		Read:         read,
		Source:       SourceNone,
		Outcome:      e.outcome,
		Service:      r.Service(),
		Account:      r.Account(),
		DialogNeeded: dialogNeeded,
		Grant:        grant,
		ElapsedMS:    elapsed.Milliseconds(),
		Signing:      signing,
		failure:      failure,
	}
	if read {
		c.Source = SourceKeychain
	}
	if failure != nil {
		c.Error = failure.JSONObject()
	}
	return c, nil
}

// ask is the one read that may raise a dialog, waiting for it at most wait
// (zero: until it is answered). One left unanswered goes on in the
// background until the process ends.
func ask(r keychain.ItemReader, wait time.Duration) end {
	type answer struct {
		read keychain.AskedRead
		err  error
	}
	var got answer
	if wait <= 0 {
		got.read, got.err = r.GetAsking()
	} else {
		ch := make(chan answer, 1)
		go func() {
			read, err := r.GetAsking()
			ch <- answer{read, err}
		}()
		select {
		case got = <-ch:
		case <-time.After(wait):
			return end{outcome: OutcomeNoAnswer}
		}
	}
	if got.err != nil {
		return end{outcome: OutcomeFailed, err: got.err}
	}
	switch got.read.Outcome {
	case keychain.AskedFound:
		return end{outcome: OutcomeRead}
	case keychain.AskedAbsent:
		return end{outcome: OutcomeAbsent}
	case keychain.AskedRefused:
		return end{outcome: OutcomeRefused, status: got.read.Status}
	}
	return end{outcome: OutcomeFailed, err: errors.New("the keychain's answer is not one this build knows")}
}

func unread(message, remedy string) *Failure {
	return &Failure{Code: CodeAuth, Base: message, Reason: "credential_unreadable", Remedy: remedy}
}
