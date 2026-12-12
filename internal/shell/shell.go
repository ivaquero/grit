// Package shell 把「平台与 shell 语法差异」全部吸收在渲染层。
// 上层只认识 alias / state / export 这些概念，不关心 bash 还是 PowerShell。
package shell

import (
	"fmt"
	"strings"
)

// Shell 是一套目标 shell 的代码生成器。
type Shell interface {
	// Name 是 grit 内部标识，也是写进 GRIT_SHELL 的值。
	Name() string
	// Interpreter 是给外部工具用的 shell 名（conda shell.<x>）。
	Interpreter() string
	// Alias 生成一条纯转发命令。
	Alias(name, cmd string) string
	// State 生成一个走 eval 通道的包装函数。
	State(cmdName, plugin, action string) string
	// Export 生成一条环境变量赋值。
	Export(key, value string) string
	// ExportDefault 只在变量未设置时赋值，用于 EDITOR 这类
	// 「用户自己配过就不该覆盖」的默认值。
	ExportDefault(key, value string) string
	// Unset 生成一条环境变量删除。
	// 与 Export(key, "") 不同：空值会被下游当成「已设置但为空」。
	Unset(key string) string
	// Assoc 生成一个关联数组。
	Assoc(name string, pairs [][2]string) string
	// Source 生成 source 一行。
	Source(path string) string
	// Guard 把一段启动代码包在「程序存在才执行」的判断里。
	// grit 默认全量生成，第三方工具的 eval 片段必须自带这层保护，
	// 否则没装 zoxide / starship 的机器每次开 shell 都会报错。
	Guard(program, body string) string
	// CdIfDir 生成「目录存在就切过去」的语句，用于启动目录。
	// 目录不存在时静默跳过：一份配置在多台机器上共用是常态。
	CdIfDir(path string) string
	// Quote 把值转成该 shell 的字面量。
	Quote(value string) string
}

// Get 按名字返回渲染器。
func Get(name string) (Shell, error) {
	switch strings.ToLower(name) {
	case "bash":
		return &posix{name: "bash", interp: "bash"}, nil
	case "zsh":
		return &posix{name: "zsh", interp: "zsh"}, nil
	case "pwsh", "powershell":
		return &pwsh{}, nil
	default:
		return nil, fmt.Errorf("unsupported shell %q (want bash, zsh or pwsh)", name)
	}
}

// splitArg 把 "conda install {0}" 拆成前缀与是否需要函数。
// 占位符在末尾时可以用 alias；在中间时必须用函数转发。
func splitArg(cmd string) (prefix string, needsFunc bool) {
	const ph = "{0}"
	i := strings.Index(cmd, ph)
	if i < 0 {
		return cmd, false
	}
	rest := strings.TrimSpace(cmd[i+len(ph):])
	if rest == "" {
		return strings.TrimSpace(cmd[:i]), false
	}
	return cmd, true
}

func posixQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func pwshQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// safeProgramName 判断一个名字能否直接写进 command -v / Get-Command。
// 带路径分隔符或 shell 元字符的值来自写坏的 requires，宁可不加保护
// 也不能把它拼进生成的代码里。
func safeProgramName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := r == '-' || r == '.' || r == '_' ||
			(r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}
