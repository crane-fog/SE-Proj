package platform

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const (
	// DefaultMaxOutputBytes bounds combined stdout/stderr when caller passes <= 0.
	DefaultMaxOutputBytes = 64 * 1024
	// DefaultSSHDialTimeout applies only when caller context has no deadline.
	DefaultSSHDialTimeout = 30 * time.Second
)

var (
	// ErrHostKeyMismatch indicates the remote SSH server presented a different host key than recorded.
	ErrHostKeyMismatch = errors.New("ssh host key mismatch")
	// ErrHostKeyMissing indicates the handshake completed without observing a server host key.
	ErrHostKeyMissing = errors.New("ssh server host key missing")
	// ErrSSHAuthFailed indicates SSH public-key authentication was rejected by the remote host.
	ErrSSHAuthFailed = errors.New("ssh authentication failed")
	// ErrInvalidPrivateKey indicates the provided SSH private key cannot be parsed.
	ErrInvalidPrivateKey = errors.New("invalid ssh private key")
	// ErrPassphraseRequired indicates the private key is encrypted and requires a passphrase.
	ErrPassphraseRequired = errors.New("ssh private key passphrase required")
	// ErrInvalidPassphrase indicates the provided passphrase failed to decrypt the private key.
	ErrInvalidPassphrase = errors.New("invalid ssh private key passphrase")
	// ErrKeyNotEncrypted indicates a passphrase was provided for an unencrypted private key.
	ErrKeyNotEncrypted = errors.New("ssh private key is unencrypted")
)

// SSHResult holds the outcome of a single SSH command dispatch.
// Started is set to true once the exec request is dispatched, even if the final
// status becomes uncertain due to timeout or connection drop. Callers must never retry.
type SSHResult struct {
	Output   string
	ExitCode int
	Started  bool
}

// SSHConfig defines target connection and authentication parameters.
// When ExpectedFingerprint is empty, ProbeSSH operates in TOFU (Trust On First Use) mode
// and returns the observed SHA-256 host key fingerprint.
type SSHConfig struct {
	Host                string
	Port                int
	User                string
	PrivateKey          string
	Passphrase          string
	ExpectedFingerprint string
}

// HostKeyMismatchError carries both the previously trusted fingerprint and the newly observed one.
type HostKeyMismatchError struct {
	Expected string
	Actual   string
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("ssh host key mismatch: expected %s, got %s", e.Expected, e.Actual)
}

func (e *HostKeyMismatchError) Unwrap() error {
	return ErrHostKeyMismatch
}

// ParseSSHSigner validates and parses an SSH private key with optional passphrase.
// It never includes raw key material or passphrase text in returned errors.
func ParseSSHSigner(privateKey, passphrase string) (ssh.Signer, error) {
	normalized := normalizePEM(privateKey)
	if normalized == "" {
		return nil, ErrInvalidPrivateKey
	}

	raw := []byte(normalized)
	defer clear(raw)

	if passphrase == "" {
		signer, err := ssh.ParsePrivateKey(raw)
		if err != nil {
			var missing *ssh.PassphraseMissingError
			if errors.As(err, &missing) {
				return nil, ErrPassphraseRequired
			}
			return nil, fmt.Errorf("%w: %s", ErrInvalidPrivateKey, sanitizeKeyParseErr(err))
		}
		return signer, nil
	}

	passBytes := []byte(passphrase)
	defer clear(passBytes)

	signer, err := ssh.ParsePrivateKeyWithPassphrase(raw, passBytes)
	if err != nil {
		if isUnencryptedKeyError(err) {
			return nil, ErrKeyNotEncrypted
		}
		if isIncorrectPassphraseError(err) {
			return nil, ErrInvalidPassphrase
		}
		return nil, fmt.Errorf("%w: %s", ErrInvalidPrivateKey, sanitizeKeyParseErr(err))
	}
	return signer, nil
}

// ProbeSSH connects to the target SSH server, enforces context deadlines across TCP dial
// and SSH handshake/authentication, verifies or captures (TOFU) the SHA-256 host key
// fingerprint, and cleanly closes the connection.
func ProbeSSH(ctx context.Context, cfg SSHConfig) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	client, fingerprint, cleanup, err := dialSSH(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer cleanup()
	_ = client

	return fingerprint, nil
}

