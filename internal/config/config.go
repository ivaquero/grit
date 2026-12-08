// Package config 定义 Grit 的唯一真源：全部行为由 TOML 声明，shell 语法不出现于此。
package config

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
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
}

// Plugin 描述一个包管理器或工具的能力矩阵。
// Actions 是纯转发的静态模板；Run 走 Go 执行器；State 走 eval 通道回写父 shell。
type Plugin struct {
	Name     string            `toml:"name"`
	Abbr     string            `toml:"abbr"`
	Requires string            `toml:"requires"`
	OS       string            `toml:"os"`
	Actions  map[string]string `toml:"actions"`
	Run      map[string]Run    `toml:"run"`
	State    map[string]string `toml:"state"`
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
type Element struct {
	Key  string `toml:"key"`
	Unix string `toml:"unix"`
	Win  string `toml:"win"`
}

// Config 是合并后的运行期配置。
type Config struct {
	Aliases  []Alias
	Elements []Element
	Plugins  map[string]*Plugin
	Converts []Convert
	Oxygen   map[string]string // grit<key> -> defaults 内的模板相对路径
	Order    []string          // 插件名，按字典序，保证生成结果稳定
}

type aliasesFile struct {
	Alias []Alias `toml:"alias"`
}

type elementsFile struct {
	Element []Element `toml:"element"`
}

type convertsFile struct {
	Convert []Convert `toml:"convert"`
}

// Load 从 fsys 的 dir 下读取全部声明。fsys 可以是 embed.FS，也可以是磁盘。
func Load(fsys fs.FS, dir string) (*Config, error) {
	cfg := &Config{Plugins: map[string]*Plugin{}}

	var a aliasesFile
	if err := readTOML(fsys, path.Join(dir, "aliases.toml"), &a); err != nil {
		return nil, err
	}
	cfg.Aliases = a.Alias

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

	matches, err := fs.Glob(fsys, path.Join(dir, "plugins", "*.toml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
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

func (p *Plugin) validate(file string) error {
	if p.Name == "" {
		return fmt.Errorf("%s: missing name", file)
	}
	if p.Abbr == "" {
		return fmt.Errorf("%s: missing abbr", file)
	}
	for k, v := range p.Actions {
		if v == "" {
			return fmt.Errorf("%s: action %q is empty", file, k)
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
	}
	return nil
}

// validate 拒绝重复的别名、命令名、element 与 convert，避免后加载的静默覆盖。
func (c *Config) validate() error {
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
	for _, a := range c.Aliases {
		if a.Name == "" || a.Cmd == "" {
			return fmt.Errorf("aliases.toml: alias with empty name or cmd")
		}
		if prev, ok := seen[a.Name]; ok {
			return fmt.Errorf("duplicate command %q (alias and %s)", a.Name, prev)
		}
		seen[a.Name] = "aliases.toml"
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
	return nil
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
