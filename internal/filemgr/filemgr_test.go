package filemgr

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ivaquero/grit/internal/ospath"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeDefaults 模拟二进制内嵌的默认模板。
func fakeDefaults() fstest.MapFS {
	return fstest.MapFS{
		"defaults/cfg": &fstest.MapFile{Data: []byte("defaults")},
	}
}

// newFileSet 造一个隔离的四张表：home/cfg 是"真实配置"，defaults/cfg 是"默认模板"。
func newFileSet(t *testing.T) Set {
	t.Helper()
	root := t.TempDir()
	s := Set{
		Element:  map[string]string{"cfg": filepath.Join(root, "home", "cfg")},
		Oxide:    map[string]string{"bkcfg": "shell/cfg"},
		Oxygen:   map[string]string{"grcfg": "defaults/cfg"},
		Backup:   filepath.Join(root, "backup"),
		Defaults: fakeDefaults(),
	}
	for _, d := range []string{filepath.Dir(s.Element["cfg"]), s.Backup} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func backupPath(s Set) string {
	return ospath.Join(s.Backup, "shell/cfg", s.IsWin)
}

func runFile(t *testing.T, s Set, a Action, keys ...string) error {
	t.Helper()
	return Run(s, a, keys, Options{Out: io.Discard})
}

func TestBackup(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, s.Element["cfg"], "live-config")

	if err := runFile(t, s, Backup, "cfg"); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if got := readFile(t, backupPath(s)); got != "live-config" {
		t.Fatalf("backup content = %q", got)
	}
}

// oxides 里的 ../ 不能把备份目标写出备份根。
func TestBackupRejectsTraversal(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, s.Element["cfg"], "live")
	s.Oxide["bkcfg"] = "../escape"

	if err := runFile(t, s, Backup, "cfg"); err == nil {
		t.Fatal("expected a traversal out of the backup root to be rejected")
	}
}

func TestRestore(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, backupPath(s), "from-backup")
	writeFile(t, s.Element["cfg"], "stale")

	if err := runFile(t, s, Restore, "cfg"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := readFile(t, s.Element["cfg"]); got != "from-backup" {
		t.Fatalf("restored content = %q", got)
	}
}

func TestCatalyze(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, s.Element["cfg"], "stale")

	if err := runFile(t, s, Catalyze, "cfg"); err != nil {
		t.Fatalf("catalyze: %v", err)
	}
	if got := readFile(t, s.Element["cfg"]); got != "defaults" {
		t.Fatalf("catalyzed content = %q", got)
	}
}

func TestPropagate(t *testing.T) {
	s := newFileSet(t)

	if err := runFile(t, s, Propagate, "cfg"); err != nil {
		t.Fatalf("propagate: %v", err)
	}
	if got := readFile(t, backupPath(s)); got != "defaults" {
		t.Fatalf("propagated content = %q", got)
	}
}

// 内嵌模板写出去之后必须可编辑：embed.FS 报的权限是只读。
func TestCatalyzeProducesWritableFile(t *testing.T) {
	s := newFileSet(t)
	if err := runFile(t, s, Catalyze, "cfg"); err != nil {
		t.Fatalf("catalyze: %v", err)
	}
	f, err := os.OpenFile(s.Element["cfg"], os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatalf("result is not writable: %v", err)
	}
	f.Close()
}

// 目录的目标位置必须先清空，否则旧文件会残留。
func TestDirectoryCopyClearsDestination(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, filepath.Join(s.Element["cfg"], "keep.txt"), "new")

	dir := backupPath(s)
	writeFile(t, filepath.Join(dir, "stale.txt"), "old")

	if err := runFile(t, s, Backup, "cfg"); err != nil {
		t.Fatalf("backup dir: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "keep.txt")); got != "new" {
		t.Fatalf("copied content = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("stale file survived the directory copy")
	}
}

// 成功替换后不应残留 .grit-tmp / .grit-old 脚手架目录。
func TestPlaceDirLeavesNoScratch(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	writeFile(t, filepath.Join(src, "new.txt"), "new")
	writeFile(t, filepath.Join(dst, "stale.txt"), "old")

	if err := placeDir(src, dst); err != nil {
		t.Fatalf("placeDir: %v", err)
	}
	if got := readFile(t, filepath.Join(dst, "new.txt")); got != "new" {
		t.Fatalf("new content missing: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("old content survived the swap")
	}
	for _, scratch := range []string{dst + ".grit-tmp", dst + ".grit-old"} {
		if _, err := os.Stat(scratch); !os.IsNotExist(err) {
			t.Fatalf("scratch dir left behind: %s", scratch)
		}
	}
}

// 拷贝中途失败时，旧目标必须原样保留，且不留临时目录。
func TestPlaceDirKeepsOldOnFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "target")
	writeFile(t, filepath.Join(dst, "keep.txt"), "old")

	if err := placeDir(filepath.Join(dir, "nope-src"), dst); err == nil {
		t.Fatal("expected the copy to fail for a missing source")
	}
	if got := readFile(t, filepath.Join(dst, "keep.txt")); got != "old" {
		t.Fatalf("old destination was not preserved: %q", got)
	}
	if _, err := os.Stat(dst + ".grit-tmp"); !os.IsNotExist(err) {
		t.Fatal("stale .grit-tmp left behind after failure")
	}
}

