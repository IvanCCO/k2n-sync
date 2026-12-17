package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var (
	errVault  = errors.New("system keychain unavailable, enable it or run k2n-sync pair --file-token to keep the token in a private file")
	errConfig = errors.New("cannot access the private configuration")
)

type settings struct {
	Folder    string `json:"folder,omitempty"`
	Digest    string `json:"sha256,omitempty"`
	Paired    bool   `json:"paired"`
	FileToken string `json:"token,omitempty"`
}

type store struct {
	dir, key string
	settings
}

func load(dir, site string) (*store, error) {
	s := &store{dir: dir, key: fmt.Sprintf("k2n-sync-%x", sha256.Sum256([]byte(site)))}
	file := s.path()
	info, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil || !info.Mode().IsRegular() || !private(info) || info.Size() > 65536 {
		return nil, errConfig
	}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &s.settings) != nil {
		return nil, errConfig
	}
	return s, nil
}

func (s *store) path() string { return filepath.Join(s.dir, s.key+".json") }

// Publishes folder, credential and receipt together without truncating the previous state.
func (s *store) save(next settings) error {
	if os.MkdirAll(s.dir, 0700) != nil {
		return errConfig
	}
	f, err := os.CreateTemp(s.dir, ".state-*")
	if err != nil {
		return errConfig
	}
	defer os.Remove(f.Name())
	if !secure(f.Name()) || json.NewEncoder(f).Encode(next) != nil || f.Sync() != nil {
		f.Close()
		return errConfig
	}
	if f.Close() != nil || os.Rename(f.Name(), s.path()) != nil {
		return errConfig
	}
	s.settings = next
	return nil
}

var validToken = regexp.MustCompile(`^k2n_dev_[A-Za-z0-9_-]{43}$`).MatchString

func (s *store) revoke(ctx context.Context) error {
	if s.FileToken == "" {
		removeCredential(ctx, s.key)
	}
	return s.save(settings{Folder: s.Folder})
}

func (s *store) token(ctx context.Context) (string, error) {
	if !s.Paired {
		return "", errAuth
	}
	token := s.FileToken
	if token == "" {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		token = credential(ctx, s.key, "")
	}
	if !validToken(token) {
		return "", errVault
	}
	return token, nil
}

func (s *store) authorize(ctx context.Context, token string, file bool) error {
	if !validToken(token) {
		return errResponse
	}
	next := settings{Folder: s.Folder, Paired: true}
	if file {
		next.FileToken = token
	} else {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if credential(ctx, s.key, token) != token {
			return errVault
		}
	}
	return s.save(next)
}
