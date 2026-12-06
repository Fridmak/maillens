//go:build windows

package secretbox

import (
	"errors"
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

const (
	cryptProtectUIForbidden = 0x1

	// entropy binds the DPAPI blob to MailLens: another application running as
	// the same user cannot decrypt it without knowing this value. It is not a
	// secret and is not a substitute for the user's Windows profile.
	dpapiEntropy = "maillens-secretbox-v1"
)

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	errDPAPICall           = errors.New("secretbox: DPAPI call failed")
)

// dataBlob mirrors the Windows DATA_BLOB structure.
type dataBlob struct {
	cbData uint32
	pbData *byte
}

// dpapiBox seals values with the current Windows user profile.
type dpapiBox struct{}

// Open returns the DPAPI user-scope box. No key file is created: Windows keeps
// the master key in the user profile.
func Open(string) (Box, error) {
	return dpapiBox{}, nil
}

// HasKey reports true because DPAPI holds the key outside the data directory.
func HasKey(string) bool { return true }

// Seal encrypts plaintext with CryptProtectData.
func (dpapiBox) Seal(plaintext []byte) ([]byte, error) {
	payload, err := protect(plaintext)
	if err != nil {
		return nil, err
	}
	return wrapVersion(payload), nil
}

// Open decrypts a value produced by Seal with CryptUnprotectData.
func (dpapiBox) Open(ciphertext []byte) ([]byte, error) {
	payload, err := unwrapVersion(ciphertext)
	if err != nil {
		return nil, err
	}
	return unprotect(payload)
}

// protect wraps plaintext into a DPAPI blob.
func protect(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("secretbox: plaintext is empty")
	}
	in, err := blobFromBytes(plaintext)
	if err != nil {
		return nil, err
	}
	entropy, err := blobFromBytes([]byte(dpapiEntropy))
	if err != nil {
		return nil, err
	}
	var out dataBlob
	ok, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ok == 0 {
		return nil, fmt.Errorf("%w: protect: %v", errDPAPICall, callErr)
	}
	defer func() {
		_, _ = syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.pbData)))
	}()
	return blobBytes(out), nil
}

// unprotect opens a DPAPI blob produced by protect.
func unprotect(payload []byte) ([]byte, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("%w: empty payload", ErrInvalidCiphertext)
	}
	in, err := blobFromBytes(payload)
	if err != nil {
		return nil, err
	}
	entropy, err := blobFromBytes([]byte(dpapiEntropy))
	if err != nil {
		return nil, err
	}
	var out dataBlob
	ok, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ok == 0 {
		return nil, fmt.Errorf("%w: unprotect: %v", ErrInvalidCiphertext, callErr)
	}
	defer func() {
		_, _ = syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.pbData)))
	}()
	return blobBytes(out), nil
}

// blobFromBytes points a DATA_BLOB at a Go slice.
//
// DATA_BLOB uses a 32-bit length, so an oversized value is rejected instead of
// being truncated. Secrets are small, but the bound keeps the conversion
// explicit.
func blobFromBytes(data []byte) (dataBlob, error) {
	if len(data) == 0 {
		return dataBlob{}, nil
	}
	if uint64(len(data)) > math.MaxUint32 {
		return dataBlob{}, errors.New("secretbox: value is too large for DPAPI")
	}
	return dataBlob{cbData: uint32(len(data)), pbData: &data[0]}, nil // #nosec G115 -- bounded by math.MaxUint32 above
}

// blobBytes copies a DPAPI output blob into a Go slice.
func blobBytes(blob dataBlob) []byte {
	if blob.cbData == 0 || blob.pbData == nil {
		return nil
	}
	out := make([]byte, blob.cbData)
	copy(out, unsafe.Slice(blob.pbData, blob.cbData))
	return out
}
