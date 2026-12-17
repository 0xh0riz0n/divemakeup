//go:build windows

package keychain

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/web-casa/divemakeup/internal/config"
)

const (
	winCredTypeGeneric   = 1
	winErrNotFound       = syscall.Errno(1168)
	winMaxCredentialSize = 64 * 1024
)

var (
	modAdvapi32   = windows.NewLazySystemDLL("advapi32.dll")
	procCredReadW = modAdvapi32.NewProc("CredReadW")
	procCredFree  = modAdvapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func readPlatformSecret(service, account string) ([]byte, error) {
	targetUTF16, err := windows.UTF16PtrFromString(service + "/" + account)
	if err != nil {
		return nil, config.ErrSecretNotFound
	}
	var credPtr *winCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetUTF16)),
		winCredTypeGeneric,
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 {
		if errors.Is(callErr, winErrNotFound) {
			return nil, config.ErrSecretNotFound
		}
		return nil, fmt.Errorf("%w: Windows Credential Manager read failed", config.ErrSecretStoreUnsupported)
	}
	if credPtr == nil {
		return nil, config.ErrSecretNotFound
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(credPtr)))

	n := int(credPtr.CredentialBlobSize)
	if credPtr.CredentialBlob == nil || n <= 0 || n > winMaxCredentialSize {
		return nil, config.ErrSecretNotFound
	}
	src := unsafe.Slice(credPtr.CredentialBlob, n)
	out := make([]byte, n)
	copy(out, src)
	return out, nil
}
