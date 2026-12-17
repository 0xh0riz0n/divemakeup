//go:build windows

package ipc

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SIO_AF_UNIX_GETPEERPID retrieves the connecting peer process ID for Windows AF_UNIX sockets
// (Windows 10/11 afunix.h: _WSAIOR(IOC_VENDOR, 256) = 0x58000100).
const sioAFUnixGetPeerPID uint32 = 0x58000100

// InspectOSPeer extracts authoritative Windows peer credentials from an accepted AF_UNIX connection
// via WSAIoctl(SIO_AF_UNIX_GETPEERPID) + QueryFullProcessImageNameW (fail-closed if unavailable).
func InspectOSPeer(conn net.Conn) (PeerIdentity, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerIdentity{}, ErrInvalidPeer
	}
	rc, err := uc.SyscallConn()
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: syscall conn: %v", ErrInvalidPeer, err)
	}
	var peerPID uint32
	var bytesRet uint32
	var ioctlErr error
	if err := rc.Control(func(fd uintptr) {
		ioctlErr = windows.WSAIoctl(
			windows.Handle(fd),
			sioAFUnixGetPeerPID,
			nil,
			0,
			(*byte)(unsafe.Pointer(&peerPID)),
			uint32(unsafe.Sizeof(peerPID)),
			&bytesRet,
			nil,
			0,
		)
	}); err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: control: %v", ErrInvalidPeer, err)
	}
	if ioctlErr != nil || peerPID == 0 {
		return PeerIdentity{}, fmt.Errorf("%w: SIO_AF_UNIX_GETPEERPID failed: %v", ErrInvalidPeer, ioctlErr)
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, peerPID)
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: OpenProcess pid %d: %v", ErrInvalidPeer, peerPID, err)
	}
	defer func() { _ = windows.CloseHandle(hProc) }()

	// Verify same Windows user SID as broker process (fail-closed against cross-user connections).
	if err := verifySameProcessUser(hProc); err != nil {
		return PeerIdentity{}, err
	}

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(hProc, 0, &buf[0], &size); err != nil || size == 0 {
		return PeerIdentity{}, fmt.Errorf("%w: QueryFullProcessImageName pid %d: %v", ErrInvalidPeer, peerPID, err)
	}
	exePath := windows.UTF16ToString(buf[:size])
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil && resolved != "" {
		exePath = resolved
	}
	return PeerIdentity{
		PID:        int(peerPID),
		BinaryPath: exePath,
	}, nil
}

func verifySameProcessUser(peerProc windows.Handle) error {
	var selfTok, peerTok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &selfTok); err != nil {
		return fmt.Errorf("%w: open self token: %v", ErrInvalidPeer, err)
	}
	defer func() { _ = selfTok.Close() }()
	if err := windows.OpenProcessToken(peerProc, windows.TOKEN_QUERY, &peerTok); err != nil {
		return fmt.Errorf("%w: open peer token: %v", ErrInvalidPeer, err)
	}
	defer func() { _ = peerTok.Close() }()

	selfUser, err := selfTok.GetTokenUser()
	if err != nil || selfUser == nil || selfUser.User.Sid == nil {
		return fmt.Errorf("%w: self token user: %v", ErrInvalidPeer, err)
	}
	peerUser, err := peerTok.GetTokenUser()
	if err != nil || peerUser == nil || peerUser.User.Sid == nil {
		return fmt.Errorf("%w: peer token user: %v", ErrInvalidPeer, err)
	}
	if !selfUser.User.Sid.Equals(peerUser.User.Sid) {
		return fmt.Errorf("%w: peer user SID differs from broker user SID", ErrPeerMismatch)
	}
	return nil
}

// CurrentPeerIdentity returns the authoritative PeerIdentity for the current Windows process.
func CurrentPeerIdentity() (PeerIdentity, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return PeerIdentity{}, errors.New("ipc: resolve current executable failed")
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	return PeerIdentity{
		PID:        os.Getpid(),
		BinaryPath: exe,
	}, nil
}

// hardenSocketPermissions applies a restrictive owner-only DACL (Protected DACL granting GENERIC_ALL
// solely to the current user's SID) on both the socket directory and AF_UNIX socket file (ZCode J1).
func hardenSocketPermissions(dir, sockPath string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		return fmt.Errorf("ipc: open process token for ACL: %w", err)
	}
	defer func() { _ = tok.Close() }()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return fmt.Errorf("ipc: query token user SID: %w", err)
	}
	ea := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(tu.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(ea, nil)
	if err != nil {
		return fmt.Errorf("ipc: build owner-only DACL: %w", err)
	}
	for _, p := range []string{dir, sockPath} {
		if err := windows.SetNamedSecurityInfo(
			p,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			nil,
			nil,
			acl,
			nil,
		); err != nil {
			return fmt.Errorf("ipc: apply owner-only DACL to %s: %w", p, err)
		}
	}
	return nil
}
