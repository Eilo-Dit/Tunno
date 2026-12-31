package connector

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/EiloPike/Tunno/internal/model"
)

type testSSHServer struct {
	addr, host, rootDir string
	port                int
	listener            net.Listener
	wg                  sync.WaitGroup
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func sshConn(id, host string, port int, user, bastionID string, secret model.ConnectionSecret) model.ConnectionWithSecret {
	return model.ConnectionWithSecret{
		Connection: model.Connection{ID: id, Alias: id, Type: model.ConnSSH, Host: host, Port: port, Username: user, BastionID: bastionID},
		Secret:     secret,
	}
}

func startTestSSHServer(t *testing.T, password string, authorizedPub ssh.PublicKey) *testSSHServer {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	mustNoErr(t, err)
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	mustNoErr(t, err)

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if password != "" && string(pass) == password {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("invalid password")
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if authorizedPub != nil && bytes.Equal(key.Marshal(), authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unauthorized public key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	mustNoErr(t, err)
	srv := &testSSHServer{
		addr: ln.Addr().String(), host: "127.0.0.1", port: ln.Addr().(*net.TCPAddr).Port,
		rootDir: t.TempDir(), listener: ln,
	}
	srv.wg.Add(1)
	go func() {
		defer srv.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			srv.wg.Add(1)
			go func(c net.Conn) {
				defer srv.wg.Done()
				srv.handleConn(c, cfg)
			}(conn)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		srv.wg.Wait()
	})
	return srv
}

func (s *testSSHServer) handleConn(raw net.Conn, cfg *ssh.ServerConfig) {
	defer raw.Close()
	_, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}()
	for newCh := range chans {
		switch newCh.ChannelType() {
		case "session":
			if ch, requests, err := newCh.Accept(); err == nil {
				go s.handleSession(ch, requests)
			}
		case "direct-tcpip":
			go s.handleDirectTCPIP(newCh)
		default:
			_ = newCh.Reject(ssh.UnknownChannelType, "unknown channel type")
		}
	}
}

func (s *testSSHServer) handleDirectTCPIP(newCh ssh.NewChannel) {
	var data struct {
		DestAddr   string
		DestPort   uint32
		OriginAddr string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newCh.ExtraData(), &data); err != nil {
		_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	remoteConn, err := net.DialTimeout("tcp", net.JoinHostPort(data.DestAddr, strconv.Itoa(int(data.DestPort))), 5*time.Second)
	if err != nil {
		_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := newCh.Accept()
	if err != nil {
		_ = remoteConn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remoteConn, ch)
		if tc, ok := remoteConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(ch, remoteConn)
		_ = ch.CloseWrite()
	}()
	wg.Wait()
	_ = ch.Close()
	_ = remoteConn.Close()
}

func (s *testSSHServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	for req := range reqs {
		switch req.Type {
		case "exec":
			var p struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &p); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			go s.runExec(ch, p.Command)
			go ssh.DiscardRequests(reqs)
			return
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go s.runShell(ch)
			for r := range reqs {
				if r.WantReply {
					_ = r.Reply(r.Type == "window-change", nil)
				}
			}
			return
		case "subsystem":
			var p struct{ Subsystem string }
			if err := ssh.Unmarshal(req.Payload, &p); err != nil || p.Subsystem != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			if srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(s.rootDir)); err == nil {
				_ = srv.Serve()
			}
			_ = ch.Close()
			return
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
	_ = ch.Close()
}

func (s *testSSHServer) runExec(ch ssh.Channel, cmd string) {
	defer ch.Close()
	var exitCode uint32
	switch {
	case strings.HasPrefix(cmd, "echo "):
		_, _ = io.WriteString(ch, strings.TrimPrefix(cmd, "echo ")+"\n")
	case cmd == "stderr_test":
		_, _ = io.WriteString(ch, "out-line\n")
		_, _ = io.WriteString(ch.Stderr(), "err-line\n")
	case cmd == "exit 42":
		_, _ = io.WriteString(ch.Stderr(), "boom\n")
		exitCode = 42
	case cmd == "sleep":
		time.Sleep(5 * time.Second)
	default:
		_, _ = io.WriteString(ch, "ran:"+cmd)
	}
	var status [4]byte
	binary.BigEndian.PutUint32(status[:], exitCode)
	_, _ = ch.SendRequest("exit-status", false, status[:])
}

func (s *testSSHServer) runShell(ch ssh.Channel) {
	defer ch.Close()
	scanner := bufio.NewScanner(ch)
	for scanner.Scan() {
		if line := scanner.Text(); line == "exit" {
			break
		} else {
			_, _ = io.WriteString(ch, "ECHO:"+line+"\n")
		}
	}
	var status [4]byte
	_, _ = ch.SendRequest("exit-status", false, status[:])
}

func generateTestKeyPair(t *testing.T, passphrase string) (string, ssh.PublicKey) {
	t.Helper()
	pubRaw, privRaw, err := ed25519.GenerateKey(rand.Reader)
	mustNoErr(t, err)
	var block *pem.Block
	if passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(privRaw, "", []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(privRaw, "")
	}
	mustNoErr(t, err)
	sshPub, err := ssh.NewPublicKey(pubRaw)
	mustNoErr(t, err)
	return string(pem.EncodeToMemory(block)), sshPub
}

func TestSSHDirectExecAndAuth(t *testing.T) {
	plainPEM, pubKey := generateTestKeyPair(t, "")
	encPEM, encPubKey := generateTestKeyPair(t, "topsecret")
	srv := startTestSSHServer(t, "pass123", pubKey)
	srvEnc := startTestSSHServer(t, "", encPubKey)

	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	conn := sshConn("ssh-direct", srv.host, srv.port, "tester", "", model.ConnectionSecret{Password: "pass123"})
	latency, err := mgr.TestConnection(ctx, conn, nil)
	if err != nil || latency < 0 || mgr.ActiveTunnels() != 1 {
		t.Fatalf("TestConnection failed: latency=%d tunnels=%d err=%v", latency, mgr.ActiveTunnels(), err)
	}

	for _, tc := range []struct {
		cmd, wantOut, wantErr string
		wantCode              int
	}{
		{"echo hello world", "hello world\n", "", 0},
		{"stderr_test", "out-line\n", "err-line\n", 0},
		{"exit 42", "", "boom\n", 42},
	} {
		res, err := mgr.SSHExec(ctx, conn, tc.cmd, 10, nil)
		mustNoErr(t, err)
		if res.ExitCode != tc.wantCode || res.Stdout != tc.wantOut || res.Stderr != tc.wantErr {
			t.Fatalf("cmd %q: got %+v", tc.cmd, res)
		}
	}

	if _, err := mgr.SSHExec(ctx, conn, "sleep", 1, nil); err == nil {
		t.Fatal("expected timeout error for sleep")
	}
	mgr.InvalidateConnection(conn.ID)
	if mgr.ActiveTunnels() != 0 {
		t.Fatalf("expected 0 active tunnels, got %d", mgr.ActiveTunnels())
	}

	keyConn := sshConn("ssh-key-inline", srv.host, srv.port, "tester", "", model.ConnectionSecret{PrivateKey: plainPEM})
	if res, err := mgr.SSHExec(ctx, keyConn, "echo inline-key", 10, nil); err != nil || res.Stdout != "inline-key\n" {
		t.Fatalf("inline key exec failed: %+v err=%v", res, err)
	}

	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	mustNoErr(t, os.WriteFile(keyFile, []byte(encPEM), 0o600))
	fileKeyConn := sshConn("ssh-key-file", srvEnc.host, srvEnc.port, "tester", "", model.ConnectionSecret{PrivateKeyPath: keyFile, Passphrase: "topsecret"})
	if res, err := mgr.SSHExec(ctx, fileKeyConn, "echo passphrase-ok", 10, nil); err != nil || res.Stdout != "passphrase-ok\n" {
		t.Fatalf("file key+passphrase exec failed: %+v err=%v", res, err)
	}
}

func TestSSHPTY(t *testing.T) {
	srv := startTestSSHServer(t, "pty-pass", nil)
	mgr := NewManager()
	defer mgr.Close()

	conn := sshConn("ssh-pty", srv.host, srv.port, "tester", "", model.ConnectionSecret{Password: "pty-pass"})
	pty, err := mgr.SSHOpenPTY(context.Background(), conn, 100, 30, nil)
	mustNoErr(t, err)
	defer pty.Close()

	mustNoErr(t, pty.Resize(120, 40))
	_, err = io.WriteString(pty, "ping\nexit\n")
	mustNoErr(t, err)
	out, err := io.ReadAll(pty)
	mustNoErr(t, err)
	if !strings.Contains(string(out), "ECHO:ping") {
		t.Fatalf("expected ECHO:ping, got %q", string(out))
	}
	mustNoErr(t, pty.Wait())
}

func TestBastionSingleHopAndTwoHop(t *testing.T) {
	b1Srv := startTestSSHServer(t, "b1pass", nil)
	b2Srv := startTestSSHServer(t, "b2pass", nil)
	tgtSrv := startTestSSHServer(t, "tpass", nil)

	c1 := sshConn("b1", b1Srv.host, b1Srv.port, "jump1", "", model.ConnectionSecret{Password: "b1pass"})
	c2 := sshConn("b2", b2Srv.host, b2Srv.port, "jump2", "b1", model.ConnectionSecret{Password: "b2pass"})
	t1 := sshConn("target-1hop", tgtSrv.host, tgtSrv.port, "app", "b1", model.ConnectionSecret{Password: "tpass"})
	t2 := sshConn("target-2hop", tgtSrv.host, tgtSrv.port, "app", "b2", model.ConnectionSecret{Password: "tpass"})
	conns := map[string]*model.ConnectionWithSecret{"b1": &c1, "b2": &c2, "target-1hop": &t1, "target-2hop": &t2}
	resolver := func(id string) (*model.ConnectionWithSecret, error) {
		if c, ok := conns[id]; ok {
			return c, nil
		}
		return nil, fmt.Errorf("not found: %s", id)
	}

	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	if res, err := mgr.SSHExec(ctx, t1, "echo one-hop", 10, resolver); err != nil || res.Stdout != "one-hop\n" {
		t.Fatalf("1-hop failed: %+v err=%v", res, err)
	}
	if res, err := mgr.SSHExec(ctx, t2, "echo two-hops", 10, resolver); err != nil || res.Stdout != "two-hops\n" {
		t.Fatalf("2-hop failed: %+v err=%v", res, err)
	}
	if mgr.ActiveTunnels() != 4 {
		t.Fatalf("expected 4 active tunnels, got %d", mgr.ActiveTunnels())
	}

	op, err := mgr.OpenFileOperator(ctx, t2, resolver)
	mustNoErr(t, err)
	defer op.Close()

	subDir := filepath.Join(tgtSrv.rootDir, "sub", "nested")
	mustNoErr(t, op.Mkdir(ctx, subDir))

	fileA, payload := filepath.Join(subDir, "hello.txt"), "hello from 2-hop sftp!"
	if n, err := op.Upload(ctx, fileA, strings.NewReader(payload)); err != nil || n != int64(len(payload)) {
		t.Fatalf("SFTP Upload: n=%d err=%v", n, err)
	}
	if entries, err := op.List(ctx, subDir); err != nil || len(entries) != 1 || entries[0].Name != "hello.txt" || entries[0].Size != int64(len(payload)) {
		t.Fatalf("SFTP List: %+v err=%v", entries, err)
	}
	var dlBuf bytes.Buffer
	if dn, err := op.Download(ctx, fileA, &dlBuf); err != nil || dn != int64(len(payload)) || dlBuf.String() != payload {
		t.Fatalf("SFTP Download: n=%d data=%q err=%v", dn, dlBuf.String(), err)
	}
	if content, err := op.ReadContent(ctx, fileA, 1024); err != nil || string(content) != payload {
		t.Fatalf("SFTP ReadContent: %q err=%v", content, err)
	}
	if _, err := op.ReadContent(ctx, fileA, 5); err == nil {
		t.Fatal("expected ReadContent maxBytes error")
	}
	mustNoErr(t, op.WriteContent(ctx, fileA, []byte("updated-content")))

	fileHelper := filepath.Join(subDir, "helper.txt")
	_, err = mgr.SFTPUpload(ctx, t2, strings.NewReader("helper-data"), fileHelper, resolver)
	mustNoErr(t, err)
	var helperOut bytes.Buffer
	_, err = mgr.SFTPDownload(ctx, t2, fileHelper, &helperOut, resolver)
	mustNoErr(t, err)
	if helperOut.String() != "helper-data" {
		t.Fatalf("unexpected helper download: %q", helperOut.String())
	}

	fileRenamed := filepath.Join(subDir, "renamed.txt")
	mustNoErr(t, op.Rename(ctx, fileA, fileRenamed))
	mustNoErr(t, op.Chmod(ctx, fileRenamed, 0o640))
	fi, err := os.Stat(fileRenamed)
	mustNoErr(t, err)
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("expected mode 0640, got %o", fi.Mode().Perm())
	}
	mustNoErr(t, op.Delete(ctx, fileRenamed))
	topSub := filepath.Join(tgtSrv.rootDir, "sub")
	mustNoErr(t, op.Delete(ctx, topSub))
	if _, err := os.Stat(topSub); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted recursively", topSub)
	}
}

