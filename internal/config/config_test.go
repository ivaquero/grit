package config

import (
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pelletier/go-toml/v2"
)

// loadPlugin 用一个最小文件树加载单个插件声明。
func loadPlugin(t *testing.T, plugin string) (*Config, error) {
	t.Helper()
	fsys := fstest.MapFS{
		"d/aliases.toml":   &fstest.MapFile{Data: []byte("")},
		"d/registry.toml":  &fstest.MapFile{Data: []byte("")},
		"d/plugins/p.toml": &fstest.MapFile{Data: []byte(plugin)},
	}
	return Load(fsys, "d")
}

// [run] 的 key 是完整命令名，与 [actions] 拼出来的名字撞车时必须拒绝，
// 否则生成哪条取决于遍历顺序。
func TestLoadRejectsDuplicateRunCommand(t *testing.T) {
	_, err := loadPlugin(t, `
name = "p"
abbr = "p"

[actions]
is = "echo {0}"

[run]
pis = { runner = "julia", op = "add" }
`)
	if err == nil || !strings.Contains(err.Error(), "duplicate command") {
		t.Fatalf("got %v, want a duplicate command error", err)
	}
}

// 同一个命令名不能同时声明两条通道。
func TestLoadRejectsRunAndStateNameClash(t *testing.T) {
	_, err := loadPlugin(t, `
name = "p"
abbr = "p"

[run]
peat = { runner = "julia", op = "activate", state = true }

[state]
peat = "conda activate {0}"
`)
	if err == nil || !strings.Contains(err.Error(), "both [run] and [state]") {
		t.Fatalf("got %v, want a run/state clash error", err)
	}
}

// 缺 runner 或 op 的声明无法执行，加载期就要失败。
func TestLoadRejectsIncompleteRun(t *testing.T) {
	for _, body := range []string{
		"pr = { op = \"add\" }",
		"pr = { runner = \"julia\" }",
	} {
		_, err := loadPlugin(t, "name = \"p\"\nabbr = \"p\"\n\n[run]\n"+body+"\n")
		if err == nil {
			t.Fatalf("%s: expected an error", body)
		}
	}
}

func TestConvertForPrefersMatchingInExt(t *testing.T) {
	c := &Config{Converts: []Convert{
		{Name: "tomd", Ext: "md", Tool: "pandoc"},
		{Name: "tomd", Ext: "md", Tool: "jupytext", InExt: "ipynb"},
	}}

	got, ok := c.ConvertFor("tomd", "ipynb")
	if !ok {
		t.Fatal("expected a rule for .ipynb")
	}
	if got.Tool != "jupytext" {
		t.Fatalf("got tool %q, want jupytext", got.Tool)
	}

	got, ok = c.ConvertFor("tomd", "rst")
	if !ok {
		t.Fatal("expected the fallback rule")
	}
	if got.Tool != "pandoc" {
		t.Fatalf("got tool %q, want pandoc", got.Tool)
	}
}

// 只有 in_ext 规则时，不匹配的输入不应命中。
func TestConvertForNoFallback(t *testing.T) {
	c := &Config{Converts: []Convert{
		{Name: "ipynb2py", Ext: "py", Tool: "marimo", InExt: "ipynb"},
	}}
	if _, ok := c.ConvertFor("ipynb2py", "md"); ok {
		t.Fatal("a rule with in_ext must not match other extensions")
	}
	if _, ok := c.ConvertFor("unknown", "md"); ok {
		t.Fatal("unknown name must not match")
	}
}

func TestConvertForEmptyConfig(t *testing.T) {
	c := &Config{}
	if _, ok := c.ConvertFor("tohtml", "md"); ok {
		t.Fatal("empty config must not match anything")
	}
}

