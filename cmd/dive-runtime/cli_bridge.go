package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ADR-0006: Isolated Official CLI Subscription Bridge (strictly inside cmd/dive-runtime;
// NEVER linked by cmd/dive or pure-core packages).

var (
	ErrCLIBinaryNotFound      = errors.New("cli-bridge: official CLI binary not found in PATH")
	ErrCLIToolLockUnsupported = errors.New("cli-bridge: installed CLI version does not support mandatory read-only tool lock (--tools); refusing fail-closed")
	ErrCLIOutputTooLarge      = errors.New("cli-bridge: CLI stdout exceeded safety bound")
)

const (
	maxCLIOutputBytes = 512 * 1024
	defaultCLITimeout = 45 * time.Second
)

var safeChildEnvAllowlist = map[string]struct{}{
	"PATH":            {},
	"HOME":            {},
	"USER":            {},
	"LOGNAME":         {},
	"LANG":            {},
	"LC_ALL":          {},
	"LC_CTYPE":        {},
	"TERM":            {},
	"TMPDIR":          {},
	"XDG_CONFIG_HOME": {},
	"XDG_CACHE_HOME":  {},
	"XDG_STATE_HOME":  {},
	"USERPROFILE":     {},
	"APPDATA":         {},
	"LOCALAPPDATA":    {},
	"SYSTEMROOT":      {},
	"COMSPEC":         {},
	"WINDIR":          {},
}

// MinimalChildEnv filters an environment slice down to a strict non-secret allowlist,
// stripping ALL *_API_KEY, *_TOKEN, *_SECRET, OPENAI_*, ANTHROPIC_*, GEMINI_*, QWEN_*, CF_*
// variables so an untrusted screen prompt can never exfiltrate host credentials (ADR-0006 / BOT-HARI-01).
func MinimalChildEnv(environ []string) []string {
	out := make([]string, 0, 16)
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(k))
		if _, allowed := safeChildEnvAllowlist[upper]; allowed {
			out = append(out, kv)
		}
	}
	return out
}

// PrepareReadOnlyWorkdir creates an isolated empty working directory with 0500 permissions
// on POSIX hosts so relative file writes fail at the OS layer (ADR-0006).
func PrepareReadOnlyWorkdir() (dir string, cleanup func(), err error) {
	tmp, err := os.MkdirTemp("", "dive-cli-ro-*")
	if err != nil {
		return "", nil, err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmp, 0o500); err != nil {
			_ = os.RemoveAll(tmp)
			return "", nil, err
		}
	}
	return tmp, func() {
		if runtime.GOOS != "windows" {
			_ = os.Chmod(tmp, 0o700)
		}
		_ = os.RemoveAll(tmp)
	}, nil
}

// FrameDeduper computes SHA-256 digests of outbound screenshots so unchanged frames are never
// redundantly transmitted to subscription CLI bridges (opensky/elreco codex optimization).
type FrameDeduper struct {
	mu       sync.Mutex
	lastHash string
}

// CheckAndMark returns (digest, unchanged).
func (d *FrameDeduper) CheckAndMark(frameBytes []byte) (string, bool) {
	sum := sha256.Sum256(frameBytes)
	digest := hex.EncodeToString(sum[:])
	d.mu.Lock()
	defer d.mu.Unlock()
	if digest == d.lastHash {
		return digest, true
	}
	d.lastHash = digest
	return digest, false
}

// CodexReadOnlyArgs returns the ADR-0006 mandatory read-only arguments for official codex CLI:
// sandbox_mode="read-only", web_search="disabled", shell_tool=false, apps=false.
func CodexReadOnlyArgs() []string {
	return []string{
		"app-server",
		"--stdio",
		"-c", `sandbox_mode="read-only"`,
		"-c", `web_search="disabled"`,
		"-c", `features.shell_tool=false`,
		"-c", `features.apps=false`,
	}
}

// ClaudeCLIBridge invokes the official installed `claude` CLI in strict zero-tool read-only mode.
type ClaudeCLIBridge struct {
	BinaryPath string
	Timeout    time.Duration
	Deduper    *FrameDeduper
}

// ProbeReadOnlySupport verifies the installed claude CLI binary supports `--tools` and
// `--permission-mode` before any prompt is ever sent, failing closed otherwise (Pi P0-2 / ADR-0006).
func (b *ClaudeCLIBridge) ProbeReadOnlySupport(ctx context.Context) error {
	bin := strings.TrimSpace(b.BinaryPath)
	if bin == "" {
		bin = "claude"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrCLIBinaryNotFound, bin)
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, resolved, "--help")
	cmd.Env = MinimalChildEnv(os.Environ())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: help stdout pipe failed", ErrCLIToolLockUnsupported)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderrBuf, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: help probe start failed", ErrCLIToolLockUnsupported)
	}
	rawHelp, _ := io.ReadAll(io.LimitReader(stdout, 64*1024))
	_ = cmd.Wait()
	helpText := string(rawHelp) + "\n" + stderrBuf.String()
	if !strings.Contains(helpText, "--tools") || !strings.Contains(helpText, "--permission-mode") {
		return ErrCLIToolLockUnsupported
	}
	return nil
}

// PlanOnce sends a pure-text read-only planning prompt to `claude --print --tools "" --permission-mode plan`
// inside an empty 0500 directory with MinimalChildEnv and bounded JSON output.
func (b *ClaudeCLIBridge) PlanOnce(ctx context.Context, prompt string) (string, error) {
	if err := b.ProbeReadOnlySupport(ctx); err != nil {
		return "", err
	}
	bin := strings.TrimSpace(b.BinaryPath)
	if bin == "" {
		bin = "claude"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrCLIBinaryNotFound, bin)
	}
	workdir, cleanup, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return "", err
	}
	defer cleanup()

	timeout := b.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pass untrusted prompt strictly via stdin (NEVER argv) so screen text cannot inject CLI flags
	// or leak via process listings (Pi P1-4 / ADR-0006).
	args := []string{
		"--print",
		"--tools", "",
		"--permission-mode", "plan",
		"--output-format", "json",
	}
	cmd := exec.CommandContext(rctx, resolved, args...)
	cmd.Dir = workdir
	cmd.Env = MinimalChildEnv(os.Environ())
	cmd.Stdin = strings.NewReader(prompt)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	raw, readErr := io.ReadAll(io.LimitReader(stdout, maxCLIOutputBytes+1))
	waitErr := cmd.Wait()
	if readErr != nil {
		return "", readErr
	}
	if len(raw) > maxCLIOutputBytes {
		return "", ErrCLIOutputTooLarge
	}
	if waitErr != nil {
		return "", fmt.Errorf("cli-bridge claude exited with error: %w", waitErr)
	}
	var parsed struct {
		Result string `json:"result"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return "", fmt.Errorf("cli-bridge claude: malformed JSON output")
	}
	if strings.TrimSpace(parsed.Result) != "" {
		return strings.TrimSpace(parsed.Result), nil
	}
	return strings.TrimSpace(parsed.Text), nil
}

type limitedWriter struct {
	w   io.Writer
	max int
	n   int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	origLen := len(p)
	if l.n >= l.max {
		return origLen, nil
	}
	rem := l.max - l.n
	if len(p) > rem {
		p = p[:rem]
	}
	n, err := l.w.Write(p)
	l.n += n
	if err != nil {
		return n, err
	}
	return origLen, nil
}
