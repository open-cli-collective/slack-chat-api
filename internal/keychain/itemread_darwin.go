//go:build darwin && cgo

package keychain

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <string.h>
#include <Security/Security.h>

#pragma clang diagnostic ignored "-Wdeprecated-declarations"

// slck_access is what the item's access control says about a read of its
// secret by /usr/bin/security, the executable credstore reads through. It is
// found without reading the secret.
typedef struct {
	int locked;              // the item's keychain: 1 locked, 0 unlocked, -1 unknown
	int decrypt_any_app;     // a decrypt entry trusts every application
	int decrypt_security;    // a decrypt entry lists /usr/bin/security
	int decrypt_passphrase;  // that entry asks for the keychain password anyway
	int has_partition;       // the item has a partition list
	int partition_apple;     // the partition list holds apple-tool:
	int partition_unread;    // the partition list could not be read
} slck_access;

static const char kSecurityPath[] = "/usr/bin/security";

static int slck_app_is_security(SecTrustedApplicationRef app) {
	CFDataRef data = NULL;
	if (SecTrustedApplicationCopyData(app, &data) != errSecSuccess || data == NULL) {
		return 0;
	}
	CFIndex n = CFDataGetLength(data);
	const UInt8 *p = CFDataGetBytePtr(data);
	while (n > 0 && p[n - 1] == 0) {
		n--;
	}
	int match = n == (CFIndex)strlen(kSecurityPath) && memcmp(p, kSecurityPath, n) == 0;
	CFRelease(data);
	return match;
}

static int slck_has_auth(CFArrayRef auths, CFStringRef want) {
	if (auths == NULL) {
		return 0;
	}
	return CFArrayContainsValue(auths, CFRangeMake(0, CFArrayGetCount(auths)), want);
}

static int slck_hexval(UniChar c) {
	if (c >= '0' && c <= '9') return c - '0';
	if (c >= 'a' && c <= 'f') return c - 'a' + 10;
	if (c >= 'A' && c <= 'F') return c - 'A' + 10;
	return -1;
}

// slck_partitions reads a partition entry's description: a property list,
// hex-encoded, whose "Partitions" array names the signing groups (teamid:…,
// cdhash:…, apple-tool:, apple:) that may use the item. Sets apple when
// apple-tool: is among them; returns 0 when the description is unreadable.
static int slck_partitions(CFStringRef desc, int *apple) {
	*apple = 0;
	if (desc == NULL) {
		return 0;
	}
	CFIndex n = CFStringGetLength(desc);
	if (n == 0 || n % 2 != 0) {
		return 0;
	}
	UInt8 *bytes = malloc(n / 2);
	if (bytes == NULL) {
		return 0;
	}
	for (CFIndex i = 0; i < n; i += 2) {
		int hi = slck_hexval(CFStringGetCharacterAtIndex(desc, i));
		int lo = slck_hexval(CFStringGetCharacterAtIndex(desc, i + 1));
		if (hi < 0 || lo < 0) {
			free(bytes);
			return 0;
		}
		bytes[i / 2] = (UInt8)(hi * 16 + lo);
	}
	CFDataRef data = CFDataCreate(NULL, bytes, n / 2);
	free(bytes);
	if (data == NULL) {
		return 0;
	}
	CFPropertyListRef plist = CFPropertyListCreateWithData(NULL, data, kCFPropertyListImmutable, NULL, NULL);
	CFRelease(data);
	if (plist == NULL) {
		return 0;
	}
	int ok = 0;
	if (CFGetTypeID(plist) == CFDictionaryGetTypeID()) {
		CFTypeRef parts = CFDictionaryGetValue((CFDictionaryRef)plist, CFSTR("Partitions"));
		if (parts != NULL && CFGetTypeID(parts) == CFArrayGetTypeID()) {
			ok = 1;
			CFArrayRef arr = (CFArrayRef)parts;
			*apple = CFArrayContainsValue(arr, CFRangeMake(0, CFArrayGetCount(arr)), CFSTR("apple-tool:"));
		}
	}
	CFRelease(plist);
	return ok;
}

