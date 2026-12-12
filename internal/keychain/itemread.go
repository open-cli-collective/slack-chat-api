package keychain

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/open-cli-collective/cli-common/credstore"
)

// QuietOutcome is what a read that may not ask the person anything found.
type QuietOutcome int

const (
	// QuietFound: the item, read without a dialog.
	QuietFound QuietOutcome = iota
	// QuietAbsent: no such item, and storing one asks nobody.
	QuietAbsent
	// QuietAbsentLocked: no such item, in a keychain that is locked. The
	// read needed nobody; storing one would raise the unlock dialog.
	QuietAbsentLocked
	// QuietNeedsPerson: the item is there, and reading it needs a person
	// (on macOS a dialog, which was not raised).
	QuietNeedsPerson
	// QuietUnsupported: this store cannot be read without possibly asking.
	// Nothing was read.
	QuietUnsupported
)

// QuietRead is the answer of ItemReader.GetQuiet. Secret is set only for
// QuietFound.
type QuietRead struct {
	Outcome QuietOutcome
	Secret  string
	// Status is the platform's code when the item's access could not be
	// read (QuietNeedsPerson); 0 otherwise.
	Status int
}

// AskedOutcome is what a read that may ask the person found.
type AskedOutcome int

const (
	// AskedFound: the item.
	AskedFound AskedOutcome = iota
	// AskedAbsent: no such item.
	AskedAbsent
	// AskedRefused: the person said no, or the platform could not ask (a
	// locked keychain, no login session). Status is the platform's code.
	AskedRefused
)

// AskedRead is the answer of ItemReader.GetAsking. Secret is set only for
// AskedFound, Status only for AskedRefused.
type AskedRead struct {
	Outcome AskedOutcome
	Secret  string
	Status  int
}

// ItemReader reads one credential item and says whether the platform had to
// ask the person for it. `slck auth key` is its only user: every other read
// goes through Store's getters, which read the same way.
type ItemReader interface {
	// GetQuiet reads the item without asking anyone. It never raises a
	// dialog and never waits on one.
	GetQuiet() (QuietRead, error)
	// GetAsking reads the item as slck's own reads do: on macOS it may raise
	// one dialog and waits for its answer.
	GetAsking() (AskedRead, error)
	// Service is the keychain service the item is under, or "" when the
	// store is not the macOS Keychain.
	Service() string
	// Account is the item's account (<profile>/<key>).
	Account() string
}

// ItemReader returns the reader for one key of this store's bundle. Every
// read of the secret goes through credstore, as slck's own reads do. On macOS
// with the Keychain backend that read runs /usr/bin/security, and the quiet
// read first finds from the item's access control whether /usr/bin/security
// may read it without a dialog, so whether macOS asks is the same question
// slck's own reads raise.
func (s *Store) ItemReader(key string) (ItemReader, error) {
	if !slices.Contains(allowedKeys, key) {
		return nil, fmt.Errorf("slck: %q is not a credential key (one of %v)", key, allowedKeys)
	}
	account := s.profile + "/" + key
	backend, _ := s.cs.Backend()
	if backend == credstore.BackendKeychain {
		if native := newKeychainItem(s, key); native != nil {
			return native, nil
		}
	}
	return &storeItem{
		store:   s,
		key:     key,
		account: account,
		// Windows Credential Manager never asks, so a plain read is quiet.
		quiet: backend == credstore.BackendWinCred,
	}, nil
}

// storeItem reads through credstore, for a store whose reads cannot be told
// apart from a dialog (or that never raises one).
type storeItem struct {
	store   *Store
	key     string
	account string
	quiet   bool
}

func (i *storeItem) read() (string, bool, error) {
	v, err := i.store.cs.Get(i.store.profile, i.key)
	if errors.Is(err, credstore.ErrNotFound) || (err == nil && v == "") {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read %s from %s: %w", i.key, i.store.ref, err)
	}
	return v, true, nil
}

func (i *storeItem) GetQuiet() (QuietRead, error) {
	if !i.quiet {
		return QuietRead{Outcome: QuietUnsupported}, nil
	}
	v, found, err := i.read()
	switch {
	case err != nil:
		return QuietRead{}, err
	case !found:
		return QuietRead{Outcome: QuietAbsent}, nil
	}
	return QuietRead{Outcome: QuietFound, Secret: v}, nil
}

func (i *storeItem) GetAsking() (AskedRead, error) {
	v, found, err := i.read()
	switch {
	case err != nil:
		return AskedRead{}, err
	case !found:
		return AskedRead{Outcome: AskedAbsent}, nil
	}
	return AskedRead{Outcome: AskedFound, Secret: v}, nil
}

// readThroughStore reads key as every slck read does, through credstore. On
// macOS credstore runs /usr/bin/security, which exits with the low byte of
// the Security framework's status; a refusal among them is told apart from
// a failure.
func readThroughStore(s *Store, key string) (AskedRead, error) {
	v, err := s.cs.Get(s.profile, key)
	switch {
	case errors.Is(err, credstore.ErrNotFound) || (err == nil && v == ""):
		return AskedRead{Outcome: AskedAbsent}, nil
	case err == nil:
		return AskedRead{Outcome: AskedFound, Secret: v}, nil
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		if status, ok := refusalFromExit(exit.ExitCode()); ok {
			return AskedRead{Outcome: AskedRefused, Status: status}, nil
		}
	}
	return AskedRead{}, fmt.Errorf("read %s from %s: %w", key, s.ref, err)
}