// ExecSSH connects to the target SSH server, strictly verifies ExpectedFingerprint (or
// captures it if empty), executes a single command without retries, and captures bounded
// combined stdout and stderr.
//
// Return semantics:
//   - Exit 0 or any definite non-zero exit status: returns SSHResult{Started: true, ExitCode: code} and nil error.
//   - Failure before command dispatch (dial/handshake/auth/host key mismatch/session open):
//     returns SSHResult{Started: false, ExitCode: -1} and non-nil error.
//   - Failure after command dispatch (timeout/disconnect/missing exit status):
//     returns SSHResult{Started: true, ExitCode: -1, Output: partial} and non-nil error.
func ExecSSH(ctx context.Context, cfg SSHConfig, command string, maxBytes int) (SSHResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return SSHResult{ExitCode: -1, Started: false}, err
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutputBytes
	}

	client, _, cleanup, err := dialSSH(ctx, cfg)
	if err != nil {
		return SSHResult{ExitCode: -1, Started: false}, err
	}
	defer cleanup()

	if err := ctx.Err(); err != nil {
		return SSHResult{ExitCode: -1, Started: false}, err
	}

	sess, err := client.NewSession()
	if err != nil {
		return SSHResult{ExitCode: -1, Started: false}, classifyContextOrErr(ctx, "ssh session", err)
	}
	defer func() {
		_ = sess.Close()
	}()

	outBuf := newBoundedBuffer(maxBytes)
	sess.Stdin = nil
	sess.Stdout = outBuf
	sess.Stderr = outBuf

	if err := ctx.Err(); err != nil {
		return SSHResult{ExitCode: -1, Started: false}, err
	}

	// Mark Started at dispatch so callers never retry if start or wait becomes uncertain.
	res := SSHResult{
		ExitCode: -1,
		Started:  true,
	}

	if err := sess.Start(command); err != nil {
		res.Output = outBuf.String()
		return res, classifyContextOrErr(ctx, "ssh start", err)
	}

	waitErr := sess.Wait()
	res.Output = outBuf.String()

	if waitErr == nil {
		res.ExitCode = 0
		return res, nil
	}

	var exitErr *ssh.ExitError
	if errors.As(waitErr, &exitErr) {
		code := exitErr.ExitStatus()
		if code == 0 && exitErr.Signal() != "" {
			code = signalExitCode(exitErr.Signal())
		}
		if code == 0 {
			code = 1
		}
		res.ExitCode = code
		return res, nil
	}

	var missingErr *ssh.ExitMissingError
	if errors.As(waitErr, &missingErr) {
		if ctxErr := detectContextErr(ctx, waitErr); ctxErr != nil {
			return res, fmt.Errorf("ssh command uncertain: %w", ctxErr)
		}
		return res, fmt.Errorf("ssh command uncertain: %w", waitErr)
	}

	return res, classifyContextOrErr(ctx, "ssh wait", waitErr)
}

func dialSSH(ctx context.Context, cfg SSHConfig) (*ssh.Client, string, func(), error) {
	signer, err := ParseSSHSigner(cfg.PrivateKey, cfg.Passphrase)
	if err != nil {
		return nil, "", nil, err
	}

	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return nil, "", nil, errors.New("ssh host is empty")
	}
	port := cfg.Port
	if port <= 0 {
		port = 22
	}
	if port > 65535 {
		return nil, "", nil, fmt.Errorf("ssh port out of range: %d", port)
	}
	user := strings.TrimSpace(cfg.User)
	if user == "" {
		return nil, "", nil, errors.New("ssh user is empty")
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{
		Timeout:   DefaultSSHDialTimeout,
		KeepAlive: 15 * time.Second,
	}

	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, "", nil, classifyContextOrErr(ctx, "ssh dial", err)
	}

	deadline, hasDeadline := ctx.Deadline()
	if hasDeadline {
		_ = rawConn.SetDeadline(deadline)
	} else {
		_ = rawConn.SetDeadline(time.Now().Add(DefaultSSHDialTimeout))
	}

	// Enforce context cancellation and deadline even while blocked in SSH handshake,
	// key exchange, authentication, session setup, or remote command execution.
	stopWatch := context.AfterFunc(ctx, func() {
		_ = rawConn.SetDeadline(time.Now())
		_ = rawConn.Close()
	})

	expectedFP := strings.TrimSpace(cfg.ExpectedFingerprint)

	var (
		hostKeyMu   sync.Mutex
		observedFP  string
		mismatchErr *HostKeyMismatchError
	)

	clientCfg := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.PublicKeys(signer),
		},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key == nil {
				return ErrHostKeyMissing
			}
			fp := ssh.FingerprintSHA256(key)
			hostKeyMu.Lock()
			observedFP = fp
			if expectedFP != "" && fp != expectedFP {
				mismatchErr = &HostKeyMismatchError{
					Expected: expectedFP,
					Actual:   fp,
				}
				errCopy := mismatchErr
				hostKeyMu.Unlock()
				return errCopy
			}
			hostKeyMu.Unlock()
			return nil
		},
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, clientCfg)
	if err != nil {
		stopWatch()
		_ = rawConn.Close()

		hostKeyMu.Lock()
		me := mismatchErr
		hostKeyMu.Unlock()
		if me != nil {
			return nil, "", nil, me
		}
		if ctxErr := detectContextErr(ctx, err); ctxErr != nil {
			return nil, "", nil, fmt.Errorf("ssh handshake: %w", ctxErr)
		}
		if isAuthFailureError(err) {
			return nil, "", nil, fmt.Errorf("%w: %v", ErrSSHAuthFailed, err)
		}
		return nil, "", nil, fmt.Errorf("ssh handshake: %w", err)
	}

	hostKeyMu.Lock()
	fp := observedFP
	me := mismatchErr
	hostKeyMu.Unlock()

	if me != nil {
		stopWatch()
		_ = sshConn.Close()
		_ = rawConn.Close()
		return nil, "", nil, me
	}
	if fp == "" {
		stopWatch()
		_ = sshConn.Close()
		_ = rawConn.Close()
		return nil, "", nil, ErrHostKeyMissing
	}

	if !hasDeadline {
		_ = rawConn.SetDeadline(time.Time{})
	}

	client := ssh.NewClient(sshConn, chans, reqs)
	var closeOnce sync.Once
	cleanup := func() {
		closeOnce.Do(func() {
			stopWatch()
			_ = client.Close()
			_ = rawConn.Close()
		})
	}

	return client, fp, cleanup, nil
}

