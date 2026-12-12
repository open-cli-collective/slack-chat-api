//go:build darwin && cgo

package codesign

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <Security/Security.h>

// slck_cfstring copies a CFString into a C string (free it), or NULL.
static char *slck_cfstring(CFTypeRef v) {
	if (v == NULL || CFGetTypeID(v) != CFStringGetTypeID()) {
		return NULL;
	}
	CFIndex n = CFStringGetMaximumSizeForEncoding(CFStringGetLength((CFStringRef)v), kCFStringEncodingUTF8) + 1;
	char *buf = malloc(n);
	if (buf == NULL) {
		return NULL;
	}
	if (!CFStringGetCString((CFStringRef)v, buf, n, kCFStringEncodingUTF8)) {
		free(buf);
		return NULL;
	}
	return buf;
}

typedef struct {
	int ok;
	int adhoc;
	char *identifier;
	char *team;
	char *identity;
	unsigned char cdhash[64];
	long cdhashLen;
} slck_signing;

// slck_self_signing reads the running binary's signature. No keychain is
// read.
static slck_signing slck_self_signing(void) {
	slck_signing s = {0};
	SecCodeRef code = NULL;
	if (SecCodeCopySelf(kSecCSDefaultFlags, &code) != errSecSuccess || code == NULL) {
		return s;
	}
	CFDictionaryRef info = NULL;
	OSStatus st = SecCodeCopySigningInformation((SecStaticCodeRef)code, kSecCSSigningInformation, &info);
	CFRelease(code);
	if (st != errSecSuccess || info == NULL) {
		return s;
	}
	s.ok = 1;
	s.identifier = slck_cfstring(CFDictionaryGetValue(info, kSecCodeInfoIdentifier));
	s.team = slck_cfstring(CFDictionaryGetValue(info, kSecCodeInfoTeamIdentifier));
	CFTypeRef flags = CFDictionaryGetValue(info, kSecCodeInfoFlags);
	if (flags != NULL && CFGetTypeID(flags) == CFNumberGetTypeID()) {
		long long f = 0;
		CFNumberGetValue((CFNumberRef)flags, kCFNumberLongLongType, &f);
		s.adhoc = (f & kSecCodeSignatureAdhoc) != 0;
	}
	CFTypeRef unique = CFDictionaryGetValue(info, kSecCodeInfoUnique);
	if (unique != NULL && CFGetTypeID(unique) == CFDataGetTypeID()) {
		CFIndex n = CFDataGetLength((CFDataRef)unique);
		if (n > 64) {
			n = 64;
		}
		CFDataGetBytes((CFDataRef)unique, CFRangeMake(0, n), s.cdhash);
		s.cdhashLen = n;
	}
	CFTypeRef certs = CFDictionaryGetValue(info, kSecCodeInfoCertificates);
	if (certs != NULL && CFGetTypeID(certs) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)certs) > 0) {
		SecCertificateRef leaf = (SecCertificateRef)CFArrayGetValueAtIndex((CFArrayRef)certs, 0);
		CFStringRef name = SecCertificateCopySubjectSummary(leaf);
		if (name != NULL) {
			s.identity = slck_cfstring(name);
			CFRelease(name);
		}
	}
	CFRelease(info);
	return s;
}
*/
import "C"

import (
	"encoding/hex"
	"unsafe"
)

// RunningBinary is the running binary's signature, or nil when macOS does
// not say.
func RunningBinary() *Signing {
	s := C.slck_self_signing()
	if s.ok == 0 {
		return nil
	}
	take := func(p *C.char) string {
		if p == nil {
			return ""
		}
		defer C.free(unsafe.Pointer(p))
		return C.GoString(p)
	}
	identifier, team, identity := take(s.identifier), take(s.team), take(s.identity)
	if identifier == "" {
		return &Signing{Kind: Unsigned}
	}
	kind := Certificate
	if s.adhoc != 0 {
		kind = AdHoc
	}
	return &Signing{
		Kind:       kind,
		Identity:   identity,
		Identifier: identifier,
		TeamID:     team,
		CDHash:     hex.EncodeToString(C.GoBytes(unsafe.Pointer(&s.cdhash[0]), C.int(s.cdhashLen))),
	}
}
