// Package filemgr 实现 L2 计算型操作：备份、恢复、用默认值覆盖、把默认值写入备份。
//
// 这四个动作原本是 epf/ipf/iif/ppgf，在 bash 与 PowerShell 里各写一份。
// 现在只有这一份实现，且不依赖任何 shell。
package filemgr

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ivaquero/grit/internal/ospath"
)

// Action 是四个文件动作之一。
type Action string

const (
	Backup    Action = "backup"    // 原 epf / oxf：ELEMENT -> BACKUP/OXIDE
	Restore   Action = "restore"   // 原 ipf / rdf：BACKUP/OXIDE -> ELEMENT
	Catalyze  Action = "catalyze"  // 原 iif / clzf：OXYGEN -> ELEMENT
	Propagate Action = "propagate" // 原 ppgf：      OXYGEN -> BACKUP/OXIDE

	// Edit 与 Browse 不复制文件，只按 key 解析路径再交给外部程序，
	// 因此走 Open 而不是 Run。
	Edit   Action = "edit"   // 原 edf / tedf
	Browse Action = "browse" // 原 brf
)

// Valid 判断动作名是否合法。
func Valid(a Action) bool {
	switch a {
	case Backup, Restore, Catalyze, Propagate:
		return true
	}
	return false
}

// Set 是四张表，路径均已展开。键带各自的前缀（bk / grit）。
type Set struct {
	Element map[string]string // 真实配置路径
	Oxide   map[string]string // 备份相对路径
	Oxygen  map[string]string // 默认模板在 Defaults 中的路径
	Backup  string            // 备份根目录
	IsWin   bool              // 目标 shell 是否 Windows 风格
	// Defaults 是默认模板的只读来源（二进制内嵌），
	// 因此 catalyze / propagate 不依赖仓库目录是否存在。
	Defaults fs.FS
}

// Options 控制执行行为。
type Options struct {
	DryRun bool
	Out    io.Writer
}

// Result 是单个 key 的执行结果。
type Result struct {
	Key  string
	Src  string
	Dst  string
	Skip string
	Err  error
}

