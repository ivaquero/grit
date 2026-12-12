// Package juliamgr 实现 Julia 的环境管理与包操作。
//
// 它同时覆盖两层：
//   - L3（环境激活）：把项目路径写回父 shell 的 JULIA_PROJECT，
//     后续所有 julia 调用自动生效，不需要 --project=；
//   - L2（包操作）：把用户参数渲染成 Pkg 表达式再交给 julia 执行，
//     参数到 Julia 数组的转换无法用静态模板表达，必须在这里算。
//
// 「多前缀 + 复杂条件」指的是：同一个插件里有 jl 包操作、jleat 激活、
// jeq 退出三套命令名，而单 abbr 拼不出不规则的 jleat —— 所以环境动作
// 走 state 表的完整命令名，包操作走 abbr + key。
package juliamgr

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/ivaquero/grit/internal/custom"
	"github.com/ivaquero/grit/internal/manifest"
	"github.com/ivaquero/grit/internal/ospath"
	"github.com/pelletier/go-toml/v2"
)

// 环境动作：改变当前 shell 状态。
const (
	OpActivate   = "activate"
	OpDeactivate = "deactivate"
	OpCurrent    = "current"
	OpEnvs       = "envs"
)

// 包操作：交给 julia 子进程。
const (
	OpAdd      = "add"
	OpRm       = "rm"
	OpUpdate   = "update"
	OpPin      = "pin"
	OpFree     = "free"
	OpBuild    = "build"
	OpTest     = "test"
	OpStatus   = "status"
	OpGc       = "gc"
	OpLeaves   = "leaves"
	OpMaturity = "maturity"
)

// Ops 是执行器接受的全部操作，顺序即帮助与补全的顺序。
var Ops = []string{
	OpActivate, OpDeactivate, OpCurrent, OpEnvs,
	OpAdd, OpRm, OpUpdate, OpPin, OpFree, OpBuild, OpTest,
	OpStatus, OpGc, OpLeaves, OpMaturity,
}

// Valid 判断操作名是否合法。
func Valid(op string) bool {
	for _, o := range Ops {
		if o == op {
			return true
		}
	}
	return false
}

// NeedsPackages 判断操作是否必须带至少一个包名。
func NeedsPackages(op string) bool {
	switch op {
	case OpAdd, OpRm, OpPin, OpFree, OpBuild:
		return true
	}
	return false
}

// TakesNoPackages 判断操作是否不接受包名。
func TakesNoPackages(op string) bool {
	switch op {
	case OpStatus, OpGc:
		return true
	}
	return false
}

