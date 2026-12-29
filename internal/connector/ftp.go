package connector

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"path"
	"strings"
	"sync"

	"github.com/jlaffaye/ftp"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

type ftpOperator struct {
	client    *ftp.ServerConn
	closeOnce sync.Once
}

func (m *Manager) dialFTP(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (*ftp.ServerConn, error) {
	addr := targetAddr(conn.Connection)
	opts := []ftp.DialOption{ftp.DialWithContext(ctx), ftp.DialWithTimeout(defaultDialTimeout)}
	if optBool(conn.Options, "disable_epsv", false) {
		opts = append(opts, ftp.DialWithDisabledEPSV(true))
	}
	if optBool(conn.Options, "tls", false) {
		tlsCfg := buildTLSConfig(conn.Options, conn.Host)
		if strings.EqualFold(optString(conn.Options, "tls_mode", "explicit"), "implicit") {
			opts = append(opts, ftp.DialWithTLS(tlsCfg))
		} else {
			opts = append(opts, ftp.DialWithExplicitTLS(tlsCfg))
		}
	}
	if conn.BastionID != "" || m.shouldUseProxy(conn) {
		opts = append(opts, ftp.DialWithDialFunc(func(network, address string) (net.Conn, error) {
			return m.DialViaBastion(ctx, conn, resolver, network, address)
		}))
	}
	sc, err := ftp.Dial(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("ftp dial %s: %w", addr, err)
	}
	user := conn.Username
	if user == "" {
		user = "anonymous"
	}
	if err := sc.Login(user, conn.Secret.Password); err != nil {
		_ = sc.Quit()
		return nil, fmt.Errorf("ftp login %s: %w", user, err)
	}
	return sc, nil
}

func (m *Manager) testFTP(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) error {
	sc, err := m.dialFTP(ctx, conn, resolver)
	if err != nil {
		return err
	}
	defer sc.Quit()
	return sc.NoOp()
}

func (m *Manager) openFTPOperator(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (model.FileOperator, error) {
	sc, err := m.dialFTP(ctx, conn, resolver)
	if err != nil {
		return nil, err
	}
	return &ftpOperator{client: sc}, nil
}

func (f *ftpOperator) List(ctx context.Context, dirPath string) ([]model.FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if dirPath == "" {
		if wd, err := f.client.CurrentDir(); err == nil && wd != "" {
			dirPath = wd
		} else {
			dirPath = "/"
		}
	}
	ftpEntries, err := f.client.List(dirPath)
	if err != nil {
		return nil, fmt.Errorf("ftp list %q: %w", dirPath, err)
	}
	entries := make([]model.FileEntry, 0, len(ftpEntries))
	for _, e := range ftpEntries {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		isDir, isSymlink := e.Type == ftp.EntryTypeFolder, e.Type == ftp.EntryTypeLink
		modeStr := "-rw-r--r--"
		if isDir {
			modeStr = "drwxr-xr-x"
		} else if isSymlink {
			modeStr = "lrwxrwxrwx"
		}
		entries = append(entries, model.FileEntry{
			Name: e.Name, Path: path.Join(dirPath, e.Name),
			IsDir: isDir, IsSymlink: isSymlink, Size: int64(e.Size), Mode: modeStr, ModTime: e.Time,
		})
	}
	sortFileEntries(entries)
	return entries, nil
}

type countingReader struct {
	ctx context.Context
	r   io.Reader
	n   int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (f *ftpOperator) Upload(ctx context.Context, remotePath string, r io.Reader) (int64, error) {
	cr := &countingReader{ctx: ctx, r: r}
	err := ctxWrap(ctx, "ftp upload %q: %w", func() error { return f.client.Stor(remotePath, cr) }, remotePath)
	return cr.n, err
}

func (f *ftpOperator) Download(ctx context.Context, remotePath string, w io.Writer) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	resp, err := f.client.Retr(remotePath)
	if err != nil {
		return 0, fmt.Errorf("ftp download %q: %w", remotePath, err)
	}
	defer resp.Close()
	n, err := io.Copy(w, &ctxReader{ctx: ctx, r: resp})
	if err != nil {
		return n, fmt.Errorf("ftp download copy %q: %w", remotePath, err)
	}
	return n, nil
}

func (f *ftpOperator) ReadContent(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxBytes > 0 {
		if size, err := f.client.FileSize(remotePath); err == nil && size > maxBytes {
			return nil, fmt.Errorf("file %q size (%d bytes) exceeds maximum allowed (%d bytes)", remotePath, size, maxBytes)
		}
	}
	resp, err := f.client.Retr(remotePath)
	if err != nil {
		return nil, fmt.Errorf("ftp retr %q: %w", remotePath, err)
	}
	defer resp.Close()
	return readAllLimited(ctx, resp, maxBytes, "ftp", remotePath)
}

func (f *ftpOperator) WriteContent(ctx context.Context, remotePath string, data []byte) error {
	_, err := f.Upload(ctx, remotePath, bytes.NewReader(data))
	return err
}

func (f *ftpOperator) Mkdir(ctx context.Context, remotePath string) error {
	return ctxWrap(ctx, "ftp mkdir %q: %w", func() error { return f.client.MakeDir(remotePath) }, remotePath)
}

func (f *ftpOperator) Rename(ctx context.Context, oldPath, newPath string) error {
	return ctxWrap(ctx, "ftp rename %q -> %q: %w", func() error { return f.client.Rename(oldPath, newPath) }, oldPath, newPath)
}

func (f *ftpOperator) Delete(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.client.Delete(remotePath); err != nil {
		if dirErr := f.client.RemoveDirRecur(remotePath); dirErr != nil {
			return fmt.Errorf("ftp delete %q: %w (rmdir: %v)", remotePath, err, dirErr)
		}
	}
	return nil
}

func (f *ftpOperator) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("chmod is not supported over FTP/FTPS (path %q, mode %04o)", remotePath, mode&0o7777)
}

func (f *ftpOperator) Close() error {
	var err error
	f.closeOnce.Do(func() { err = f.client.Quit() })
	return err
}
