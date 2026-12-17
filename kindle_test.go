package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func kindle(t *testing.T, root string, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "documents"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, clipping)
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestVolumes(t *testing.T) {
	base := t.TempDir()
	scan := func() []string {
		return linuxVolumes(filepath.Join(base, "run", "media"), filepath.Join(base, "media"), filepath.Join(base, "mnt"), "leitor")
	}
	for _, sub := range []string{"run/media/leitor/Livros de verão", "media/leitor/Anotações", "media/USB", "mnt", "mnt/Meus livros"} {
		root := filepath.Join(base, sub)
		file := kindle(t, root, "abc")
		found, _, err := locate("", scan)
		if err != nil || found != root {
			t.Fatalf("%s: %s %v", sub, found, err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if _, _, err = locate("", scan); !errors.Is(err, errMissing) {
			t.Fatal(err)
		}
	}
}

func TestLimitedAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	root := t.TempDir()
	name := kindle(t, root, "abc")
	if err := os.Chmod(name, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		_, info, _ := locate(root, nil)
		if _, err := readStable(t.Context(), root, info, time.Millisecond); err != errRead {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(name, filepath.Join(root, "outro")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "outro"), name); err != nil {
		t.Fatal(err)
	}
	if _, _, err := locate(root, nil); err != errRead {
		t.Fatal(err)
	}
}

func TestAmbiguous(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	kindle(t, a, "a")
	kindle(t, b, "b")
	scan := func() []string { return []string{a, b} }
	if _, _, err := locate("", scan); err != errMultiple {
		t.Fatal(err)
	}
	if found, _, err := locate(b, nil); err != nil || found != b {
		t.Fatal(err)
	}
}

func TestLinksAndSize(t *testing.T) {
	root := t.TempDir()
	file := kindle(t, root, "abc")
	if err := os.Truncate(file, 10000001); err != nil {
		t.Fatal(err)
	}
	_, info, err := locate(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readStable(t.Context(), root, info, time.Millisecond); err != rejected("file_too_large") {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		other := t.TempDir()
		if err = os.Symlink(filepath.Join(root, "documents"), filepath.Join(other, "documents")); err != nil {
			t.Fatal(err)
		}
		if _, _, err = locate(other, nil); err != errRead {
			t.Fatal(err)
		}
	}
}
