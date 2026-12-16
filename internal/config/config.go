// Package config 定义 Grit 的唯一真源：全部行为由 TOML 声明，shell 语法不出现于此。
package config

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Alias 是纯转发的命令：不需要任何 shell 状态，生成 alias 即可。
type Alias struct {
	Name string `toml:"name"`
	Cmd  string `toml:"cmd"`
	OS   string `toml:"os"` // 空 = 全平台；其余取 runtime.GOOS 的值
}

// Run 是一条需要 Go 侧计算的动作声明。
//
// 声明它的理由与 State 相同：有些参数变换静态模板表达不了
// （例如「包名列表变成 Julia 数组字面量」），只能由执行器现算。
// key 是完整命令名，与 State 同一套约定 —— 需要计算的动作不走 abbr 拼接。
type Run struct {
	// Runner 是执行器名，由 main 侧的注册表分派。
	Runner string `toml:"runner"`
	// Op 是执行器内部的操作名，例如 add / clean。
	Op string `toml:"op"`
	// State 为真表示执行器输出的是 shell 代码，必须由父 shell eval。
	// 这类条目会被渲染成包装函数而不是 alias。
	State bool `toml:"state"`
	// Default 是「用户没给参数时」的取值，目前只有 env 执行器用到：
	// oxidizer 的 ol_host / ol_num_parallel 这类函数在参数为空时写回一个默认值，
	// 静态模板做不到「有参数用参数、没参数用默认」，只能交给执行器现算。
	Default string `toml:"default"`
}

// Plugin 描述一个包管理器或工具的能力矩阵。
// Actions 是纯转发的静态模板；Run 走 Go 执行器；State 走 eval 通道回写父 shell。
// Init 是启动期原样写进 shell 集成的片段（键为目标 shell 名），
// 用于 zoxide / starship / fzf 这类「必须由父 shell eval」的第三方初始化。
type Plugin struct {
	Name     string            `toml:"name"`
	Abbr     string            `toml:"abbr"`
	Requires string            `toml:"requires"`
	OS       string            `toml:"os"`
	Actions  map[string]string `toml:"actions"`
	Run      map[string]Run    `toml:"run"`
	State    map[string]string `toml:"state"`
	Init     map[string]string `toml:"init"`
	Backend  *Backend          `toml:"backend"`
	Env      *EnvArg           `toml:"env"`
}

// Backend 声明「同一类工具、多个可执行程序」的探测顺序。
//
// conda 家族有三个后端（micromamba / mamba / conda），子命令形状基本一致但程序名不同。
// 把 `conda` 写死进模板，只装了 micromamba 的机器上每条 ch / cis / cls 都会
// command not found，而 oxidizer 是在启动时探测后存进 $OX_CONDA 的。
// Grit 的探测发生在 grit init 生成期（profile 每次开 shell 都会跑一遍 init），
// 语义与 oxidizer 的运行期探测等价，但不需要在 shell 里存变量。
type Backend struct {
	// Probe 按顺序取第一个在 PATH 里的程序。一个都没有时取 Probe[0] 作占位
	// （oxidizer 的 else 分支同样是 micromamba），插件此时按「未安装」判定，
	// --only-installed 会跳过它。
	Probe []string `toml:"probe"`
	// Activate 是激活端的替换表：键为 Probe 命中的程序，值为真正执行
	// shell activate / deactivate 的程序。mamba 的 shell hook 不完整，
	// oxidizer 也退回 conda，所以这里必须能把「管理端」和「激活端」拆开。
	Activate map[string]string `toml:"activate"`
}

// EnvArg 声明「这个动作的参数是环境槽位」。
//
// oxidizer 的规则是参数长度小于 2 就查 OX_CONDA_ENV 表，否则原样传给工具。
// Grit 用同一套 [env.<tool>] 表（软件清单族已经在用），差别是展开发生在
// grit run / grit state 的渲染期，而不是写进 shell 函数体。
type EnvArg struct {
	// Tool 决定查 custom 的 [env.<Tool>]。
	Tool string `toml:"tool"`
	// Flag 是 {envarg} 渲染时的参数前缀，例如 -n。
	Flag string `toml:"flag"`
	// Default 是无参数时 {env} 的取值；留空表示无参数就不渲染 {env}。
	Default string `toml:"default"`
}

