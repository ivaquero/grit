// Package complete 生成 shell 补全。
//
// 设计要点：补全脚本是静态的，候选值是动态的。
// 脚本只生成一次，每次按 TAB 都调用 `grit complete <context>`，
// 所以新增转换、element、插件之后不需要重新生成脚本。
package complete

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/custom"
	"github.com/ivaquero/grit/internal/juliamgr"
	"github.com/ivaquero/grit/internal/shell"
)

var subcommands = []string{
	"init", "state", "run", "file", "manifest", "hash", "bench", "shell", "doctor",
	"migrate", "self-update", "conv", "completion", "complete", "list", "version",
	"help",
}

var fileActions = []string{"backup", "restore", "catalyze", "propagate", "edit", "browse"}

var manifestActions = []string{"backup", "apply", "clean"}

var listTargets = []string{"aliases", "plugins", "elements", "keys", "conv", "oxides", "oxygen", "manifests"}

// Contexts 是 `grit complete` 接受的全部上下文。
func Contexts() []string {
	return []string{
		"subcommands", "actions", "keys", "plugins", "converts", "ports",
		"shells", "list-targets", "state-actions", "run-plugins", "run-actions",
		"manifest-actions", "manifest-tools", "julia-envs",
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

// Candidates 按目标 shell（GRIT_SHELL，缺省 bash）取候选值。
// 调用方若已从 resolveContext 拿到 isWin，应直接用 CandidatesFor，
// 免得两处对同一个 shell 给出不同答案。
func Candidates(ctx string, cfg *config.Config, cu *custom.Config, extra ...string) ([]string, error) {
	sh, err := shell.Get(os.Getenv("GRIT_SHELL"))
	return CandidatesFor(ctx, cfg, cu, err == nil && sh.Name() == "pwsh", extra...)
}

// CandidatesFor 返回某个上下文下的候选值，目标 shell 的路径风格由 isWin 显式给出。
// extra 用于需要额外参数的上下文：state-actions 取插件名。
// cfg / cu 允许为 nil：NeedsConfig / NeedsCustom 的承诺在这里统一兑现，
// 空表退化成空候选而不是 panic，调用方不需要逐 case 判空。
func CandidatesFor(ctx string, cfg *config.Config, cu *custom.Config, isWin bool, extra ...string) ([]string, error) {
	if cfg == nil {
		cfg = &config.Config{}
	}
	if cu == nil {
		cu = &custom.Config{}
	}
	switch ctx {
	case "subcommands":
		return slices.Clone(subcommands), nil
	case "actions":
		return slices.Clone(fileActions), nil
	case "manifest-actions":
		return slices.Clone(manifestActions), nil
	case "list-targets":
		return slices.Clone(listTargets), nil
	case "shells":
		return []string{"bash", "zsh", "pwsh"}, nil

	case "manifest-tools":
		out := make([]string, 0, len(cfg.Manifests))
		for _, m := range cfg.Manifests {
			out = append(out, m.Tool)
		}
		slices.Sort(out)
		return out, nil

	case "keys":
		return elementKeys(cfg, isWin), nil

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
		// 声明了 [run] 的插件要走 grit run；含环境槽位的 [actions] 也算，
		// 因为它们的别名在 grit init 里就生成成 `grit run <plugin> <key> {0}`。
		// 判定与 config.Plugin.HasEnvActions 共用，不在这里重复模板规则。
		out := make([]string, 0, len(cfg.Order))
		for _, name := range cfg.Order {
			p := cfg.Plugins[name]
			if len(p.Run) > 0 || p.HasEnvActions() {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out, nil

	case "run-actions", "state-actions":
		// 第二层要插件名；缺失时静默返回空，避免打断用户输入。
		if len(extra) == 0 {
			return nil, nil
		}
		p, ok := cfg.Plugin(extra[0])
		if !ok {
			return nil, nil
		}
		if ctx == "state-actions" {
			return slices.Sorted(maps.Keys(p.State)), nil
		}
		// run 的 key 就是完整命令名，不需要再拼 abbr。
		// [actions] 的 key 也要一起给出：含环境槽位的动作（cls / cup 这类）
		// 在 grit init 里生成的别名就是 `grit run <plugin> <key>`，
		// 只列 [run] 会让 TAB 漏掉这些实际能用的入口。
		out := slices.Sorted(maps.Keys(p.Run))
		out = append(out, slices.Sorted(maps.Keys(p.Actions))...)
		slices.Sort(out)
		return slices.Compact(out), nil

	case "julia-envs":
		return juliamgr.ShortcutNames(cu, isWin), nil
	}
	return nil, fmt.Errorf("unknown completion context %q", ctx)
}

// elementKeys 只给出当前平台实际存在的 element。
// 判定走 Element.Path，registry 里的 {conf} / ${VAR} 记号在这里只判「有没有声明」，
// 环境变量缺失导致展开失败的项仍会出现在候选里——补全多一个候选，
// 比因为一次 env 读取失败而让常用键凭空消失更可用。
func elementKeys(cfg *config.Config, isWin bool) []string {
	out := make([]string, 0, len(cfg.Elements))
	for _, e := range cfg.Elements {
		if e.Path(isWin) == "" {
			continue
		}
		out = append(out, e.Key)
	}
	slices.Sort(out)
	return out
}
