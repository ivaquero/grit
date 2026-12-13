package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ivaquero/grit/internal/complete"
	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/custom"
	"github.com/ivaquero/grit/internal/doctor"
	"github.com/ivaquero/grit/internal/shell"
)

// main.go 是 1000+ 行的编排层，此前 0% 覆盖。这里锁定其中不依赖外部子进程、
// 可以纯函数化的关键逻辑：占位符渲染、平台匹配、执行器校验、字节格式化。
// 真正的风险面（生成给 shell eval 的字符串）尤其需要断言。

func mustShell(t *testing.T, name string) shell.Shell {
	t.Helper()
	sh, err := shell.Get(name)
	if err != nil {
		t.Fatalf("shell.Get(%q): %v", name, err)
	}
	return sh
}

// mustRender 渲染并终止于意外错误：只有 {self} 定位失败才会返回错误，
// 下面的用例都不含 {self}，出错即视为回归。
func mustRender(t *testing.T, sh shell.Shell, tmpl string, args []string) string {
	t.Helper()
	got, err := renderTemplate(sh, tmpl, args)
	if err != nil {
		t.Fatalf("renderTemplate(%q): %v", tmpl, err)
	}
	return got
}

func TestRenderTemplatePlaceholders(t *testing.T) {
	bash := mustShell(t, "bash")

	// {shell} 换成解释器名，{0} 换成逐个引号包裹的参数。
	got := mustRender(t, bash, "conda shell.{shell} activate {0}", []string{"kaggle"})
	if want := "conda shell.bash activate 'kaggle'"; got != want {
		t.Fatalf("render got %q want %q", got, want)
	}

	// 多个参数各自安全引号，空格不会把参数拆开。
	got = mustRender(t, bash, "echo {0}", []string{"a b", "c"})
	if want := "echo 'a b' 'c'"; got != want {
		t.Fatalf("multi-arg render got %q want %q", got, want)
	}

	// 无参数时，占位符连同前导空格一起去掉，模板退化成无参调用。
	got = mustRender(t, bash, "conda install {0}", nil)
	if want := "conda install"; got != want {
		t.Fatalf("no-arg render got %q want %q", got, want)
	}
}

// 用户参数必须整体交给 Quote 包裹，否则含单引号/命令分隔符的输入会被 shell 拆开执行。
func TestRenderTemplateQuotesInjection(t *testing.T) {
	bash := mustShell(t, "bash")
	hostile := "x'; rm -rf /; '"
	got := mustRender(t, bash, "conda activate {0}", []string{hostile})
	want := "conda activate " + bash.Quote(hostile)
	if got != want {
		t.Fatalf("render must delegate arg to Quote.\ngot  %q\nwant %q", got, want)
	}
}

func TestRenderTemplatePwshQuoting(t *testing.T) {
	pw := mustShell(t, "pwsh")
	got := mustRender(t, pw, "echo {0}", []string{"it's"})
	if want := "echo 'it''s'"; got != want {
		t.Fatalf("pwsh render got %q want %q", got, want)
	}
}