func TestBastionCycleAndDepthLimit(t *testing.T) {
	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	ca := sshConn("a", "127.0.0.1", 22, "", "b", model.ConnectionSecret{})
	cb := sshConn("b", "127.0.0.1", 22, "", "a", model.ConnectionSecret{})
	cycleMap := map[string]*model.ConnectionWithSecret{"a": &ca, "b": &cb}
	if _, err := mgr.DialViaBastion(ctx, ca, func(id string) (*model.ConnectionWithSecret, error) { return cycleMap[id], nil }, "tcp", "127.0.0.1:22"); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected bastion cycle error, got: %v", err)
	}

	deepMap := make(map[string]*model.ConnectionWithSecret)
	chain := []string{"h6", "h5", "h4", "h3", "h2", "h1", "t"}
	for i, id := range chain {
		bid := ""
		if i > 0 {
			bid = chain[i-1]
		}
		c := sshConn(id, "127.0.0.1", 22, "", bid, model.ConnectionSecret{Password: "x"})
		deepMap[id] = &c
	}
	if _, err := mgr.DialViaBastion(ctx, *deepMap["t"], func(id string) (*model.ConnectionWithSecret, error) { return deepMap[id], nil }, "tcp", "127.0.0.1:22"); err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("expected max depth error, got: %v", err)
	}
}

