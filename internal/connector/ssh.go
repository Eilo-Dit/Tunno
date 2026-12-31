package connector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/EiloPike/Tunno/internal/model"
)

func (m *Manager) getOrDialSSH(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(string) (*model.ConnectionWithSecret, error),
	visited map[string]bool, depth int,
) (*ssh.Client, bool, error) {
	var call *inflightDial
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, false, errManagerClosed
	}
	if conn.ID != "" {
		if entry, ok := m.sshPool[conn.ID]; ok {
			m.mu.Unlock()
			return entry.client, false, nil
		}
		if existing, ok := m.inflight[conn.ID]; ok {
			m.mu.Unlock()
			select {
			case <-existing.done:
				return existing.client, false, existing.err
			case <-ctx.Done():
				return nil, false, ctx.Err()
			}
		}
		call = &inflightDial{done: make(chan struct{})}
		m.inflight[conn.ID] = call
	}
	m.mu.Unlock()

	finish := func(cl *ssh.Client, err error) (*ssh.Client, bool, error) {
		if call != nil {
			call.client, call.err = cl, err
			m.mu.Lock()
			if m.inflight[conn.ID] == call {
				delete(m.inflight, conn.ID)
			}
			m.mu.Unlock()
			close(call.done)
		}
		return cl, false, err
	}

	authMethods, agentConn, err := buildSSHAuthMethods(conn)
	if err != nil {
		return finish(nil, err)
	}
	if agentConn != nil {
		defer agentConn.Close()
	}

	user := conn.Username
	if user == "" {
		user = "root"
	}
	sshConfig := &ssh.ClientConfig{
		User: user, Auth: authMethods, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: defaultDialTimeout, //nolint:gosec
	}

	addr := targetAddr(conn.Connection)
	netConn, err := m.dialViaBastion(ctx, conn, resolver, "tcp", addr, visited, depth)
	if err != nil {
		return finish(nil, err)
	}

	handshakeDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = netConn.Close()
		case <-handshakeDone:
		}
	}()

	c, chans, reqs, err := ssh.NewClientConn(netConn, addr, sshConfig)
	close(handshakeDone)
	if err != nil {
		_ = netConn.Close()
		if ctx.Err() != nil {
			return finish(nil, ctx.Err())
		}
		return finish(nil, fmt.Errorf("ssh handshake with %s: %w", addr, err))
	}

	client := ssh.NewClient(c, chans, reqs)
	if conn.ID == "" {
		return client, true, nil
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = client.Close()
		return finish(nil, errManagerClosed)
	}
	if existing, ok := m.sshPool[conn.ID]; ok {
		m.mu.Unlock()
		_ = client.Close()
		return finish(existing.client, nil)
	}
	entryCtx, entryCancel := context.WithCancel(m.ctx)
	m.sshPool[conn.ID] = &sshPoolEntry{client: client, cancel: entryCancel}
	m.mu.Unlock()

	go m.startKeepAlive(conn.ID, client, entryCtx)
	return finish(client, nil)
}

func buildSSHAuthMethods(conn model.ConnectionWithSecret) ([]ssh.AuthMethod, net.Conn, error) {
	var methods []ssh.AuthMethod
	var agentConn net.Conn

	if pemKey := strings.TrimSpace(conn.Secret.PrivateKey); pemKey != "" {
		signer, err := parsePrivateKey([]byte(pemKey), conn.Secret.Passphrase)
		if err != nil {
			return nil, nil, fmt.Errorf("parse inline private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if keyPath := strings.TrimSpace(conn.Secret.PrivateKeyPath); keyPath != "" {
		keyPath = expandHomePath(keyPath)
		keyBytes, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, nil, fmt.Errorf("read private key file %q: %w", keyPath, err)
		}
		signer, err := parsePrivateKey(keyBytes, conn.Secret.Passphrase)
		if err != nil {
			return nil, nil, fmt.Errorf("parse private key file %q: %w", keyPath, err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if pwd := conn.Secret.Password; pwd != "" {
		methods = append(methods, ssh.Password(pwd), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = pwd
			}
			return answers, nil
		}))
	}
	if optBool(conn.Options, "use_agent", len(methods) == 0) || optString(conn.Options, "ssh_auth_type", "") == "agent" {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if ac, err := net.Dial("unix", sock); err == nil {
				agentConn = ac
				methods = append(methods, ssh.PublicKeysCallback(agent.NewClient(ac).Signers))
			}
		}
	}
	if len(methods) == 0 {
		return nil, nil, errors.New("no SSH authentication method configured (provide password, private key, or SSH_AUTH_SOCK)")
	}
	return methods, agentConn, nil
}