// 平台列的选择规则：win 只按目标 shell，darwin / linux 覆盖只按宿主系统，
// 两者搞混会让 Windows 上的 Git Bash 拿到 AppData 路径。
func TestElementPathColumns(t *testing.T) {
	e := Element{Key: "lg", Unix: "~/.config/lazygit/config.yml", Win: `C:\x\lazygit.yml`, Linux: "/etc/lg.yml"}
	if got := e.Path(true); got != `C:\x\lazygit.yml` {
		t.Fatalf("windows column: %q", got)
	}
	if got := e.Path(false); got == `C:\x\lazygit.yml` || got == "" {
		t.Fatalf("posix shell on any host must not take the win column: %q", got)
	}
	if runtime.GOOS == "linux" && e.Path(false) != "/etc/lg.yml" {
		t.Fatalf("linux override must win over unix: %q", e.Path(false))
	}
	if runtime.GOOS == "darwin" && e.Path(false) != "~/.config/lazygit/config.yml" {
		t.Fatalf("unix must survive on macOS without a darwin value: %q", e.Path(false))
	}
	// 本平台没声明的列返回空串，调用方据此跳过而不是生成空路径。
	if (Element{Key: "ps", Win: "x"}).Path(false) != "" {
		t.Fatal("missing unix column must read as unregistered")
	}
}

func TestManifestCommands(t *testing.T) {
	m := Manifest{Stem: "conda", Remove: "conda remove {pkg}", Clean: true}
	got := strings.Join(m.Commands(), ",")
	if got != "back_conda,up_conda,clean_conda" {
		t.Fatalf("got %q", got)
	}
	if got := strings.Join(Manifest{Stem: "scoop"}.Commands(), ","); got != "back_scoop,up_scoop" {
		t.Fatalf("clean must require the flag: %q", got)
	}
}

// loadManifest 用一份最小文件树验证 manifest.toml 的加载期规则。
// aliases 传进 aliases.toml：命令撞名是跨文件检查的，清单与别名共用一套注册表。
func loadManifest(t *testing.T, aliases, manifest string) (*Config, error) {
	t.Helper()
	fsys := fstest.MapFS{
		"d/aliases.toml":   &fstest.MapFile{Data: []byte(aliases)},
		"d/registry.toml":  &fstest.MapFile{Data: []byte("")},
		"d/manifest.toml":  &fstest.MapFile{Data: []byte(manifest)},
		"d/plugins/p.toml": &fstest.MapFile{Data: []byte("name = \"conda\"\nabbr = \"c\"\n")},
		"d/plugins/q.toml": &fstest.MapFile{Data: []byte("name = \"scoop\"\nabbr = \"s\"\n")},
	}
	return Load(fsys, "d")
}

// manifestTOML 拼一份只含一条 [[manifest]] 的清单文本。
// 写成单行参数而不是多行反引号串：TOML 里的引号与括号不该再跟 Go 的词法打架。
func manifestTOML(pairs ...string) string {
	return "[[manifest]]\n" + strings.Join(pairs, "\n") + "\n"
}

func kv(k, v string) string { return k + ` = "` + v + `"` }

