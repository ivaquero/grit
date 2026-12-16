// Package manifest 实现「已安装清单」的备份、还原与清理，对应 oxidizer 的
// back_* / up_* / clean_*。
//
// 它和 filemgr 是两套东西：filemgr 搬配置文件，这里搬「装了什么」这张列表。
// 规则全部来自 defaults/manifest.toml，本包只解释模板与执行子进程，
// 不认得任何具体工具；julia 需要读 Project.toml，因此留了一个注入点。
package manifest

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/ospath"
)

// 三种动作，取值与 grit manifest 的子命令一致。
const (
	Backup = "backup"
	Apply  = "apply"
	Clean  = "clean"
)

// DefaultSlot 是带槽位的清单在未给参数时使用的槽位，
// 对应 oxidizer 的 bkceb / bkjlb（base 环境）。
const DefaultSlot = "b"

// DefaultEnv 是槽位为 DefaultSlot 时传给工具的环境名。
const DefaultEnv = "base"

// Env 是一次调用需要的全部上下文。
type Env struct {
	Tool       string            // 插件名，报错时回显
	Slot       string            // 用户给的槽位 / 环境短名，可为空
	BackupRoot string            // 清单文件的落点根目录
	Oxides     map[string]string // custom.toml 的 [oxides]
	Shortcuts  map[string]string // custom.toml 的 [env.<tool>]
	Out        io.Writer
	Err        io.Writer
	DryRun     bool

	// Julia 接管 julia 清单：Project.toml 的读写不是子进程模板能表达的。
	Julia func(verb, slot, file string) error
}

// Run 执行 verb（backup / apply / clean）。
func Run(m config.Manifest, verb string, e *Env) error {
	if e.Out == nil {
		e.Out = os.Stdout
	}
	if e.Err == nil {
		e.Err = os.Stderr
	}
	switch verb {
	case Backup, Apply, Clean:
	default:
		return fmt.Errorf("unknown manifest action %q (want backup, apply or clean)", verb)
	}

	slot, env, err := e.resolve(m)
	if err != nil {
		return err
	}
	file, err := e.manifestPath(m, slot)
	if err != nil {
		return err
	}
	if m.Runner != "" {
		if e.Julia == nil {
			return fmt.Errorf("manifest %q needs the %s executor, which is unavailable here", m.Stem, m.Runner)
		}
		return e.Julia(verb, slot, file)
	}

	v := vars{env: env, slot: slot, file: file}
	switch verb {
	case Backup:
		return e.backup(m, v)
	case Apply:
		if m.Verbatim {
			// 清单交给工具自己解析，grit 只确认文件在、不是空的。
			raw, err := os.ReadFile(file)
			if err != nil {
				return readListError(file)
			}
			if strings.TrimSpace(string(raw)) == "" {
				return fmt.Errorf("%s is empty: nothing to install", file)
			}
			return e.exec(m.Apply, v)
		}
		pkgs, err := ReadList(file)
		if err != nil {
			return err
		}
		if len(pkgs) == 0 {
			return fmt.Errorf("%s is empty: nothing to install", file)
		}
		return e.runAll(m.Apply, v, pkgs)
	case Clean:
		return e.clean(m, v)
	}
	return nil
}

// resolve 归一槽位与环境名：槽位决定清单文件名（保持短），
// 环境名交给工具——[env.<tool>] 里配过就用展开值，否则用槽位本身。
func (e *Env) resolve(m config.Manifest) (slot, env string, err error) {
	slot = strings.TrimSpace(e.Slot)
	if !m.Slot {
		if slot != "" {
			return "", "", fmt.Errorf("%s does not take an environment argument", m.Tool)
		}
		return "", "", nil
	}
	if slot == "" {
		slot = DefaultSlot
	}
	// 直接写 base 与不写参数等价：清单文件仍叫 bkceb / bkjlb。
	if slot == DefaultEnv {
		slot = DefaultSlot
	}
	env = slot
	if slot == DefaultSlot {
		env = DefaultEnv
	}
	if v, ok := e.Shortcuts[slot]; ok && v != "" {
		env = v
	}
	return slot, env, nil
}