// slck_inspect finds the generic password service/account over the default
// search list, as `security find-generic-password` does, and fills *out from
// its access control. It never reads the secret, and turns the keychain's
// user interaction off around the lookup, so it raises no dialog: a lookup
// that would need one returns errSecInteractionNotAllowed.
static OSStatus slck_inspect(const char *service, const char *account, slck_access *out) {
	memset(out, 0, sizeof(*out));
	out->locked = -1;

	Boolean wasAllowed = true;
	OSStatus st = SecKeychainGetUserInteractionAllowed(&wasAllowed);
	if (st != errSecSuccess) {
		return st;
	}
	if (wasAllowed) {
		st = SecKeychainSetUserInteractionAllowed(false);
		if (st != errSecSuccess) {
			return st;
		}
	}

	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef acct = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	const void *keys[] = {kSecClass, kSecAttrService, kSecAttrAccount, kSecMatchLimit, kSecReturnRef};
	const void *values[] = {kSecClassGenericPassword, svc, acct, kSecMatchLimitOne, kCFBooleanTrue};
	CFDictionaryRef query = CFDictionaryCreate(NULL, keys, values, 5,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFTypeRef item = NULL;
	OSStatus status = SecItemCopyMatching(query, &item);
	CFRelease(query);
	CFRelease(svc);
	CFRelease(acct);

	SecAccessRef access = NULL;
	CFArrayRef acls = NULL;
	if (status == errSecSuccess && (item == NULL || CFGetTypeID(item) != SecKeychainItemGetTypeID())) {
		status = errSecItemNotFound;
	}
	if (status == errSecSuccess) {
		SecKeychainRef kc = NULL;
		if (SecKeychainItemCopyKeychain((SecKeychainItemRef)item, &kc) == errSecSuccess && kc != NULL) {
			SecKeychainStatus ks = 0;
			if (SecKeychainGetStatus(kc, &ks) == errSecSuccess) {
				out->locked = (ks & kSecUnlockStateStatus) ? 0 : 1;
			}
			CFRelease(kc);
		}
		status = SecKeychainItemCopyAccess((SecKeychainItemRef)item, &access);
	}
	if (status == errSecSuccess) {
		status = SecAccessCopyACLList(access, &acls);
	}
	if (status == errSecSuccess && acls != NULL) {
		for (CFIndex i = 0; i < CFArrayGetCount(acls); i++) {
			SecACLRef acl = (SecACLRef)CFArrayGetValueAtIndex(acls, i);
			CFArrayRef auths = SecACLCopyAuthorizations(acl);
			int decrypt = slck_has_auth(auths, kSecACLAuthorizationDecrypt) ||
				slck_has_auth(auths, kSecACLAuthorizationAny);
			int partition = slck_has_auth(auths, CFSTR("ACLAuthorizationPartitionID"));
			if (auths != NULL) {
				CFRelease(auths);
			}
			if (!decrypt && !partition) {
				continue;
			}
			CFArrayRef apps = NULL;
			CFStringRef desc = NULL;
			SecKeychainPromptSelector selector = 0;
			if (SecACLCopyContents(acl, &apps, &desc, &selector) != errSecSuccess) {
				if (partition) {
					out->has_partition = 1;
					out->partition_unread = 1;
				}
				continue;
			}
			if (partition) {
				int apple = 0;
				out->has_partition = 1;
				if (slck_partitions(desc, &apple)) {
					out->partition_apple = out->partition_apple || apple;
				} else {
					out->partition_unread = 1;
				}
			}
			if (decrypt) {
				int listed = 0;
				if (apps == NULL) {
					out->decrypt_any_app = 1;
					listed = 1;
				} else {
					for (CFIndex j = 0; j < CFArrayGetCount(apps); j++) {
						if (slck_app_is_security((SecTrustedApplicationRef)CFArrayGetValueAtIndex(apps, j))) {
							out->decrypt_security = 1;
							listed = 1;
						}
					}
				}
				if (listed && (selector & kSecKeychainPromptRequirePassphase)) {
					out->decrypt_passphrase = 1;
				}
			}
			if (apps != NULL) {
				CFRelease(apps);
			}
			if (desc != NULL) {
				CFRelease(desc);
			}
		}
	}
	if (acls != NULL) {
		CFRelease(acls);
	}
	if (access != NULL) {
		CFRelease(access);
	}
	if (item != NULL) {
		CFRelease(item);
	}
	if (wasAllowed) {
		SecKeychainSetUserInteractionAllowed(true);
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
	"fmt"
	"sync"
	"unsafe"
)

// quietMu serializes inspections: the interaction switch is the process's,
// not the call's, so two at once would turn dialogs back on under each other.
var quietMu sync.Mutex

// keychainItem reads one item of the macOS Keychain. Its secret is read the
// way every slck read is, through credstore (which runs /usr/bin/security);
// whether that read needs a dialog is found first from the item's access
// control, which the inspection reads without asking anyone.
type keychainItem struct {
	store   *Store
	key     string
	service string
	account string
}

func newKeychainItem(s *Store, key string) ItemReader {
	return &keychainItem{store: s, key: key, service: s.service, account: s.profile + "/" + key}
}

// inspect reads the item's access control with dialogs off.
func (k *keychainItem) inspect() (int, itemAccess) {
	quietMu.Lock()
	defer quietMu.Unlock()
	svc := C.CString(k.service)
	acct := C.CString(k.account)
	defer C.free(unsafe.Pointer(svc))
	defer C.free(unsafe.Pointer(acct))
	var a C.slck_access
	status := C.slck_inspect(svc, acct, &a)
	return int(status), itemAccess{
		Locked:            int(a.locked),
		DecryptAnyApp:     a.decrypt_any_app != 0,
		DecryptSecurity:   a.decrypt_security != 0,
		DecryptPassphrase: a.decrypt_passphrase != 0,
		HasPartition:      a.has_partition != 0,
		PartitionApple:    a.partition_apple != 0,
		PartitionUnread:   a.partition_unread != 0,
	}
}

func (k *keychainItem) GetQuiet() (QuietRead, error) {
	status, access := k.inspect()
	switch {
	case status == errSecItemNotFound:
		// A locked keychain that macOS does not describe is not one a write
		// can be promised in.
		if C.slck_default_locked() != 0 {
			return QuietRead{Outcome: QuietAbsentLocked}, nil
		}
		return QuietRead{Outcome: QuietAbsent}, nil
	case isRefusal(status):
		return QuietRead{Outcome: QuietNeedsPerson}, nil
	case status != 0:
		return QuietRead{}, fmt.Errorf("reading the keychain item's access: OSStatus %d", status)
	case !access.SecurityReadsSilently():
		return QuietRead{Outcome: QuietNeedsPerson}, nil
	}
	read, err := k.GetAsking()
	if err != nil {
		return QuietRead{}, err
	}
	return quietFromAsked(read, func() bool { return C.slck_default_locked() != 0 }), nil
}

func (k *keychainItem) GetAsking() (AskedRead, error) { return readThroughStore(k.store, k.key) }
func (k *keychainItem) Service() string               { return k.service }
func (k *keychainItem) Account() string               { return k.account }
