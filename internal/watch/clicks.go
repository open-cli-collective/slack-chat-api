package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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

// tsBefore orders two Slack ts values as numbers.
func tsBefore(a, b string) bool {
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	if as != bs {
		return as < bs
	}
	return af < bf
}

// TSAfter reports whether Slack ts a comes after b.
func TSAfter(a, b string) bool {
	return tsBefore(b, a)
}

// Clicks reads the clicks the listener kept, oldest first.
func (s *Store) Clicks() ([]Click, error) {
	var clicks []Click
	if err := readJSON(filepath.Join(s.dir, clicksFile), &clicks); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return clicks, nil
}

// AddClicks keeps new clicks, dropping those older than KeepClicks before
// now and the oldest past MaxClicks.
func (s *Store) AddClicks(added []Click, now time.Time) error {
	return s.withLock(func() error {
		clicks, err := s.Clicks()
		if err != nil {
			return err
		}
		clicks = append(clicks, added...)
		sort.SliceStable(clicks, func(i, j int) bool { return tsBefore(clicks[i].At, clicks[j].At) })
		kept := clicks[:0]
		for _, c := range clicks {
			if at := tsTime(c.At); at.IsZero() || now.Sub(at) <= KeepClicks {
				kept = append(kept, c)
			}
		}
		if len(kept) > MaxClicks {
			kept = kept[len(kept)-MaxClicks:]
		}
		return writeJSON(filepath.Join(s.dir, clicksFile), kept)
	})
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
		fmt.Fprintf(&b, "  %s  %s clicked %s", when, c.User, c.ActionID)
		if c.Value != "" {
			fmt.Fprintf(&b, " (%s)", c.Value)
		}
		b.WriteString("\n")
	}
	return b.String()
}