func TestRedisViaBastionWithMockRESP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	mustNoErr(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			if c, err := ln.Accept(); err == nil {
				go handleMockRESP(c)
			} else {
				return
			}
		}
	}()

	bastion := startTestSSHServer(t, "rbpass", nil)
	bastionConn := sshConn("redis-bastion", bastion.host, bastion.port, "jump", "", model.ConnectionSecret{Password: "rbpass"})
	redisConn := model.ConnectionWithSecret{
		Connection: model.Connection{
			ID: "redis-1", Alias: "redis-1", Type: model.ConnRedis,
			Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, BastionID: "redis-bastion",
		},
	}
	resolver := func(id string) (*model.ConnectionWithSecret, error) {
		if id == "redis-bastion" {
			return &bastionConn, nil
		}
		return nil, fmt.Errorf("not found: %s", id)
	}

	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	_, err = mgr.TestConnection(ctx, redisConn, resolver)
	mustNoErr(t, err)
	if res, err := mgr.RedisExec(ctx, redisConn, []string{"GET", "foo"}, resolver); err != nil || res.Formatted != "bar" {
		t.Fatalf("GET foo: %+v err=%v", res, err)
	}
	if res, err := mgr.RedisExec(ctx, redisConn, []string{"GET", "missing"}, resolver); err != nil || res.Formatted != "(nil)" {
		t.Fatalf("GET missing: %+v err=%v", res, err)
	}
}

func handleMockRESP(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "*") {
			continue
		}
		n, err := strconv.Atoi(line[1:])
		if err != nil || n <= 0 {
			return
		}
		args := make([]string, 0, n)
		for i := 0; i < n; i++ {
			lenLine, err := r.ReadString('\n')
			if err != nil {
				return
			}
			strLen, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(lenLine, "$")))
			if err != nil {
				return
			}
			buf := make([]byte, strLen+2)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			args = append(args, string(buf[:strLen]))
		}
		switch strings.ToUpper(args[0]) {
		case "HELLO":
			_, _ = io.WriteString(c, "-ERR unknown command 'HELLO'\r\n")
		case "CLIENT":
			_, _ = io.WriteString(c, "+OK\r\n")
		case "PING":
			_, _ = io.WriteString(c, "+PONG\r\n")
		case "GET":
			if len(args) > 1 && args[1] == "foo" {
				_, _ = io.WriteString(c, "$3\r\nbar\r\n")
			} else {
				_, _ = io.WriteString(c, "$-1\r\n")
			}
		default:
			_, _ = io.WriteString(c, "+OK\r\n")
		}
	}
}