// Resolve 把短名 / 相对路径 / 绝对路径 / @named 归一成 julia 能接受的取值。
//
// 判定顺序即「复杂条件」的落点：
//  1. 空 → 当前 Julia 版本的共享环境 @vX.Y；
//  2. @ 开头 → 原样交给 julia（@name / @. 由 julia 自己解析）；
//  3. 命中 [env.julia] 短名 → 展开成路径；
//  4. 其余按路径处理，相对路径基于用户主目录。
func Resolve(name string, cu *custom.Config, isWin bool) (string, error) {
	if name == "" {
		return defaultSpec()
	}
	if strings.HasPrefix(name, "@") {
		return name, nil
	}
	if cu != nil {
		if v, ok := cu.EnvShortcuts("julia", isWin)[name]; ok && v != "" {
			name = v
		}
	}
	// 两段式：先按宿主风格展开，供 os.Stat 访问真实文件系统；再按目标 shell
	// 归一返回值，写进 sh.Export 时才是目标 shell 能识别的路径。
	// 只用 isWin 展开会在 Linux CI 上把 /tmp/x 变成 \tmp\x，stat 必然失败。
	host := ospath.Expand(name, runtime.GOOS == "windows")
	if host == "" {
		return "", fmt.Errorf("empty julia environment")
	}
	info, err := os.Stat(host)
	if err != nil {
		return "", fmt.Errorf("julia environment %q: %w", name, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("julia environment %q is not a directory", host)
	}
	return ospath.Norm(host, isWin), nil
}

// defaultSpec 返回当前 Julia 版本的共享环境。
// 用 julia 自己报版本，升级 Julia 之后不必改配置。
func defaultSpec() (string, error) {
	bin, err := exec.LookPath("julia")
	if err != nil {
		return "", fmt.Errorf("julia is required but was not found in PATH")
	}
	out, err := exec.Command(bin, "--startup-file=no", "-e",
		`print("v", VERSION.major, ".", VERSION.minor)`).Output()
	if err != nil {
		return "", fmt.Errorf("cannot determine the julia version: %w", err)
	}
	v := strings.TrimSpace(string(out))
	if v == "" {
		return "", fmt.Errorf("julia returned an empty version")
	}
	return "@" + v, nil
}

// Shortcuts 返回当前平台的 [env.julia] 短名表。
func Shortcuts(cu *custom.Config, isWin bool) map[string]string {
	if cu == nil {
		return nil
	}
	return cu.EnvShortcuts("julia", isWin)
}

// ShortcutNames 返回排序后的短名，供补全与 envs 使用。
func ShortcutNames(cu *custom.Config, isWin bool) []string {
	m := Shortcuts(cu, isWin)
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ProjectFile 返回环境对应的 Project.toml 路径。
// @ 开头的环境在 depot 下，其余是项目目录。
func ProjectFile(spec string) (string, error) {
	if strings.HasPrefix(spec, "@") {
		name := strings.TrimPrefix(spec, "@")
		if name == "" || name == "." {
			return "", fmt.Errorf("%q has no fixed project file", spec)
		}
		return filepath.Join(depot(), "environments", name, "Project.toml"), nil
	}
	return filepath.Join(spec, "Project.toml"), nil
}

// depot 返回 JULIA_DEPOT_PATH 的第一项，缺省是 ~/.julia。
func depot() string {
	if v := os.Getenv("JULIA_DEPOT_PATH"); v != "" {
		return strings.Split(v, string(os.PathListSeparator))[0]
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".julia"
	}
	return filepath.Join(home, ".julia")
}

// PkgExpr 把操作与包名渲染成一条 Julia 表达式。
func PkgExpr(op string, pkgs []string) (string, error) {
	arr := juliaArray(pkgs)

	switch op {
	case OpAdd:
		return "using Pkg; Pkg.add(" + arr + ")", nil
	case OpRm:
		return "using Pkg; Pkg.rm(" + arr + ")", nil
	case OpPin:
		return "using Pkg; Pkg.pin(" + arr + ")", nil
	case OpFree:
		return "using Pkg; Pkg.free(" + arr + ")", nil
	case OpBuild:
		return "using Pkg; Pkg.build(" + arr + ")", nil
	case OpUpdate:
		if len(pkgs) == 0 {
			return "using Pkg; Pkg.update()", nil
		}
		return "using Pkg; Pkg.update(" + arr + ")", nil
	case OpTest:
		if len(pkgs) == 0 {
			return "using Pkg; Pkg.test()", nil
		}
		return "using Pkg; Pkg.test(" + arr + ")", nil
	case OpStatus:
		return "using Pkg; Pkg.status()", nil
	case OpGc:
		return "using Pkg; Pkg.gc()", nil
	}
	return "", fmt.Errorf("unknown julia package operation %q", op)
}

// juliaArray 生成 Julia 的字符串数组字面量。
func juliaArray(pkgs []string) string {
	quoted := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		q := strings.ReplaceAll(p, `\`, `\\`)
		q = strings.ReplaceAll(q, `"`, `\"`)
		// Julia 双引号串会做 $/$(…) 插值：不转义 $，一个含 $(…) 的「包名」
		// 会被当表达式求值。字符串里 \$ 代表字面 $。反斜杠已在上一步转义完，
		// 这里补进去的反斜杠不会再被二次转义。
		q = strings.ReplaceAll(q, "$", `\$`)
		quoted = append(quoted, `"`+q+`"`)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// Options 控制子进程的输入输出。
type Options struct {
	Spec  string
	Stdin io.Reader
	Out   io.Writer
	Err   io.Writer
}

// RunPackage 在指定环境下执行一条 Pkg 操作。
func RunPackage(op string, pkgs []string, opt Options) error {
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Err == nil {
		opt.Err = io.Discard
	}
	expr, err := PkgExpr(op, pkgs)
	if err != nil {
		return err
	}
	bin, err := exec.LookPath("julia")
	if err != nil {
		return fmt.Errorf("julia is required but was not found in PATH")
	}

	args := []string{"--startup-file=no", "--quiet"}
	if opt.Spec != "" {
		args = append(args, "--project="+opt.Spec)
	}
	args = append(args, "--eval", expr)

	fmt.Fprintf(opt.Err, "julia %s\n", expr)
	cmd := exec.Command(bin, args...)
	cmd.Stdin = opt.Stdin
	cmd.Stdout = opt.Out
	cmd.Stderr = opt.Err
	return cmd.Run()
}

// Leaves 读取 Project.toml 的 [deps]，返回直接依赖名。
func Leaves(spec string) ([]string, error) {
	path, err := ProjectFile(spec)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var doc struct {
		Deps map[string]string `toml:"deps"`
	}
	if err := toml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	out := make([]string, 0, len(doc.Deps))
	for k := range doc.Deps {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// Maturity 统计 Manifest 里 0.x 版本包的比例，用于判断环境是否成熟。
type Maturity struct {
	Total    int
	Immature int
}

// Rate 返回成熟度百分比。
func (m Maturity) Rate() int {
	if m.Total == 0 {
		return 100
	}
	return 100 - m.Immature*100/m.Total
}

// CheckMaturity 解析环境目录下的 Manifest.toml。
func CheckMaturity(spec string) (Maturity, error) {
	project, err := ProjectFile(spec)
	if err != nil {
		return Maturity{}, err
	}
	path := filepath.Join(filepath.Dir(project), "Manifest.toml")
	b, err := os.ReadFile(path)
	if err != nil {
		return Maturity{}, fmt.Errorf("read %s: %w", path, err)
	}
	// Julia 的 Manifest 用 [[deps.X]] 这种数组表，每个包恰好一项。
	var doc struct {
		Deps map[string][]struct {
			Version string `toml:"version"`
		} `toml:"deps"`
	}
	if err := toml.Unmarshal(b, &doc); err != nil {
		return Maturity{}, fmt.Errorf("parse %s: %w", path, err)
	}

	var m Maturity
	for _, entries := range doc.Deps {
		for _, d := range entries {
			if d.Version == "" {
				continue
			}
			m.Total++
			if strings.HasPrefix(d.Version, "0.") {
				m.Immature++
			}
		}
	}
	return m, nil
}

// Manifest 执行 julia 环境的清单三件套，供 grit manifest 委派。
//
// 之所以要走 Go 而不是模板：julia 的「已装列表」是 Project.toml 的 [deps]，
// 读它需要理解 TOML，反向清理需要集合差集，两者都没法用一条命令行表达。
// 与 conda / brew 的 leaves 语义对齐——只算直接依赖，不碰传递依赖。
func Manifest(verb, slot, file string, cu *custom.Config, isWin bool, out, errw io.Writer, dry bool) error {
	spec, err := Resolve(slot, cu, isWin)
	if err != nil {
		return err
	}
	// 默认槽位落回当前版本的共享环境，与 oxidizer 的 base 对应。
	if slot == manifest.DefaultSlot || slot == manifest.DefaultEnv {
		spec, err = defaultSpec()
		if err != nil {
			return err
		}
	}

	switch verb {
	case manifest.Backup:
		pkgs, err := Leaves(spec)
		if err != nil {
			return err
		}
		if len(pkgs) == 0 {
			return fmt.Errorf("no direct dependencies in %s; %s left untouched", spec, file)
		}
		if dry {
			fmt.Fprintf(out, "# %d entries -> %s\n%s\n", len(pkgs), file, strings.Join(pkgs, "\n"))
			return nil
		}
		if err := manifest.WriteList(file, pkgs); err != nil {
			return err
		}
		fmt.Fprintf(out, "wrote %d entries to %s\n", len(pkgs), file)
		return nil

	case manifest.Apply:
		pkgs, err := manifest.ReadList(file)
		if err != nil {
			return err
		}
		if len(pkgs) == 0 {
			return fmt.Errorf("%s is empty: nothing to install", file)
		}
		if dry {
			expr, err := PkgExpr(OpAdd, pkgs)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "julia --project=%s -e %s\n", spec, expr)
			return nil
		}
		return RunPackage(OpAdd, pkgs, Options{Spec: spec, Out: out, Err: errw, Stdin: os.Stdin})

	case manifest.Clean:
		keep, err := manifest.ReadList(file)
		if err != nil {
			return fmt.Errorf("cannot read the kept list: %w", err)
		}
		current, err := Leaves(spec)
		if err != nil {
			return err
		}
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
		if len(doomed) == 0 {
			fmt.Fprintln(out, "nothing to remove")
			return nil
		}
		fmt.Fprintf(out, "removing %d package(s) missing from %s\n", len(doomed), filepath.Base(file))
		if dry {
			return nil
		}
		return RunPackage(OpRm, doomed, Options{Spec: spec, Out: out, Err: errw, Stdin: os.Stdin})
	}
	return fmt.Errorf("unknown manifest action %q", verb)
}