// refusalFromExit maps /usr/bin/security's exit status (the status's low
// byte) back to a refusal status.
func refusalFromExit(code int) (int, bool) {
	for _, status := range []int{errSecAuthFailed, errSecUserCanceled, errSecInteractionNotAllowed, errSecInteractionRequired} {
		if status&0xff == code {
			return status, true
		}
	}
	return 0, false
}

// QuietReadTimeout bounds the read that follows a prediction of no dialog.
// The prediction models the access control macOS checks; if it is wrong,
// /usr/bin/security raises a dialog and waits, and the quiet read gives up
// after this long rather than waiting on it.
const QuietReadTimeout = 10 * time.Second

// readAfterPrediction is the quiet read once the access control said no
// dialog is needed: read reads the secret, as every slck read does. A
// refusal, or no answer within timeout (a dialog the prediction missed), is
// QuietNeedsPerson, so `auth key --no-dialog` exits 3 rather than failing
// or waiting. Any other failure is returned. locked says whether the default
// keychain is locked, asked only for an absent item.
func readAfterPrediction(read func() (AskedRead, error), timeout time.Duration, locked func() bool) (QuietRead, error) {
	type answer struct {
		read AskedRead
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		r, err := read()
		ch <- answer{r, err}
	}()
	select {
	case got := <-ch:
		if got.err != nil {
			return QuietRead{}, got.err
		}
		return quietFromAsked(got.read, locked), nil
	case <-time.After(timeout):
		return QuietRead{Outcome: QuietNeedsPerson}, nil
	}
}

// itemAccess is what a macOS Keychain item's access control says, read
// without its secret (itemread_darwin.go).
type itemAccess struct {
	// Locked is the item's keychain: 1 locked, 0 unlocked, -1 unknown.
	Locked int
	// DecryptAnyApp: an entry allowing the secret's decryption trusts
	// every application.
	DecryptAnyApp bool
	// DecryptSecurity: such an entry lists /usr/bin/security.
	DecryptSecurity bool
	// DecryptPassphrase: that entry asks for the keychain password anyway.
	DecryptPassphrase bool
	// HasPartition: the item has a partition list.
	HasPartition bool
	// PartitionApple: the partition list holds apple-tool:, the group
	// /usr/bin/security signs as.
	PartitionApple bool
	// PartitionUnread: a partition list could not be read.
	PartitionUnread bool
}

// SecurityReadsSilently reports whether /usr/bin/security, which credstore
// reads through, may read the secret with no dialog: the keychain is
// unlocked, an entry allowing decryption trusts it (or every application)
// without asking for the password, and the partition list, when the item has
// one, admits apple-tool:. Anything unknown counts as a dialog.
func (a itemAccess) SecurityReadsSilently() bool {
	if a.Locked != 0 {
		return false
	}
	if (!a.DecryptAnyApp && !a.DecryptSecurity) || a.DecryptPassphrase {
		return false
	}
	if a.HasPartition && (a.PartitionUnread || !a.PartitionApple) {
		return false
	}
	return true
}

func (i *storeItem) Service() string { return "" }
func (i *storeItem) Account() string { return i.account }

// macOS Security framework statuses.
const (
	errSecItemNotFound          = -25300
	errSecAuthFailed            = -25293
	errSecUserCanceled          = -128
	errSecInteractionNotAllowed = -25308
	errSecInteractionRequired   = -25315
)

// isRefusal reports whether a read's status means the person refused, or the
// platform would have had to ask and could not.
func isRefusal(status int) bool {
	switch status {
	case errSecAuthFailed, errSecUserCanceled, errSecInteractionNotAllowed, errSecInteractionRequired:
		return true
	}
	return false
}

// askedFromStatus turns a keychain read's status into its answer. data is
// the item when status is 0.
func askedFromStatus(status int, data []byte) (AskedRead, error) {
	switch {
	case status == 0:
		return AskedRead{Outcome: AskedFound, Secret: string(data)}, nil
	case status == errSecItemNotFound:
		return AskedRead{Outcome: AskedAbsent}, nil
	case isRefusal(status):
		return AskedRead{Outcome: AskedRefused, Status: status}, nil
	}
	return AskedRead{}, fmt.Errorf("reading credential: OSStatus %d", status)
}

// quietFromInspection is GetQuiet's answer from the access inspection: its
// status and the access facts it read. done is false only when the
// inspection predicts a read without a dialog, and the real read follows. An
// access that cannot be read, whatever the status, needs a person:
// `security` is likely to ask for such an item. locked is asked only for an
// absent item.
func quietFromInspection(status int, access itemAccess, locked func() bool) (q QuietRead, done bool) {
	switch {
	case status == errSecItemNotFound:
		// A locked keychain that macOS does not describe is not one a write
		// can be promised in.
		if locked() {
			return QuietRead{Outcome: QuietAbsentLocked}, true
		}
		return QuietRead{Outcome: QuietAbsent}, true
	case status != 0:
		return QuietRead{Outcome: QuietNeedsPerson, Status: status}, true
	case !access.SecurityReadsSilently():
		return QuietRead{Outcome: QuietNeedsPerson}, true
	}
	return QuietRead{}, false
}

// quietFromAsked turns a read made with interaction off into a quiet answer.
// locked says whether the default keychain is locked, asked only for an
// absent item.
func quietFromAsked(read AskedRead, locked func() bool) QuietRead {
	switch read.Outcome {
	case AskedFound:
		return QuietRead{Outcome: QuietFound, Secret: read.Secret}
	case AskedAbsent:
		if locked() {
			return QuietRead{Outcome: QuietAbsentLocked}
		}
		return QuietRead{Outcome: QuietAbsent}
	}
	return QuietRead{Outcome: QuietNeedsPerson}
}
