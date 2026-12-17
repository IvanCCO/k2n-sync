package main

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
)

const clipping = "documents/My Clippings.txt"

var (
	errMissing  = errors.New("connect your Kindle over USB")
	errRead     = errors.New("cannot read the highlights file")
	errWriting  = errors.New("waiting for the Kindle to finish writing")
	errMultiple = errors.New("more than one Kindle found, choose the folder of one of them")
)

func volumes() []string {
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

// Never follow links on the drive, and never accept pipes or devices as the file.
func inspect(root string) (os.FileInfo, error) {
	for _, path := range []string{root, filepath.Join(root, "documents")} {
		d, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !d.IsDir() {
			return nil, errRead
		}
	}
	f, err := os.Lstat(filepath.Join(root, clipping))
	if err == nil && !f.Mode().IsRegular() {
		return nil, errRead
	}
	return f, err
}

func locate(folder string, scan func() []string) (string, os.FileInfo, error) {
	roots := []string{folder}
	if folder == "" {
		roots = scan()
	}
	var found string
	var info os.FileInfo
	failure := errMissing
	for _, root := range roots {
		f, err := inspect(root)
		if err != nil {
			if errors.Is(err, errRead) || errors.Is(err, os.ErrPermission) {
				failure = errRead
			}
			continue
		}
		if found != "" && !os.SameFile(info, f) {
			return "", nil, errMultiple
		}
		found, info = root, f
	}
	if found == "" {
		return "", nil, failure
	}
	return found, info, nil
}

func same(a, b os.FileInfo) bool {
	return b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type source struct {
	*os.File
	root   string
	info   os.FileInfo
	digest string
}

func (s *source) stable() bool {
	info, _ := inspect(s.root)
	return same(s.info, info)
}

func readStable(ctx context.Context, root string, info os.FileInfo, delay time.Duration) (*source, error) {
	for attempt := 0; attempt < 10; attempt++ {
		if err := sleep(ctx, delay); err != nil {
			return nil, err
		}
		next, err := inspect(root)
		if err != nil {
			return nil, errMissing
		}
		if next.Size() > 10000000 {
			return nil, rejected("file_too_large")
		}
		if !same(info, next) || next.Size() == 0 {
			info = next
			continue
		}
		dir, err := os.OpenRoot(root)
		if err != nil {
			return nil, errRead
		}
		f, err := dir.Open(clipping)
		dir.Close()
		if err != nil {
			return nil, errRead
		}
		opened, err := f.Stat()
		if err != nil || !same(info, opened) {
			f.Close()
			return nil, errWriting
		}
		h := sha256.New()
		_, err = io.CopyN(h, f, info.Size())
		s := &source{f, root, info, hex.EncodeToString(h.Sum(nil))}
		if err != nil || !s.stable() {
			f.Close()
			return nil, errWriting
		}
		return s, nil
	}
	return nil, errWriting
}