// 清单的 tool 必须指向真实插件，否则 requires 与 --only-installed 门控无从判断；
// 槽位写法、正则、命令名都要在加载期兜住，坏声明宁可拒绝启动。
func TestLoadRejectsBrokenManifestDeclarations(t *testing.T) {
	base := []string{kv("tool", "conda"), kv("stem", "conda"), kv("file", "bkc"), kv("dump", "x"), kv("apply", "y")}
	other := []string{kv("tool", "conda"), kv("stem", "conda"), kv("file", "bk2"), kv("dump", "x"), kv("apply", "y")}
	cases := []struct {
		name    string
		aliases string
		body    string
		want    string
	}{
		{"unknown tool", "", manifestTOML(kv("tool", "docker"), kv("stem", "conda"), kv("file", "bkd"), kv("dump", "x"), kv("apply", "y")), "unknown tool"},
		{"missing dump", "", manifestTOML(kv("tool", "conda"), kv("stem", "conda"), kv("file", "bkc"), kv("apply", "y")), "dump and apply are required"},
		{"missing file", "", manifestTOML(kv("tool", "conda"), kv("stem", "conda"), kv("dump", "x"), kv("apply", "y")), "missing file key"},
		{"clean needs leaves", "", manifestTOML(append(append([]string{}, base...), "clean = true")...), "needs leaves"},
		{"slot in file without slot", "", manifestTOML(kv("tool", "conda"), kv("stem", "conda"), kv("file", "bkce{slot}"), kv("dump", "x"), kv("apply", "y")), "not declared slot"},
		{"slot in dump without slot", "", manifestTOML(kv("tool", "conda"), kv("stem", "conda"), kv("file", "bkc"), kv("dump", "conda-tree -n {env} leaves"), kv("apply", "y")), "not declared slot"},
		{"bad filter", "", manifestTOML(append(append([]string{}, base...), kv("filter", "(["))...), "bad filter"},
		{"bad drop", "", manifestTOML(append(append([]string{}, base...), kv("drop", "*"))...), "bad drop"},
		{"unknown format", "", manifestTOML(append(append([]string{}, base...), kv("format", "yaml"))...), "unknown format"},
		{"verbatim without file", "", manifestTOML(kv("tool", "scoop"), kv("stem", "scoop"), kv("file", "bks"), kv("dump", "scoop export"), kv("apply", "scoop install {list}"), "verbatim = true"), "does not take {file}"},
		{"verbatim with filter", "", manifestTOML(kv("tool", "scoop"), kv("stem", "scoop"), kv("file", "bks"), kv("dump", "scoop export"), kv("apply", "scoop import {file}"), "verbatim = true", kv("filter", "x")), "ignored"},
		{"verbatim with clean", "", manifestTOML(kv("tool", "scoop"), kv("stem", "scoop"), kv("file", "bks"), kv("dump", "scoop export"), kv("apply", "scoop import {file}"), "verbatim = true", "clean = true", kv("leaves", "x"), kv("remove", "y")), "clean needs a per-package list"},
		{"duplicate stem", "", manifestTOML(base...) + manifestTOML(other...), "duplicate manifest stem"},
		{"clashes with an alias", "[[alias]]\nname = \"up_conda\"\ncmd = '\"echo\"'\n", manifestTOML(base...), "duplicate command"},
	}
	for _, c := range cases {
		_, err := loadManifest(t, c.aliases, c.body)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error containing %q", c.name, err, c.want)
		}
	}
}

func TestLoadAcceptsCondaManifest(t *testing.T) {
	cfg, err := loadManifest(t, "", `[[manifest]]
tool = "conda"
stem = "conda"
file = "bkce{slot}"
slot = true
clean = true
dump = "conda-tree -n {env} leaves"
leaves = "conda-tree -n {env} leaves"
apply = "conda install {list}"
remove = "conda remove -n {env} {pkg}"`)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	m, ok := cfg.ManifestFor("conda")
	if !ok {
		t.Fatal("ManifestFor(conda) not found")
	}
	if m.Stem != "conda" || !m.Clean {
		t.Fatalf("unexpected entry: %+v", m)
	}
	if _, ok := cfg.ManifestFor("scoop"); ok {
		t.Fatal("only conda is declared")
	}
}

// [init] 的键必须是目标 shell，写成 "powershell" 或 "posix" 会静默不生效。
func TestLoadRejectsUnknownInitShell(t *testing.T) {
	_, err := loadPlugin(t, `
name = "p"
abbr = "p"

[init]
posix = 'eval "$(zoxide init bash)"'
`)
	if err == nil || !strings.Contains(err.Error(), "not a target shell") {
		t.Fatalf("got %v", err)
	}
}

// export 的键会直接拼进赋值语句，空值等于生成一条无意义语句。
func TestLoadRejectsIncompleteExport(t *testing.T) {
	fsys := fstest.MapFS{
		"d/aliases.toml": &fstest.MapFile{Data: []byte(`
[[alias]]
name = "ll"
cmd = "lsd -l"

[[export]]
key = "EDITOR"
`)},
		"d/registry.toml": &fstest.MapFile{Data: []byte("")},
	}
	if _, err := Load(fsys, "d"); err == nil ||
		!strings.Contains(err.Error(), "empty key or value") {
		t.Fatalf("got %v", err)
	}
}