// Convert 描述一条格式转换：工具 + 固定参数 + 输出扩展名。
// 输入为 in_ext 时优先匹配，否则用不带 in_ext 的规则作默认。
type Convert struct {
	Name     string   `toml:"name"`
	Ext      string   `toml:"ext"`
	InExt    string   `toml:"in_ext"`
	Tool     string   `toml:"tool"`
	Requires string   `toml:"requires"`
	Args     []string `toml:"args"`
	Engine   bool     `toml:"engine"` // 需要探测 pdf 引擎
	Stdout   bool     `toml:"stdout"` // 命令把结果写到 stdout，由 grit 落盘
	Out      string   `toml:"out"`    // 固定输出文件名；设置时不从输入推导
	OS       string   `toml:"os"`
}

// NeedsInput 判断转换是否必须带输入文件。
// 固定输出名的规则（如 pdref）从模板生成结果，可以不带文件调用。
func (c *Convert) NeedsInput() bool {
	if c.Out == "" {
		return true
	}
	for _, a := range c.Args {
		if strings.Contains(a, "{in}") {
			return true
		}
	}
	return false
}

// Element 是 GRIT_ELEMENT 注册表中的一项，平台差异在这里表达，不在代码里。
// Unix 是两个 POSIX 平台的公共值；macOS 与 Linux 确实不同步时（lazygit 的
// 配置目录）再用 darwin / linux 覆盖它。
type Element struct {
	Key    string `toml:"key"`
	Unix   string `toml:"unix"`
	Win    string `toml:"win"`
	Darwin string `toml:"darwin"`
	Linux  string `toml:"linux"`
}

// Path 返回该元素在「目标 shell + 宿主系统」下的声明值，空串表示本平台不注册。
// isWin 来自目标 shell（Windows 上跑 Git Bash 取 POSIX 值），
// darwin / linux 覆盖来自宿主系统（路径本身由操作系统决定）。
func (e Element) Path(isWin bool) string {
	if isWin {
		return e.Win
	}
	switch runtime.GOOS {
	case "darwin":
		if e.Darwin != "" {
			return e.Darwin
		}
	case "linux":
		if e.Linux != "" {
			return e.Linux
		}
	}
	return e.Unix
}

// Export 是一条启动期环境变量，按目标 shell 的语法渲染。
// oxidizer 在 aliases.sh 与 aliases.ps1 里各写一份，这里声明一次。
type Export struct {
	Key   string `toml:"key"`
	Value string `toml:"value"`
	OS    string `toml:"os"`
}

// Manifest 是一份「已安装清单」的备份与还原规则，对应 oxidizer 的
// back_* / up_* / clean_* 三件套。它管的是包列表而不是配置文件，
// 命令词干因此沿用 oxidizer 的叫法（node / texlive / vscode…）。
//
// 模板占位符：
//
//	{file}  清单文件在磁盘上的完整路径
//	{slot}  用户给的槽位（环境短名），缺省为 b
//	{env}   槽位展开后的真实环境名
//	{list}  全部包名，空格分隔（整条命令执行一次）
//	{pkg}   单个包名（每个包执行一次）
//
// dump 含 {file} 时由工具自己写文件，否则捕获其标准输出后由 grit 落盘。
type Manifest struct {
	Tool   string `toml:"tool"`   // 插件名，决定 requires 与 --only-installed 门控
	Stem   string `toml:"stem"`   // 命令词干：back_<stem> / up_<stem> / clean_<stem>
	File   string `toml:"file"`   // [oxides] 里的键，支持 {slot}
	Slot   bool   `toml:"slot"`   // 是否接受槽位参数
	Runner string `toml:"runner"` // 需要 Go 侧语义时委派给执行器（目前是 julia）
	Clean  bool   `toml:"clean"`  // 是否生成 clean_<stem>
	Dump   string `toml:"dump"`   // 生成清单
	Apply  string `toml:"apply"`  // 按清单安装
	Leaves string `toml:"leaves"` // 当前顶层依赖，clean 的左操作数
	Remove string `toml:"remove"` // 逐包卸载
	Filter string `toml:"filter"` // 只保留匹配行，有捕获组时取第 1 组
	Drop   string `toml:"drop"`   // 丢弃匹配行
	Format string `toml:"format"` // lines（默认）或 json-deps
	// Verbatim：dump 的输出就是清单本体，原样落盘、原样交给工具。
	// scoop 是唯一需要它的工具——`scoop export --config` 产出结构化 JSON，
	// 由 `scoop import` 消费（它会连 bucket 一起恢复）；按行提取包名再
	// `scoop install` 会丢掉 bucket 信息，语义与 oxidizer 不同。
	Verbatim bool `toml:"verbatim"`
}

