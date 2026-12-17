// Package state keeps the chosen folder, the last uploaded SHA-256 and the
// device link in a private file, one per server origin. The device token goes
// to the system keychain unless the user opted into keeping it in the file.
package state

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/deviceapi"
	"github.com/IvanCCO/k2n-sync/internal/keychain"
)

var (
	ErrVault  = errors.New("system keychain unavailable, enable it or run k2n-sync pair --file-token to keep the token in a private file")
	ErrConfig = errors.New("cannot access the private configuration")
)

// Settings is what the state file holds.
type Settings struct {
	Folder    string `json:"folder,omitempty"`
	Digest    string `json:"sha256,omitempty"`
	Paired    bool   `json:"paired"`
	FileToken string `json:"token,omitempty"`
	// ImportID is the server's import of Digest.
	ImportID string `json:"importId,omitempty"`
	// Delivered is the SHA-256 whose delivery to Notion finished.
	Delivered string `json:"delivered,omitempty"`
	// Autostart records that start at login was set up once, so a later
	// "off" from the user stays off.
	Autostart bool `json:"autostart,omitempty"`
}

// Store is the state for one server origin.
type Store struct {
	dir, key string
	Settings
}

// Load reads the state for site from dir. A missing file is an empty state.
func Load(dir, site string) (*Store, error) {
	s := &Store{dir: dir, key: fmt.Sprintf("k2n-sync-%x", sha256.Sum256([]byte(site)))}
	file := s.Path()
	info, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil || !info.Mode().IsRegular() || !private(info) || info.Size() > 65536 {
		return nil, ErrConfig
	}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &s.Settings) != nil {
		return nil, ErrConfig
	}
	return s, nil
}

// Dir is the folder that holds the state file.
func (s *Store) Dir() string { return s.dir }

// Path is the state file.
func (s *Store) Path() string { return filepath.Join(s.dir, s.key+".json") }

// Save publishes folder, credential and receipt together, without truncating
// the previous state.
func (s *Store) Save(next Settings) error {
	if os.MkdirAll(s.dir, 0700) != nil {
		return ErrConfig
	}
	f, err := os.CreateTemp(s.dir, ".state-*")
	if err != nil {
		return ErrConfig
	}
	defer os.Remove(f.Name())
	if !secure(f.Name()) || json.NewEncoder(f).Encode(next) != nil || f.Sync() != nil {
		f.Close()
		return ErrConfig
	}
	if f.Close() != nil || os.Rename(f.Name(), s.Path()) != nil {
		return ErrConfig
	}
	s.Settings = next
	return nil
}

// Revoke forgets the token and the receipt, keeping the chosen folder and
// the start-at-login choice.
func (s *Store) Revoke(ctx context.Context) error {
	if s.FileToken == "" {
		keychain.Delete(ctx, s.key)
	}
	return s.Save(Settings{Folder: s.Folder, Autostart: s.Autostart})
}

// Token returns the device token, from the file or the keychain.
func (s *Store) Token(ctx context.Context) (string, error) {
	if !s.Paired {
		return "", deviceapi.ErrAuth
	}
	token := s.FileToken
	if token == "" {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		token = keychain.Read(ctx, s.key)
	}
	if !deviceapi.ValidToken(token) {
		return "", ErrVault
	}
	return token, nil
}

// Authorize stores a new device token, in the keychain or, if file is set,
// in the state file.
func (s *Store) Authorize(ctx context.Context, token string, file bool) error {
	if !deviceapi.ValidToken(token) {
		return deviceapi.ErrResponse
	}
	next := Settings{Folder: s.Folder, Paired: true, Autostart: s.Autostart}
	if file {
		next.FileToken = token
	} else {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if !keychain.Write(ctx, s.key, token) {
			return ErrVault
		}
	}
	return s.Save(next)
}