// {self} 定位成功时必须被替换；若失败则返回错误——两种情况都不能把 "{self}"
// 原样留在要交给 shell 执行的命令里（这正是本轮修复的点）。
func TestRenderTemplateSelf(t *testing.T) {
	bash := mustShell(t, "bash")
	got, err := renderTemplate(bash, "{self} complete keys", nil)
	if err != nil {
		t.Skipf("os.Executable unavailable in this environment: %v", err)
	}
	if strings.Contains(got, "{self}") {
		t.Fatalf("rendered command still contains {self}: %q", got)
	}
	if !strings.Contains(got, "complete keys") {
		t.Fatalf("unexpected render: %q", got)
	}
	// Windows 上的 bash / zsh 里反斜杠是转义符，自路径必须用斜杠形式；
	// pwsh 保持原生形式，不做转换。
	if runtime.GOOS == "windows" {
		if strings.Contains(got, `\`) {
			t.Fatalf("posix render keeps a windows path: %q", got)
		}
		pwsh := mustShell(t, "pwsh")
		g, err := renderTemplate(pwsh, "{self} shell profile", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(g, ":\\") {
			t.Fatalf("pwsh render should keep the native path: %q", g)
		}
	}
}

// {self} 在 PowerShell 里必须带调用运算符，否则整条命令解析不过去。
func TestRenderTemplateSelfNeedsCallOperator(t *testing.T) {
	pwsh := mustShell(t, "pwsh")
	got, err := renderTemplate(pwsh, "{self} shell export -d '2' K {0}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "& ") {
		t.Fatalf("pwsh self must be callable, got %q", got)
	}
	bash := mustShell(t, "bash")
	g, err := renderTemplate(bash, "{self} shell profile", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(g, "&") || strings.Contains(g, " & ") {
		t.Fatalf("posix self must not carry a call operator: %q", g)
	}
}

func TestMatchesOS(t *testing.T) {
	if !matchesOS("") {
		t.Fatal("empty os must match every platform")
	}
	if !matchesOS(runtime.GOOS) {
		t.Fatalf("runtime.GOOS %q must match", runtime.GOOS)
	}
	if matchesOS("not-a-real-os") {
		t.Fatal("bogus os must not match")
	}
}

func TestSortedKeysAndRunKeys(t *testing.T) {
	got := sortedKeys(map[string]string{"b": "2", "a": "1", "c": "3"})
	if strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("sortedKeys = %v", got)
	}

	run := map[string]config.Run{
		"jlis":  {Runner: "julia", Op: "add"},
		"jleat": {Runner: "julia", Op: "activate", State: true},
		"jlmt":  {Runner: "julia", Op: "maturity"},
	}
	// 直接执行通道（state=false）与 eval 通道（state=true）互斥且各自有序。
	if got := strings.Join(sortedRunKeys(run, false), ","); got != "jlis,jlmt" {
		t.Fatalf("non-state run keys = %q", got)
	}
	if got := strings.Join(sortedRunKeys(run, true), ","); got != "jleat" {
		t.Fatalf("state run keys = %q", got)
	}
}

// checkRunners 必须在生成前拒绝未知执行器，
// 否则会产生一条一调用就报 unknown runner 的坏别名。
func TestCheckRunners(t *testing.T) {
	valid := &config.Config{
		Order: []string{"p"},
		Plugins: map[string]*config.Plugin{"p": {Name: "p", Run: map[string]config.Run{
			"pa": {Runner: runnerJulia, Op: "add"},
			"pv": {Runner: runnerVSCode, Op: "clean"},
		}}},
	}
	if err := checkRunners(valid); err != nil {
		t.Fatalf("known runners must pass: %v", err)
	}

	bad := &config.Config{
		Order: []string{"p"},
		Plugins: map[string]*config.Plugin{"p": {Name: "p", Run: map[string]config.Run{
			"px": {Runner: "nonexistent", Op: "x"},
		}}},
	}
	err := checkRunners(bad)
	if err == nil || !strings.Contains(err.Error(), "unknown runner") {
		t.Fatalf("unknown runner must error, got %v", err)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1048576, "1.0 MiB"},
		{1073741824, "1.0 GiB"},
	}
	for _, c := range cases {
		if got := humanBytes(c.n); got != c.want {
			t.Errorf("humanBytes(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// flagSet 是全部子命令共用的解析器，它的每条规则都必须确定：
// 布尔开关、别名取值、位置参数收集、未知短横线开关报错、缺值报错、-- 透传。
func TestFlagSetParse(t *testing.T) {
	build := func() *flagSet {
		return newFlagSet().
			Value("shell", "-s").
			Bool("dry-run", "-n").
			Bool("force", "-f")
	}

	// 别名取值 + 长/短布尔 + 位置参数混排。
	f := build()
	if err := f.parse([]string{"-s", "zsh", "--dry-run", "bkzs", "-f", "bkg"}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if f.value("shell") != "zsh" {
		t.Errorf("shell = %q, want zsh", f.value("shell"))
	}
	if !f.has("dry-run") || !f.has("force") {
		t.Errorf("bools: dry-run=%v force=%v", f.has("dry-run"), f.has("force"))
	}
	if got := strings.Join(f.Pos, ","); got != "bkzs,bkg" {
		t.Errorf("Pos = %q, want bkzs,bkg", got)
	}

	// 未登记的短横线开关是拼写错误，必须报错而非静默吞掉。
	f = build()
	if err := f.parse([]string{"--shel", "zsh"}); err == nil ||
		!strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("unknown flag must error, got %v", err)
	}

	// 带值开关缺少值必须报错。
	f = build()
	if err := f.parse([]string{"-s"}); err == nil ||
		!strings.Contains(err.Error(), "needs a value") {
		t.Errorf("missing value must error, got %v", err)
	}

	// -- 之后一律按位置参数处理，即便看起来像开关。
	f = build()
	if err := f.parse([]string{"--", "-n", "--force"}); err != nil {
		t.Fatalf("after -- must not error: %v", err)
	}
	if f.has("dry-run") || f.has("force") {
		t.Error("tokens after -- must not be consumed as flags")
	}
	if got := strings.Join(f.Pos, ","); got != "-n,--force" {
		t.Errorf("Pos after -- = %q, want -n,--force", got)
	}
}

// rejectPositional 给不接受位置参数的命令兜底：多余 token 立即报错。
func TestFlagSetRejectPositional(t *testing.T) {
	f := newFlagSet().Bool("strict")
	if err := f.parse([]string{"--strict", "oops"}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := f.rejectPositional(); err == nil ||
		!strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("rejectPositional got %v, want an unexpected-argument error", err)
	}

	clean := newFlagSet().Bool("strict")
	if err := clean.parse([]string{"--strict"}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := clean.rejectPositional(); err != nil {
		t.Fatalf("no positional args must pass, got %v", err)
	}
}

// resolveShell 的回退链：显式参数 > GRIT_SHELL > bash。
func TestResolveShellPrecedence(t *testing.T) {
	sh, err := resolveShell("zsh")
	if err != nil {
		t.Fatalf("explicit: %v", err)
	}
	if sh.Name() != "zsh" {
		t.Fatalf("explicit shell = %q, want zsh", sh.Name())
	}

	t.Setenv("GRIT_SHELL", "pwsh")
	sh, err = resolveShell("")
	if err != nil {
		t.Fatalf("env: %v", err)
	}
	if sh.Name() != "pwsh" {
		t.Fatalf("GRIT_SHELL shell = %q, want pwsh", sh.Name())
	}

	t.Setenv("GRIT_SHELL", "")
	sh, err = resolveShell("")
	if err != nil {
		t.Fatalf("default: %v", err)
	}
	if sh.Name() != "bash" {
		t.Fatalf("default shell = %q, want bash", sh.Name())
	}
}

// L2: 值型 flag 漏写值时不得吞掉下一个 flag。
func TestFlagSetValueDoesNotEatNextFlag(t *testing.T) {
	f := newFlagSet().Value("shell", "-s").Bool("check")
	if err := f.parse([]string{"--shell", "--check"}); err == nil {
		t.Fatal("parser swallowed --check as the value of --shell")
	}
}

// L3: flag=value 与 flag value 必须同解；bool 开关带值要拒绝；
// 畸形输入（"=x"、"-=x"）不能被误认成赋值语法。
func TestFlagSetEqualsSyntax(t *testing.T) {
	f := newFlagSet().Value("shell", "-s").Bool("check")
	if err := f.parse([]string{"--shell=bash"}); err != nil {
		t.Fatalf("--shell=bash rejected: %v", err)
	}
	if f.value("shell") != "bash" {
		t.Fatalf("value = %q, want bash", f.value("shell"))
	}
	f2 := newFlagSet().Value("shell", "-s").Bool("check")
	if err := f2.parse([]string{"-s=zsh"}); err != nil || f2.value("shell") != "zsh" {
		t.Fatalf("short form with =: err=%v value=%q", err, f2.value("shell"))
	}
	f3 := newFlagSet().Value("shell", "-s").Bool("check")
	if err := f3.parse([]string{"--check=true"}); err == nil {
		t.Fatal("bool flag with value must be rejected, not guessed")
	}
	f4 := newFlagSet().Value("shell", "-s").Bool("check")
	if err := f4.parse([]string{"=bash"}); err != nil {
		t.Fatalf("bare =value is not a flag token: %v", err)
	}
	if len(f4.Pos) != 1 || f4.Pos[0] != "=bash" {
		t.Fatalf("=bash should land in positional args, got %v", f4.Pos)
	}
	// --shell= 空值等价于漏写值。
	f5 := newFlagSet().Value("shell", "-s")
	if err := f5.parse([]string{"--shell="}); err == nil {
		t.Fatal("empty inline value must be rejected")
	}
}

// elementPairs 决定 grit init 导出多少条路径。三条规则都要兜住：
// custom.toml 的 [elements] 覆盖 registry；覆盖成空串表示本机禁用；
// 记号解不开（未设置的 ${VAR}、没有配置目录时的 {conf}）就整条丢掉，
// 宁可少一个 element，也不能导出 /Packages/.../settings.json 这种半截路径。
func TestElementPairsOverrideAndDrop(t *testing.T) {
	cfg := &config.Config{Elements: []config.Element{
		{Key: "ps", Unix: "~/powershell/profile.ps1", Win: `C:\x\profile.ps1`},
		{Key: "vs", Unix: "{conf}/Code/User/settings.json"},
		{Key: "tb", Unix: "${GRIT_TEST_UNDEFINED}/tb.toml"},
		{Key: "lg", Unix: "~/.config/lazygit/config.yml"},
		{Key: "off", Unix: "~/nowhere"},
	}}
	cu := &custom.Config{Elements: map[string]string{
		"vs":  "/portable/settings.json",
		"lg":  "",
		"off": "",
	}}

	got := map[string]string{}
	for _, kv := range elementPairs(cfg, cu, false, "") {
		got[kv[0]] = kv[1]
	}

	// {conf} 没给配置目录时无法解析，但 custom.toml 已把它改成具体路径。
	if got["vs"] != "/portable/settings.json" {
		t.Fatalf("override must win: %q", got["vs"])
	}
	if _, ok := got["lg"]; ok {
		t.Fatal("an empty override disables the element on this machine")
	}
	if _, ok := got["off"]; ok {
		t.Fatal("an empty override disables the element on this machine")
	}
	if _, ok := got["tb"]; ok {
		t.Fatalf("unresolved ${VAR} must drop the element: %q", got["tb"])
	}
	if !strings.HasSuffix(got["ps"], filepath.ToSlash(filepath.Join("powershell", "profile.ps1"))) &&
		!strings.HasSuffix(got["ps"], "powershell\\profile.ps1") {
		t.Fatalf("unix column for a posix shell: %q", got["ps"])
	}

	// 目标 shell 是 Windows 时才取 win 列。
	winOnly := map[string]string{}
	for _, kv := range elementPairs(cfg, nil, true, "") {
		winOnly[kv[0]] = kv[1]
	}
	if winOnly["ps"] != `C:\x\profile.ps1` {
		t.Fatalf("windows column: %q", winOnly["ps"])
	}
}

// 同一份配置目录既可能来自内嵌 defaults，也可能来自自定义根，
// {conf} 必须按传入的根展开。
func TestElementPairsConfToken(t *testing.T) {
	cfg := &config.Config{Elements: []config.Element{{Key: "st", Unix: "{conf}/starship.toml"}}}
	pairs := elementPairs(cfg, nil, false, "/opt/boxed")
	if len(pairs) != 1 || pairs[0][1] != "/opt/boxed/starship.toml" {
		t.Fatalf("got %v", pairs)
	}
	if got := elementPairs(cfg, nil, false, ""); len(got) != 0 {
		t.Fatalf("no conf dir must drop the element, got %v", got)
	}
}

// grit shell profile 只认已知 shell，且要把家目录展开成真实路径。
func TestProfilePathKnownShells(t *testing.T) {
	for _, name := range []string{"zsh", "bash"} {
		p, ok := profilePath(name)
		if !ok || p == "" || filepath.Base(p) != "."+name+"rc" {
			t.Fatalf("%s: got %q, %v", name, p, ok)
		}
		if !filepath.IsAbs(p) {
			t.Fatalf("%s: profile path must be expanded, got %q", name, p)
		}
	}
	for _, name := range []string{"pwsh", "fish", ""} {
		if _, ok := profilePath(name); ok {
			t.Fatalf("%q must not resolve to a POSIX profile", name)
		}
	}
}

// 出厂 defaults 必须自洽：oxygen 里每个 gr<key> 都要在 registry.toml 找得到
// element，并且模板文件真的被 //go:embed 收进二进制。
// 搬模板时最容易漏的正是这三者的一致性——键登记了但文件没进 defaults/files/，
// 或文件搬了却没登记，都会让 grit file catalyze <key> 在用户机器上空转。
func TestBundledDefaultsAreSelfConsistent(t *testing.T) {
	cfg, err := config.Load(defaultsFS, "defaults")
	if err != nil {
		t.Fatalf("load shipped defaults: %v", err)
	}
	if len(cfg.Oxygen) == 0 {
		t.Fatal("shipped oxygen table is empty")
	}

	elements := map[string]bool{}
	for _, e := range cfg.Elements {
		elements[e.Key] = true
	}
	for key := range cfg.Oxygen {
		if !strings.HasPrefix(key, "gr") {
			t.Errorf("oxygen key %q must use the gr prefix", key)
			continue
		}
		if name := strings.TrimPrefix(key, "gr"); !elements[name] {
			t.Errorf("oxygen %q has no element %q in registry.toml", key, name)
		}
	}

	verdict := map[string]doctor.Level{}
	rep := doctor.Check(cfg, &custom.Config{Path: filepath.Join(t.TempDir(), "custom.toml")}, t.TempDir(), defaultsFS)
	for _, e := range rep.Entries {
		if e.Scope == "config" {
			verdict[e.Name] = e.Level
		}
	}
	for key := range cfg.Oxygen {
		lv, ok := verdict[key]
		if !ok {
			t.Errorf("doctor reported nothing for oxygen %q", key)
			continue
		}
		if lv != doctor.OK {
			t.Errorf("oxygen %q = %v, want OK (template not embedded?)", key, lv)
		}
	}
}

// withFakePath 把 PATH 查找换成固定集合，测试因此与本机装了什么无关。
func withFakePath(t *testing.T, installed ...string) {
	t.Helper()
	old := lookPath
	set := map[string]bool{}
	for _, s := range installed {
		set[s] = true
	}
	lookPath = func(name string) (string, error) {
		if set[name] {
			return filepath.Join("/fake/bin", name), nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = old })
}

func condaPlugin() *config.Plugin {
	return &config.Plugin{
		Name: "conda",
		Abbr: "c",
		Backend: &config.Backend{
			Probe:    []string{"micromamba", "mamba", "conda"},
			Activate: map[string]string{"mamba": "conda"},
		},
		Env: &config.EnvArg{Tool: "conda", Flag: "-n", Default: "base"},
	}
}

// 探测顺序、可用性口径、以及「缺什么」这句文案都要跟着 [backend] 走。
// 判定函数直接用 config 的方法 + pathHit 注入，不再经过已删的 main 层薄包装。
func TestBackendProbeDrivesAvailability(t *testing.T) {
	withFakePath(t, "conda")
	manage, act, found := condaPlugin().BackendPair(pathHit)
	if manage != "conda" || act != "conda" || !found {
		t.Fatalf("conda only: %s / %s / %v", manage, act, found)
	}
	// 只装 micromamba 的机器不能再被判成「conda 未安装」。
	if !condaPlugin().Available(pathHit) {
		t.Fatal("conda present must be installed")
	}
	withFakePath(t, "mamba")
	manage, act, found = condaPlugin().BackendPair(pathHit)
	if manage != "mamba" || act != "conda" || !found {
		t.Fatalf("mamba must manage itself but activate via conda: %s / %s", manage, act)
	}
	withFakePath(t)
	if _, _, found = condaPlugin().BackendPair(pathHit); found {
		t.Fatal("nothing installed must not report found")
	}
	if condaPlugin().Available(pathHit) {
		t.Fatal("nothing installed must not be installed")
	}
	if got := requirementLabel(condaPlugin()); !strings.Contains(got, "micromamba") {
		t.Fatalf("requirement label: %q", got)
	}

	// 没声明 [backend] 的插件仍按 requires 判定。
	plain := &config.Plugin{Name: "brew", Abbr: "b", Requires: "brew"}
	withFakePath(t, "conda")
	if plain.Available(pathHit) {
		t.Fatal("brew is not on PATH here")
	}
	if requirementLabel(plain) != "brew" {
		t.Fatalf("plain label: %q", requirementLabel(plain))
	}
}

// {backend:act} 是 {backend} 的前缀扩展，替换顺序错了会渲染出 "micromamba:act}"。
func TestExpandBackendOrdering(t *testing.T) {
	withFakePath(t, "mamba")
	p := condaPlugin()
	for _, tmpl := range []string{"{backend} list", "{backend:act} shell.bash activate x", "{backend} x {backend:act} y"} {
		got, err := expandBackend(tmpl, p)
		if err != nil {
			t.Fatalf("%s: %v", tmpl, err)
		}
		if strings.Contains(got, "backend:") || strings.Contains(got, "mamba:act") {
			t.Fatalf("%s -> %q", tmpl, got)
		}
	}
	if got, _ := expandBackend("{backend} list {backend:act} activate", p); got != "mamba list conda activate" {
		t.Fatalf("got %q", got)
	}
}

// 环境槽位：短名展开、原样透传、查不到报错、无参用默认值。
func TestExpandEnvArgs(t *testing.T) {
	sh := mustShell(t, "bash")
	cu := &custom.Config{Env: custom.Env{Conda: map[string]string{
		"b": "base",
		"k": "kaggle",
		"w": "has space",
	}}}
	p := condaPlugin()

	// 无参 -> [env].default
	got, rest, err := expandEnvArgs(sh, p, cu, false, "{backend} update --all {envarg}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 || strings.Trim(got, " ") != "{backend} update --all" {
		t.Fatalf("no arg must drop the env flag: %q %+v", got, rest)
	}

	// 短名命中 -> flag + 引号包裹的真实名字（带空格的名字不能被劈开）
	got, rest, err = expandEnvArgs(sh, p, cu, false, "{backend} list {envarg}", []string{"w"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 || got != `{backend} list -n 'has space'` {
		t.Fatalf("short name: %q %+v", got, rest)
	}

	// {env} 只要名字，不带 flag
	got, rest, err = expandEnvArgs(sh, p, cu, false, "conda activate {env}", []string{"k"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 || got != "conda activate 'kaggle'" {
		t.Fatalf("{env}: %q %+v", got, rest)
	}

	// 长度不小于 2 的参数原样透传（oxidizer 的 Length -lt 2 规则）
	if got, _, err = expandEnvArgs(sh, p, cu, false, "conda activate {env}", []string{"torch"}); err != nil || got != "conda activate 'torch'" {
		t.Fatalf("literal name: %q %v", got, err)
	}

	// 短名查不到必须报错：拼出空环境名会让 conda 静默落到 base，比失败更糟
	if _, _, err = expandEnvArgs(sh, p, cu, false, "conda activate {env}", []string{"z"}); err == nil ||
		!strings.Contains(err.Error(), `shortcut "z"`) {
		t.Fatalf("unknown short name: %v", err)
	}
}

// 模板渲染的完整链路：后端 + 槽位 + {0} 之外的占位符都要在同一处解开。
func TestRenderPluginTemplateEndToEnd(t *testing.T) {
	withFakePath(t, "micromamba")
	sh := mustShell(t, "bash")
	p := condaPlugin()
	cu := &custom.Config{Env: custom.Env{Conda: map[string]string{"b": "base"}}}

	got, err := renderPluginTemplate(sh, p, cu, false, "{backend} list {envarg}", []string{"b"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "micromamba list -n 'base'" {
		t.Fatalf("got %q", got)
	}

	// 激活端模板：{shell} 要留给 renderTemplate 换成目标 shell 的名字。
	got, err = renderPluginTemplate(sh, p, cu, false, "{backend:act} shell.{shell} activate {env}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "micromamba shell.bash activate 'base'" {
		t.Fatalf("got %q", got)
	}
}

// exportPair 的 -d 分支是 ollama 四个 setter 的基础：
// 有参数用参数、没参数用默认，两者都没有才算错。
func TestExportPairDefaultWinsOnlyWhenValueMissing(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		key     string
		value   string
		wantErr bool
	}{
		{"no default", []string{"OLLAMA_HOST", "1.2.3.4"}, "OLLAMA_HOST", "1.2.3.4", false},
		{"default used", []string{"-d", "127.0.0.1", "OLLAMA_HOST"}, "OLLAMA_HOST", "127.0.0.1", false},
		{"value overrides default", []string{"-d", "127.0.0.1", "OLLAMA_HOST", "0.0.0.0"}, "OLLAMA_HOST", "0.0.0.0", false},
		{"multi word value joined", []string{"-d", "x", "K", "a", "b"}, "K", "a b", false},
		{"empty value falls back", []string{"-d", "4", "N", ""}, "N", "4", false},
		{"no value at all", []string{"OLLAMA_HOST"}, "", "", true},
		{"d without default", []string{"-d", "OLLAMA_HOST"}, "OLLAMA_HOST", "", true},
		{"no args", nil, "", "", true},
		{"injection in key", []string{"K;rm", "v"}, "", "", true},
	}
	for _, c := range cases {
		key, value, err := exportPair(c.args)
		if c.wantErr {
			if err == nil {
				t.Errorf("%s: expected error", c.name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if key != c.key || value != c.value {
			t.Errorf("%s: got (%q,%q) want (%q,%q)", c.name, key, value, c.key, c.value)
		}
	}
}

// tt 的实现分散在两个 shell 里，必须各自给出 hyperfine 能直接执行的命令串。
func TestBenchSpecPerShell(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	pwsh := mustShell(t, "pwsh")
	name, cmd, err := benchSpec(pwsh)
	if err != nil {
		t.Fatal(err)
	}
	// $PROFILE 不能加引号，否则变成字面量；hyperfine 收的是 powershell.exe。
	if name != "powershell" || cmd != ". $PROFILE" {
		t.Fatalf("pwsh spec = (%q,%q)", name, cmd)
	}

	bash := mustShell(t, "bash")
	if _, _, err := benchSpec(bash); err == nil {
		t.Fatal("bash 在 rc 文件不存在时必须报错，不能计一个空命令的时")
	}
	rc := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(rc, []byte("export A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, cmd, err = benchSpec(bash)
	if err != nil {
		t.Fatal(err)
	}
	if name != "bash" {
		t.Fatalf("shell name = %q", name)
	}
	if runtime.GOOS == "windows" {
		// Windows 宿主：不能传绝对路径（WSL 的 bash 看不见 C:/），也不能给
		// ~ 加引号——加了引号 tilde 就不展开，source 一定失败。
		if cmd != ". ~/.bashrc" {
			t.Fatalf("windows posix source = %q, want \". ~/.bashrc\"", cmd)
		}
		return
	}
	// 路径自带引用，含空格时也不会被 hyperfine 劈成两个 argv。
	if !strings.HasPrefix(cmd, ". '") || !strings.HasSuffix(cmd, "'") {
		t.Fatalf("posix source = %q", cmd)
	}
	if !strings.Contains(cmd, ".bashrc") {
		t.Fatalf("posix source = %q", cmd)
	}
}

// 子命令帮助表必须与补全表里的子命令一致：漏一个，`grit <cmd> -h` 就会把
// -h 当成参数往下传，报一个用户看不懂的错。
func TestSubUsageCoversSubcommands(t *testing.T) {
	all, err := complete.Candidates("subcommands", &config.Config{}, &custom.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// version 直接由 flag 打印，help 打印总用法，二者不需要单独的表项。
	needless := map[string]bool{"version": true, "help": true}
	for _, name := range all {
		if needless[name] {
			continue
		}
		if text, ok := subUsage[name]; !ok {
			t.Fatalf("%s 没有子命令帮助", name)
		} else if !strings.HasPrefix(text, "grit "+name) {
			t.Fatalf("%s 的帮助文本没有以「grit %s」开头", name, name)
		}
	}
	for name := range subUsage {
		if !contains(all, name) {
			t.Fatalf("subUsage 有 %s，但补全表里没有——多半是改名时漏了一处", name)
		}
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// grit bench 把用户的额外 flag 原样转给 hyperfine，因此 grit 自己的默认值
// 必须让位——hyperfine 遇到重复的 --warmup 会直接报错，不会取后者。
func TestBenchArgvUserFlagsWin(t *testing.T) {
	if got := strings.Join(benchArgv("bash", nil, ". ~/.bashrc"), " "); got != "--warmup 3 --shell bash . ~/.bashrc" {
		t.Fatalf("default argv = %q", got)
	}
	for _, tc := range []struct {
		args []string
		cmd  string
		want string
	}{
		{[]string{"--warmup", "10"}, ". ~/.bashrc", "--shell bash --warmup 10 . ~/.bashrc"},
		{[]string{"--warmup=10"}, ". ~/.bashrc", "--shell bash --warmup=10 . ~/.bashrc"},
		{[]string{"-w", "10"}, ". ~/.bashrc", "--shell bash -w 10 . ~/.bashrc"},
		{[]string{"-w10"}, ". ~/.bashrc", "--shell bash -w10 . ~/.bashrc"},
		{[]string{"--runs", "5"}, ". ~/.bashrc", "--warmup 3 --shell bash --runs 5 . ~/.bashrc"},
		{[]string{"--shell", "zsh", "--runs", "5"}, ". ~/.zshrc", "--warmup 3 --shell zsh --runs 5 . ~/.zshrc"},
	} {
		if got := strings.Join(benchArgv("bash", tc.args, tc.cmd), " "); got != tc.want {
			t.Fatalf("args %v -> %q, want %q", tc.args, got, tc.want)
		}
	}
}

// ccc 的三条语句各 shell 不同，写错一条就会把用户的历史文件留在原地。
func TestHistoryClearLinesPerShell(t *testing.T) {
	bashLines, err := historyClearLines(mustShell(t, "bash"))
	if err != nil {
		t.Fatal(err)
	}
	if len(bashLines) != 3 || bashLines[0] != "history -c" || bashLines[2] != "reset" {
		t.Fatalf("bash lines = %v", bashLines)
	}
	if !strings.Contains(bashLines[1], ".bash_history") || !strings.HasPrefix(bashLines[1], ": > ") {
		t.Fatalf("bash truncation = %q", bashLines[1])
	}

	zshLines, err := historyClearLines(mustShell(t, "zsh"))
	if err != nil {
		t.Fatal(err)
	}
	// zsh 的 history 就是 fc，不接受 -c；清完文件必须 fc -R 重新装载。
	for _, l := range zshLines {
		if strings.HasPrefix(l, "history -c") {
			t.Fatalf("zsh must not use the bash-only history -c: %v", zshLines)
		}
	}
	if !strings.Contains(strings.Join(zshLines, " "), "fc -R") {
		t.Fatalf("zsh lines = %v", zshLines)
	}

	pwLines, err := historyClearLines(mustShell(t, "pwsh"))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(pwLines, " ")
	if !strings.Contains(joined, "Clear-History") || !strings.Contains(joined, "ConsoleHost_history.txt") {
		t.Fatalf("pwsh lines = %v", pwLines)
	}
	// 落盘历史的路径要由 PowerShell 自己展开，所以 $env: 必须留在双引号里。
	if !strings.Contains(joined, `"$env:APPDATA`) {
		t.Fatalf("pwsh must let the shell expand APPDATA: %v", pwLines)
	}
	// pwsh 跨平台分发，Linux/macOS 上历史在 ~/.local/share；只删 APPDATA
	// 那行在这两个平台上是静默 no-op，历史实际上清不掉。
	if !strings.Contains(joined, `"$HOME/.local/share`) {
		t.Fatalf("pwsh must also clear the unix history location: %v", pwLines)
	}
}

// custom.toml 的 [aliases] 与出厂表合并时：同名只换命令体（保留出厂的 os 限定，
// 用户改的多半是行为不是平台），新名字追加在后面，整体顺序确定。
func TestMergedAliasesUserOverride(t *testing.T) {
	// 用户自定义别名要能盖掉出厂条目，且只覆盖同名项、顺序稳定。
	cfg := &config.Config{Aliases: []config.Alias{
		{Name: "ll", Cmd: "lsd -l", OS: "linux"},
		{Name: "la", Cmd: "lsd -a"},
	}}
	cu := &custom.Config{Aliases: map[string]string{
		"ll":  "exa -la",
		"own": "chown $(id -un) {0}",
	}}
	got := mergedAliases(cfg, cu)
	if len(got) != 3 {
		t.Fatalf("merged len = %d: %+v", len(got), got)
	}
	if got[0].Name != "ll" || got[0].Cmd != "exa -la" || got[0].OS != "linux" {
		t.Fatalf("override lost order / cmd / os: %+v", got[0])
	}
	if got[2].Name != "own" || got[2].Cmd == "" {
		t.Fatalf("new alias must be appended last: %+v", got[2])
	}
	if cfg.Aliases[0].Cmd != "lsd -l" {
		t.Fatal("mergedAliases must not mutate the shipped defaults")
	}
}
