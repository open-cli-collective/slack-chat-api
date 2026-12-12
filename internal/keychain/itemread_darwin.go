//go:build darwin && cgo

package keychain

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <string.h>
#include <Security/Security.h>

#pragma clang diagnostic ignored "-Wdeprecated-declarations"

// slck_read reads the generic password service/account as byteness/keyring
// does (SecItemCopyMatching over the default search list). With quiet set it
// turns the keychain's user interaction off for the read, so macOS refuses
// in milliseconds where it would otherwise raise a dialog. The item, when
// found, is copied into *out (free it with free).
static OSStatus slck_read(const char *service, const char *account, int quiet,
                          char **out, long *outLen) {
	*out = NULL;
	*outLen = 0;
	Boolean wasAllowed = true;
	int turnedOff = 0;
	if (quiet) {
		OSStatus st = SecKeychainGetUserInteractionAllowed(&wasAllowed);
		if (st != errSecSuccess) {
			return st;
		}
		if (wasAllowed) {
			st = SecKeychainSetUserInteractionAllowed(false);
			if (st != errSecSuccess) {
				return st;
			}
			turnedOff = 1;
		}
	}

	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef acct = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	const void *keys[] = {kSecClass, kSecAttrService, kSecAttrAccount, kSecMatchLimit, kSecReturnData};
	const void *values[] = {kSecClassGenericPassword, svc, acct, kSecMatchLimitOne, kCFBooleanTrue};
	CFDictionaryRef query = CFDictionaryCreate(NULL, keys, values, 5,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFTypeRef result = NULL;
	OSStatus status = SecItemCopyMatching(query, &result);
	CFRelease(query);
	CFRelease(svc);
	CFRelease(acct);

	if (turnedOff) {
		SecKeychainSetUserInteractionAllowed(true);
	}

	if (status == errSecSuccess && result != NULL && CFGetTypeID(result) == CFDataGetTypeID()) {
		CFIndex n = CFDataGetLength((CFDataRef)result);
		*out = malloc(n > 0 ? n : 1);
		if (*out == NULL) {
			CFRelease(result);
			return errSecAllocate;
		}
		memcpy(*out, CFDataGetBytePtr((CFDataRef)result), n);
		*outLen = n;
	} else if (status == errSecSuccess) {
		status = errSecItemNotFound;
	}
	if (result != NULL) {
		CFRelease(result);
	}
	return status;
}

// slck_default_locked reports 1 when the default keychain is locked, 0 when
// it is unlocked, and -1 when macOS does not say.
static int slck_default_locked(void) {
	SecKeychainRef kc = NULL;
	if (SecKeychainCopyDefault(&kc) != errSecSuccess || kc == NULL) {
		return -1;
	}
	SecKeychainStatus state = 0;
	OSStatus st = SecKeychainGetStatus(kc, &state);
	CFRelease(kc);
	if (st != errSecSuccess) {
		return -1;
	}
	return (state & kSecUnlockStateStatus) ? 0 : 1;
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

// quietMu serializes quiet reads: the interaction switch is the process's,
// not the call's, so two at once would turn dialogs back on under each other.
var quietMu sync.Mutex

type keychainItem struct {
	service string
	account string
}

func newKeychainItem(service, account string) ItemReader {
	return &keychainItem{service: service, account: account}
}

func (k *keychainItem) read(quiet bool) (AskedRead, error) {
	svc := C.CString(k.service)
	acct := C.CString(k.account)
	defer C.free(unsafe.Pointer(svc))
	defer C.free(unsafe.Pointer(acct))
	var out *C.char
	var n C.long
	q := C.int(0)
	if quiet {
		q = 1
	}
	status := C.slck_read(svc, acct, q, &out, &n)
	var data []byte
	if out != nil {
		data = C.GoBytes(unsafe.Pointer(out), C.int(n))
		C.free(unsafe.Pointer(out))
	}
	return askedFromStatus(int(status), data)
}

func (k *keychainItem) GetQuiet() (QuietRead, error) {
	quietMu.Lock()
	defer quietMu.Unlock()
	read, err := k.read(true)
	if err != nil {
		return QuietRead{}, err
	}
	// A locked keychain that macOS does not describe is not one a write can
	// be promised in.
	return quietFromAsked(read, func() bool { return C.slck_default_locked() != 0 }), nil
}

func (k *keychainItem) GetAsking() (AskedRead, error) { return k.read(false) }
func (k *keychainItem) Service() string               { return k.service }
func (k *keychainItem) Account() string               { return k.account }
