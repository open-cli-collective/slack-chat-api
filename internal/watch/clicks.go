package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

// Click is one press of a button in a message, as Slack sends it in a
// block_actions interaction over the Socket Mode connection.
type Click struct {
	// At is the click's action_ts.
	At        string `json:"action_ts"`
	Channel   string `json:"channel"`
	MessageTS string `json:"message_ts"`
	User      string `json:"user"`
	ActionID  string `json:"action_id"`
	BlockID   string `json:"block_id,omitempty"`
	Value     string `json:"value,omitempty"`
}

// KeepClicks is how long the listener keeps a click.
const KeepClicks = 30 * 24 * time.Hour

// MaxClicks bounds the clicks kept, newest first.
const MaxClicks = 5000

// MaxWatchClicks bounds the clicks listed under one watched message, newest
// first, so a busy message keeps its file and status small.
const MaxWatchClicks = 100

const clicksFile = "clicks.json"

type interaction struct {
	Type string `json:"type"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	Container struct {
		ChannelID string `json:"channel_id"`
		MessageTS string `json:"message_ts"`
	} `json:"container"`
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
	Message struct {
		TS string `json:"ts"`
	} `json:"message"`
	Actions []struct {
		ActionID string `json:"action_id"`
		BlockID  string `json:"block_id"`
		Value    string `json:"value"`
		ActionTS string `json:"action_ts"`
	} `json:"actions"`
}

// ParseClicks reads the clicks an interactive payload carries. Only a
// block_actions interaction on a message carries any; every other kind (a
// shortcut, a modal's submission) yields none.
func ParseClicks(payload json.RawMessage) ([]Click, error) {
	var in interaction
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, fmt.Errorf("an interaction that does not parse: %w", err)
	}
	if in.Type != "block_actions" {
		return nil, nil
	}
	channel := firstOf(in.Container.ChannelID, in.Channel.ID)
	message := firstOf(in.Container.MessageTS, in.Message.TS)
	if channel == "" || message == "" || in.User.ID == "" {
		return nil, nil
	}
	clicks := make([]Click, 0, len(in.Actions))
	for _, a := range in.Actions {
		clicks = append(clicks, Click{
			At:        a.ActionTS,
			Channel:   channel,
			MessageTS: message,
			User:      in.User.ID,
			ActionID:  a.ActionID,
			BlockID:   a.BlockID,
			Value:     a.Value,
		})
	}
	return clicks, nil
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// tsTime reads a Slack ts (seconds.micros) as a time; zero when it is not one.
func tsTime(ts string) time.Time {
	secs, _, _ := strings.Cut(ts, ".")
	n, err := strconv.ParseInt(secs, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// ValidTS reports whether text is a Slack ts: digits, optionally a dot and
// more digits.
func ValidTS(text string) bool {
	secs, frac, dotted := strings.Cut(text, ".")
	return secs != "" && allDigits(secs) && (!dotted || (frac != "" && allDigits(frac)))
}

func allDigits(text string) bool {
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// tsBefore orders two Slack ts values as numbers: the seconds by value, then
// the fractions with the shorter padded, so ".5" comes after ".000001".
func tsBefore(a, b string) bool {
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	as, bs = strings.TrimLeft(as, "0"), strings.TrimLeft(bs, "0")
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	if as != bs {
		return as < bs
	}
	for len(af) < len(bf) {
		af += "0"
	}
	for len(bf) < len(af) {
		bf += "0"
	}
	return af < bf
}

// key names a click, so a payload Slack sends again is kept once.
func (c Click) key() string {
	return strings.Join([]string{c.At, c.Channel, c.MessageTS, c.User, c.ActionID}, "\x00")
}

// TSAfter reports whether Slack ts a comes after b.
func TSAfter(a, b string) bool {
	return tsBefore(b, a)
}

// Clicks reads the clicks the listener kept, oldest first.
func (s *Store) Clicks() ([]Click, error) {
	var clicks []Click
	if err := readJSON(s.meta(clicksFile), &clicks); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return clicks, nil
}

// AddClicks keeps new clicks, dropping those older than KeepClicks before
// now and the oldest past MaxClicks. A click it already keeps (Slack sends a
// payload again when its acknowledgement was lost) is kept once. Returns
// the clicks it added.
func (s *Store) AddClicks(clicks []Click, now time.Time) ([]Click, error) {
	var added []Click
	err := s.withLock(func() error {
		existing, err := s.Clicks()
		if err != nil {
			return err
		}
		seen := make(map[string]bool, len(existing))
		for _, c := range existing {
			seen[c.key()] = true
		}
		for _, c := range clicks {
			if !seen[c.key()] {
				seen[c.key()] = true
				added = append(added, c)
			}
		}
		if len(added) == 0 {
			return nil
		}
		all := append(existing, added...)
		sort.SliceStable(all, func(i, j int) bool { return tsBefore(all[i].At, all[j].At) })
		kept := all[:0]
		for _, c := range all {
			if at := tsTime(c.At); at.IsZero() || now.Sub(at) <= KeepClicks {
				kept = append(kept, c)
			}
		}
		if len(kept) > MaxClicks {
			kept = kept[len(kept)-MaxClicks:]
		}
		return writeJSON(s.meta(clicksFile), kept)
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// HasClick reports whether clicks holds c.
func HasClick(clicks []Click, c Click) bool {
	for _, k := range clicks {
		if k.key() == c.key() {
			return true
		}
	}
	return false
}

// renderClicks lists a watched message's clicks under its thread, so
// status and wait see a click as a change.
func renderClicks(clicks []Click) string {
	if len(clicks) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nClicks:\n")
	for _, c := range clicks {
		at := tsTime(c.At)
		when := c.At
		if !at.IsZero() {
			when = at.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(&b, "  %s  %s clicked %s", when, output.OneLine(c.User), output.OneLine(c.ActionID))
		if c.Value != "" {
			fmt.Fprintf(&b, " (%s)", output.OneLine(c.Value))
		}
		b.WriteString("\n")
	}
	return b.String()
}