func parsePrivateKey(pemBytes []byte, passphrase string) (ssh.Signer, error) {
	if passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(pemBytes, []byte(passphrase))
	}
	return ssh.ParsePrivateKey(pemBytes)
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func openSSHResource[T any](
	m *Manager, ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(string) (*model.ConnectionWithSecret, error),
	opName string, open func(*ssh.Client) (T, error),
) (*ssh.Client, T, bool, error) {
	var zero T
	visited := make(map[string]bool)
	if conn.ID != "" {
		visited[conn.ID] = true
	}
	for attempt := 0; attempt < 2; attempt++ {
		client, ephemeral, err := m.getOrDialSSH(ctx, conn, resolver, visited, 0)
		if err != nil {
			return nil, zero, false, err
		}
		if res, err := open(client); err == nil {
			return client, res, ephemeral, nil
		} else if ephemeral || attempt == 1 {
			if ephemeral {
				_ = client.Close()
			}
			return nil, zero, false, fmt.Errorf("%s: %w", opName, err)
		}
		m.evictIfSame(conn.ID, client)
	}
	return nil, zero, false, fmt.Errorf("%s failed", opName)
}

func (m *Manager) withSSHSession(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (*ssh.Client, *ssh.Session, bool, error) {
	return openSSHResource(m, ctx, conn, resolver, "open ssh session", (*ssh.Client).NewSession)
}

func (m *Manager) testSSH(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) error {
	client, session, ephemeral, err := m.withSSHSession(ctx, conn, resolver)
	if err != nil {
		return err
	}
	_ = session.Close()
	if ephemeral {
		_ = client.Close()
	}
	return nil
}

func (m *Manager) SSHExec(ctx context.Context, conn model.ConnectionWithSecret, command string, timeoutSec int, resolver func(string) (*model.ConnectionWithSecret, error)) (*model.ExecResult, error) {
	if timeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
	}
	start := time.Now()
	client, session, ephemeral, err := m.withSSHSession(ctx, conn, resolver)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if ephemeral {
		defer client.Close()
	}

	var stdout, stderr bytes.Buffer
	session.Stdout, session.Stderr = &stdout, &stderr
	if err := session.Start(command); err != nil {
		return nil, fmt.Errorf("start ssh command: %w", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- session.Wait() }()

	var runErr error
	select {
	case runErr = <-waitCh:
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		runErr = ctx.Err()
	}

	res := &model.ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), DurationMs: time.Since(start).Milliseconds()}
	if runErr != nil {
		var exitErr *ssh.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return res, nil
		}
		res.ExitCode = -1
		return res, runErr
	}
	return res, nil
}

type sshPTYSession struct {
	session   *ssh.Session
	stdin     io.WriteCloser
	stdout    io.Reader
	ephemeral *ssh.Client
	closeOnce sync.Once
}

func (p *sshPTYSession) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *sshPTYSession) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *sshPTYSession) Wait() error                 { return p.session.Wait() }

func (p *sshPTYSession) Resize(cols, rows int) error {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return p.session.WindowChange(rows, cols)
}

