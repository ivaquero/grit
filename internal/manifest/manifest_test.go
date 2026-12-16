package manifest

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ivaquero/grit/internal/config"
)

// 清单文件是「装了什么」的唯一凭据，归一化决定了还原结果：
// 必须排序、去重、丢注释，且 filter 有捕获组时取组内容而不是整行。
func TestNormalize(t *testing.T) {
	raw := "b\na\nb\n\n# comment\n  c  \r\n"
	got, err := normalize(raw, config.Manifest{})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("got %v, want a,b,c sorted and deduped", got)
	}

	// tlmgr 的行形如 "i: collection-latex: latex"，只取 collection 名。
	got, err = normalize("i: collection-latex: the latex collection\ni: collection-basic: basic\ni: texsize: x",
		config.Manifest{Filter: `(collection-[0-9A-Za-z]+)`, Drop: `basic`})
	if err != nil {
		t.Fatalf("filter: %v", err)
	}
	if strings.Join(got, ",") != "collection-latex" {
		t.Fatalf("got %v, want only collection-latex", got)
	}
}

func TestNormalizeJSONDeps(t *testing.T) {
	raw := `{"name":"lib","dependencies":{"zod":{"version":"3.0"},"typescript":{"version":"5.0"}}}`
	got, err := normalize(raw, config.Manifest{Format: "json-deps"})
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	if strings.Join(got, ",") != "typescript,zod" {
		t.Fatalf("got %v, want sorted dependency names", got)
	}

	// 空输出不是错误（全局什么都没装是合法状态），坏 JSON 才是。
	if got, err := normalize("  ", config.Manifest{Format: "json-deps"}); err != nil || len(got) != 0 {
		t.Fatalf("empty json: got %v,%v", got, err)
	}
	if _, err := normalize("not json", config.Manifest{Format: "json-deps"}); err == nil {
		t.Fatal("malformed json must be an error")
	}
}

// 槽位决定清单文件名，环境名决定传给工具的参数：两者必须分开解析，
// 否则 bkcek 与真实 conda 环境名会被混为一谈。
func TestResolveSlot(t *testing.T) {
	e := &Env{Shortcuts: map[string]string{"k": "kaggle-env"}}
	m := config.Manifest{Tool: "conda", Slot: true}

	if slot, env, err := e.resolve(m); err != nil || slot != "b" || env != "base" {
		t.Fatalf("default slot: got %q/%q/%v, want b/base", slot, env, err)
	}
	e.Slot = "k"
	if _, env, err := e.resolve(m); err != nil || env != "kaggle-env" {
		t.Fatalf("shortcut: got %q/%v, want kaggle-env", env, err)
	}
	e.Slot = "longname"
	if _, env, _ := e.resolve(m); env != "longname" {
		t.Fatalf("unlisted slot must pass through, got %q", env)
	}
	// 写 base 与不写参数等价，避免生成 bkcebase 这种第二个文件。
	e.Slot = "base"
	if slot, env, _ := e.resolve(m); slot != "b" || env != "base" {
		t.Fatalf("base must collapse to the default slot, got %q/%q", slot, env)
	}

	// 不接受槽位的工具传了参数要立刻报错，而不是静默忽略。
	e.Slot = "x"
	if _, _, err := e.resolve(config.Manifest{Tool: "scoop"}); err == nil {
		t.Fatal("non-slot tool must reject an argument")
	}
}

