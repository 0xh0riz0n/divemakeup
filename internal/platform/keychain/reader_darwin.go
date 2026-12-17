//go:build darwin

package keychain

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/web-casa/divemakeup/internal/config"
)

const (
	errSecSuccess      = 0
	errSecItemNotFound = -25300
	errSecAuthFailed   = -25293
)

var (
	darwinSecOnce   sync.Once
	darwinSecErr    error
	fnFindGenericPW func(keychain uintptr, serviceLen uint32, service *byte, accountLen uint32, account *byte, passwordLen *uint32, passwordData *unsafe.Pointer, itemRef uintptr) int32
	fnFreeContent   func(attrList uintptr, data unsafe.Pointer) int32
)

func initDarwinSecurity() error {
	darwinSecOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_LAZY)
		if err != nil {
			darwinSecErr = fmt.Errorf("keychain: load Security.framework: %w", err)
			return
		}
		purego.RegisterLibFunc(&fnFindGenericPW, lib, "SecKeychainFindGenericPassword")
		purego.RegisterLibFunc(&fnFreeContent, lib, "SecKeychainItemFreeContent")
	})
	return darwinSecErr
}

func readPlatformSecret(service, account string) ([]byte, error) {
	if err := initDarwinSecurity(); err != nil {
		return nil, fmt.Errorf("%w: %v", config.ErrSecretStoreUnsupported, err)
	}
	svcBytes := []byte(service)
	acctBytes := []byte(account)
	if len(svcBytes) == 0 || len(acctBytes) == 0 {
		return nil, config.ErrSecretNotFound
	}
	var pwLen uint32
	var pwPtr unsafe.Pointer
	status := fnFindGenericPW(
		0,
		uint32(len(svcBytes)),
		&svcBytes[0],
		uint32(len(acctBytes)),
		&acctBytes[0],
		&pwLen,
		&pwPtr,
		0,
	)
	switch status {
	case errSecSuccess:
		defer func() {
			if pwPtr != nil {
				_ = fnFreeContent(0, pwPtr)
			}
		}()
		if pwPtr == nil || pwLen == 0 {
			return nil, config.ErrSecretNotFound
		}
		src := unsafe.Slice((*byte)(pwPtr), int(pwLen))
		out := make([]byte, int(pwLen))
		copy(out, src)
		return out, nil
	case errSecItemNotFound:
		return nil, config.ErrSecretNotFound
	case errSecAuthFailed:
		return nil, fmt.Errorf("%w: macOS Keychain locked or access denied", config.ErrSecretStoreUnsupported)
	default:
		return nil, fmt.Errorf("%w: macOS Keychain status=%d", config.ErrSecretStoreUnsupported, status)
	}
}
