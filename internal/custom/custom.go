// Package custom 加载用户配置。TOML 是唯一格式，不再有 JSON 双路径。
package custom

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Env 是环境别名表：把短名映射到具体环境。
// julia_win 是平台变体，与 oxide_folder_win 同一套约定。
type Env struct {
	// Conda 仅由 migrate 迁移保留，运行期不被读取：conda 的 ceat 直接用原生环境名。
	// 只有 Julia 的短名会被 juliamgr 展开。
	Conda    map[string]string `toml:"conda,omitempty"`
	Julia    map[string]string `toml:"julia,omitempty"`
	JuliaWin map[string]string `toml:"julia_win,omitempty"`
}

// Config 是用户的个性化设置，对应原来的 custom.json。
type Config struct {
	OxideFolder    string `toml:"oxide_folder,omitempty"`
	OxideFolderWin string `toml:"oxide_folder_win,omitempty"`

	// DownloadFolder / StartupFolder 由 grit init 导出为 GRIT_DOWNLOAD
	// 并在集成末尾生成一条 cd；OxideFolderWin 只在 Windows 目标 shell 下生效。
	DownloadFolder string `toml:"download_folder,omitempty"`
	StartupFolder  string `toml:"startup_folder,omitempty"`

	Oxides map[string]string `toml:"oxides,omitempty"`
	// Elements 覆盖 registry.toml 里的路径，用于同一份配置在多种安装布局下
	// 都要可用的场景（VS Code portable / scoop persist 之类）。
	// 值支持 registry 用的同一套记号；写成空串表示在本机禁用该 element。
	Elements        map[string]string `toml:"elements,omitempty"`
	PluginsLoad     []string          `toml:"plugins_load,omitempty"`
	PluginsPlus     map[string]string `toml:"plugins_plus,omitempty"`
	PluginsLoadPlus []string          `toml:"plugins_load_plus,omitempty"`

	ProxyPorts map[string]int `toml:"proxy_ports,omitempty"`
	Env        Env            `toml:"env,omitempty"`

	// Aliases 是用户自己的纯转发别名（name -> 命令）。这是不重新编译就能扩
	// 命令面的唯一入口：defaults/ 是 //go:embed 进二进制的，改它等于改仓库。
	// 值支持 defaults/aliases.toml 用的同一套占位符（{0} / {self} / {shell}），
	// 因为渲染走的是同一条路径。
	Aliases map[string]string `toml:"aliases,omitempty"`

	Path string `toml:"-"`

	// Exists 表示 Path 指向的文件在 Load 时确实存在。
	// 让 doctor 等调用方无需再 stat 一次，区分"文件缺失"与"路径未知"。
	Exists bool `toml:"-"`
}

// Load 读取 custom.toml。文件不存在时返回空配置，不视为错误。
func Load(path string) (*Config, error) {
	c := &Config{Path: path}

	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		c.init()
		return c, nil // Exists 保持 false
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := toml.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	c.init()
	c.Path = path
	c.Exists = true
	return c, nil
}

func (c *Config) init() {
	if c.Oxides == nil {
		c.Oxides = map[string]string{}
	}
	if c.Elements == nil {
		c.Elements = map[string]string{}
	}
	if c.PluginsPlus == nil {
		c.PluginsPlus = map[string]string{}
	}
	if c.ProxyPorts == nil {
		c.ProxyPorts = map[string]int{}
	}
}

// UserAlias 是一条用户自定义别名的稳定视图（name + cmd）。
type UserAlias struct {
	Name string
	Cmd  string
}

// UserAliases 按名字排序返回 [aliases]，保证 `grit init` 的输出可复现——
// map 的遍历顺序是随机的，不排序会让同一次配置每次生成出不同顺序的 shell 脚本。
// 非法名字在这里直接跳过并由 ValidateAliases 报错，不静默渲染出坏命令。
func (c *Config) UserAliases() []UserAlias {
	if c == nil || len(c.Aliases) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.Aliases))
	for n := range c.Aliases {
		if validAliasName(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]UserAlias, 0, len(names))
	for _, n := range names {
		out = append(out, UserAlias{Name: n, Cmd: c.Aliases[n]})
	}
	return out
}

// ValidateAliases 检查 [aliases] 的名字与命令。名字必须是 shell 可用的标识符
// （与 defaults/aliases.toml 同一口径），命令不能为空。
func (c *Config) ValidateAliases() error {
	if c == nil {
		return nil
	}
	for n, cmd := range c.Aliases {
		if !validAliasName(n) {
			return fmt.Errorf("custom.toml: alias name %q is not a valid command name (letters, digits, _ . -)", n)
		}
		if strings.TrimSpace(cmd) == "" {
			return fmt.Errorf("custom.toml: alias %q has an empty command", n)
		}
	}
	return nil
}

var aliasNameRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)

func validAliasName(s string) bool { return aliasNameRe.MatchString(s) }

// ElementOverride 返回用户对本机 element 路径的覆盖。
// 第二个返回值为 false 表示未覆盖，应沿用 registry 的声明。
func (c *Config) ElementOverride(key string) (string, bool) {
	if c == nil || c.Elements == nil {
		return "", false
	}
	v, ok := c.Elements[key]
	return v, ok
}

// BackupRoot 返回备份根目录（未展开）。Windows 上优先用 oxide_folder_win。
func (c *Config) BackupRoot(isWin bool) string {
	if isWin && c.OxideFolderWin != "" {
		return c.OxideFolderWin
	}
	return c.OxideFolder
}

// EnvShortcuts 按平台返回环境别名表。
func (c *Config) EnvShortcuts(kind string, isWin bool) map[string]string {
	switch kind {
	case "conda":
		return c.Env.Conda
	case "julia":
		if isWin && len(c.Env.JuliaWin) > 0 {
			return c.Env.JuliaWin
		}
		return c.Env.Julia
	}
	return nil
}

// Marshal 把配置序列化成 TOML。Path 带 toml:"-" 本就不参与序列化，
// 无需（也不应）改动接收者——此前清空 c.Path 会让同一实例的后续使用者
// 误判"配置路径未知"。
func (c *Config) Marshal() ([]byte, error) {
	return toml.Marshal(c)
}