// 清单只能写进备份根内：oxides 里的 "../" 或绝对路径不能把它带出去。
func TestManifestPathGuards(t *testing.T) {
	root := t.TempDir()
	m := config.Manifest{Tool: "scoop", Stem: "scoop", File: "bks"}

	if _, err := (&Env{}).manifestPath(m, ""); err == nil ||
		!strings.Contains(err.Error(), "backup root") {
		t.Fatalf("missing root: %v", err)
	}

	e := &Env{BackupRoot: root, Oxides: map[string]string{"bks": "../evil.txt"}}
	if _, err := e.manifestPath(m, ""); err == nil ||
		!strings.Contains(err.Error(), "outside the backup root") {
		t.Fatalf("escape must be rejected: %v", err)
	}

	e.Oxides = map[string]string{}
	if _, err := e.manifestPath(m, ""); err == nil ||
		!strings.Contains(err.Error(), "no oxides entry") {
		t.Fatalf("missing entry: %v", err)
	}

	// {slot} 参与键名解析，缺省槽位落在 bkceb。
	mc := config.Manifest{Tool: "conda", Stem: "conda", File: "bkce{slot}", Slot: true}
	e.Oxides = map[string]string{"bkceb": "conda/base.txt"}
	got, err := (&Env{BackupRoot: root, Oxides: e.Oxides}).manifestPath(mc, "b")
	if err != nil {
		t.Fatalf("slot key: %v", err)
	}
	if filepath.Base(got) != "base.txt" {
		t.Fatalf("got %q", got)
	}
}

// 符号链接同样能逃出备份根：字面路径在根内，真实落点却在根外。
func TestManifestPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks are unavailable here: %v", err)
	}
	e := &Env{BackupRoot: root, Oxides: map[string]string{"bks": "link/evil.txt"}}
	m := config.Manifest{Tool: "scoop", Stem: "scoop", File: "bks"}
	if _, err := e.manifestPath(m, ""); err == nil ||
		!strings.Contains(err.Error(), "outside the backup root") {
		t.Fatalf("symlink escape must be rejected, got %v", err)
	}
}

// 模板里的 {file} 可能带空格（OneDrive / "My Name" 之类的目录很常见），
// 先切词再替换才能保证它始终是一个参数。
func TestArgvForKeepsValuesWhole(t *testing.T) {
	v := vars{file: `C:\Users\My Name\winget.json`, env: "base", list: []string{"a", "b"}}

	argv := argvFor("winget import -i {file}", v)
	if len(argv) != 4 || argv[3] != `C:\Users\My Name\winget.json` {
		t.Fatalf("path with a space split apart: %#v", argv)
	}

	argv = argvFor("conda install {list}", v)
	if strings.Join(argv, "|") != "conda|install|a|b" {
		t.Fatalf("list must expand into separate arguments: %#v", argv)
	}

	argv = argvFor("conda remove -n {env} {pkg}", vars{env: "base", pkg: "numpy"})
	if strings.Join(argv, "|") != "conda|remove|-n|base|numpy" {
		t.Fatalf("got %#v", argv)
	}

	// 没被填上的占位符不能原样交给工具。
	if _, err := prepare("code --install-extension {pkg}", vars{}); err == nil ||
		!strings.Contains(err.Error(), "has no value") {
		t.Fatalf("unresolved placeholder must be rejected: %v", err)
	}

	if got := display(argvFor("winget import -i {file}", v)); !strings.Contains(got, "'C:\\Users\\My Name\\winget.json'") {
		t.Fatalf("display must quote the spaced value: %q", got)
	}
}

