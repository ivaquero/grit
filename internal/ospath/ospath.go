// Package ospath 统一路径展开与风格归一。
// 目标 shell 决定路径风格：Windows 上的 Git Bash 需要 POSIX 风格的路径。
package ospath

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// ToSlash 无条件把反斜杠换成正斜杠。
// 不用 filepath.ToSlash：它只在 Windows 宿主上替换，
// 于是同一段代码在 Linux / macOS 上对 "C:\a\b" 会原样放过，
// 三平台行为不一致。
func ToSlash(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}

// FromSlash 无条件把正斜杠换成反斜杠，与 ToSlash 严格对称。
// 不用 filepath.FromSlash：它只在 Windows 宿主上替换，非 Windows 宿主上是恒等，
// 会让「目标 shell 是 Windows」的生成结果依赖 CI/用户宿主而漂移。
func FromSlash(p string) string {
	return strings.ReplaceAll(p, "/", `\`)
}

// Norm 把路径归一成目标平台的风格。
func Norm(p string, isWin bool) string {
	p = ToSlash(p)
	if isWin {
		return FromSlash(p)
	}
	return p
}

// isAbs 判断绝对路径，同时认 Windows 的盘符与 UNC 形式，
// 这样 "C:\x" 在非 Windows 宿主上也不会被当成相对路径拼上主目录。
func isAbs(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && p[2] == '/'
}

// Conf 展开声明式路径里的三类记号，然后交给 Expand 归一风格：
//
//	{conf}   → 配置根目录（与 GRIT 环境变量 / os.UserConfigDir 同源）
//	${NAME}  → 环境变量，用于 Windows 的 %LOCALAPPDATA% / %APPDATA% 这类系统位置
//	~/相对    → 用户主目录
//
// 记号无法解析（配置根为空、环境变量未设置）时返回空串，而不是留下半截路径：
// 调用方一律按「该平台没有这一项」跳过，宁可少一个 element 也不能写出
// "/Packages/.../settings.json" 这种指向不存在的目录、却看起来合法的路径。
func Conf(p string, confDir string, isWin bool) string {
	if p == "" {
		return ""
	}
	if strings.Contains(p, "{conf}") {
		if confDir == "" {
			return ""
		}
		p = strings.ReplaceAll(p, "{conf}", ToSlash(confDir))
	}
	if strings.Contains(p, "${") {
		resolved, ok := expandEnv(p)
		if !ok {
			return ""
		}
		p = resolved
	}
	return Expand(p, isWin)
}

// expandEnv 就地替换 ${NAME}，任一变量未设置即整体失败。
func expandEnv(p string) (string, bool) {
	var b strings.Builder
	for {
		i := strings.Index(p, "${")
		if i < 0 {
			b.WriteString(p)
			return b.String(), true
		}
		j := strings.Index(p[i:], "}")
		if j < 0 {
			return "", false // 花括号不闭合，视为写坏的声明
		}
		name := p[i+2 : i+j]
		if !ValidEnvName(name) {
			return "", false
		}
		v, ok := os.LookupEnv(name)
		if !ok || v == "" {
			return "", false
		}
		b.WriteString(p[:i])
		b.WriteString(ToSlash(v))
		p = p[i+j+1:]
	}
}

// ValidEnvName 判断是否是 POSIX/Windows 通用的环境变量名：字母或下划线开头，
// 后续仅字母、数字、下划线。这是两种 shell 都能安全用作变量名的交集，
// ${VAR} 记号解析与 grit shell export 的键校验共用这一份口径。
func ValidEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// Expand 展开 ~ 与相对路径，然后归一风格。
// 相对路径相对于用户主目录，与 grit 原有语义一致。
func Expand(p string, isWin bool) string {
	if p == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		h := ToSlash(home)
		q := ToSlash(p)
		switch {
		case q == "~":
			p = h
		case strings.HasPrefix(q, "~/"):
			p = h + "/" + strings.TrimPrefix(q, "~/")
		case !isAbs(q):
			p = h + "/" + q
		default:
			p = q
		}
	}
	return Norm(p, isWin)
}

// Join 拼接路径，并按目标 shell 的风格输出。
// 不用 filepath.Join：它总是输出宿主风格，会让 bash 侧看到反斜杠。
func Join(base, rel string, isWin bool) string {
	if base == "" {
		return ""
	}
	p := path.Join(ToSlash(base), ToSlash(rel))
	if isWin {
		return FromSlash(p)
	}
	return p
}

// RealPath 把路径解析成绝对路径并尽量跟随符号链接，用于归属/等价判定。
// 目标文件可能尚不存在（写入前的 dst），此时解析最近的存在祖先再拼回剩余段；
// 这样指向目录外的符号链接仍能显出真实落点。任何无法解析的情况退回绝对路径，
// 绝不返回空——归属判定宁可保守拒绝，也不能静默放行。
func RealPath(p string) string {
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{filepath.Base(cur)}, tail...)
			return filepath.Clean(filepath.Join(append([]string{resolved}, parts...)...))
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	return abs
}

// Within 判断 target 是否位于 base 之下（含 base 本身，不含同级）。
// Windows 文件系统大小写不敏感：filepath.Rel 不做大小写折叠，
// 会让 C:\Users\Foo\Code 与 c:\users\foo\Code\Cache 被误判为不相关，
// 因此先按宿主平台折叠再比较。宿主平台用 runtime.GOOS 而非目标 shell：
// 归属判定针对真实文件系统，与生成路径的风格无关。
// macOS 只在折叠与不折叠之间二选一：卷可能是大小写敏感格式（APFS case-sensitive），
// 折叠会把两个真实不同的目录误判成同一个，方向上等于放行越界——所以这里
// 宁可保持大小写敏感，误判的后果是 fail-closed 拒绝一次合法操作，可恢复。
func Within(base, target string) bool {
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		target = strings.ToLower(target)
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// GuardRoot 拒绝把根目录、盘符根或主目录本身当作操作目标。
// filemgr 与 vscode 共用这一口径，避免两处各写一份且行为漂移。
func GuardRoot(p string) error {
	clean := filepath.Clean(p)
	if clean == "." || clean == string(filepath.Separator) {
		return fmt.Errorf("refusing to use %s", clean)
	}
	if vol := filepath.VolumeName(clean); vol != "" && clean == vol {
		return fmt.Errorf("refusing to use drive root %s", clean)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if strings.EqualFold(filepath.Clean(home), clean) {
			return errors.New("refusing to use the home directory itself")
		}
	}
	return nil
}