// 同键同平台的重复 export 会生成两条赋值、后一条静默覆盖前一条——
// 多半是改值忘了删旧条，必须在加载期拒绝。
func TestLoadRejectsDuplicateExport(t *testing.T) {
	fsys := fstest.MapFS{
		"d/aliases.toml": &fstest.MapFile{Data: []byte(`
[[export]]
key = "EDITOR"
value = "code"

[[export]]
key = "EDITOR"
value = "nvim"
`)},
		"d/registry.toml": &fstest.MapFile{Data: []byte("")},
	}
	if _, err := Load(fsys, "d"); err == nil ||
		!strings.Contains(err.Error(), "duplicate export") {
		t.Fatalf("got %v", err)
	}

	// 不同平台同键是合法的分平台默认值。
	fsysOK := fstest.MapFS{
		"d/aliases.toml": &fstest.MapFile{Data: []byte(`
[[export]]
key = "EDITOR"
value = "code"

[[export]]
key = "EDITOR"
value = "vi"
os = "linux"
`)},
		"d/registry.toml": &fstest.MapFile{Data: []byte("")},
	}
	if _, err := Load(fsysOK, "d"); err != nil {
		t.Fatalf("per-os exports must stay valid: %v", err)
	}
}

// pluginTOML 拼一份最小插件声明。与 manifestTOML 同样的理由：
// 用单行参数拼装，别让 TOML 的引号和 Go 的反引号串打架。
func pluginTOML(lines ...string) string {
	return "name = \"p\"\nabbr = \"p\"\n" + strings.Join(lines, "\n") + "\n"
}

// table 生成一个表头加若干 `k = "v"` 行；调用方负责按 TOML 顺序排布表。
func table(title string, pairs ...string) string {
	return "[" + title + "]\n" + strings.Join(pairs, "\n") + "\n"
}

// Resolve 的三条规则都要固定：按 probe 顺序取第一个命中的；
// 一个都没有时退回 probe 首项（宁可留个会明确报错的命令名）；
// Activate 只替换激活端，管理端不受影响。
func TestBackendResolve(t *testing.T) {
	b := &Backend{
		Probe:    []string{"micromamba", "mamba", "conda"},
		Activate: map[string]string{"mamba": "conda"},
	}
	hit := func(set ...string) func(string) bool {
		m := map[string]bool{}
		for _, s := range set {
			m[s] = true
		}
		return func(name string) bool { return m[name] }
	}

	if manage, act := b.Resolve(hit("micromamba", "conda")); manage != "micromamba" || act != "micromamba" {
		t.Fatalf("micromamba wins the order: %s / %s", manage, act)
	}
	// 只有 mamba 时管理端用 mamba，激活端退回 conda（oxidizer 的 OX_CONDA2）。
	if manage, act := b.Resolve(hit("mamba")); manage != "mamba" || act != "conda" {
		t.Fatalf("mamba must activate via conda: %s / %s", manage, act)
	}
	if manage, act := b.Resolve(hit("conda")); manage != "conda" || act != "conda" {
		t.Fatalf("conda: %s / %s", manage, act)
	}
	// 全都没装也要给出确定名字，好让 doctor 报 miss 而不是生成空命令。
	if manage, act := b.Resolve(hit()); manage != "micromamba" || act != "micromamba" {
		t.Fatalf("fallback is probe[0]: %s / %s", manage, act)
	}
}

// Available 的口径：声明 [backend] 看任一成员，否则看 requires，都没有就算可用。
func TestPluginAvailable(t *testing.T) {
	always := func(string) bool { return false }

	withBackend := &Plugin{Name: "conda", Abbr: "c", Backend: &Backend{Probe: []string{"micromamba", "conda"}}}
	if withBackend.Available(always) {
		t.Fatal("no backend installed must not count as available")
	}
	if !withBackend.Available(func(n string) bool { return n == "conda" }) {
		t.Fatal("any probe hit must count as available")
	}

	withRequires := &Plugin{Name: "brew", Abbr: "b", Requires: "brew"}
	if withRequires.Available(always) {
		t.Fatal("missing requires must not count as available")
	}
	if !withRequires.Available(func(n string) bool { return n == "brew" }) {
		t.Fatal("requires present must count as available")
	}

	// 只写 [actions] 的纯别名插件（proxy / demo）不依赖外部命令。
	none := &Plugin{Name: "demo", Abbr: "d"}
	if !none.Available(always) {
		t.Fatal("a plugin with no requirement is always available")
	}
}

