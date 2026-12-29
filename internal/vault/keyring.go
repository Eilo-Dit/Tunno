package vault

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

const (
	keyringService = "tunno"
	keyringAccount = "master-key"
	masterKeySize  = 32
	keyFileName    = "master.key"
	keyFileWarning = "system keyring unavailable; master key is stored in local keyfile (0600)"
)

var errKeyNotFound = errors.New("master key not found")

type keyProvider interface {
	Get() ([]byte, error)
	Set(key []byte) error
	Delete() error
	Mode() string
	Warning() string
}

// osKeyringProvider stores the master key in ~/.tunno/master.key (0600).
// On first read, if master.key does not exist yet, it performs a one-time
// migration from the legacy OS keyring so existing vaults keep working seamlessly.
type osKeyringProvider struct {
	mu           sync.Mutex
	file         *fileKeyProvider
	legacyGet    func() (string, error)
	legacyDelete func() error
}

func newOSKeyringProvider(dataDir string) *osKeyringProvider {
	return &osKeyringProvider{
		file: newFileKeyProvider(dataDir),
		legacyGet: func() (string, error) {
			return keyring.Get(keyringService, keyringAccount)
		},
		legacyDelete: func() error {
			return keyring.Delete(keyringService, keyringAccount)
		},
	}
}

func (p *osKeyringProvider) Get() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k, err := p.file.Get()
	if err == nil {
		return k, nil
	}
	if !errors.Is(err, errKeyNotFound) {
		return nil, err
	}
	// One-time migration from legacy OS keyring when master.key does not exist yet.
	if p.legacyGet != nil {
		if raw, kerr := p.legacyGet(); kerr == nil {
			if migrated, derr := decodeKey(raw); derr == nil {
				_ = p.file.Set(migrated)
				return migrated, nil
			}
		}
	}
	return nil, errKeyNotFound
}

func (p *osKeyringProvider) Set(key []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.file.Set(key)
}

func (p *osKeyringProvider) Delete() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.legacyDelete != nil {
		_ = p.legacyDelete()
	}
	return p.file.Delete()
}

func (p *osKeyringProvider) Mode() string    { return "keyfile" }
func (p *osKeyringProvider) Warning() string { return "" }

type fileKeyProvider struct{ path string }

func newFileKeyProvider(dataDir string) *fileKeyProvider {
	return &fileKeyProvider{path: filepath.Join(dataDir, keyFileName)}
}

func (f *fileKeyProvider) Get() ([]byte, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errKeyNotFound
		}
		return nil, fmt.Errorf("read keyfile: %w", err)
	}
	return decodeKey(string(data))
}

func (f *fileKeyProvider) Set(key []byte) error {
	if err := checkKeyLen(key); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0700); err != nil {
		return fmt.Errorf("mkdir for keyfile: %w", err)
	}
	if err := os.WriteFile(f.path, []byte(encodeKey(key)+"\n"), 0600); err != nil {
		return fmt.Errorf("write keyfile: %w", err)
	}
	_ = os.Chmod(f.path, 0600)
	return nil
}

func (f *fileKeyProvider) Delete() error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (f *fileKeyProvider) Mode() string    { return "keyfile" }
func (f *fileKeyProvider) Warning() string { return keyFileWarning }

type memoryKeyProvider struct {
	mu  sync.Mutex
	key []byte
}

func newMemoryKeyProvider() *memoryKeyProvider { return &memoryKeyProvider{} }

func (m *memoryKeyProvider) Get() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.key) == 0 {
		return nil, errKeyNotFound
	}
	return append([]byte(nil), m.key...), nil
}

func (m *memoryKeyProvider) Set(key []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkKeyLen(key); err != nil {
		return err
	}
	m.key = append([]byte(nil), key...)
	return nil
}

func (m *memoryKeyProvider) Delete() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	zeroBytes(m.key)
	m.key = nil
	return nil
}

func (m *memoryKeyProvider) Mode() string    { return "keyring" }
func (m *memoryKeyProvider) Warning() string { return "" }

func checkKeyLen(key []byte) error {
	if len(key) != masterKeySize {
		return fmt.Errorf("invalid key length %d, want %d", len(key), masterKeySize)
	}
	return nil
}

func generateRandomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return nil, fmt.Errorf("generate random bytes: %w", err)
	}
	return b, nil
}

func encodeKey(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

func decodeKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("decode master key: %w", err)
	}
	if err := checkKeyLen(b); err != nil {
		return nil, err
	}
	return b, nil
}
