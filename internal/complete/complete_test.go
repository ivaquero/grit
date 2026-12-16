package complete

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/custom"
)

func TestCandidatesSubcommands(t *testing.T) {
	got, err := Candidates("subcommands", &config.Config{}, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"init", "file", "conv", "list"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing subcommand %q in %v", want, got)
		}
	}
}

// tomd 有两条规则（pandoc 与 jupytext），补全只能出现一次。
func TestCandidatesConvertsAreDeduplicated(t *testing.T) {
	cfg := &config.Config{Converts: []config.Convert{
		{Name: "tomd", Ext: "md", Tool: "pandoc"},
		{Name: "tomd", Ext: "md", Tool: "jupytext", InExt: "ipynb"},
		{Name: "tohtml", Ext: "html", Tool: "pandoc"},
	}}
	got, err := Candidates("converts", cfg, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %v, want 2 unique conversions", got)
	}
}

// 只提供当前平台真实存在的 element。
func TestCandidatesElementKeysFilterByPlatform(t *testing.T) {
	cfg := &config.Config{Elements: []config.Element{
		{Key: "both", Unix: "/a", Win: "C:/a"},
		{Key: "unixonly", Unix: "/b"},
		{Key: "winonly", Win: "C:/c"},
	}}
	// 这里测的是列过滤本身，显式传入宿主风格；目标 shell 的覆盖见下一个测试。
	got, err := CandidatesFor("keys", cfg, &custom.Config{}, runtime.GOOS == "windows")
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(got, "both") {
		t.Fatal("universal element missing")
	}
	if runtime.GOOS == "windows" {
		if !slices.Contains(got, "winonly") || slices.Contains(got, "unixonly") {
			t.Fatalf("windows filter wrong: %v", got)
		}
	} else {
		if !slices.Contains(got, "unixonly") || slices.Contains(got, "winonly") {
			t.Fatalf("unix filter wrong: %v", got)
		}
	}
}

func TestCandidatesPorts(t *testing.T) {
	cu := &custom.Config{ProxyPorts: map[string]int{"c": 7890, "m": 7898}}
	got, err := Candidates("ports", &config.Config{}, cu)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "c" || got[1] != "m" {
		t.Fatalf("got %v", got)
	}
}

func TestCandidatesUnknownContext(t *testing.T) {
	if _, err := Candidates("nope", &config.Config{}, &custom.Config{}); err == nil {
		t.Fatal("expected an error for an unknown context")
	}
}

// state 的第二层补全需要插件名；插件不存在时静默返回空。
func TestCandidatesStateActions(t *testing.T) {
	cfg := &config.Config{
		Plugins: map[string]*config.Plugin{
			"julia": {Name: "julia", Abbr: "jl", State: map[string]string{"jeq": "x", "jleat": "y"}},
		},
	}
	got, err := Candidates("state-actions", cfg, &custom.Config{}, "julia")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "jeq" || got[1] != "jleat" {
		t.Fatalf("got %v", got)
	}

	for _, extra := range [][]string{nil, {"ghost"}} {
		got, err := Candidates("state-actions", cfg, &custom.Config{}, extra...)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("extra=%v: got %v", extra, got)
		}
	}
}

func TestCandidatesJuliaEnvs(t *testing.T) {
	cu := &custom.Config{Env: custom.Env{Julia: map[string]string{"t": "/tmp/t", "b": "/tmp/b"}}}
	got, err := Candidates("julia-envs", &config.Config{}, cu)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "b" || got[1] != "t" {
		t.Fatalf("got %v", got)
	}
}

// 补全必须跟随目标 shell，而不是宿主系统：Windows 上用 Git Bash 时，
// jlis 实际读 [env.julia]，补全却提示 [env.julia_win] 的名字就会误导。
func TestCandidatesFollowTargetShell(t *testing.T) {
	t.Setenv("GRIT_SHELL", "bash")
	cu := &custom.Config{Env: custom.Env{
		Julia:    map[string]string{"unixenv": "/tmp/u"},
		JuliaWin: map[string]string{"winenv": "C:/w"},
	}}
	got, err := Candidates("julia-envs", &config.Config{}, cu)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got, "unixenv") || slices.Contains(got, "winenv") {
		t.Fatalf("target shell is bash, but candidates are %v", got)
	}
}