// Commands 返回该清单对外生成的命令名。
func (m Manifest) Commands() []string {
	out := []string{"back_" + m.Stem, "up_" + m.Stem}
	if m.Clean {
		out = append(out, "clean_"+m.Stem)
	}
	return out
}

// Config 是合并后的运行期配置。
type Config struct {
	Aliases   []Alias
	Exports   []Export
	Elements  []Element
	Plugins   map[string]*Plugin
	Converts  []Convert
	Manifests []Manifest
	Oxygen    map[string]string // grit<key> -> defaults 内的模板相对路径
	Order     []string          // 插件名，按字典序，保证生成结果稳定
}

type aliasesFile struct {
	Alias  []Alias  `toml:"alias"`
	Export []Export `toml:"export"`
}

type elementsFile struct {
	Element []Element `toml:"element"`
}

type convertsFile struct {
	Convert []Convert `toml:"convert"`
}

type manifestsFile struct {
	Manifest []Manifest `toml:"manifest"`
}

// Load 从 fsys 的 dir 下读取全部声明。fsys 可以是 embed.FS，也可以是磁盘。
func Load(fsys fs.FS, dir string) (*Config, error) {
	cfg := &Config{Plugins: map[string]*Plugin{}}

	var a aliasesFile
	if err := readTOML(fsys, path.Join(dir, "aliases.toml"), &a); err != nil {
		return nil, err
	}
	cfg.Aliases = a.Alias
	cfg.Exports = a.Export

	var e elementsFile
	if err := readTOML(fsys, path.Join(dir, "registry.toml"), &e); err != nil {
		return nil, err
	}
	cfg.Elements = e.Element

	// oxygen.toml 是可选的：没有它时 catalyze / propagate 无从执行，
	// 但不影响其余功能。
	oxPath := path.Join(dir, "oxygen.toml")
	if _, statErr := fs.Stat(fsys, oxPath); statErr == nil {
		var o struct {
			Files map[string]string `toml:"files"`
		}
		if err := readTOML(fsys, oxPath, &o); err != nil {
			return nil, err
		}
		cfg.Oxygen = o.Files
	}

	convPath := path.Join(dir, "convert.toml")
	if _, statErr := fs.Stat(fsys, convPath); statErr == nil {
		var c convertsFile
		if err := readTOML(fsys, convPath, &c); err != nil {
			return nil, err
		}
		cfg.Converts = c.Convert
	}

	// manifest.toml 是可选的：没有它时 back_* / up_* / clean_* 不生成，
	// 其余装配不受影响。
	manPath := path.Join(dir, "manifest.toml")
	if _, statErr := fs.Stat(fsys, manPath); statErr == nil {
		var mf manifestsFile
		if err := readTOML(fsys, manPath, &mf); err != nil {
			return nil, err
		}
		cfg.Manifests = mf.Manifest
	}

	matches, err := fs.Glob(fsys, path.Join(dir, "plugins", "*.toml"))
	if err != nil {
		return nil, err
	}
	slices.Sort(matches)
	for _, m := range matches {
		var p Plugin
		if err := readTOML(fsys, m, &p); err != nil {
			return nil, err
		}
		if err := p.validate(m); err != nil {
			return nil, err
		}
		// 插件名重复会让 cfg.Plugins 后者覆盖前者，但 cfg.Order 保留两份，
		// 生成结果因此依赖加载顺序。直接拒绝，避免静默的不确定性。
		if _, dup := cfg.Plugins[p.Name]; dup {
			return nil, fmt.Errorf("duplicate plugin name %q (%s)", p.Name, m)
		}
		cfg.Plugins[p.Name] = &p
		cfg.Order = append(cfg.Order, p.Name)
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func readTOML(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if err := toml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}
	return nil
}

// knownOS 列出 matchesOS 认得的平台限定值；键与 runtime.GOOS 一致。
var knownOS = map[string]bool{
	"windows": true,
	"linux":   true,
	"darwin":  true,
	"freebsd": true,
	"openbsd": true,
}

// validateOSFields 扫描三类带 os 限定的声明。空值表示全平台，不校验。
func (c *Config) validateOSFields() error {
	known := strings.Join(slices.Sorted(maps.Keys(knownOS)), ", ")
	for _, a := range c.Aliases {
		if a.OS != "" && !knownOS[a.OS] {
			return fmt.Errorf("aliases.toml: alias %q has unknown os %q (use one of %s, or omit it for all platforms)",
				a.Name, a.OS, known)
		}
	}
	for _, ex := range c.Exports {
		if ex.OS != "" && !knownOS[ex.OS] {
			return fmt.Errorf("aliases.toml: export %q has unknown os %q (use one of %s, or omit it for all platforms)",
				ex.Key, ex.OS, known)
		}
	}
	for _, cv := range c.Converts {
		if cv.OS != "" && !knownOS[cv.OS] {
			return fmt.Errorf("convert.toml: convert %q has unknown os %q", cv.Name, cv.OS)
		}
	}
	for _, name := range c.Order {
		p := c.Plugins[name]
		if p == nil || p.OS == "" || knownOS[p.OS] {
			continue
		}
		return fmt.Errorf("plugins/%s: unknown os %q", name, p.OS)
	}
	return nil
}

// osScopesDisjoint 报告新的平台限定是否与已有的一组互不重叠。
// 空字符串表示全平台，它与任何值都重叠，因此一定返回 false。
func osScopesDisjoint(existing []string, want string) bool {
	if want == "" {
		return false
	}
	for _, e := range existing {
		if e == "" || e == want {
			return false
		}
	}
	return true
}

func (p *Plugin) validate(file string) error {
	if p.Name == "" {
		return fmt.Errorf("%s: missing name", file)
	}
	if p.Abbr == "" {
		return fmt.Errorf("%s: missing abbr", file)
	}
	if err := p.validateBackend(file); err != nil {
		return err
	}
	if p.Env != nil && p.Env.Tool == "" {
		return fmt.Errorf("%s: [env] needs a tool name", file)
	}
	for k, v := range p.Actions {
		if v == "" {
			return fmt.Errorf("%s: action %q is empty", file, k)
		}
		if err := p.checkTemplate(file, "action "+k, v); err != nil {
			return err
		}
	}
	for k, r := range p.Run {
		if r.Runner == "" {
			return fmt.Errorf("%s: run %q has no runner", file, k)
		}
		if r.Op == "" {
			return fmt.Errorf("%s: run %q has no op", file, k)
		}
		// 同一个命令名只能属于一条通道，否则生成结果取决于遍历顺序。
		if _, dup := p.State[k]; dup {
			return fmt.Errorf("%s: %q is declared in both [run] and [state]", file, k)
		}
	}
	for k, v := range p.State {
		if v == "" {
			return fmt.Errorf("%s: state %q is empty", file, k)
		}
		if err := p.checkTemplate(file, "state "+k, v); err != nil {
			return err
		}
	}
	for k := range p.Init {
		switch k {
		case "bash", "zsh", "pwsh":
		default:
			return fmt.Errorf("%s: init key %q is not a target shell (bash, zsh, pwsh)", file, k)
		}
	}
	return nil
}

// pluginPlaceholders 是 [actions] / [state] 模板里允许的全部占位符。
// 未知占位符不可能被渲染，留在模板里只会被原样交给 shell 执行，
// 所以一律在加载期拒绝，而不是等到用户敲命令时才报 command not found。
var pluginPlaceholders = map[string]bool{
	"{0}":           true, // 用户参数
	"{shell}":       true, // 目标 shell 的解释器名
	"{self}":        true, // grit 二进制自身
	"{backend}":     true, // 管理端程序（需要 [backend]）
	"{backend:act}": true, // 激活端程序（需要 [backend]）
	"{env}":         true, // 展开后的环境名（需要 [env]）
	"{envarg}":      true, // flag + 展开后的环境名（需要 [env].flag）
}

// NeedsEnv 报告模板是否要用环境槽位占位符。
// 这类动作的参数只有在调用时才存在，因此别名必须绕道 grit run / grit state，
// 不能像纯转发模板那样把命令行直接写死进 alias。
func NeedsEnv(tmpl string) bool {
	return strings.Contains(tmpl, "{env}") || strings.Contains(tmpl, "{envarg}")
}

// validProgramName 只接受裸程序名：不含路径分隔符、空白与 shell 元字符。
// 探测到的名字会直接拼进生成的命令行，所以宁可拒绝声明，也不生成可疑命令。
func validProgramName(s string) bool {
	if s == "" || s != strings.TrimSpace(s) {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
			// 连字符与点合法，但不能打头（`-n` 会被 shell 当成参数而不是程序）。
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (p *Plugin) validateBackend(file string) error {
	if p.Backend == nil {
		return nil
	}
	b := p.Backend
	if len(b.Probe) == 0 {
		return fmt.Errorf("%s: [backend] needs a non-empty probe list", file)
	}
	seen := make(map[string]bool, len(b.Probe))
	for _, prog := range b.Probe {
		if !validProgramName(prog) {
			return fmt.Errorf("%s: [backend] probe %q is not a bare program name", file, prog)
		}
		if seen[prog] {
			return fmt.Errorf("%s: [backend] probe %q is listed twice", file, prog)
		}
		seen[prog] = true
	}
	for from, to := range b.Activate {
		if !seen[from] {
			return fmt.Errorf("%s: [backend].activate key %q is not in probe", file, from)
		}
		if !validProgramName(to) {
			return fmt.Errorf("%s: [backend].activate %q -> %q is not a bare program name", file, from, to)
		}
	}
	return nil
}

// checkTemplate 校验单条模板：占位符必须已知，且用到的能力确实声明过。
func (p *Plugin) checkTemplate(file, where, tmpl string) error {
	for _, ph := range placeholderTokens(tmpl) {
		if !pluginPlaceholders[ph] {
			return fmt.Errorf("%s: %s uses unknown placeholder %s", file, where, ph)
		}
		switch ph {
		case "{backend}", "{backend:act}":
			if p.Backend == nil {
				return fmt.Errorf("%s: %s uses %s but declares no [backend]", file, where, ph)
			}
		case "{env}":
			if p.Env == nil {
				return fmt.Errorf("%s: %s uses {env} but declares no [env]", file, where)
			}
		case "{envarg}":
			if p.Env == nil {
				return fmt.Errorf("%s: %s uses {envarg} but declares no [env]", file, where)
			}
			if p.Env.Flag == "" {
				return fmt.Errorf("%s: %s uses {envarg} but [env].flag is empty", file, where)
			}
		}
	}
	// {env} / {envarg} 与 {0} 抢的是同一个参数：同时出现时两者都会被填上
	// 同一个值，语义几乎一定是错的，直接拒绝比留到运行时猜更好。
	if NeedsEnv(tmpl) && strings.Contains(tmpl, "{0}") {
		return fmt.Errorf("%s: %s mixes {0} with an env placeholder", file, where)
	}
	return nil
}

// placeholderTokens 抓出模板里所有 {…} 片段（不越过花括号嵌套，raw 片段里的
// `${VAR+x}` 这类 shell 写法不会被误判，因为这里只扫 [actions] / [state]）。
func placeholderTokens(tmpl string) []string {
	var out []string
	for {
		i := strings.IndexByte(tmpl, '{')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(tmpl[i:], '}')
		if j < 0 {
			return out
		}
		out = append(out, tmpl[i:i+j+1])
		tmpl = tmpl[i+j+1:]
	}
}

// Resolve 按 probe 顺序挑后端，并给出激活端程序。
// hits 由调用方提供（生产环境是 exec.LookPath，测试里注入），
// config 包因此不依赖 os/exec。
func (b *Backend) Resolve(hits func(string) bool) (manage, act string) {
	manage = b.Probe[0]
	for _, prog := range b.Probe {
		if hits(prog) {
			manage = prog
			break
		}
	}
	act = manage
	if mapped, ok := b.Activate[manage]; ok {
		act = mapped
	}
	return manage, act
}

// BackendPair 给出模板里 {backend} / {backend:act} 的实际程序名，
// 以及这个插件在本机是否可用（probe 里至少命中一个）。
// 未声明 [backend] 时退回 requires：只有一个后端的插件不必重复写一遍探测表。
func (p *Plugin) BackendPair(hits func(string) bool) (manage, act string, found bool) {
	if p.Backend == nil {
		if p.Requires == "" {
			// 没有依赖声明的插件（demo / proxy）永远「可用」，它不依赖外部程序。
			return "", "", true
		}
		return p.Requires, p.Requires, hits(p.Requires)
	}
	manage, act = p.Backend.Resolve(hits)
	found = false
	for _, prog := range p.Backend.Probe {
		if hits(prog) {
			found = true
			break
		}
	}
	return manage, act, found
}

// Available 是「这个插件在本机能不能跑」的唯一口径。
// init 的 --only-installed、doctor 的依赖检查与 {backend} 渲染共用，避免三处规则漂移。
// 平台过滤由调用方负责（init 按目标 shell，doctor 按宿主系统），这里只看命令是否存在。
func (p *Plugin) Available(hits func(string) bool) bool {
	_, _, found := p.BackendPair(hits)
	return found
}

// HasEnvActions 报告这个插件是否有「参数要在调用期展开环境槽位」的动作。
// grit init 对这类动作生成的别名不是写死的命令行，而是 `grit run <plugin> <key> {0}`，
// 所以补全也得把它们当成 run 入口的一部分（run-plugins / run-actions 共用此判定）。
func (p *Plugin) HasEnvActions() bool {
	for _, tmpl := range p.Actions {
		if NeedsEnv(tmpl) {
			return true
		}
	}
	return false
}

// validate 拒绝重复的别名、命令名、element 与 convert，避免后加载的静默覆盖。
func (c *Config) validate() error {
	// os 只接受空（全平台）或 runtime.GOOS 的真实取值。写成 "all" / "macos"
	// 这种看着对的值不会报错，只会让命令在生成期静默消失——排查一次要
	// 重新读一遍 matchesOS，成本远高于在加载期直接拒绝。
	if err := c.validateOSFields(); err != nil {
		return err
	}
	// element key 重复会让 doctor.elementMap 与运行期只认最后一个，漏报体检项。
	elements := map[string]bool{}
	for _, e := range c.Elements {
		if e.Key == "" {
			return fmt.Errorf("registry.toml: element with empty key")
		}
		if elements[e.Key] {
			return fmt.Errorf("duplicate element key %q in registry.toml", e.Key)
		}
		elements[e.Key] = true
	}
	// 同一 name + in_ext 的 convert 会被 ConvertFor 静默取第一个，
	// 使后声明的规则（往往是更具体的那个）永不生效。
	converts := map[string]bool{}
	for _, cv := range c.Converts {
		key := cv.Name + "|" + cv.InExt
		if converts[key] {
			return fmt.Errorf("duplicate convert %q for in_ext %q", cv.Name, cv.InExt)
		}
		converts[key] = true
	}

	seen := map[string]string{}
	aliasOS := map[string][]string{}
	for _, a := range c.Aliases {
		if a.Name == "" || a.Cmd == "" {
			return fmt.Errorf("aliases.toml: alias with empty name or cmd")
		}
		if prev, ok := seen[a.Name]; ok {
			if !osScopesDisjoint(aliasOS[a.Name], a.OS) {
				return fmt.Errorf("duplicate command %q (alias and %s)", a.Name, prev)
			}
			// 同名但平台限定互不重叠时放行：own 在 linux 与 darwin 各有一条，
			// 生成期按 runtime.GOOS 只会命中一条，不会真的生成两次。
		}
		seen[a.Name] = "aliases.toml"
		aliasOS[a.Name] = append(aliasOS[a.Name], a.OS)
	}
	exported := map[string]bool{}
	for _, e := range c.Exports {
		if e.Key == "" || e.Value == "" {
			return fmt.Errorf("aliases.toml: export with empty key or value")
		}
		// 同键同平台的重复 export 会生成两条赋值、后一条赢——多半是改值时
		// 忘了删旧条，静默的「谁赢」比加载期报错难排查，直接拒绝。
		k := e.Key + "|" + e.OS
		if exported[k] {
			return fmt.Errorf("aliases.toml: duplicate export %q (os %q)", e.Key, e.OS)
		}
		exported[k] = true
	}
	for _, name := range c.Order {
		p := c.Plugins[name]
		for suffix := range p.Actions {
			cmd := p.Abbr + suffix
			if prev, ok := seen[cmd]; ok {
				return fmt.Errorf("duplicate command %q (%s/%s and %s)", cmd, name, suffix, prev)
			}
			seen[cmd] = name + "/actions." + suffix
		}
		for cmd := range p.Run {
			// run 的 key 已经是完整命令名，与 state 同一套口径；
			// state 型 run 条目同样占用这个名字（渲染成包装函数）。
			if prev, ok := seen[cmd]; ok {
				return fmt.Errorf("duplicate command %q (%s/run.%s and %s)", cmd, name, cmd, prev)
			}
			seen[cmd] = name + "/run." + cmd
		}
		for cmd := range p.State {
			// state 的 key 已经是完整命令名：前缀不规则（ceat 而非 cat）。
			if prev, ok := seen[cmd]; ok {
				return fmt.Errorf("duplicate command %q (%s/state.%s and %s)", cmd, name, cmd, prev)
			}
			seen[cmd] = name + "/state." + cmd
		}
	}

	// 清单命令由 manifest.toml 自动生成，同样占用命令名；tool 必须指向
	// 一个真实插件，否则 requires 门控与 --only-installed 都无从判断。
	stems := map[string]bool{}
	for _, m := range c.Manifests {
		if m.Tool == "" {
			return fmt.Errorf("manifest.toml: entry with empty tool")
		}
		if _, ok := c.Plugins[m.Tool]; !ok {
			return fmt.Errorf("manifest %q: unknown tool %q", m.Stem, m.Tool)
		}
		if m.Stem == "" {
			return fmt.Errorf("manifest for tool %q: missing stem", m.Tool)
		}
		if m.File == "" {
			return fmt.Errorf("manifest %q: missing file key", m.Stem)
		}
		if m.Runner == "" && (m.Dump == "" || m.Apply == "") {
			return fmt.Errorf("manifest %q: dump and apply are required", m.Stem)
		}
		if m.Clean && m.Runner == "" && (m.Leaves == "" || m.Remove == "") {
			return fmt.Errorf("manifest %q: clean needs leaves and remove", m.Stem)
		}
		// verbatim 清单是给工具读的输入文件，不是给 grit 读的包名列表，
		// 因此还原模板必须自己接 {file}，且反向清理（按差集逐包卸载）无从谈起。
		if m.Verbatim {
			if !strings.Contains(m.Apply, "{file}") {
				return fmt.Errorf("manifest %q is verbatim but apply does not take {file}", m.Stem)
			}
			if m.Filter != "" || m.Drop != "" || m.Format != "" && m.Format != "lines" {
				return fmt.Errorf("manifest %q is verbatim: filter, drop and format are ignored", m.Stem)
			}
			if m.Clean {
				return fmt.Errorf("manifest %q is verbatim: clean needs a per-package list", m.Stem)
			}
		}
		if stems[m.Stem] {
			return fmt.Errorf("duplicate manifest stem %q", m.Stem)
		}
		stems[m.Stem] = true
		if !m.Slot {
			for _, tmpl := range []string{m.File, m.Dump, m.Apply, m.Leaves, m.Remove} {
				if strings.Contains(tmpl, "{slot}") || strings.Contains(tmpl, "{env}") {
					return fmt.Errorf("manifest %q uses {slot}/{env} but is not declared slot = true", m.Stem)
				}
			}
		}
		switch m.Format {
		case "", "lines", "json-deps":
		default:
			return fmt.Errorf("manifest %q: unknown format %q", m.Stem, m.Format)
		}
		if m.Filter != "" {
			if _, err := regexp.Compile(m.Filter); err != nil {
				return fmt.Errorf("manifest %q: bad filter: %w", m.Stem, err)
			}
		}
		if m.Drop != "" {
			if _, err := regexp.Compile(m.Drop); err != nil {
				return fmt.Errorf("manifest %q: bad drop: %w", m.Stem, err)
			}
		}
		for _, cmd := range m.Commands() {
			if prev, ok := seen[cmd]; ok {
				return fmt.Errorf("duplicate command %q (manifest and %s)", cmd, prev)
			}
			seen[cmd] = "manifest." + m.Tool
		}
	}
	return nil
}

// ManifestFor 按插件名取清单声明。
func (c *Config) ManifestFor(tool string) (Manifest, bool) {
	for _, m := range c.Manifests {
		if m.Tool == tool {
			return m, true
		}
	}
	return Manifest{}, false
}

// Plugin 按名字取插件。
func (c *Config) Plugin(name string) (*Plugin, bool) {
	p, ok := c.Plugins[name]
	return p, ok
}

// ConvertFor 按命令名与输入扩展名选规则。
// in_ext 精确匹配优先；没有 in_ext 的规则作默认。
func (c *Config) ConvertFor(name, inExt string) (*Convert, bool) {
	var fallback *Convert
	for i := range c.Converts {
		cv := &c.Converts[i]
		if cv.Name != name {
			continue
		}
		if cv.InExt != "" && cv.InExt == inExt {
			return cv, true
		}
		if cv.InExt == "" && fallback == nil {
			fallback = cv
		}
	}
	return fallback, fallback != nil
}
