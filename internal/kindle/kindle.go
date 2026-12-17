// Package kindle finds a Kindle mounted as a drive and reads its highlights
// file. It never follows links on the drive and only hands out the file once
// its size and modification time stop changing.
package kindle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/IvanCCO/k2n-sync/internal/wait"
)

// ClippingsPath is the highlights file, relative to the drive root.
const ClippingsPath = "documents/My Clippings.txt"

// MaxBytes is the largest highlights file that is read.
const MaxBytes = 10000000

var (
	ErrMissing  = errors.New("connect your Kindle over USB")
	ErrRead     = errors.New("cannot read the highlights file")
	ErrWriting  = errors.New("waiting for the Kindle to finish writing")
	ErrMultiple = errors.New("more than one Kindle found, choose the folder of one of them")
	// ErrTooLarge is final for this file: wait until it changes.
	ErrTooLarge = errors.New("file rejected (file_too_large)")
)

// Volumes lists the folders where a Kindle may be mounted on this system.
func Volumes() []string {
	switch runtime.GOOS {
	case "windows":
		var roots []string
		for drive := 'A'; drive <= 'Z'; drive++ {
			roots = append(roots, string(drive)+":\\")
		}
		return roots
	case "darwin":
		return children("/Volumes")
	default:
		return linuxVolumes("/run/media", "/media", "/mnt", os.Getenv("USER"))
	}
}

func children(dir string) []string {
	var paths []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths
}

func linuxVolumes(run, media, mnt, user string) []string {
	roots := []string{media, mnt}
	if user != "" && filepath.Base(user) == user && user != ".." && user != "." {
		for _, base := range []string{run, media} {
			roots = append(roots, children(filepath.Join(base, user))...)
		}
	}
	for _, base := range []string{media, mnt} {
		roots = append(roots, children(base)...)
	}
	return roots
}

// inspect never follows links on the drive and never accepts pipes or
// devices as the file.
func inspect(root string) (os.FileInfo, error) {
	for _, path := range []string{root, filepath.Join(root, "documents")} {
		d, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !d.IsDir() {
			return nil, ErrRead
		}
	}
	f, err := os.Lstat(filepath.Join(root, ClippingsPath))
	if err == nil && !f.Mode().IsRegular() {
		return nil, ErrRead
	}
	return f, err
}

// Locate returns the drive root that holds the highlights file. A non-empty
// folder is the only candidate; otherwise scan lists the candidates.
func Locate(folder string, scan func() []string) (string, os.FileInfo, error) {
	roots := []string{folder}
	if folder == "" {
		roots = scan()
	}
	var found string
	var info os.FileInfo
	failure := ErrMissing
	for _, root := range roots {
		f, err := inspect(root)
		if err != nil {
			if errors.Is(err, ErrRead) || errors.Is(err, os.ErrPermission) {
				failure = ErrRead
			}
			continue
		}
		if found != "" && !os.SameFile(info, f) {
			return "", nil, ErrMultiple
		}
		found, info = root, f
	}
	if found == "" {
		return "", nil, failure
	}
	return found, info, nil
}

// Same reports whether b is the same file as a, with the same size and
// modification time.
func Same(a, b os.FileInfo) bool {
	return b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// Source is an open, hashed highlights file.
type Source struct {
	file   *os.File
	root   string
	info   os.FileInfo
	digest string
}

// ReadAt reads from the open file.
func (s *Source) ReadAt(p []byte, off int64) (int, error) { return s.file.ReadAt(p, off) }

// Close closes the file.
func (s *Source) Close() error { return s.file.Close() }

// Size is the size that was hashed.
func (s *Source) Size() int64 { return s.info.Size() }

// Digest is the hex SHA-256 of the file.
func (s *Source) Digest() string { return s.digest }

// Info is the file metadata that was hashed.
func (s *Source) Info() os.FileInfo { return s.info }

// Check returns ErrWriting if the file changed since it was hashed.
func (s *Source) Check() error {
	if !s.stable() {
		return ErrWriting
	}
	return nil
}

func (s *Source) stable() bool {
	info, _ := inspect(s.root)
	return Same(s.info, info)
}

// ReadStable waits until the file found at root stops changing, then opens
// and hashes it. info is the metadata seen by Locate.
func ReadStable(ctx context.Context, root string, info os.FileInfo, delay time.Duration) (*Source, error) {
	for range 10 {
		if err := wait.Sleep(ctx, delay); err != nil {
			return nil, err
		}
		next, err := inspect(root)
		if err != nil {
			return nil, ErrMissing
		}
		if next.Size() > MaxBytes {
			return nil, ErrTooLarge
		}
		if !Same(info, next) || next.Size() == 0 {
			info = next
			continue
		}
		dir, err := os.OpenRoot(root)
		if err != nil {
			return nil, ErrRead
		}
		f, err := dir.Open(ClippingsPath)
		dir.Close()
		if err != nil {
			return nil, ErrRead
		}
		opened, err := f.Stat()
		if err != nil || !Same(info, opened) {
			f.Close()
			return nil, ErrWriting
		}
		h := sha256.New()
		_, err = io.CopyN(h, f, info.Size())
		s := &Source{f, root, info, hex.EncodeToString(h.Sum(nil))}
		if err != nil || !s.stable() {
			f.Close()
			return nil, ErrWriting
		}
		return s, nil
	}
	return nil, ErrWriting
}