// 单个 key 失败不能中断其余 key。
func TestFailureIsIsolated(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, s.Element["cfg"], "ok")
	s.Element["broken"] = filepath.Join(t.TempDir(), "does-not-exist")
	s.Oxide["bkbroken"] = "shell/broken"

	err := runFile(t, s, Backup, "broken", "cfg")
	if err == nil {
		t.Fatal("expected an error for the broken key")
	}
	if got := readFile(t, backupPath(s)); got != "ok" {
		t.Fatalf("second key was not processed: %q", got)
	}
}

// 未配置的 key 只跳过，不算失败。
func TestMissingEntryIsSkip(t *testing.T) {
	s := newFileSet(t)
	if err := runFile(t, s, Backup, "nope"); err != nil {
		t.Fatalf("missing entry should not fail: %v", err)
	}
}

// 绝不能把整个主目录当作目标做 RemoveAll。
func TestGuardRejectsHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	s := Set{
		Element:  map[string]string{"cfg": home},
		Oxide:    map[string]string{"bkcfg": "x"},
		Oxygen:   map[string]string{"grcfg": "defaults/cfg"},
		Backup:   t.TempDir(),
		Defaults: fakeDefaults(),
	}
	if err := runFile(t, s, Catalyze, "cfg"); err == nil {
		t.Fatal("expected guard to reject the home directory as a destination")
	}
}

// 目录动作先 RemoveAll(dst) 再 copyDir(src,dst)：dst 是 src 的祖先会连带删源，
// src 是 dst 的祖先会让 copyDir 自我递归。两个方向的嵌套都要拒，
// 同时不能把普通兄弟路径误判为嵌套。
func TestGuardRejectsNesting(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "outer")
	child := filepath.Join(parent, "inner")

	if err := guard(child, parent); err == nil || !strings.Contains(err.Error(), "nest") {
		t.Fatalf("dst as ancestor of src must be rejected, got %v", err)
	}
	if err := guard(parent, child); err == nil || !strings.Contains(err.Error(), "nest") {
		t.Fatalf("src as ancestor of dst must be rejected, got %v", err)
	}

	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	if err := guard(a, b); err != nil {
		t.Fatalf("sibling paths must not trip the nesting guard: %v", err)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	s := newFileSet(t)
	writeFile(t, s.Element["cfg"], "live")

	if err := Run(s, Backup, []string{"cfg"}, Options{DryRun: true, Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backupPath(s)); !os.IsNotExist(err) {
		t.Fatal("dry run created a file")
	}
}

func TestUnknownAction(t *testing.T) {
	if Valid("frobnicate") {
		t.Fatal("unknown action accepted")
	}
	for _, a := range []Action{Backup, Restore, Catalyze, Propagate} {
		if !Valid(a) {
			t.Fatalf("%s should be valid", a)
		}
	}
}

// 内嵌模板缺失时要报错，而不是静默成功。
func TestCatalyzeMissingTemplate(t *testing.T) {
	s := newFileSet(t)
	s.Defaults = nil
	if err := runFile(t, s, Catalyze, "cfg"); err == nil {
		t.Fatal("expected an error when defaults are unavailable")
	}
}

// H1: restore 的源必须落在备份根内，oxides 里的 "../" 不能逃逸到任意文件。
func TestRestoreRejectsSourceOutsideBackupRoot(t *testing.T) {
	s := newFileSet(t)
	// 在备份根之外放一个"敏感"文件，并让 oxide 键指向它。
	root := filepath.Dir(s.Backup)
	secret := filepath.Join(root, "secret")
	writeFile(t, secret, "SHOULD-NOT-BE-READ")
	s.Oxide["bkcfg"] = "../secret"

	// 源不在备份根内，restore 必须拒绝；目标文件不应被创建/改写。
	if err := runFile(t, s, Restore, "cfg"); err == nil {
		t.Fatal("restore accepted a source escaping the backup root")
	}
	if _, err := os.Stat(s.Element["cfg"]); !os.IsNotExist(err) {
		t.Fatal("restore wrote the destination despite an escaping source")
	}
}

// H2: src 经符号链接指向 dst 时，不能在 Stat(src) 后 O_TRUNC(dst) 把源清空。
func TestGuardRejectsSymlinkAliases(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	writeFile(t, real, "keep-me")
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := guard(link, real); err == nil {
		t.Fatal("guard accepted two paths resolving to the same file")
	}
}