func (p *sshPTYSession) Close() error {
	var err error
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		err = p.session.Close()
		if p.ephemeral != nil {
			_ = p.ephemeral.Close()
		}
	})
	return err
}

func (m *Manager) SSHOpenPTY(ctx context.Context, conn model.ConnectionWithSecret, cols, rows int, resolver func(string) (*model.ConnectionWithSecret, error)) (model.PTYSession, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	client, session, ephemeral, err := m.withSSHSession(ctx, conn, resolver)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (model.PTYSession, error) {
		_ = session.Close()
		if ephemeral {
			_ = client.Close()
		}
		return nil, err
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		return fail(fmt.Errorf("request pty: %w", err))
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return fail(fmt.Errorf("pty stdin pipe: %w", err))
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return fail(fmt.Errorf("pty stdout pipe: %w", err))
	}
	if err := session.Shell(); err != nil {
		return fail(fmt.Errorf("start shell: %w", err))
	}
	return &sshPTYSession{session: session, stdin: stdin, stdout: stdout, ephemeral: ephemeralClient(client, ephemeral)}, nil
}

// --- SFTP FileOperator ---

type sftpOperator struct {
	sftpClient *sftp.Client
	ephemeral  *ssh.Client
	closeOnce  sync.Once
}

func (m *Manager) openSFTPOperator(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (model.FileOperator, error) {
	client, sc, ephemeral, err := openSSHResource(m, ctx, conn, resolver, "open sftp subsystem", func(c *ssh.Client) (*sftp.Client, error) {
		return sftp.NewClient(c)
	})
	if err != nil {
		return nil, err
	}
	return &sftpOperator{sftpClient: sc, ephemeral: ephemeralClient(client, ephemeral)}, nil
}

func (s *sftpOperator) List(ctx context.Context, dirPath string) ([]model.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if dirPath == "" {
		if wd, err := s.sftpClient.Getwd(); err == nil {
			dirPath = wd
		} else {
			dirPath = "/"
		}
	}
	infos, err := s.sftpClient.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("sftp readdir %q: %w", dirPath, err)
	}
	entries := make([]model.FileEntry, 0, len(infos))
	for _, info := range infos {
		fullPath := path.Join(dirPath, info.Name())
		isSymlink, isDir := info.Mode()&os.ModeSymlink != 0, info.IsDir()
		if isSymlink {
			if targetInfo, err := s.sftpClient.Stat(fullPath); err == nil && targetInfo.IsDir() {
				isDir = true
			}
		}
		entries = append(entries, model.FileEntry{
			Name: info.Name(), Path: fullPath, IsDir: isDir, IsSymlink: isSymlink,
			Size: info.Size(), Mode: info.Mode().String(), ModTime: info.ModTime(),
		})
	}
	sortFileEntries(entries)
	return entries, nil
}

func (s *sftpOperator) Upload(ctx context.Context, remotePath string, r io.Reader) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f, err := s.sftpClient.Create(remotePath)
	if err != nil {
		return 0, fmt.Errorf("sftp create %q: %w", remotePath, err)
	}
	defer f.Close()
	n, err := io.Copy(f, &ctxReader{ctx: ctx, r: r})
	if err != nil {
		return n, fmt.Errorf("sftp upload %q: %w", remotePath, err)
	}
	return n, nil
}

func (s *sftpOperator) Download(ctx context.Context, remotePath string, w io.Writer) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f, err := s.sftpClient.Open(remotePath)
	if err != nil {
		return 0, fmt.Errorf("sftp open %q: %w", remotePath, err)
	}
	defer f.Close()
	n, err := io.Copy(w, &ctxReader{ctx: ctx, r: f})
	if err != nil {
		return n, fmt.Errorf("sftp download %q: %w", remotePath, err)
	}
	return n, nil
}