// manifestPath 把 [oxides] 里的键解析成备份根目录下的绝对路径。
// 路径必须落在备份根内：清单文件写错位置等于往随机目录里撒列表。
func (e *Env) manifestPath(m config.Manifest, slot string) (string, error) {
	if e.BackupRoot == "" {
		return "", fmt.Errorf("backup root is not configured: set oxide_folder in custom.toml")
	}
	if err := ospath.GuardRoot(e.BackupRoot); err != nil {
		return "", err
	}
	key := strings.ReplaceAll(m.File, "{slot}", slot)
	rel, ok := e.Oxides[key]
	if !ok {
		return "", fmt.Errorf("no oxides entry %q in custom.toml: point it at a file under the backup root", key)
	}
	abs, err := filepath.Abs(ospath.Join(e.BackupRoot, rel, false))
	if err != nil {
		return "", fmt.Errorf("cannot resolve manifest path for %q", key)
	}
	root, err := filepath.Abs(e.BackupRoot)
	if err != nil {
		return "", fmt.Errorf("cannot resolve backup root %q", e.BackupRoot)
	}
	// 只比字面路径挡不住符号链接：oxides 里写 link/evil.txt，link 指向根外，
	// 字面仍在根内，写文件却落到外面。按真实路径判定。
	if !ospath.Within(ospath.RealPath(root), ospath.RealPath(abs)) {
		return "", fmt.Errorf("oxides %q resolves outside the backup root: %s", key, abs)
	}
	return abs, nil
}

// ---------------------------------------------------------------- backup

func (e *Env) backup(m config.Manifest, v vars) error {
	if m.Dump == "" {
		return fmt.Errorf("manifest %q has no dump command", m.Stem)
	}
	// dump 模板里出现 {file} 表示由工具自己写文件（winget export -o）。
	if strings.Contains(m.Dump, "{file}") {
		if err := os.MkdirAll(filepath.Dir(v.file), 0o755); err != nil {
			return err
		}
		if err := e.exec(m.Dump, v); err != nil {
			return err
		}
		if !e.DryRun {
			fmt.Fprintf(e.Out, "wrote %s\n", v.file)
		}
		return nil
	}

	raw, err := e.capture(m.Dump, v)
	if err != nil {
		return err
	}
	if m.Verbatim {
		return e.writeVerbatim(m, raw, v)
	}
	pkgs, err := normalize(raw, m)
	if err != nil {
		return err
	}
	if len(pkgs) == 0 {
		return fmt.Errorf("%s produced an empty list; %s left untouched", m.Tool, v.file)
	}
	if e.DryRun {
		e.report(m, pkgs, v)
		return nil
	}
	if err := WriteList(v.file, pkgs); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "wrote %d entries to %s\n", len(pkgs), v.file)
	return nil
}