// grit run 的两层补全：先给声明了 [run] 的插件名，再给该插件的命令名。
func TestCandidatesRun(t *testing.T) {
	cfg := &config.Config{
		Order: []string{"julia", "scoop"},
		Plugins: map[string]*config.Plugin{
			"julia": {Name: "julia", Abbr: "jl", Run: map[string]config.Run{
				"jlis":  {Runner: "julia", Op: "add"},
				"jleat": {Runner: "julia", Op: "activate", State: true},
			}},
			"scoop": {Name: "scoop", Abbr: "sc", Actions: map[string]string{"is": "scoop install {0}"}},
		},
	}

	plugins, err := Candidates("run-plugins", cfg, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// 只有 [run] 非空的插件才需要通过 grit run 调用。
	if len(plugins) != 1 || plugins[0] != "julia" {
		t.Fatalf("got %v", plugins)
	}

	acts, err := Candidates("run-actions", cfg, &custom.Config{}, "julia")
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) != 2 || acts[0] != "jleat" || acts[1] != "jlis" {
		t.Fatalf("got %v", acts)
	}

	for _, extra := range [][]string{nil, {"ghost"}} {
		got, err := Candidates("run-actions", cfg, &custom.Config{}, extra...)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("extra=%v: got %v", extra, got)
		}
	}
}

// 新增子命令必须出现在第一层补全里；工具名不再作为子命令出现。
func TestSubcommandsCoverNewCommands(t *testing.T) {
	got, err := Candidates("subcommands", &config.Config{}, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run", "doctor", "hash", "bench"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing subcommand %q", want)
		}
	}
	for _, banned := range []string{"julia", "vscode"} {
		if slices.Contains(got, banned) {
			t.Fatalf("%q must not be a subcommand", banned)
		}
	}
	// 脚本里出现的每个上下文都必须真实存在。
	ctxs := Contexts()
	for _, c := range []string{"state-actions", "run-plugins", "run-actions", "julia-envs"} {
		if !slices.Contains(ctxs, c) {
			t.Fatalf("context %q not registered", c)
		}
	}
}

// 三份脚本都必须非空且包含对应的注册方式。
func TestScripts(t *testing.T) {
	cases := map[string]string{
		"bash": "complete -F",
		"zsh":  "compdef",
		"pwsh": "Register-ArgumentCompleter",
	}
	for name, marker := range cases {
		s, err := Script(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s == "" {
			t.Fatalf("%s: empty script", name)
		}
		if !strings.Contains(s, marker) {
			t.Fatalf("%s script does not contain %q", name, marker)
		}
	}
	if _, err := Script("fish"); err == nil {
		t.Fatal("expected an error for an unsupported shell")
	}
}

// 含环境槽位的动作在 grit init 里生成的别名是 `grit run <plugin> <key> {0}`，
// 补全的两层都必须跟着这条生成规则走，否则 TAB 列不出真实可用的入口。
func TestCandidatesRunCoversEnvActions(t *testing.T) {
	cfg := &config.Config{
		Order: []string{"conda", "zoxide"},
		Plugins: map[string]*config.Plugin{
			"conda": {Name: "conda", Abbr: "c", Actions: map[string]string{
				"ls": "{backend} list {envarg}",
				"is": "{backend} install {0}",
			}},
			"zoxide": {Name: "zoxide", Abbr: "z", Actions: map[string]string{"is": "zoxide add {0}"}},
		},
	}

	plugins, err := Candidates("run-plugins", cfg, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// zoxide 只有普通转发模板，alias 直接写死命令行，不该出现在 run 列表里。
	if len(plugins) != 1 || plugins[0] != "conda" {
		t.Fatalf("run-plugins: got %v", plugins)
	}

	acts, err := Candidates("run-actions", cfg, &custom.Config{}, "conda")
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) != 2 || acts[0] != "is" || acts[1] != "ls" {
		t.Fatalf("run-actions: got %v", acts)
	}
}

// NeedsConfig / NeedsCustom 承诺「返回 false 时传 nil 也安全」。补全在用户
// shell 里每次 TAB 都执行，任何上下文对 nil cfg/cu 都必须退化成空候选，
// 一次 panic 就是一次 TAB 失败。这里把所有上下文都过一遍。
func TestCandidatesNilSafe(t *testing.T) {
	for _, ctx := range Contexts() {
		if _, err := Candidates(ctx, nil, nil, "nonexistent-plugin"); err != nil {
			t.Fatalf("ctx %s: %v", ctx, err)
		}
	}
}