func (s *sftpOperator) ReadContent(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxBytes > 0 {
		if info, err := s.sftpClient.Stat(remotePath); err == nil && info.Size() > maxBytes {
			return nil, fmt.Errorf("file %q size (%d bytes) exceeds maximum allowed (%d bytes)", remotePath, info.Size(), maxBytes)
		}
	}
	f, err := s.sftpClient.Open(remotePath)
	if err != nil {
		return nil, fmt.Errorf("sftp open %q: %w", remotePath, err)
	}
	defer f.Close()
	return readAllLimited(ctx, f, maxBytes, "sftp", remotePath)
}

func (s *sftpOperator) WriteContent(ctx context.Context, remotePath string, data []byte) error {
	_, err := s.Upload(ctx, remotePath, bytes.NewReader(data))
	return err
}

func (s *sftpOperator) Mkdir(ctx context.Context, remotePath string) error {
	return ctxWrap(ctx, "sftp mkdir %q: %w", func() error { return s.sftpClient.MkdirAll(remotePath) }, remotePath)
}

func (s *sftpOperator) Rename(ctx context.Context, oldPath, newPath string) error {
	return ctxWrap(ctx, "sftp rename %q -> %q: %w", func() error { return s.sftpClient.Rename(oldPath, newPath) }, oldPath, newPath)
}

func (s *sftpOperator) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	return ctxWrap(ctx, "sftp chmod %q: %w", func() error { return s.sftpClient.Chmod(remotePath, os.FileMode(mode)) }, remotePath)
}

func (s *sftpOperator) Delete(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := s.sftpClient.Lstat(remotePath)
	if err != nil {
		return fmt.Errorf("sftp lstat %q: %w", remotePath, err)
	}
	if !info.IsDir() {
		return ctxWrap(ctx, "sftp remove %q: %w", func() error { return s.sftpClient.Remove(remotePath) }, remotePath)
	}
	return s.deleteRecursive(ctx, remotePath)
}

func (s *sftpOperator) deleteRecursive(ctx context.Context, dirPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := s.sftpClient.ReadDir(dirPath)
	if err != nil {
		return fmt.Errorf("sftp readdir %q: %w", dirPath, err)
	}
	for _, entry := range entries {
		childPath := path.Join(dirPath, entry.Name())
		info, err := s.sftpClient.Lstat(childPath)
		if err != nil {
			return fmt.Errorf("sftp lstat %q: %w", childPath, err)
		}
		if info.IsDir() {
			if err := s.deleteRecursive(ctx, childPath); err != nil {
				return err
			}
		} else if err := s.sftpClient.Remove(childPath); err != nil {
			return fmt.Errorf("sftp remove %q: %w", childPath, err)
		}
	}
	if err := s.sftpClient.RemoveDirectory(dirPath); err != nil {
		return fmt.Errorf("sftp rmdir %q: %w", dirPath, err)
	}
	return nil
}

func (s *sftpOperator) Close() error {
	var err error
	s.closeOnce.Do(func() {
		err = s.sftpClient.Close()
		if s.ephemeral != nil {
			_ = s.ephemeral.Close()
		}
	})
	return err
}

func (m *Manager) SFTPUpload(ctx context.Context, conn model.ConnectionWithSecret, localReader io.Reader, remotePath string, resolver func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	op, err := m.OpenFileOperator(ctx, conn, resolver)
	if err != nil {
		return 0, err
	}
	defer op.Close()
	return op.Upload(ctx, remotePath, localReader)
}

func (m *Manager) SFTPDownload(ctx context.Context, conn model.ConnectionWithSecret, remotePath string, localWriter io.Writer, resolver func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	op, err := m.OpenFileOperator(ctx, conn, resolver)
	if err != nil {
		return 0, err
	}
	defer op.Close()
	return op.Download(ctx, remotePath, localWriter)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (cr *ctxReader) Read(p []byte) (int, error) {
	if err := cr.ctx.Err(); err != nil {
		return 0, err
	}
	return cr.r.Read(p)
}
