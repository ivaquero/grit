// Package complete 生成 shell 补全。
//
// 设计要点：补全脚本是静态的，候选值是动态的。
// 脚本只生成一次，每次按 TAB 都调用 `grit complete <context>`，
// 所以新增转换、element、插件之后不需要重新生成脚本。
package complete

import (
	"fmt"
	"maps"
	"runtime"
	"slices"

	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/custom"
	"github.com/ivaquero/grit/internal/juliamgr"
)

var subcommands = []string{
	"init", "state", "run", "file", "shell", "doctor",
	"migrate", "self-update", "conv", "completion", "complete", "list", "version",
}

var fileActions = []string{"backup", "restore", "catalyze", "propagate"}

var listTargets = []string{"aliases", "plugins", "elements", "keys", "conv"}

// Contexts 是 `grit complete` 接受的全部上下文。
func Contexts() []string {
	return []string{
		"subcommands", "actions", "keys", "plugins", "converts", "ports",
		"shells", "list-targets", "state-actions", "run-plugins", "run-actions",
		"julia-envs",
	}
}

// NeedsConfig / NeedsCustom 声明每个上下文真正依赖的数据。
// 每次 TAB 都会调用 grit complete，让调用方据此按需加载：
// 4 个上下文两者都不用，8 个只用内嵌配置，只有 ports / julia-envs 读用户配置。
// 返回 false 表示 Candidates 完全不访问对应参数，传 nil 也安全。
func NeedsConfig(ctx string) bool {
	switch ctx {
	case "subcommands", "actions", "list-targets", "shells":
		return false
	default:
		return true
	}
}

func NeedsCustom(ctx string) bool {
	switch ctx {
	case "ports", "julia-envs":
		return true
	default:
		return false
	}
}

// Candidates 返回某个上下文下的候选值。
// extra 用于需要额外参数的上下文：state-actions 取插件名。
func Candidates(ctx string, cfg *config.Config, cu *custom.Config, extra ...string) ([]string, error) {
	switch ctx {
	case "subcommands":
		return append([]string(nil), subcommands...), nil
	case "actions":
		return append([]string(nil), fileActions...), nil
	case "list-targets":
		return append([]string(nil), listTargets...), nil
	case "shells":
		return []string{"bash", "zsh", "pwsh"}, nil

	case "keys":
		return elementKeys(cfg), nil

	case "plugins":
		return slices.Sorted(slices.Values(cfg.Order)), nil

	case "converts":
		seen := map[string]bool{}
		out := make([]string, 0, len(cfg.Converts))
		for _, cv := range cfg.Converts {
			if seen[cv.Name] {
				continue
			}
			seen[cv.Name] = true
			out = append(out, cv.Name)
		}
		slices.Sort(out)
		return out, nil

	case "ports":
		return slices.Sorted(maps.Keys(cu.ProxyPorts)), nil

	case "run-plugins":
		// 只有声明了 [run] 的插件才需要通过 grit run 调用。
		out := make([]string, 0, len(cfg.Order))
		for _, name := range cfg.Order {
			if len(cfg.Plugins[name].Run) > 0 {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out, nil

	case "run-actions":
		// 第二层要插件名；缺失时静默返回空，避免打断用户输入。
		if len(extra) == 0 || cfg == nil {
			return nil, nil
		}
		p, ok := cfg.Plugin(extra[0])
		if !ok {
			return nil, nil
		}
		// run 的 key 就是完整命令名，不需要再拼 abbr。
		return slices.Sorted(maps.Keys(p.Run)), nil

	case "state-actions":
		// 没有插件名时静默返回空：补全过程里报错只会打断用户输入。
		if len(extra) == 0 || cfg == nil {
			return nil, nil
		}
		p, ok := cfg.Plugin(extra[0])
		if !ok {
			return nil, nil
		}
		return slices.Sorted(maps.Keys(p.State)), nil

	case "julia-envs":
		return juliamgr.ShortcutNames(cu, runtime.GOOS == "windows"), nil
	}
	return nil, fmt.Errorf("unknown completion context %q", ctx)
}

// elementKeys 只给出当前平台实际存在的 element。
func elementKeys(cfg *config.Config) []string {
	out := make([]string, 0, len(cfg.Elements))
	for _, e := range cfg.Elements {
		if runtime.GOOS == "windows" && e.Win == "" {
			continue
		}
		if runtime.GOOS != "windows" && e.Unix == "" {
			continue
		}
		out = append(out, e.Key)
	}
	slices.Sort(out)
	return out
}