// writeVerbatim 原样落盘工具自己的清单格式。
// 不做归一化是刻意的：这份文件是给 `scoop import` 读的输入，不是包名列表。
func (e *Env) writeVerbatim(m config.Manifest, raw string, v vars) error {
	if strings.TrimSpace(raw) == "" {
		return fmt.Errorf("%s produced an empty manifest; %s left untouched", m.Tool, v.file)
	}
	if e.DryRun {
		fmt.Fprintf(e.Out, "# %d lines, %d bytes -> %s\n", len(strings.Split(raw, "\n")), len(raw), v.file)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(v.file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(v.file, []byte(raw), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "wrote %d bytes to %s\n", len(raw), v.file)
	return nil
}

// report 是 dry-run 的预览：给出数量、目标路径与头几条，不把整张清单刷屏。
func (e *Env) report(m config.Manifest, pkgs []string, v vars) {
	const show = 5
	fmt.Fprintf(e.Out, "# %d entries -> %s\n", len(pkgs), v.file)
	for i, p := range pkgs {
		if i == show {
			fmt.Fprintf(e.Out, "# … %d more\n", len(pkgs)-show)
			break
		}
		fmt.Fprintf(e.Out, "  %s\n", p)
	}
}

// normalize 把 dump 输出整理成排序去重的包名列表。
func normalize(raw string, m config.Manifest) ([]string, error) {
	var lines []string
	switch m.Format {
	case "json-deps":
		names, err := jsonDeps(raw)
		if err != nil {
			return nil, err
		}
		lines = names
	default:
		lines = strings.Split(raw, "\n")
	}

	filter, err := compile(m.Filter, "filter", m.Stem)
	if err != nil {
		return nil, err
	}
	drop, err := compile(m.Drop, "drop", m.Stem)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if drop != nil && drop.MatchString(line) {
			continue
		}
		name := line
		if filter != nil {
			g := filter.FindStringSubmatch(line)
			if g == nil {
				continue
			}
			name = g[0]
			if len(g) > 1 && g[1] != "" {
				name = g[1]
			}
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func compile(expr, what, stem string) (*regexp.Regexp, error) {
	if expr == "" {
		return nil, nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("manifest %q: bad %s: %w", stem, what, err)
	}
	return re, nil
}

// jsonDeps 取 `npm ls --json` 这类输出的 dependencies 键名。
func jsonDeps(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var doc struct {
		Dependencies map[string]json.RawMessage `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, fmt.Errorf("output is not the expected json: %w", err)
	}
	names := make([]string, 0, len(doc.Dependencies))
	for k := range doc.Dependencies {
		names = append(names, k)
	}
	sort.Strings(names)
	return names, nil
}

// ---------------------------------------------------------------- clean

func (e *Env) clean(m config.Manifest, v vars) error {
	if m.Leaves == "" || m.Remove == "" {
		return fmt.Errorf("manifest %q does not support clean", m.Stem)
	}
	keep, err := ReadList(v.file)
	if err != nil {
		return fmt.Errorf("cannot read the kept list: %w", err)
	}
	raw, err := e.capture(m.Leaves, v)
	if err != nil {
		return err
	}
	// leaves 与 dump 同一套输出格式，filter/drop 也必须一起带上；
	// 只传 Format 会把表头行当成包名，clean 从而卸掉不该动的东西。
	current, err := normalize(raw, m)
	if err != nil {
		return err
	}
	doomed := Diff(keep, current)
	if len(doomed) == 0 {
		fmt.Fprintln(e.Out, "nothing to remove")
		return nil
	}
	fmt.Fprintf(e.Out, "removing %d package(s) missing from %s\n", len(doomed), filepath.Base(v.file))
	return e.runAll(m.Remove, v, doomed)
}

// Diff 返回 current 里不在 keep 中的项，保持 current 的顺序。
// clean 的「保留清单 ⊖ 当前列表」语义在这里定义一次，
// julia 的清单执行器共用（见 juliamgr.Manifest）。
func Diff(keep, current []string) []string {
	set := make(map[string]bool, len(keep))
	for _, k := range keep {
		set[k] = true
	}
	var doomed []string
	for _, c := range current {
		if !set[c] {
			doomed = append(doomed, c)
		}
	}
	return doomed
}

// runAll 执行安装 / 卸载模板：含 {pkg} 时逐包执行，否则整批执行一次。
func (e *Env) runAll(tmpl string, v vars, pkgs []string) error {
	if tmpl == "" {
		return fmt.Errorf("empty command template")
	}
	if strings.Contains(tmpl, "{pkg}") {
		for _, p := range pkgs {
			one := v
			one.pkg = p
			if err := e.exec(tmpl, one); err != nil {
				return fmt.Errorf("%s (package %q): %w", tmpl, p, err)
			}
		}
		return nil
	}
	batch := v
	batch.list = pkgs
	return e.exec(tmpl, batch)
}

// ---------------------------------------------------------------- process

func (e *Env) exec(tmpl string, v vars) error {
	argv, err := prepare(tmpl, v)
	if err != nil {
		return err
	}
	if e.DryRun {
		fmt.Fprintln(e.Out, display(argv))
		return nil
	}
	if err := look(argv[0]); err != nil {
		return err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = e.Out, e.Err, os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s exited with an error: %w", argv[0], err)
	}
	return nil
}

func (e *Env) capture(tmpl string, v vars) (string, error) {
	argv, err := prepare(tmpl, v)
	if err != nil {
		return "", err
	}
	if err := look(argv[0]); err != nil {
		return "", err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = e.Err
	cmd.Stdin = os.Stdin
	// 管道式命令（tlmgr / conda-tree）在部分包被跳过时会返回非零，
	// 但已经打印了可用列表。因此只在「非零且一个字都没输出」时报错，
	// 否则把输出口交给调用方判空。
	err = cmd.Run()
	if err != nil && strings.TrimSpace(out.String()) == "" {
		return "", fmt.Errorf("%s exited with an error: %w", argv[0], err)
	}
	return out.String(), nil
}

func look(bin string) error {
	if _, err := exec.LookPath(bin); err != nil {
		return fmt.Errorf("%s is required but was not found in PATH", bin)
	}
	return nil
}

// ---------------------------------------------------------------- list io

// readListError 把「还没有清单」说成下一步该做什么，而不是一个裸的 no such file。
func readListError(file string) error {
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return fmt.Errorf("no manifest file at %s: run grit manifest backup first", file)
	}
	return fmt.Errorf("cannot read %s", file)
}

// ReadList 读取清单文件：一行一个包，允许一行多个，忽略注释与空行。
func ReadList(file string) ([]string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, readListError(file)
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, strings.Fields(line)...)
	}
	return out, nil
}

// WriteList 落盘清单，父目录自动创建。
func WriteList(file string, pkgs []string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(strings.Join(pkgs, "\n")+"\n"), 0o644)
}

// vars 是模板可用的替换值。
type vars struct {
	env  string
	slot string
	file string
	list []string
	pkg  string
}

// prepare 切词 + 替换，并拦住没被填上的占位符。
// 模板写了 {pkg} 却没有包名可填时，执行 "code --install-extension {pkg}"
// 会把一个字面量交给工具，报错也比假装成功强。
func prepare(tmpl string, v vars) ([]string, error) {
	argv := argvFor(tmpl, v)
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	for _, a := range argv {
		for _, ph := range []string{"{pkg}", "{env}", "{file}", "{slot}", "{list}"} {
			if strings.Contains(a, ph) {
				return nil, fmt.Errorf("placeholder %s in %q has no value", ph, tmpl)
			}
		}
	}
	return argv, nil
}

// argvFor 把模板切词之后**逐词**替换占位符。
//
// 顺序很关键：先替换再切词的话，`winget import -i {file}` 遇上
// `C:\Users\My Name\winget.json` 会被劈成两个参数，工具收到的是个不存在的路径。
// 先切词则替换结果无论含不含空格都保持为一个参数。
// 独立的 {list} 词会展开成多个参数，其余占位符始终是一个。
func argvFor(tmpl string, v vars) []string {
	words := splitWords(tmpl)
	out := make([]string, 0, len(words))
	for _, w := range words {
		if w == "{list}" {
			out = append(out, v.list...)
			continue
		}
		if !strings.Contains(w, "{") {
			out = append(out, w)
			continue
		}
		t := strings.ReplaceAll(w, "{file}", v.file)
		t = strings.ReplaceAll(t, "{env}", v.env)
		t = strings.ReplaceAll(t, "{slot}", v.slot)
		if v.pkg != "" {
			t = strings.ReplaceAll(t, "{pkg}", v.pkg)
		}
		if len(v.list) > 0 {
			t = strings.ReplaceAll(t, "{list}", strings.Join(v.list, " "))
		}
		out = append(out, t)
	}
	return out
}

// display 把 argv 还原成可读的一行，供 --dry-run 打印。
// 只有需要时才加引号，让输出与用户手敲的形式一致。
func display(argv []string) string {
	parts := make([]string, 0, len(argv))
	for _, a := range argv {
		if a == "" || strings.ContainsAny(a, " \t'\"") {
			parts = append(parts, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
			continue
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// splitWords 按空白切分模板，尊重单 / 双引号。
// 输入只来自仓库内的模板，不接收用户自由文本。
func splitWords(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inWord := false
	flush := func() {
		if inWord {
			out = append(out, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for _, r := range cmd {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
			inWord = true
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	flush()
	return out
}
