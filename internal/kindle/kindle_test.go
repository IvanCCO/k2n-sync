package kindle

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeClippings(t *testing.T, root string, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "documents"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, ClippingsPath)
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
		file := writeClippings(t, root, "abc")
		found, _, err := Locate("", scan)
		if err != nil || found != root {
			t.Fatalf("%s: %s %v", sub, found, err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if _, _, err = Locate("", scan); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
	}
}

func TestLimitedAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	root := t.TempDir()
	name := writeClippings(t, root, "abc")
	if err := os.Chmod(name, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		_, info, _ := Locate(root, nil)
		if _, err := ReadStable(t.Context(), root, info, time.Millisecond); !errors.Is(err, ErrRead) {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(name, filepath.Join(root, "outro")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "outro"), name); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Locate(root, nil); !errors.Is(err, ErrRead) {
		t.Fatal(err)
	}
}

func TestAmbiguous(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeClippings(t, a, "a")
	writeClippings(t, b, "b")
	scan := func() []string { return []string{a, b} }
	if _, _, err := Locate("", scan); !errors.Is(err, ErrMultiple) {
		t.Fatal(err)
	}
	if found, _, err := Locate(b, nil); err != nil || found != b {
		t.Fatal(err)
	}
}

func TestLinksAndSize(t *testing.T) {
	root := t.TempDir()
	file := writeClippings(t, root, "abc")
	if err := os.Truncate(file, 10000001); err != nil {
		t.Fatal(err)
	}
	_, info, err := Locate(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadStable(t.Context(), root, info, time.Millisecond); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		other := t.TempDir()
		if err = os.Symlink(filepath.Join(root, "documents"), filepath.Join(other, "documents")); err != nil {
			t.Fatal(err)
		}
		if _, _, err = Locate(other, nil); !errors.Is(err, ErrRead) {
			t.Fatal(err)
		}
	}
}

func TestChangesDuringRead(t *testing.T) {
	root := t.TempDir()
	writeClippings(t, root, "parcial")
	_, before, err := Locate(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeClippings(t, root, "arquivo completo")
	start := time.Now()
	s, err := ReadStable(t.Context(), root, before, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if time.Since(start) < 40*time.Millisecond || s.Size() != 16 {
		t.Fatal("stabilization ignored")
	}
	writeClippings(t, root, "outra escrita")
	if s.stable() {
		t.Fatal("change ignored")
	}
}
