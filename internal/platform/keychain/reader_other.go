//go:build !darwin && !windows

package keychain

import "github.com/web-casa/divemakeup/internal/config"

func readPlatformSecret(_, _ string) ([]byte, error) {
	return nil, config.ErrSecretStoreUnsupported
}
