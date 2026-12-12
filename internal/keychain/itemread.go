package keychain

import (
	"errors"
	"fmt"
	"slices"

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
// goes through Store's getters.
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

// ItemReader returns the reader for one key of this store's bundle. On macOS
// with the Keychain backend it reads the item natively, as byteness/keyring
// does, so whether macOS asks is the same question slck's own reads raise.
func (s *Store) ItemReader(key string) (ItemReader, error) {
	if !slices.Contains(allowedKeys, key) {
		return nil, fmt.Errorf("slck: %q is not a credential key (one of %v)", key, allowedKeys)
	}
	account := s.profile + "/" + key
	backend, _ := s.cs.Backend()
	if backend == credstore.BackendKeychain {
		if native := newKeychainItem(s.service, account); native != nil {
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