type boundedBuffer struct {
	mu        sync.Mutex
	maxBytes  int
	buf       bytes.Buffer
	truncated bool
}

func newBoundedBuffer(maxBytes int) *boundedBuffer {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutputBytes
	}
	return &boundedBuffer{
		maxBytes: maxBytes,
	}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	rem := b.maxBytes - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return n, nil
	}
	if n > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return n, nil
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	data := b.buf.Bytes()
	if b.truncated {
		data = trimIncompleteUTF8(data)
	}
	return string(data)
}

func (b *boundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// trimIncompleteUTF8 removes a trailing partial multi-byte UTF-8 sequence when output was truncated.
func trimIncompleteUTF8(b []byte) []byte {
	for i := 1; i <= 3 && i <= len(b); i++ {
		tail := b[len(b)-i:]
		if utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return b[:len(b)-i]
			}
			return b
		}
	}
	return b
}

func normalizePEM(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func sanitizeKeyParseErr(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if idx := strings.IndexAny(msg, "\r\n"); idx >= 0 {
		msg = msg[:idx]
	}
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return msg
}

func isUnencryptedKeyError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "unencrypted")
}

func isIncorrectPassphraseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, x509.IncorrectPasswordError) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "incorrect password") ||
		strings.Contains(msg, "decryption password") ||
		strings.Contains(msg, "cannot decode encrypted private keys") ||
		strings.Contains(msg, "passphrase")
}

func isAuthFailureError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unable to authenticate") ||
		strings.Contains(msg, "no supported methods remain")
}

func detectContextErr(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return context.DeadlineExceeded
		}
		var missing *ssh.ExitMissingError
		if errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) || errors.As(err, &missing) {
			return context.DeadlineExceeded
		}
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "i/o timeout") {
			return context.DeadlineExceeded
		}
	}
	return nil
}

func classifyContextOrErr(ctx context.Context, stage string, err error) error {
	if ctxErr := detectContextErr(ctx, err); ctxErr != nil {
		return fmt.Errorf("%s: %w", stage, ctxErr)
	}
	return fmt.Errorf("%s: %w", stage, err)
}

func signalExitCode(sig string) int {
	switch strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(sig), "SIG")) {
	case "HUP":
		return 128 + 1
	case "INT":
		return 128 + 2
	case "QUIT":
		return 128 + 3
	case "ILL":
		return 128 + 4
	case "ABRT":
		return 128 + 6
	case "FPE":
		return 128 + 8
	case "KILL":
		return 128 + 9
	case "SEGV":
		return 128 + 11
	case "PIPE":
		return 128 + 13
	case "ALRM":
		return 128 + 14
	case "TERM":
		return 128 + 15
	default:
		return 128 + 1
	}
}