func TestListRoundTrip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "list.txt")
	if err := WriteList(file, []string{"zod", "typescript"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := ReadList(file)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Join(got, ",") != "zod,typescript" {
		t.Fatalf("got %v", got)
	}

	// 文件不存在时的报错必须指出下一步该做什么。
	if _, err := ReadList(filepath.Join(t.TempDir(), "missing.txt")); err == nil ||
		!strings.Contains(err.Error(), "grit manifest backup") {
		t.Fatalf("missing file: %v", err)
	}
}

// verbatim 清单（scoop）原样读写：不做行提取，dry-run 也只报体量。
func TestVerbatimKeepsToolFormat(t *testing.T) {
	root := t.TempDir()
	e := &Env{
		BackupRoot: root,
		Oxides:     map[string]string{"bks": "win/Scoopfile.json"},
		Out:        io.Discard,
	}
	m := config.Manifest{Tool: "scoop", Stem: "scoop", File: "bks", Verbatim: true,
		Dump: "printf 'a\\nb\\nb\\n'", Apply: "scoop import {file}"}
	if err := Run(m, Backup, e); err != nil {
		t.Fatalf("verbatim backup: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "win", "Scoopfile.json"))
	if err != nil {
		t.Fatalf("written file: %v", err)
	}
	// 原样落盘意味着不排序、不去重、不加注释头。
	if string(raw) != "a\nb\nb\n" {
		t.Fatalf("verbatim output was normalized: %q", raw)
	}

	// 空输出不能写成一个空清单把旧文件覆盖掉。
	empty := &Env{BackupRoot: root, Oxides: e.Oxides, Out: io.Discard}
	if err := Run(config.Manifest{Tool: "scoop", Stem: "scoop", File: "bks", Verbatim: true,
		Dump: "printf ''", Apply: "scoop import {file}"}, Backup, empty); err == nil ||
		!strings.Contains(err.Error(), "empty manifest") {
		t.Fatalf("empty verbatim dump: %v", err)
	}
	if again, _ := os.ReadFile(filepath.Join(root, "win", "Scoopfile.json")); string(again) != "a\nb\nb\n" {
		t.Fatalf("a failed backup must leave the old list intact: %q", again)
	}
}

// dry-run 的预览只报数量与头几条，不把整张清单刷屏。
func TestDryRunPreviewIsBounded(t *testing.T) {
	var out strings.Builder
	e := &Env{BackupRoot: t.TempDir(), Oxides: map[string]string{"bkb": "b.txt"}, Out: &out, DryRun: true}
	m := config.Manifest{Tool: "brew", Stem: "brew", File: "bkb", Dump: "printf 'c\\na\\nb\\n'", Apply: "x {list}"}
	if err := Run(m, Backup, e); err != nil {
		t.Fatalf("dry backup: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "3 entries ->") {
		t.Fatalf("got %q", got)
	}
	if strings.Count(got, "\n") > 4 {
		t.Fatalf("preview must be bounded, got %q", got)
	}
	// 归一化仍然发生，预览里看到的是将要写入的内容。
	// 只看缩进行（"  a"），不要把首行目标路径算进去——临时目录名在
	// Windows 上恰含 'a'（AppData），在 Linux 上不含，曾让这条断言变成假阳性。
	var entries []string
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "  ") {
			entries = append(entries, strings.TrimSpace(line))
		}
	}
	if !slices.Equal(entries, []string{"a", "b", "c"}) {
		t.Fatalf("entries should be sorted in the preview: %q", got)
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	e := &Env{BackupRoot: t.TempDir()}
	m := config.Manifest{Tool: "scoop", Stem: "scoop", File: "bks"}
	if err := Run(m, "upgrade", e); err == nil ||
		!strings.Contains(err.Error(), "unknown manifest action") {
		t.Fatalf("verb: %v", err)
	}

	// runner 存在但没注入执行器时必须失败，而不是退化成子进程。
	mj := config.Manifest{Tool: "julia", Stem: "julia", File: "bkjl{slot}", Slot: true, Runner: "julia"}
	err := Run(mj, Backup, &Env{BackupRoot: t.TempDir(), Oxides: map[string]string{"bkjlb": "j.txt"}})
	if err == nil || !strings.Contains(err.Error(), "julia executor") {
		t.Fatalf("missing runner: %v", err)
	}
}

// dry-run 不得触网、不得执行工具、也不得谎报已经写了文件。
func TestDryRunDoesNotClaimSuccess(t *testing.T) {
	var out strings.Builder
	root := t.TempDir()
	e := &Env{
		BackupRoot: root,
		Oxides:     map[string]string{"bkwx": "win/Wingetfile.json"},
		Out:        &out,
		DryRun:     true,
	}
	m := config.Manifest{Tool: "winget", Stem: "winget", File: "bkwx",
		Dump: "winget export -o {file}", Apply: "winget import -i {file}"}
	if err := Run(m, Backup, e); err != nil {
		t.Fatalf("dry backup: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "winget export -o") {
		t.Fatalf("dry run must print the command: %q", got)
	}
	if strings.Contains(got, "wrote") {
		t.Fatalf("dry run must not claim it wrote a file: %q", got)
	}
}
