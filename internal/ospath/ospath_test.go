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
	// Windows 风格由目标 shell 决定，与宿主无关：Linux CI 上也要产出反斜杠。
	if got := Norm("C:/a/b", true); got != `C:\a\b` {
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
func TestToSlash(t *testing.T) {
	if got := ToSlash(`D:\a\b`); got != "D:/a/b" {
		t.Fatalf("got %q", got)
	}
	if got := ToSlash("a/b"); got != "a/b" {
		t.Fatalf("got %q", got)
	}
}

func TestValidEnvName(t *testing.T) {
	// 含 shell 元字符的名字必须在生成代码前拒绝（原 main.validEnvKey 用例并入）。
	ok := []string{"PATH", "GRIT_SHELL", "_x", "a1_B2"}
	for _, s := range ok {
		if !ValidEnvName(s) {
			t.Fatalf("%q should be valid", s)
		}
	}
	bad := []string{"", "1ABC", "A=1;echo pwned", "A-B", "A B", "A.B", "A[0]", "ß"}
	for _, s := range bad {
		if ValidEnvName(s) {
			t.Fatalf("%q should be invalid", s)
		}
	}
}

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
	// 同样与宿主无关：期望字面反斜杠，而不是 filepath.FromSlash 的宿主结果。
	got := Join("C:/base", "a/b", true)
	if got != `C:\base\a\b` {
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

// {conf} 必须换成配置根：registry 里的 ox 元素（custom.toml 自己）只能这样表达。
func TestConfRootToken(t *testing.T) {
	got := Conf("{conf}/custom.toml", "/etc/grit", false)
	if got != "/etc/grit/custom.toml" {
		t.Fatalf("got %q", got)
	}
	// 根目录未知时整条路径作废，不能生成 "/custom.toml" 这种指向根的路径。
	if got := Conf("{conf}/custom.toml", "", false); got != "" {
		t.Fatalf("empty root must void the path, got %q", got)
	}
}

// ${VAR} 用于 %LOCALAPPDATA% 这类系统位置。未设置时宁可少一个 element，
// 也不能写出 "/Packages/Microsoft.…/settings.json" 这种看起来合法的半截路径。
func TestConfEnvToken(t *testing.T) {
	t.Setenv("GRIT_TEST_LOCAL", filepath.Join(string(filepath.Separator), "tmp", "appdata"))
	got := Conf("${GRIT_TEST_LOCAL}/zoxide/db.zo", "", false)
	if got != "/tmp/appdata/zoxide/db.zo" {
		t.Fatalf("got %q", got)
	}

	t.Setenv("GRIT_TEST_MISSING", "")
	if got := Conf("${GRIT_TEST_MISSING}/x", "", false); got != "" {
		t.Fatalf("unset variable must void the path, got %q", got)
	}
	// 花括号不闭合 / 变量名非法同样作废，而不是把 "${" 留在路径里。
	if got := Conf("${BROKEN/x", "", false); got != "" {
		t.Fatalf("unterminated token must void the path, got %q", got)
	}
	if got := Conf("${A;rm -rf}/x", "", false); got != "" {
		t.Fatalf("illegal variable name must void the path, got %q", got)
	}
}

func TestConfPlainPathsUnaffected(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got := Conf("~/x", "/ignored", false); got != filepath.ToSlash(home)+"/x" {
		t.Fatalf("got %q", got)
	}
	if got := Conf("", "/ignored", false); got != "" {
		t.Fatalf("got %q", got)
	}
}
