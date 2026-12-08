package ospath

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNorm(t *testing.T) {
	if got := Norm(`C:\a\b`, false); got != "C:/a/b" {
		t.Fatalf("posix style: %q", got)
	}
	if got := Norm("C:/a/b", true); got != filepath.FromSlash("C:/a/b") {
		t.Fatalf("windows style: %q", got)
	}
}

func TestExpandTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	want := filepath.ToSlash(home) + "/Documents/x"
	if got := Expand("~/Documents/x", false); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// 相对路径基于用户主目录展开，与 grit 原有语义一致。
func TestExpandRelative(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	want := filepath.ToSlash(home) + "/Documents/backup"
	if got := Expand("Documents/backup", false); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestExpandEmpty(t *testing.T) {
	if got := Expand("", false); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestJoin(t *testing.T) {
	if got := Join("C:/base", "a/b", false); got != "C:/base/a/b" {
		t.Fatalf("got %q", got)
	}
	// ../ 必须被清理掉，氧化物路径常写成 ../notes/xxx。
	if got := Join("C:/base/backup", "../notes/x", false); got != "C:/base/notes/x" {
		t.Fatalf("dotdot: %q", got)
	}
	if got := Join("", "a", false); got != "" {
		t.Fatalf("empty base: %q", got)
	}
}

func TestJoinWindowsStyle(t *testing.T) {
	got := Join("C:/base", "a/b", true)
	if got != filepath.FromSlash("C:/base/a/b") {
		t.Fatalf("got %q", got)
	}
}

func TestWithin(t *testing.T) {
	base := filepath.Join("a", "b")
	if !Within(base, filepath.Join(base, "c")) {
		t.Fatal("child should be within base")
	}
	if Within(base, filepath.Join("a", "b2")) {
		t.Fatal("sibling must not count as within")
	}
	if Within(base, filepath.Join(base, "..", "..", "etc")) {
		t.Fatal("escape must not count as within")
	}
}

// M4: Windows 文件系统大小写不敏感，Within 必须折叠大小写，
// 否则 C:\Users\Foo\Code 与 c:\users\foo\Code\Cache 会被误判为不相关。
func TestWithinCaseInsensitiveOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitivity is a Windows host concern")
	}
	base := `C:\Users\Foo\Code`
	target := `c:\users\foo\Code\Cache\x`
	if !Within(base, target) {
		t.Fatalf("Within(%q, %q) = false, want true", base, target)
	}
}