// 坏的后端声明与坏模板都要在加载期拒绝。
func TestLoadRejectsBrokenBackendAndTemplates(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"empty probe", pluginTOML(table("backend", "probe = []")), "non-empty probe"},
		{"path in probe", pluginTOML(table("backend", `probe = ["/usr/bin/conda"]`)), "bare program name"},
		{"metachar in probe", pluginTOML(table("backend", `probe = ["conda; rm"]`)), "bare program name"},
		{"flag-like probe", pluginTOML(table("backend", `probe = ["-conda"]`)), "bare program name"},
		{"duplicate probe", pluginTOML(table("backend", `probe = ["conda", "conda"]`)), "listed twice"},
		{"activate key off the list", pluginTOML(table("backend", `probe = ["conda"]`), table("backend.activate", `mamba = "conda"`)), "not in probe"},
		{"bad activate target", pluginTOML(table("backend", `probe = ["conda"]`), table("backend.activate", `conda = "conda sh -c"`)), "bare program name"},
		{"backend without declaration", pluginTOML(table("actions", `ls = "{backend} list"`)), "declares no [backend]"},
		{"unknown placeholder", pluginTOML(table("actions", `ls = "conda {lst}"`)), "unknown placeholder"},
		{"env without declaration", pluginTOML(table("actions", `ls = "conda list {envarg}"`)), "declares no [env]"},
		{"envarg without flag", pluginTOML(table("env", kv("tool", "conda")), table("actions", `ls = "conda list {envarg}"`)), "flag is empty"},
		{"env without tool", pluginTOML(table("env", kv("flag", "-n")), table("actions", `ls = "conda list {env}"`)), "needs a tool name"},
		{"env mixed with arg", pluginTOML(table("env", kv("tool", "conda"), kv("flag", "-n")), table("actions", `ls = "conda list {env} {0}"`)), "mixes {0}"},
		{"state env without declaration", pluginTOML(table("state", `ceat = "conda activate {env}"`)), "declares no [env]"},
	}
	for _, c := range cases {
		_, err := loadPlugin(t, c.body)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error containing %q", c.name, err, c.want)
		}
	}
}

// conda 那一整套写法必须能通过校验，否则 pkg_conda.toml 会在加载期就崩。
func TestLoadAcceptsBackendAndEnvPlugin(t *testing.T) {
	body := pluginTOML(
		table("backend", `probe = ["micromamba", "mamba", "conda"]`),
		table("backend.activate", `mamba = "conda"`),
		table("env", kv("tool", "conda"), kv("flag", "-n"), kv("default", "base")),
		table("actions",
			`ls = "{backend} list {envarg}"`,
			`is = "{backend} install {0}"`),
		table("state",
			`ceat = "{backend:act} shell.{shell} activate {env}"`,
			`cerat = "{backend:act} shell.{shell} deactivate; {backend:act} shell.{shell} activate {env}"`),
	)
	cfg, err := loadPlugin(t, body)
	if err != nil {
		t.Fatalf("valid declaration rejected: %v", err)
	}
	p := cfg.Plugins["p"]
	if p.Backend == nil || len(p.Backend.Probe) != 3 || p.Backend.Activate["mamba"] != "conda" {
		t.Fatalf("backend not parsed: %+v", p.Backend)
	}
	if p.Env == nil || p.Env.Tool != "conda" || p.Env.Flag != "-n" || p.Env.Default != "base" {
		t.Fatalf("env not parsed: %+v", p.Env)
	}
	// {backend:act} 是 {backend} 的前缀扩展，判定必须认它。
	if !NeedsEnv(p.State["ceat"]) {
		t.Fatal("ceat uses an env placeholder")
	}
	if NeedsEnv(p.Actions["is"]) {
		t.Fatal("a plain forward template needs no call-time env")
	}
}