// Run 依次处理 keys，单个失败不影响其余，最后汇报失败数。
func Run(s Set, action Action, keys []string, opt Options) error {
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if len(keys) == 0 {
		return fmt.Errorf("no keys given")
	}

	failed := 0
	for _, key := range keys {
		r := s.do(action, key, opt)
		switch {
		case r.Err != nil:
			failed++
			fmt.Fprintf(opt.Out, "%-9s %-4s error: %v\n", action, key, r.Err)
		case r.Skip != "":
			fmt.Fprintf(opt.Out, "%-9s %-4s skip: %s\n", action, key, r.Skip)
		default:
			mark := ""
			if opt.DryRun {
				mark = "[dry] "
			}
			fmt.Fprintf(opt.Out, "%s%-9s %-4s %s -> %s\n", mark, action, key, r.Src, r.Dst)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d failed", failed, len(keys))
	}
	return nil
}

func (s Set) do(action Action, key string, opt Options) Result {
	res := Result{Key: key}

	src, dst, fromDefaults, within, err := s.resolve(action, key)
	if err != nil {
		res.Skip = err.Error()
		return res
	}
	res.Src, res.Dst = src, dst

	if err := guard(src, dst); err != nil {
		res.Err = err
		return res
	}
	// 备份根内的路径必须真的还在根内：oxides 里写歪的 "../" 不能把读写
	// 导向备份根之外。backup / propagate 受约束的是 dst，restore 受约束的是
	// src（它从备份根读，dst 是真实配置位置，本就不在根内）。
	if action == Restore {
		if err := checkWithin(s.Backup, src); err != nil {
			res.Err = err
			return res
		}
	} else if within != "" {
		if err := checkWithin(within, dst); err != nil {
			res.Err = err
			return res
		}
	}

	if fromDefaults {
		return s.fromDefaults(res, src, dst, opt)
	}

	info, err := os.Stat(src)
	if err != nil {
		res.Err = fmt.Errorf("source unavailable: %w", err)
		return res
	}

	if opt.DryRun {
		if info.IsDir() {
			res.Src += "/"
		}
		return res
	}

	if err := place(src, dst, info.IsDir()); err != nil {
		res.Err = err
	}
	return res
}

// fromDefaults 把内嵌模板写到目标位置。模板都是单文件，不支持目录。
func (s Set) fromDefaults(res Result, src, dst string, opt Options) Result {
	if s.Defaults == nil {
		res.Err = errors.New("no embedded defaults available")
		return res
	}
	f, err := s.Defaults.Open(src)
	if err != nil {
		res.Err = fmt.Errorf("default template %s: %w", src, err)
		return res
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		res.Err = err
		return res
	}
	if info.IsDir() {
		res.Err = fmt.Errorf("default template %s is a directory", src)
		return res
	}
	if opt.DryRun {
		return res
	}
	// 默认模板的来源常报零权限（fstest.MapFS）或只读权限（embed.FS），
	// 直接照搬会写出用户既改不了、也读不了的文件，统一补齐读写位。
	res.Err = copyReader(f, dst, info.Mode().Perm()|0o644)
	return res
}

func copyReader(r io.Reader, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create parent: %w", err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// resolve 按动作把 key 映射到源与目标。
// fromDefaults 为真时表示源在 Set.Defaults 里，而不是本地磁盘。
// within 非空时是 dst 必须落在其中的根目录（备份根），供 checkWithin 兜底。
func (s Set) resolve(action Action, key string) (string, string, bool, string, error) {
	bkKey := "bk" + key
	grKey := "gr" + key

	need := func(m map[string]string, k, table string) (string, error) {
		v, ok := m[k]
		if !ok || v == "" {
			return "", fmt.Errorf("no %s entry for %q", table, k)
		}
		return v, nil
	}

	switch action {
	case Backup:
		src, err := need(s.Element, key, "element")
		if err != nil {
			return "", "", false, "", err
		}
		rel, err := need(s.Oxide, bkKey, "oxides")
		if err != nil {
			return "", "", false, "", err
		}
		return src, ospath.Join(s.Backup, rel, s.IsWin), false, s.Backup, nil

	case Restore:
		rel, err := need(s.Oxide, bkKey, "oxides")
		if err != nil {
			return "", "", false, "", err
		}
		dst, err := need(s.Element, key, "element")
		if err != nil {
			return "", "", false, "", err
		}
		// 目标是真实配置位置，不受备份根约束；源仍须落在备份根内，
		// 由 do() 统一校验，避免 oxides 里的 "../" 逃逸到任意文件。
		return ospath.Join(s.Backup, rel, s.IsWin), dst, false, s.Backup, nil

	case Catalyze:
		src, err := need(s.Oxygen, grKey, "oxygen")
		if err != nil {
			return "", "", false, "", err
		}
		dst, err := need(s.Element, key, "element")
		if err != nil {
			return "", "", false, "", err
		}
		return src, dst, true, "", nil

	case Propagate:
		src, err := need(s.Oxygen, grKey, "oxygen")
		if err != nil {
			return "", "", false, "", err
		}
		rel, err := need(s.Oxide, bkKey, "oxides")
		if err != nil {
			return "", "", false, "", err
		}
		return src, ospath.Join(s.Backup, rel, s.IsWin), true, s.Backup, nil
	}
	return "", "", false, "", fmt.Errorf("unknown action %q", action)
}

// realPath 把路径解析成绝对路径并尽量跟随符号链接，用于归属/等价判定。
// 目标文件可能尚不存在（写入前的 dst），此时解析最近的存在祖先再拼回剩余段；
// 这样指向目录外的符号链接仍能显出真实落点。任何无法解析的情况退回绝对路径，
// 绝不返回空——归属判定宁可保守拒绝，也不能静默放行。
func realPath(p string) string {
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	// 从最长存在祖先解析，再补回其余分段。
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			parts := append([]string{filepath.Base(cur)}, tail...)
			return filepath.Clean(filepath.Join(append([]string{resolved}, parts...)...))
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	return abs
}

// checkWithin 要求 dst 落在 root 之内。oxides 里的 "../"、写歪的绝对路径，
// 以及指向根外的符号链接，都可能把读写导向备份根之外，一律拒绝。
// 无法判定绝对路径时保守拒绝（fail-closed），不静默放行。
func checkWithin(root, dst string) error {
	absRoot, err1 := filepath.Abs(filepath.Clean(root))
	absDst, err2 := filepath.Abs(filepath.Clean(dst))
	if err1 != nil || err2 != nil {
		return fmt.Errorf("cannot resolve paths for containment check: root=%q dst=%q", root, dst)
	}
	if !ospath.Within(realPath(absRoot), realPath(absDst)) {
		return fmt.Errorf("path %s escapes the backup root %s", absDst, absRoot)
	}
	return nil
}

// guard 拒绝会让读写落到危险位置的组合。
func guard(src, dst string) error {
	if src == "" || dst == "" {
		return errors.New("empty source or destination")
	}
	cs, cd := filepath.Clean(src), filepath.Clean(dst)
	// 用真实路径判等价：两个不同的字面路径若经符号链接指向同一文件，
	// copyFile 会先 Stat(src) 再 O_TRUNC(dst)，把 src 一并清空。
	if strings.EqualFold(realPath(cs), realPath(cd)) {
		return fmt.Errorf("source and destination are the same: %s", cs)
	}
	if err := ospath.GuardRoot(cd); err != nil {
		return err
	}
	// 目录动作先 RemoveAll(dst) 再 copyDir(src,dst)：dst 是 src 的祖先会连带
	// 删掉源（自我清空），src 是 dst 的祖先会让 copyDir 自我递归。两种嵌套都拒。
	// 用真实绝对路径比较，符号链接制造的"假嵌套"同样要拦。
	absS, absD := realPath(cs), realPath(cd)
	if ospath.Within(absD, absS) || ospath.Within(absS, absD) {
		return fmt.Errorf("source %s and destination %s nest each other", absS, absD)
	}
	return nil
}

func place(src, dst string, isDir bool) error {
	if isDir {
		return placeDir(src, dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create parent: %w", err)
	}
	return copyFile(src, dst)
}

// placeDir 原子地替换目录：先把整棵树拷进同目录的临时名，成功后才换名就位。
// 旧的先挪去 .old → 临时目录改名成正式名 → 删旧。任一步失败都把 .old 还原，
// 绝不留下「旧的已删、新的又没拷全」。用同级临时名保证每次 rename 都在同一文件系统、可原子完成。
func placeDir(src, dst string) error {
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create parent: %w", err)
	}
	tmp := dst + ".grit-tmp"
	old := dst + ".grit-old"

	// 先清掉上次崩溃可能残留的临时/旧目录，否则换名会撞上已存在的目标。
	if err := os.RemoveAll(tmp); err != nil {
		return fmt.Errorf("clear stale temp: %w", err)
	}
	if err := os.RemoveAll(old); err != nil {
		return fmt.Errorf("clear stale old: %w", err)
	}

	if err := copyDir(src, tmp); err != nil {
		os.RemoveAll(tmp) // 拷坏的半成品不留在下次运行里
		return err
	}

	hadOld := false
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			os.RemoveAll(tmp)
			return fmt.Errorf("park current destination: %w", err)
		}
		hadOld = true
	}

	if err := os.Rename(tmp, dst); err != nil {
		if hadOld {
			os.Rename(old, dst) // 尽力回滚，让旧目录先回来
		}
		os.RemoveAll(tmp)
		return fmt.Errorf("install new destination: %w", err)
	}

	if hadOld {
		// 新数据已成功就位，清理旧目录失败不影响结果。
		_ = os.RemoveAll(old)
	}
	return nil
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// 补上属主读写位：恢复出来的配置若沿袭备份的只读权限，用户就改不动了。
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		return copyFile(p, target)
	})
}

