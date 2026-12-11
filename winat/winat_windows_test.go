// Copyright (c) 2026 The SLUG developers. ISC license.

//go:build windows

package winat

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) (*os.File, string) {
	t.Helper()
	dir := t.TempDir()
	root, parts, ok := Split(dir)
	if !ok {
		t.Fatalf("split %q", dir)
	}
	d, e := OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range parts {
		next, e := OpenDir(d, p)
		d.Close()
		if e != nil {
			t.Fatalf("%s: %v", p, e)
		}
		d = next
	}
	t.Cleanup(func() { d.Close() })
	return d, dir
}

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		in, root string
		n        int
		ok       bool
	}{{`C:\a\b`, `C:\`, 2, true}, {`C:\`, `C:\`, 0, true}, {`\\srv\share\x`, `\\srv\share\`, 1, true}, {`C:a`, "", 0, false}, {`\a`, "", 0, false}, {`a\b`, "", 0, false}} {
		root, parts, ok := Split(c.in)
		if ok != c.ok || root != c.root || len(parts) != c.n {
			t.Fatalf("%q: %q %q %v", c.in, root, parts, ok)
		}
	}
}

// The relative calls behave like their unix counterparts: exclusive create,
// stable identity, link never replacing, rename replacing an open file,
// remove of an open file, private DACLs, the lock, and no link following.
func TestRelativeCalls(t *testing.T) {
	d, path := openTemp(t)
	if !OwnerOnly(d) {
		t.Log("temp directory is not owner-only (inherited ACL); created entries must still be")
	}
	f, e := OpenFile(d, "a", CreateExclusive)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := OpenFile(d, "a", CreateExclusive); !os.IsExist(e) {
		t.Fatalf("second exclusive create: %v", e)
	}
	before, _ := Stat(f)
	if _, e = f.Write([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	if e = f.Sync(); e != nil {
		t.Fatal(e)
	}
	written, _ := Stat(f)
	if !written.Regular() || written.Size != 5 || written.Index != before.Index || written.LastWrite != before.LastWrite || written.Links != 1 {
		t.Fatalf("stamp %+v -> %+v", before, written)
	}
	if !OwnerOnly(f) {
		t.Fatal("created file is not owner-only")
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	closed, e := Lstat(d, "a")
	if e != nil || closed != written {
		t.Fatalf("stamp moved at close: %+v %+v %v", written, closed, e)
	}
	if _, ok, e := LstatOwnerOnly(d, "a"); e != nil || !ok {
		t.Fatalf("owner only %v %v", ok, e)
	}
	if e = Link(d, "a", "b"); e != nil {
		t.Fatal(e)
	}
	if e = Link(d, "a", "b"); !os.IsExist(e) {
		t.Fatalf("link replaced: %v", e)
	}
	if l, _ := Lstat(d, "b"); l.Index != closed.Index || l.Links != 2 {
		t.Fatalf("link %+v", l)
	}
	if e = Remove(d, "b"); e != nil {
		t.Fatal(e)
	}
	if _, e = Lstat(d, "b"); !os.IsNotExist(e) {
		t.Fatalf("removed name: %v", e)
	}
	// Rename over a target that is still open (the journal keeps its state
	// file open while it publishes the next one).
	held, e := OpenFile(d, "a", Read)
	if e != nil {
		t.Fatal(e)
	}
	n, _ := OpenFile(d, "next", CreateExclusive)
	n.Write([]byte("next"))
	n.Close()
	if e = Rename(d, "next", "a"); e != nil {
		t.Fatalf("rename over open file: %v", e)
	}
	got, _ := os.ReadFile(filepath.Join(path, "a"))
	if string(got) != "next" {
		t.Fatalf("renamed content %q", got)
	}
	if e = Remove(d, "a"); e != nil {
		t.Fatalf("remove open file: %v", e)
	}
	held.Close()
	if e = Mkdir(d, "sub"); e != nil {
		t.Fatal(e)
	}
	sub, e := OpenDir(d, "sub")
	if e != nil || !OwnerOnly(sub) || SyncDir(sub) != nil {
		t.Fatalf("private directory: %v", e)
	}
	sub.Close()
	if e = Remove(d, "sub"); e == nil {
		t.Fatal("removed a directory")
	}
	if _, e = OpenDir(d, "missing"); !os.IsNotExist(e) {
		t.Fatalf("missing dir %v", e)
	}
	for _, bad := range []string{"", ".", "..", `x\y`, "x/y", "x:stream"} {
		if _, e = OpenFile(d, bad, Read); !errors.Is(e, ErrName) {
			t.Fatalf("name %q: %v", bad, e)
		}
	}
	lf, _ := OpenFile(d, "LOCK", OpenOrCreate)
	if e = Lock(lf); e != nil {
		t.Fatal(e)
	}
	lf2, e := OpenFile(d, "LOCK", OpenOrCreate)
	if e != nil {
		t.Fatal(e)
	}
	if Lock(lf2) == nil {
		t.Fatal("second lock")
	}
	lf.Close()
	if e = Lock(lf2); e != nil {
		t.Fatalf("lock after release: %v", e)
	}
	lf2.Close()
	if fi, e := os.Open(filepath.Join(path, "LOCK")); e == nil {
		if SyncDir(fi) == nil {
			t.Fatal("a file passed as a directory")
		}
		fi.Close()
	}
}

// Symbolic links are never followed (needs the symlink privilege, which the
// Windows runner's administrator has; skipped elsewhere).
func TestNoFollow(t *testing.T) {
	d, path := openTemp(t)
	if e := os.WriteFile(filepath.Join(path, "target"), []byte("x"), 0o600); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(filepath.Join(path, "dir"), 0o700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(filepath.Join(path, "target"), filepath.Join(path, "flink")); e != nil {
		t.Skipf("no symlink privilege: %v", e)
	}
	if e := os.Symlink(filepath.Join(path, "dir"), filepath.Join(path, "dlink")); e != nil {
		t.Fatal(e)
	}
	if _, e := OpenFile(d, "flink", Read); !errors.Is(e, ErrReparse) {
		t.Fatalf("file link followed: %v", e)
	}
	if _, e := OpenDir(d, "dlink"); !errors.Is(e, ErrReparse) {
		t.Fatalf("directory link followed: %v", e)
	}
	l, e := Lstat(d, "flink")
	if e != nil || !l.Surrogate() || l.Regular() || l.Dir() {
		t.Fatalf("lstat link %+v %v", l, e)
	}
	if _, e := OpenFile(d, "flink", CreateExclusive); !os.IsExist(e) {
		t.Fatalf("create over link %v", e)
	}
}