// os 限定写错时命令不会静默消失：matchesOS 只认 runtime.GOOS 的取值，
// "all" 这种看着正确的写法会被拒绝，否则排查一次要重读一遍生成逻辑。
func TestValidateRejectsUnknownOSQualifier(t *testing.T) {
	// Config.Aliases 没有 toml tag（加载时从 aliasesFile 搬运），
	// 所以必须按真实加载路径解析，否则测的是空切片。
	load := func(t *testing.T, text string) *Config {
		t.Helper()
		c := &Config{}
		var af aliasesFile
		if err := toml.Unmarshal([]byte(text), &af); err != nil {
			t.Fatal(err)
		}
		c.Aliases = af.Alias
		var cf convertsFile
		if err := toml.Unmarshal([]byte(text), &cf); err != nil {
			t.Fatal(err)
		}
		c.Converts = cf.Convert
		return c
	}
	alias := func(os string) string {
		lines := "[[alias]]\n" + kv("name", "x") + "\n" + kv("cmd", "y")
		if os != "" {
			lines += "\n" + kv("os", os)
		}
		return lines
	}
	if err := load(t, alias("all")).validate(); err == nil {
		t.Fatal("os = all must be rejected")
	}
	if err := load(t, alias("macos")).validate(); err == nil {
		t.Fatal("os = macos must be rejected; runtime.GOOS spells it darwin")
	}
	if err := load(t, alias("windows")).validate(); err != nil {
		t.Fatalf("os = windows: %v", err)
	}
	if err := load(t, alias("")).validate(); err != nil {
		t.Fatalf("omitted os: %v", err)
	}
	conv := "[[convert]]\n" + kv("name", "c") + "\n" + kv("in_ext", "md") + "\n" +
		kv("out_ext", "pdf") + "\n" + kv("os", "al")
	if err := load(t, conv).validate(); err == nil {
		t.Fatal("convert with a bogus os must be rejected")
	}
}

// 同名别名允许「平台限定互不重叠」，但全平台声明与任何声明都冲突。
func TestAliasDuplicateAllowedOnlyAcrossDisjointOS(t *testing.T) {
	loadAliases := func(t *testing.T, body string) *Config {
		t.Helper()
		var af aliasesFile
		if err := toml.Unmarshal([]byte(body), &af); err != nil {
			t.Fatal(err)
		}
		return &Config{Aliases: af.Alias}
	}
	pair := func(osA, osB string) string {
		return "[[alias]]\n" + kv("name", "own") + "\n" + kv("cmd", "x") + "\n" + kv("os", osA) +
			"\n[[alias]]\n" + kv("name", "own") + "\n" + kv("cmd", "x") + "\n" + kv("os", osB)
	}
	if err := loadAliases(t, pair("linux", "darwin")).validate(); err != nil {
		t.Fatalf("linux + darwin must be allowed: %v", err)
	}
	if err := loadAliases(t, pair("linux", "linux")).validate(); err == nil {
		t.Fatal("two linux entries for one name must be rejected")
	}
	wildcard := "[[alias]]\n" + kv("name", "own") + "\n" + kv("cmd", "x") +
		"\n[[alias]]\n" + kv("name", "own") + "\n" + kv("cmd", "x") + "\n" + kv("os", "linux")
	if err := loadAliases(t, wildcard).validate(); err == nil {
		t.Fatal("an unqualified duplicate must be rejected")
	}
}

// export 和 alias 一样带 os 字段，写错时同样会静默不生成。
func TestValidateRejectsUnknownOSOnExport(t *testing.T) {
	fsys := fstest.MapFS{
		"d/aliases.toml": &fstest.MapFile{Data: []byte(`
[[export]]
key = "EDITOR"
value = "code"
os = "macos"
`)},
		"d/registry.toml": &fstest.MapFile{Data: []byte("")},
	}
	if _, err := Load(fsys, "d"); err == nil ||
		!strings.Contains(err.Error(), "unknown os") {
		t.Fatalf("export with a bogus os must be rejected, got %v", err)
	}
}