// ---------------------------------------------------------------- 打开配置

// OpenMode 决定用哪一类程序打开解析出来的路径，对应 oxidizer 的
// edf / tedf / brf 三个命令。
type OpenMode int

const (
	InEditor     OpenMode = iota // $EDITOR，默认 code
	InTermEditor                 // $EDITOR_T，默认 vi
	InPager                      // bat / less，目录用 lsd / ls
)

const (
	defaultEditor = "code"
	defaultTerm   = "vi"
)

// Path 按 key 解析出要打开的文件。
// 三种键与 grit file 的口径一致：element 键、bk 开头的备份键；
// gr 开头的内嵌模板没有磁盘位置，只能先 catalyze。
func (s Set) Path(key string) (string, error) {
	if strings.HasPrefix(key, "bk") {
		rel, ok := s.Oxide[key]
		if !ok || rel == "" {
			return "", fmt.Errorf("no oxides entry %q", key)
		}
		if s.Backup == "" {
			return "", errors.New("oxide_folder is not set")
		}
		p := ospath.Join(s.Backup, rel, s.IsWin)
		if err := checkWithin(s.Backup, p); err != nil {
			return "", err
		}
		return p, nil
	}
	if _, isTemplate := s.Oxygen[key]; isTemplate && strings.HasPrefix(key, "gr") {
		return "", fmt.Errorf("%s is an embedded default template: run `grit file catalyze %s` first, then edit the target",
			key, strings.TrimPrefix(key, "gr"))
	}
	p, ok := s.Element[key]
	if !ok || p == "" {
		return "", fmt.Errorf("no element entry for %q", key)
	}
	return p, nil
}

// Open 把 keys 逐个交给外部程序，单个失败不影响其余。
// 目录不存在时照常打开：编辑一个尚未创建的配置文件是常规操作，
// 编辑器自己会建文件；父目录在这里补齐，避免编辑器报「路径不存在」。
func Open(s Set, mode OpenMode, keys []string, opt Options) error {
	if len(keys) == 0 {
		return fmt.Errorf("no keys given")
	}
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	failed := 0
	for _, key := range keys {
		p, err := s.Path(key)
		if err != nil {
			failed++
			fmt.Fprintf(opt.Out, "%-7s %-4s skip: %v\n", "open", key, err)
			continue
		}
		if opt.DryRun {
			fmt.Fprintf(opt.Out, "[dry] %-7s %-4s %s\n", "open", key, p)
			continue
		}
		if err := openPath(mode, p); err != nil {
			failed++
			fmt.Fprintf(opt.Out, "%-7s %-4s error: %v\n", "open", key, err)
			continue
		}
		fmt.Fprintf(opt.Out, "%-7s %-4s %s\n", "open", key, p)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d failed", failed, len(keys))
	}
	return nil
}

func openPath(mode OpenMode, p string) error {
	info, statErr := os.Stat(p)
	isDir := statErr == nil && info.IsDir()

	argv, err := openArgv(mode, p, isDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("create parent: %w", err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", argv[0], err)
	}
	return nil
}

// openArgv 决定用哪个程序打开 p。选择规则与 oxidizer 一致：
// 编辑器看 $EDITOR / $EDITOR_T，浏览优先花哨实现、退到系统自带。
func openArgv(mode OpenMode, p string, isDir bool) ([]string, error) {
	switch mode {
	case InPager:
		if isDir {
			prog := firstProgram("lsd", "exa", "ls")
			if prog == nil {
				return nil, errors.New("no directory lister in PATH (lsd, exa, ls)")
			}
			return append(prog, "-l", p), nil
		}
		prog := firstProgram("bat", "most", "less", "more")
		if prog == nil {
			return nil, errors.New("no pager in PATH (bat, most, less, more)")
		}
		return append(prog, p), nil
	case InTermEditor:
		if isDir {
			return nil, fmt.Errorf("%s is a directory, not a file", p)
		}
		prog := splitProgram(os.Getenv("EDITOR_T"), defaultTerm)
		if prog == nil {
			return nil, fmt.Errorf("no terminal editor: set $EDITOR_T or install %s", defaultTerm)
		}
		return append(prog, p), nil
	default:
		if isDir {
			return nil, fmt.Errorf("%s is a directory, not a file", p)
		}
		prog := splitProgram(os.Getenv("EDITOR"), defaultEditor)
		if prog == nil {
			return nil, fmt.Errorf("no editor: set $EDITOR or install %s", defaultEditor)
		}
		return append(prog, p), nil
	}
}

// lookPath 是为测试留的注入点。分页器与目录列表器按 PATH 挑，
// 直接查真实 PATH 会让同一用例在这台机器绿、那台机器红。
var lookPath = exec.LookPath

// firstProgram 返回 PATH 里第一个可用的程序，全都没有时返回 nil。
func firstProgram(candidates ...string) []string {
	for _, c := range candidates {
		if _, err := lookPath(c); err == nil {
			return []string{c}
		}
	}
	return nil
}

// splitProgram 拆 "C:\Program Files\app\code.exe" --wait 这类值：
// 引号内允许空格，其余按空白切分。
func splitProgram(value, fallback string) []string {
	if strings.TrimSpace(value) == "" {
		if _, err := lookPath(fallback); err != nil {
			return nil
		}
		return []string{fallback}
	}
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range value {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		return []string{fallback}
	}
	return out
}
