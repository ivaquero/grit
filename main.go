// Command grit 是 Grit 的唯一可执行真源。
// 所有行为由 defaults/*.toml 声明，shell 代码由 grit 生成，不再手写第二份实现。
package main

import (
	"embed"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/ivaquero/grit/internal/complete"
	"github.com/ivaquero/grit/internal/config"
	"github.com/ivaquero/grit/internal/convert"
	"github.com/ivaquero/grit/internal/custom"
	"github.com/ivaquero/grit/internal/digest"
	"github.com/ivaquero/grit/internal/doctor"
	"github.com/ivaquero/grit/internal/filemgr"
	"github.com/ivaquero/grit/internal/juliamgr"
	"github.com/ivaquero/grit/internal/manifest"
	"github.com/ivaquero/grit/internal/migrate"
	"github.com/ivaquero/grit/internal/ospath"
	"github.com/ivaquero/grit/internal/selfupdate"
	"github.com/ivaquero/grit/internal/shell"
	"github.com/ivaquero/grit/internal/vscode"
)

//go:embed defaults/*.toml defaults/plugins/*.toml all:defaults/files
var defaultsFS embed.FS

// version 由构建时注入：-ldflags "-X main.version=0.1.0"。
var version = "0.1.0-dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	// `grit help` / `-h` / `--help` 是成功的查询，退出码必须和敲错命令区分开；
	// 以前两者都落到 default，于是 help 也返回 2，脚本里 `grit help && ...`
	// 永远走不到第二支。
	switch os.Args[1] {
	case "help", "-h", "--help":
		usageTo(os.Stdout)
		return
	}
	if len(os.Args) > 2 && (os.Args[2] == "-h" || os.Args[2] == "--help") {
		if text, ok := subUsage[os.Args[1]]; ok {
			fmt.Fprintln(os.Stdout, text)
			return
		}
	}

	var err error
	switch os.Args[1] {
	case "init":
		err = cmdInit(os.Args[2:])
	case "state":
		err = cmdState(os.Args[2:])
	case "shell":
		err = cmdShell(os.Args[2:])
	case "list":
		err = cmdList(os.Args[2:])
	case "file":
		err = cmdFile(os.Args[2:])
	case "manifest":
		err = cmdManifest(os.Args[2:])
	case "hash":
		err = cmdHash(os.Args[2:])
	case "bench":
		err = cmdBench(os.Args[2:])
	case "migrate":
		err = cmdMigrate(os.Args[2:])
	case "self-update":
		err = cmdSelfUpdate(os.Args[2:])
	case "conv":
		err = cmdConv(os.Args[2:])
	case "run":
		err = cmdRun(os.Args[2:])
	case "doctor":
		err = cmdDoctor(os.Args[2:])
	case "complete":
		err = cmdComplete(os.Args[2:])
	case "completion":
		err = cmdCompletion(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println("grit " + version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "grit: %v\n", err)
		os.Exit(1)
	}
}

func usage() { usageTo(os.Stderr) }

func usageTo(w io.Writer) {
	fmt.Fprintf(w, `grit — declarative shell and dotfile assembler

  grit init --shell <bash|zsh|pwsh> [--only-installed] [--check]
                                    generate shell integration
  grit state <plugin> <action> [args] print shell code to eval (state channel)
  grit run <plugin> <action> [args]  run a declared action that needs Go-side logic
  grit shell <proxy|export|history|profile> [args]
                                    the state channel for session-scoped settings
  grit file <backup|restore|catalyze|propagate|edit|browse> [-n] [-t] <key>...
  grit manifest <backup|apply|clean> <tool> [slot] [-n]
                                    install-list backup, restore and cleanup
  grit hash <%s> [file...]
                                    file digests, identical output in every shell
  grit bench [hyperfine flags]      time loading the current shell profile
  grit doctor [--strict]            check required commands and references
  grit conv <name> [file]           convert a file in place, or emit a fixed-name output
  grit migrate [--from <json>] [--to <toml>] [-n] [-f]
  grit self-update [-f] [--version <tag>] [-n]
                                    download and install a release binary
  grit list <aliases|plugins|elements|keys|conv|oxides|oxygen|manifests>
  grit completion --shell <sh>      print a shell completion script
  grit complete <context> [args]    print candidates (used by the script)
  grit version | help

Run "grit <command> -h" for one command's usage.
`, strings.Join(digest.Names(), "|"))
}

// subUsage 支撑 `grit <子命令> -h`：把总用法原样再打一遍没有信息量，
// 用户还得自己在二十行里挑那一行。
var subUsage = map[string]string{
	"init": `grit init --shell <bash|zsh|pwsh> [--only-installed] [--check]

生成 shell 集成片段：别名、element 解析结果、proxy 函数、插件 [init]。
--shell 省略时读 $GRIT_SHELL，再回退 bash。
--only-installed  跳过可执行文件不存在的插件条目。
--check           不打印片段，只校验 required 命令是否齐备（缺失退出码 1），适合 CI 门禁。`,
	"state": `grit state <plugin> <action> [args...]

输出「需要 eval 的 shell 代码」，用于改变当前会话状态（切目录、设环境变量、
起代理）。命令本身不改变状态，效果来自 shell eval 它的输出——所以
` + "`grit state ...`" + ` 失败时你的会话一定没被动过。
别名表里的 state 型条目走的就是这条路。`,
	"run": `grit run <plugin> <action> [args...]

执行声明中 runner = "run" 的动作：需要 Go 侧逻辑、但不产生 shell 代码的
一次性操作（例如把 VS Code 配置目录打开、清理 Julia 缓存）。`,
	"shell": `grit shell <proxy|export|history|profile> [args...]

  proxy [port|alias]          会话代理；无参数清除，别名取自 custom.toml 的 proxy_ports
  export [-d <default>] <key> [value...]
                              打印一条目标 shell 语法的 export；空值回落到 -d
  profile                     打印当前 shell 的 rc 文件 source 行
  history                     清理历史（连同历史文件一起截断）
所有子命令都按 $GRIT_SHELL / 探测出的 shell 语法输出。`,
	"file": `grit file <backup|restore|catalyze|propagate|edit|browse> [-n] [-t] <key>...

围绕注册表里的 element 操作配置文件：
  backup     把用户目录的文件收进 grit 的备份区（写入前自动备份）
  restore    从备份区写回用户目录
  catalyze   用内置默认模板生成文件（模板路径见 defaults/oxygen.toml）
  propagate  备份区 → 用户目录，方向与 restore 相同但语义是「同步」
  edit       $EDITOR 打开注册表里该键的文件
  browse     $FILEMANAGER 打开它所在目录
  -n         dry-run，只说要做什么
  -t         仅 edit：改用终端编辑器 $EDITOR_T（默认 vi），而不是 $EDITOR
<key>... 取 element 键（` + "`g`" + `、` + "`grc`" + `）；未知键跳过并说明原因，不会被当成路径。`,
	"manifest": `grit manifest <backup|apply|clean> <tool> [slot] [-n]

软件清单：backup 导出当前安装列表，apply 按清单装回来，clean 清缓存。
<tool> 取 defaults/manifest.toml 的段名（conda julia npm scoop tlmgr vscode winget）。
[slot] 是该工具声明的命名清单，省略则用默认清单。
-n 只打印将要执行的命令，不装不删。`,
	"hash": `grit hash <md5|sha1|sha224|sha256|sha384|sha512> [file...]

输出格式为 <hex> 两个空格 <name>，与 coreutils 的 md5sum / sha*sum 逐字节一致，
三个平台三种 shell 同一格式。省略 file 时读标准输入。`,
	"bench": `grit bench [hyperfine flags...]

用 hyperfine 计时「当前 shell 加载它的 rc 要多久」，即 alias tt 的实现。
额外参数原样转给 hyperfine，且以你传的为准（grit 的 --warmup 3 会自动让位，
否则 hyperfine 会因重复开关直接报错）。需要 PATH 上有 hyperfine。`,
	"doctor": `grit doctor [--strict]

检查三件事：插件要求的命令在不在 PATH、注册表引用的文件是否可达、
备份归属是否与 defaults/manifest.toml 一致（不一致会提示 manifestOwner）。
--strict 把 warning 也当失败，退出码 1，适合放进 CI。`,
	"conv": `grit conv <name> [file]

执行 defaults/convert.toml 里声明的文档转换，<name> 见
` + "`grit list conv`" + `（todocx / tohtml / topdf / totyp / tomp3 / tomp4 /
toipynb / tomd / tojpg / topng / py2html / ipynb2py / pdref）。
省略 file 时对当前目录的约定名操作，各转换器的输入输出名见 grit list conv。`,
	"list": `grit list <aliases|plugins|elements|keys|conv|oxides|oxygen|manifests>

  aliases    出厂 + custom.toml [aliases] 合并后的别名表
  plugins    每个插件的动作及其 runner 类型
  elements   注册表里的 element 键
  keys       所有可传给 grit file 的键
  conv       可用的文档转换器
  oxides     每个键的备份路径（OX_OXIDE 的等价物）
  oxygen     每个键的生成命令（OX_OXYGEN 的等价物）
  manifests  defaults/manifest.toml 的工具与清单槽位`,
	"completion": `grit completion --shell <bash|zsh|pwsh>

打印补全脚本，直接 source / eval 即可，候选项实时向二进制查询，
所以新增别名不需要重新生成任何东西。`,
	"complete": `grit complete <context> [args...]

补全脚本调用的底层接口，不适合人手使用。context 取
subcommands / actions / keys / converts / plugins / state-actions /
run-plugins / run-actions / manifest-actions / manifest-tools /
list-targets / shells / ports / julia-envs。`,
	"migrate": `grit migrate [--from <json>] [--to <toml>] [-n] [-f]

把 oxidizer 留下的 config.json 迁成 custom.toml。--from 默认在 oxidizer
的几个常见位置查找，--to 默认写进 $GRIT 配置目录，-n 只看会发生什么，
-f 覆盖已存在的目标文件。`,
	"self-update": `grit self-update [-f] [--version <tag>] [-n]

从 GitHub Release 下载对应平台的二进制并替换当前可执行文件。
-f 强制重装同一版本；--version 指定 tag；-n 只报告目标版本与将要落盘的路径。`,
}

func loadConfig() (*config.Config, error) {
	return config.Load(defaultsFS, "defaults")
}

func cmdInit(args []string) error {
	f := newFlagSet().
		Value("shell", "-s").
		Bool("only-installed").
		Bool("check")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}

	sh, err := resolveShell(f.value("shell"))
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := checkRunners(cfg); err != nil {
		return err
	}

	// 默认全量生成：命令暂时不在 PATH 不等于用户不需要那个别名。
	onlyInstalled, check := f.has("only-installed"), f.has("check")
	// 每个插件只判定一次，避免 actions 与 state 各打印一遍跳过原因。
	isEnabled := make(map[string]bool, len(cfg.Order))
	for _, pname := range cfg.Order {
		p := cfg.Plugins[pname]
		// 默认全量生成：命令暂时不在 PATH 不等于用户不需要那个别名。
		ok := matchesOS(p.OS)
		if ok && onlyInstalled && !p.Available(pathHit) {
			fmt.Fprintf(os.Stderr, "skip %s: %s not found in PATH\n", p.Name, requirementLabel(p))
			ok = false
		}
		isEnabled[pname] = ok
	}

	isWin := sh.Name() == "pwsh"

	root := gritRoot(isWin)

	// custom.toml 决定 element 覆盖、备份根与启动目录，因此必须一起参与生成。
	// 文件不存在时 custom.Load 返回空配置，首次使用不会报错。
	cu, err := loadCustom(root)
	if err != nil {
		return err
	}
	// [aliases] 是用户手写内容，坏名字会让生成的脚本在整个 shell 里语法失败，
	// 所以在这里拒绝而不是渲染出半条命令。
	if err := cu.ValidateAliases(); err != nil {
		return err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Grit — generated by `grit init --shell %s`. Do not edit.\n", sh.Name())
	b.WriteString("# Source of truth: defaults/*.toml. Regenerate after any change.\n\n")

	b.WriteString(sh.Export("GRIT", root) + "\n")
	b.WriteString(sh.Export("GRIT_SHELL", sh.Name()) + "\n")
	// GRIT_BACKUP / GRIT_DOWNLOAD 对应 oxidizer 的 OX_BACKUP / OX_DOWNLOAD：
	// 少了它们，shell 里就没有办法引用备份根。
	if backup := ospath.Conf(cu.BackupRoot(isWin), root, isWin); backup != "" {
		b.WriteString(sh.Export("GRIT_BACKUP", backup) + "\n")
	}
	if dl := ospath.Conf(cu.DownloadFolder, root, isWin); dl != "" {
		b.WriteString(sh.Export("GRIT_DOWNLOAD", dl) + "\n")
	}
	for _, ex := range cfg.Exports {
		if !matchesOS(ex.OS) {
			continue
		}
		// 只补默认值：EDITOR 这类变量用户多半自己配过，覆盖它属于越权。
		b.WriteString(sh.ExportDefault(ex.Key, ex.Value) + "\n")
	}
	b.WriteString("\n")

	b.WriteString(sh.Assoc("GRIT_ELEMENT", elementPairs(cfg, cu, isWin, root)) + "\n\n")

	b.WriteString("# --- aliases ---\n")
	for _, a := range mergedAliases(cfg, cu) {
		if !matchesOS(a.OS) {
			continue
		}
		b.WriteString(sh.Alias(a.Name, a.Cmd) + "\n")
	}

	b.WriteString("\n# --- package managers ---\n")
	for _, pname := range cfg.Order {
		p := cfg.Plugins[pname]
		if !isEnabled[pname] {
			continue
		}
		for _, k := range sortedKeys(p.Actions) {
			tmpl := p.Actions[k]
			// 参数是环境槽位的动作必须现算（短名要查 [env.<tool>]），
			// alias 里写死的命令行做不到，因此和 [run] 一样绕道 grit run。
			// 判定口径与 dispatchRun 的回退分支一致：模板仍然只有一份。
			if config.NeedsEnv(tmpl) {
				b.WriteString(sh.Alias(p.Abbr+k, "grit run "+p.Name+" "+k+" {0}") + "\n")
				continue
			}
			tmpl, err = expandBackend(tmpl, p)
			if err != nil {
				return err
			}
			b.WriteString(sh.Alias(p.Abbr+k, tmpl) + "\n")
		}
		// run 的 key 是完整命令名，统一走 grit run 这一个入口：
		// julia / vscode 存在与否不影响命令树，新增插件不必再加子命令。
		for _, k := range sortedRunKeys(p.Run, false) {
			b.WriteString(sh.Alias(k, "grit run "+p.Name+" "+k+" {0}") + "\n")
		}
	}

	// 清单三件套：命令名由 defaults/manifest.toml 派生，工具名只出现在参数里，
	// 因此命令树本身与 oxidizer 的 back_* / up_* / clean_* 对齐。
	if len(cfg.Manifests) > 0 {
		b.WriteString("\n# --- install manifests ---\n")
		for _, m := range cfg.Manifests {
			if !isEnabled[m.Tool] {
				continue
			}
			slot := ""
			if m.Slot {
				slot = " {0}"
			}
			b.WriteString(sh.Alias("back_"+m.Stem, "grit manifest backup "+m.Tool+slot) + "\n")
			b.WriteString(sh.Alias("up_"+m.Stem, "grit manifest apply "+m.Tool+slot) + "\n")
			if m.Clean {
				b.WriteString(sh.Alias("clean_"+m.Stem, "grit manifest clean "+m.Tool+slot) + "\n")
			}
		}
	}

	b.WriteString("\n# --- conversions ---\n")
	seenConv := make(map[string]bool, len(cfg.Converts))
	for _, cv := range cfg.Converts {
		if !matchesOS(cv.OS) || seenConv[cv.Name] {
			continue
		}
		seenConv[cv.Name] = true
		b.WriteString(sh.Alias(cv.Name, "grit conv "+cv.Name) + "\n")
	}

	b.WriteString("\n# --- tool integrations (must run in the parent shell) ---\n")
	for _, pname := range cfg.Order {
		p := cfg.Plugins[pname]
		if !isEnabled[pname] || len(p.Init) == 0 {
			continue
		}
		snippet, ok := p.Init[sh.Name()]
		if !ok || strings.TrimSpace(snippet) == "" {
			continue
		}
		// requires 非空时套一层存在性判断：grit 默认全量生成，
		// 没装 zoxide / starship 的机器不该每次开 shell 都报错。
		b.WriteString(sh.Guard(p.Requires, snippet) + "\n")
	}

	b.WriteString("\n# --- state channel: these must mutate the current shell ---\n")
	for _, pname := range cfg.Order {
		p := cfg.Plugins[pname]
		if !isEnabled[pname] {
			continue
		}
		keys := sortedKeys(p.State)
		for _, k := range keys {
			b.WriteString(sh.State(k, p.Name, k) + "\n")
		}
		// 标了 state 的 run 条目走同一条 eval 通道：
		// 执行器只打印 shell 代码，真正改环境的是父 shell。
		for _, k := range sortedRunKeys(p.Run, true) {
			b.WriteString(sh.State(k, p.Name, k) + "\n")
		}
	}

	// 启动目录放在最后：前面的别名与集成不该被一次 cd 影响，
	// 而用户期望「打开 shell 就落在工作目录」。
	if cu.StartupFolder != "" {
		if dir := ospath.Conf(cu.StartupFolder, root, isWin); dir != "" {
			b.WriteString("\n# --- startup directory ---\n")
			b.WriteString(sh.CdIfDir(dir) + "\n")
		}
	}

	if !check {
		_, err = os.Stdout.WriteString(b.String())
		return err
	}
	// --check 的语义是 CI 门禁：不打印片段（stdout 是要 eval 的内容，
	// 混进任何东西都不对），只校验 required 命令齐不齐，缺失时非零退出。
	rep := doctor.Check(cfg, cu, root, defaultsFS)
	fmt.Fprintln(os.Stderr, "grit: "+rep.Summary())
	if len(rep.Missing) > 0 {
		return fmt.Errorf("--check: %d required command(s) missing", len(rep.Missing))
	}
	return nil
}

// mergedAliases 把 custom.toml 的 [aliases] 接到出厂别名表上。
//
// 同名时用户的赢，但保留出厂条目的 os 限定（用户多半只是换个命令体，不是换平台）；
// 覆盖会在 stderr 提示一行——出厂有 49 条别名，`ll` / `cl` 这种短名很容易撞上，
// 不提示的话用户只会觉得「我写的别名没生效」。
// 值走的是和 defaults/aliases.toml 完全相同的渲染路径，因此 {0} / {self} / {shell}
// 与「参数出现在命令中间就降级成函数」这些规则一并生效。
func mergedAliases(cfg *config.Config, cu *custom.Config) []config.Alias {
	out := append([]config.Alias(nil), cfg.Aliases...)
	at := make(map[string]int, len(out))
	for i, a := range out {
		at[a.Name] = i
	}
	for _, ua := range cu.UserAliases() {
		if i, ok := at[ua.Name]; ok {
			fmt.Fprintf(os.Stderr, "note: custom.toml overrides alias %q\n", ua.Name)
			out[i].Cmd = ua.Cmd
			continue
		}
		out = append(out, config.Alias{Name: ua.Name, Cmd: ua.Cmd})
	}
	return out
}

// elementPairs 生成 GRIT_ELEMENT 的键值对。
// 先取 custom.toml 的 [elements] 覆盖，再按目标 shell 选列并展开记号；
// 展开失败（环境变量缺失）的项直接不注册，而不是留下半截路径。
func elementPairs(cfg *config.Config, cu *custom.Config, isWin bool, root string) [][2]string {
	var pairs [][2]string
	for _, e := range cfg.Elements {
		p, overridden := cu.ElementOverride(e.Key)
		if !overridden {
			p = e.Path(isWin)
		}
		if p == "" {
			continue
		}
		if v := ospath.Conf(p, root, isWin); v != "" {
			pairs = append(pairs, [2]string{e.Key, v})
		}
	}
	return pairs
}

func cmdState(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: grit state <plugin> <action> [args...]")
	}
	pluginName, action, rest := args[0], args[1], args[2:]

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	p, ok := cfg.Plugin(pluginName)
	if !ok {
		return fmt.Errorf("unknown plugin %q", pluginName)
	}
	tmpl, ok := p.State[action]
	if !ok {
		// [run] 里标了 state 的条目属于同一条 eval 通道：
		// 它没有 shell 模板，输出由执行器现算，但仍然只打印 shell 代码。
		if r, isRun := p.Run[action]; isRun && r.State {
			return dispatchRun(p, action, rest)
		}
		return fmt.Errorf("plugin %q has no state action %q", pluginName, action)
	}

	// resolveContext 已经按 GRIT_SHELL 选过 shell，这里复用它，
	// 避免两处解析在边界情况下给出不同答案。
	ctx, err := resolveContext("")
	if err != nil {
		return err
	}
	sh := ctx.sh

	cmdline, err := renderPluginTemplate(sh, p, ctx.cu, ctx.isWin, tmpl, rest)
	if err != nil {
		return err
	}
	return runShell(sh, cmdline)
}

// runShell 执行一条命令并把它的输出原样交给调用方 shell 去 eval。
// grit 不计算环境，只做路由：真正懂「怎么改环境」的是被调用的工具。
func runShell(sh shell.Shell, cmdline string) error {
	var c *exec.Cmd
	if sh.Name() == "pwsh" {
		// Windows 自带 Windows PowerShell（powershell），但越来越多环境只装了
		// PowerShell 7（pwsh），macOS / Linux 更是只有 pwsh。按可用性探测，
		// 两种都没有时给出可操作的错误，而不是笼统的 "file not found"。
		exe := firstInPath("pwsh", "powershell")
		if exe == "" {
			return fmt.Errorf("neither pwsh nor powershell is in PATH; install PowerShell or choose another shell")
		}
		c = exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", cmdline)
	} else {
		c = exec.Command(sh.Interpreter(), "-c", cmdline)
	}
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Stdin = os.Stdin
	return c.Run()
}

// lookPath 是 PATH 查询的注入点，与 filemgr 的做法一致：
// 后端探测与 --only-installed / doctor 的判定都要查 PATH，测试里换成假表即可。
var lookPath = exec.LookPath

// firstInPath 返回第一个能在 PATH 中找到的可执行文件名，全找不到返回空。
func firstInPath(names ...string) string {
	for _, n := range names {
		if _, err := lookPath(n); err == nil {
			return n
		}
	}
	return ""
}

// historyClearLines 给出「清空当前 shell 命令历史」必须在父 shell 执行的语句。
// 对应 oxidizer 的 ccc：它按 ${SHELL} 分岔，zsh 走 history -p、bash 走 history -c。
// 这里按各 shell 真实有效的写法实现——zsh 的 history 就是 fc，不接受 -c，
// 所以清文件之后用 fc -R 重新装载；PowerShell 的历史落在 PSReadLine 的
// ConsoleHost_history.txt，只 Clear-History 是清不掉磁盘上那份的。
// pwsh 跨平台分发，Windows 落 %APPDATA%、Linux/macOS 落 ~/.local/share，
// 两个位置都发一条静默删除，本机命不中的那条是 no-op。
func historyClearLines(sh shell.Shell) ([]string, error) {
	switch sh.Name() {
	case "pwsh":
		return []string{
			"Clear-History",
			`Remove-Item -ErrorAction SilentlyContinue "$env:APPDATA\Microsoft\Windows\PowerShell\PSReadLine\ConsoleHost_history.txt"`,
			`Remove-Item -ErrorAction SilentlyContinue "$HOME/.local/share/powershell/PSReadLine/ConsoleHost_history.txt"`,
			"Clear-Host",
		}, nil
	case "zsh":
		path := ospath.Expand("~/.zsh_history", false)
		return []string{
			": > " + sh.Quote(path),
			"fc -R " + sh.Quote(path),
			"reset",
		}, nil
	case "bash":
		path := ospath.Expand("~/.bash_history", false)
		return []string{
			"history -c",
			": > " + sh.Quote(path),
			"reset",
		}, nil
	}
	return nil, fmt.Errorf("grit shell history 不支持 %s", sh.Name())
}

// exportPair 解析 `grit shell export` 的参数：可选 -d <default>、变量名、可选值。
//
// -d 对应 oxidizer 里 `if ([string]::IsNullOrEmpty($args)) { $value = <默认> }`
// 那一类分支：静态模板做不到「有参数用参数、没参数用默认」，只能在这一层兜住。
// key 会直接拼进 `export K='V'` / `$env:K = 'V'`，只有 value 被引用，
// 所以 key 必须校验——否则 key 里的 ';' 在 eval 时就变成命令注入。
func exportPair(rest []string) (key, value string, err error) {
	def := ""
	if len(rest) >= 2 && rest[0] == "-d" {
		def, rest = rest[1], rest[2:]
	}
	if len(rest) < 1 {
		return "", "", fmt.Errorf("usage: grit shell export [-d <default>] <key> [value...]")
	}
	if len(rest) == 1 && def == "" {
		return "", "", fmt.Errorf("missing value for %s", rest[0])
	}
	key = rest[0]
	if !ospath.ValidEnvName(key) {
		return "", "", fmt.Errorf("invalid environment variable name %q", key)
	}
	value = strings.Join(rest[1:], " ")
	if value == "" {
		value = def
	}
	return key, value, nil
}

func cmdShell(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: grit shell <export|proxy|profile|history> ...")
	}
	sh, err := resolveShell("")
	if err != nil {
		return err
	}

	switch args[0] {
	case "export":
		key, value, err := exportPair(args[1:])
		if err != nil {
			return err
		}
		fmt.Println(sh.Export(key, value))
		return nil
	case "proxy":
		return printProxy(sh, args[1:])
	case "history":
		lines, err := historyClearLines(sh)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}
		return nil
	case "profile":
		// frf 的实现体：grit 是子进程，source 必须由父 shell 执行，
		// 所以这里只打印那一行，由生成的包装函数 eval。
		if sh.Name() == "pwsh" {
			// $PROFILE 是 PowerShell 的自动变量，加上引号就变成字面量。
			fmt.Println(". $PROFILE")
			return nil
		}
		path, ok := profilePath(sh.Name())
		if !ok {
			return fmt.Errorf("cannot determine the profile file for %s", sh.Name())
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("profile %s does not exist", path)
		}
		fmt.Println(sh.Source(path))
		return nil
	}
	return fmt.Errorf("unknown shell subcommand %q", args[0])
}

// profilePath 返回 POSIX shell 的配置文件；PowerShell 走 $PROFILE 自动变量。
func profilePath(name string) (string, bool) {
	switch name {
	case "zsh":
		return ospath.Expand("~/.zshrc", false), true
	case "bash":
		return ospath.Expand("~/.bashrc", false), true
	}
	return "", false
}

// printProxy 输出代理环境变量。无参数表示清除；参数先查 custom.toml 的
// proxy_ports 别名，查不到再按端口号解析。
// 别名不再限制单字符：表里写 cl = 7890 是用户配置，按长度猜「这是别名还是端口」
// 会让两位数端口与多字符别名互相抢语义。
func printProxy(sh shell.Shell, args []string) error {
	keys := []string{"https_proxy", "http_proxy", "all_proxy"}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "unset all proxies")
		for _, k := range keys {
			fmt.Println(sh.Export(k, ""))
		}
		return nil
	}

	port := args[0]
	cu, err := loadCustom(gritRoot(sh.Name() == "pwsh"))
	if err != nil {
		return err
	}
	if n, ok := cu.ProxyPorts[port]; ok {
		port = strconv.Itoa(n)
	}
	// 端口必须是 1-65535：配置里写错或直接传字符串时及早失败，
	// 避免生成 http://127.0.0.1:-1 这类无效代理 URL。
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid proxy port %q (want 1-65535 or a name in proxy_ports)", args[0])
	}
	fmt.Fprintf(os.Stderr, "using proxies with port %s\n", port)

	fmt.Println(sh.Export("https_proxy", "http://127.0.0.1:"+port))
	fmt.Println(sh.Export("http_proxy", "http://127.0.0.1:"+port))
	fmt.Println(sh.Export("all_proxy", "socks5://127.0.0.1:"+port))
	return nil
}

func cmdList(args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return fmt.Errorf("usage: grit list <aliases|plugins|elements|keys|conv>")
	}

	switch args[0] {
	case "aliases":
		cu, err := loadCustom(gritRoot(runtime.GOOS == "windows"))
		if err != nil {
			return err
		}
		if err := cu.ValidateAliases(); err != nil {
			return err
		}
		for _, a := range mergedAliases(cfg, cu) {
			fmt.Printf("%-8s %s\n", a.Name, a.Cmd)
		}
	case "plugins":
		for _, name := range cfg.Order {
			p := cfg.Plugins[name]
			fmt.Printf("%s (%s)\n", p.Name, p.Abbr)
			// 列宽 = 三组命令名里最长者；run / state 的 key 是完整命令名，
			// 长短不一（jlenvs 比 jlis 长），写死会错位。
			actKeys, runKeys, stKeys := sortedKeys(p.Actions), sortedRunKeys(p.Run, false), sortedKeys(p.State)
			evalKeys := sortedRunKeys(p.Run, true)
			width := len(p.Abbr)
			for _, k := range actKeys {
				width = max(width, len(p.Abbr+k))
			}
			for _, k := range append(runKeys, append(stKeys, evalKeys...)...) {
				width = max(width, len(k))
			}
			for _, k := range actKeys {
				fmt.Printf("  %-*s %-4s %s\n", width, p.Abbr+k, "exec", p.Actions[k])
			}
			for _, k := range runKeys {
				fmt.Printf("  %-*s %-4s grit run %s %s\n", width, k, "run", p.Name, k)
			}
			for _, k := range evalKeys {
				// eval 通道：执行器只打印 shell 代码，改环境的是父 shell。
				fmt.Printf("  %-*s %-4s grit run %s %s  [eval]\n", width, k, "run", p.Name, k)
			}
			for _, k := range stKeys {
				// state 的 key 已经是完整命令名。
				fmt.Printf("  %-*s %-4s %s\n", width, k, "state", p.State[k])
			}
		}
	case "elements":
		isWin := false
		root := ""
		var cu *custom.Config
		if ctx, e := resolveContext(""); e == nil {
			isWin, root, cu = ctx.isWin, ctx.root, ctx.cu
		}
		for _, kv := range elementPairs(cfg, cu, isWin, root) {
			fmt.Printf("%-5s %s\n", kv[0], kv[1])
		}
	case "oxygen":
		// 原 lsox：列出可以用 grit file catalyze 的默认模板键。
		for _, k := range sortedKeys(cfg.Oxygen) {
			fmt.Printf("%-5s %s\n", k, cfg.Oxygen[k])
		}
	case "oxides":
		// 原 lsoxbk：备份槽位及其落点，路径相对 oxide_folder。
		ctx, err := resolveContext("")
		if err != nil {
			return err
		}
		if len(ctx.cu.Oxides) == 0 {
			fmt.Fprintf(os.Stderr, "no oxides entries in %s\n", ctx.cu.Path)
			return nil
		}
		for _, k := range sortedKeys(ctx.cu.Oxides) {
			fmt.Printf("%-6s %s\n", k, ctx.cu.Oxides[k])
		}
	case "manifests":
		// 先算列宽：file 带 {slot} 时长度不一，写死会错位。
		wFile, wDump := 0, 0
		for _, m := range cfg.Manifests {
			wFile, wDump = max(wFile, len(m.File)), max(wDump, len(m.Dump))
		}
		for _, m := range cfg.Manifests {
			clean := ""
			if m.Clean {
				clean = "  [clean]"
			}
			runner := ""
			if m.Runner != "" {
				runner = "  [runner: " + m.Runner + "]"
			}
			fmt.Printf("%-8s %-9s %-*s  %-*s%s%s\n",
				m.Tool, m.Stem, wFile, m.File, wDump, m.Dump, clean, runner)
		}
	case "keys":
		// 与补全共用一套平台过滤，避免两处规则漂移。
		// keys 上下文只用 cfg，不读 custom.toml；显式传 nil 表达这一依赖，
		// 避免伪造空配置掩盖将来的 plumbing 错误。
		sh, err := resolveShell("")
		if err != nil {
			return err
		}
		keys, err := complete.CandidatesFor("keys", cfg, nil, sh.Name() == "pwsh")
		if err != nil {
			return err
		}
		for _, k := range keys {
			fmt.Println(k)
		}
	case "conv":
		for _, cv := range cfg.Converts {
			from := cv.InExt
			if from == "" {
				from = "*"
			}
			extra := ""
			if cv.Engine {
				extra = "  [engine]"
			}
			if cv.Stdout {
				extra += "  [stdout]"
			}
			if cv.Out != "" {
				extra += "  [out: " + cv.Out + "]"
			}
			fmt.Printf("%-10s %-6s -> %-5s %s%s\n", cv.Name, from, cv.Ext, cv.Tool, extra)
		}
	default:
		return fmt.Errorf("unknown list target %q", args[0])
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// sortedRunKeys 取出 [run] 表里属于指定通道的 key，已排序。
// state 为真的是 eval 通道（执行器只打印 shell 代码），其余直接执行。
func sortedRunKeys(m map[string]config.Run, state bool) []string {
	out := make([]string, 0, len(m))
	for k, r := range m {
		if r.State == state {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// checkRunners 在生成之前校验执行器名：
// 写出一条一调用就报 unknown runner 的 alias 比直接失败更糟。
func checkRunners(cfg *config.Config) error {
	for _, name := range cfg.Order {
		for k, r := range cfg.Plugins[name].Run {
			switch r.Runner {
			case runnerJulia, runnerVSCode:
			default:
				return fmt.Errorf("%s/%s: unknown runner %q", name, k, r.Runner)
			}
		}
	}
	return nil
}

// matchesOS 判断声明里的平台限定是否适用于当前系统。
// 用 runtime.GOOS 而不是目标 shell：命令是否存在由宿主系统决定，
// 与路径风格由目标 shell 决定是两件事。
func matchesOS(want string) bool {
	return want == "" || want == runtime.GOOS
}

// gritRoot 返回用户配置目录。
// 设置 GRIT 时用仓库模式（配置与 defaults 都在仓库里）；
// 否则是独立分发模式，配置放在系统的用户配置目录下。
func gritRoot(isWin bool) string {
	if root := os.Getenv("GRIT"); root != "" {
		return ospath.Norm(root, isWin)
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return ospath.Norm(filepath.Join(dir, "grit"), isWin)
	}
	if exe, err := os.Executable(); err == nil {
		return ospath.Norm(filepath.Dir(exe), isWin)
	}
	return ""
}

// loadCustom 读取 root 下的 custom.toml。root 为空时立即失败：
// 拼出相对路径会让配置来源随当前工作目录漂移，读到仓库副本或空表都是错的。
func loadCustom(root string) (*custom.Config, error) {
	if root == "" {
		return nil, fmt.Errorf("cannot locate the grit config directory; set $GRIT")
	}
	return custom.Load(filepath.Join(root, "custom.toml"))
}

// cmdFile 实现 L2：四个文件动作，纯 IO，不依赖 shell。
func cmdFile(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: grit file <backup|restore|catalyze|propagate|edit|browse> [-n] [-t] <key>...")
	}
	action := filemgr.Action(args[0])
	isOpen := action == filemgr.Edit || action == filemgr.Browse
	if !isOpen && !filemgr.Valid(action) {
		return fmt.Errorf("unknown action %q", args[0])
	}

	f := newFlagSet().Bool("dry-run", "-n").Bool("terminal", "-t")
	if err := f.parse(args[1:]); err != nil {
		return err
	}
	dry := f.has("dry-run")
	keys := f.Pos

	if action != filemgr.Edit && f.has("terminal") {
		return fmt.Errorf("-t only applies to grit file edit")
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, err := resolveContext("")
	if err != nil {
		return err
	}
	isWin, cu := ctx.isWin, ctx.cu

	set := filemgr.Set{
		Element:  map[string]string{},
		Oxide:    cu.Oxides,
		Oxygen:   map[string]string{},
		Backup:   ospath.Expand(cu.BackupRoot(isWin), isWin),
		IsWin:    isWin,
		Defaults: defaultsFS,
	}
	for _, kv := range elementPairs(cfg, cu, isWin, ctx.root) {
		set.Element[kv[0]] = kv[1]
	}
	// 默认模板随二进制内嵌，因此不依赖仓库目录。
	for k, rel := range cfg.Oxygen {
		set.Oxygen[k] = filepath.ToSlash(rel)
	}

	if isOpen {
		mode := filemgr.InEditor
		if action == filemgr.Browse {
			mode = filemgr.InPager
		} else if f.has("terminal") {
			mode = filemgr.InTermEditor
		}
		return filemgr.Open(set, mode, keys, filemgr.Options{DryRun: dry, Out: os.Stdout})
	}

	if set.Backup == "" && action != filemgr.Catalyze {
		return fmt.Errorf("oxide_folder is not set in %s", cu.Path)
	}

	return filemgr.Run(set, action, keys, filemgr.Options{DryRun: dry, Out: os.Stdout})
}

// benchSpec 组装 grit bench 要计时的命令。对应 oxidizer 的 tt
// （hyperfine --warmup 3 --shell powershell '. $PROFILE'）。
//
// 之所以放在 Go 侧而不是写成别名：目标 shell 不同，被计时的命令就不同——
// bash / zsh 要 source 具体的 rc 文件路径，PowerShell 要 source $PROFILE
// 自动变量；别名模板在生成期写死，拿不到运行期的 shell 判定。
//
// 返回的 command 已经自带所需的引用，直接作为一个 argv 传给 hyperfine。
func benchSpec(sh shell.Shell) (shellName, command string, err error) {
	if sh.Name() == "pwsh" {
		// $PROFILE 不能加引号，否则变成字面量；hyperfine 的 --shell 收 Windows 上
		// 真实存在的 powershell.exe，而不是 pwsh 这个名字。
		return sh.Interpreter(), ". $PROFILE", nil
	}
	path, ok := profilePath(sh.Name())
	if !ok {
		return "", "", fmt.Errorf("cannot determine the profile file for %s", sh.Name())
	}
	// 与 grit shell profile 同口径：rc 文件不存在时如实报错，
	// 而不是计一个空命令的时——那会让"我的 shell 很快"这个结论失去意义。
	if _, e := os.Stat(path); e != nil {
		return "", "", fmt.Errorf("profile %s does not exist", path)
	}
	if runtime.GOOS == "windows" {
		// Windows 宿主上被 `--shell bash` 拉起来的可能是 Git Bash，也可能是
		// WSL 的 /bin/bash（本机实测两者对同一个命令串的结果不同：WSL 看不见
		// C:/ 开头的路径）。计时语义是「这个 shell 加载它自己的 rc 要多久」，
		// 所以传 ~ 形式，让实际执行的那个 shell 自己解析主目录。
		return sh.Name(), ". ~/" + filepath.Base(path), nil
	}
	return sh.Name(), sh.Source(path), nil
}

// cmdBench 用 hyperfine 计时当前 shell 加载配置文件的耗时。
// 除位置参数外的额外 flag（如 --runs 10）原样转给 hyperfine，便于调参。
func cmdBench(args []string) error {
	sh, err := resolveShell("")
	if err != nil {
		return err
	}
	shellName, command, err := benchSpec(sh)
	if err != nil {
		return err
	}
	if _, e := lookPath("hyperfine"); e != nil {
		return fmt.Errorf("grit bench 需要 hyperfine，先安装：scoop install hyperfine / brew install hyperfine")
	}
	argv := benchArgv(shellName, args, command)
	cmd := exec.Command("hyperfine", argv...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		// hyperfine 自己的报错已经打到 stderr，这里不再重复，只传递退出码。
		if exit, ok := e.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		return e
	}
	return nil
}

// benchArgv 组装 hyperfine 的参数。grit 的默认值（--warmup 3 / --shell <name>）
// 允许用户覆盖：hyperfine 对重复开关是直接报错的
// （`error: the argument '--warmup <NUM>' cannot be used multiple times`），
// 而「原样把额外 flag 转给 hyperfine」正是 grit bench 的卖点，两者必须兼容。
func benchArgv(shellName string, args []string, command string) []string {
	out := make([]string, 0, len(args)+4)
	if !hasFlag(args, "--warmup", "-w") {
		out = append(out, "--warmup", "3")
	}
	if !hasFlag(args, "--shell", "-s") {
		out = append(out, "--shell", shellName)
	}
	out = append(out, args...)
	return append(out, command)
}

// hasFlag 认四种写法：--warmup 2 / --warmup=2 / -w 2 / -w2。
func hasFlag(args []string, long, short string) bool {
	for _, a := range args {
		if a == long || a == short || strings.HasPrefix(a, long+"=") || strings.HasPrefix(a, short) {
			return true
		}
	}
	return false
}

// cmdHash 计算文件摘要，对应 md5 / sha1 / sha2 / sha5 四个别名。
// oxidizer 把这四条直接转发给 coreutils 的 md5sum.exe / sha256sum.exe，
// 在 Windows 上要求额外装 coreutils，在 Linux / macOS 上命令名又各不相同；
// 收进二进制后三种 shell、三个平台给出同样的输出格式（`<hex>  <name>`）。
func cmdHash(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: grit hash <%s> [file...]（无文件时读标准输入）",
			strings.Join(digest.Names(), "|"))
	}
	algo := args[0]
	if !digest.Supports(algo) {
		return fmt.Errorf("unsupported algorithm %q; supported: %s", algo, strings.Join(digest.Names(), ", "))
	}
	return digest.Run(algo, args[1:], os.Stdout, os.Stderr)
}

// cmdManifest 执行安装清单的备份 / 还原 / 清理，对应 back_* / up_* / clean_*。
// 工具名只作为参数出现，命令树保持 grit manifest <action> <tool>。
func cmdManifest(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: grit manifest <backup|apply|clean> <tool> [slot] [-n]")
	}
	verb, tool := args[0], args[1]

	f := newFlagSet().Bool("dry-run", "-n")
	if err := f.parse(args[2:]); err != nil {
		return err
	}
	slot := ""
	if len(f.Pos) > 0 {
		slot = f.Pos[0]
	}
	if len(f.Pos) > 1 {
		return fmt.Errorf("unexpected argument %q", f.Pos[1])
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	m, ok := cfg.ManifestFor(tool)
	if !ok {
		var known []string
		for _, x := range cfg.Manifests {
			known = append(known, x.Tool)
		}
		return fmt.Errorf("no manifest declared for %q (known: %s)", tool, strings.Join(known, ", "))
	}
	ctx, err := resolveContext("")
	if err != nil {
		return err
	}

	env := &manifest.Env{
		Tool:       m.Tool,
		Slot:       slot,
		BackupRoot: ospath.Expand(ctx.cu.BackupRoot(ctx.isWin), ctx.isWin),
		Oxides:     ctx.cu.Oxides,
		Shortcuts:  ctx.cu.EnvShortcuts(m.Tool, ctx.isWin),
		Out:        os.Stdout,
		Err:        os.Stderr,
		DryRun:     f.has("dry-run"),
	}
	if m.Runner == runnerJulia {
		env.Julia = func(v, s, file string) error {
			return juliamgr.Manifest(v, s, file, ctx.cu, ctx.isWin, os.Stdout, os.Stderr, env.DryRun)
		}
	} else if m.Runner != "" {
		return fmt.Errorf("manifest %q: unknown runner %q", m.Stem, m.Runner)
	}
	return manifest.Run(m, verb, env)
}

// cmdMigrate 把 custom.json 转成 custom.toml，一次性、可预演。
func cmdMigrate(args []string) error {
	f := newFlagSet().
		Value("from").
		Value("to").
		Bool("force", "-f").
		Bool("dry-run", "-n")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}
	force, dry := f.has("force"), f.has("dry-run")

	// migrate 是一次性引导动作，路径风格与目标 shell 无关：用非 Windows 默认根目录。
	root := gritRoot(false)
	from := f.value("from")
	if from == "" {
		from = filepath.Join(root, "custom.json")
	}
	to := f.value("to")
	if to == "" {
		to = filepath.Join(root, "custom.toml")
	}

	if _, err := os.Stat(from); err != nil {
		return fmt.Errorf("cannot read %s: %w", from, err)
	}
	if !dry {
		if _, err := os.Stat(to); err == nil && !force {
			return fmt.Errorf("%s already exists; pass --force to overwrite", to)
		}
	}

	cfg, err := migrate.FromFile(from)
	if err != nil {
		return err
	}
	out, err := migrate.Render(cfg)
	if err != nil {
		return err
	}

	if dry {
		_, err = os.Stdout.Write(out)
		return err
	}
	if err := os.WriteFile(to, out, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", to)
	fmt.Println("custom.json is no longer read; edit custom.toml from now on")
	return nil
}

// cmdSelfUpdate 从 GitHub Release 更新本体。
// 不依赖 git：独立分发模式与仓库模式走同一条路径。
func cmdSelfUpdate(args []string) error {
	f := newFlagSet().
		Bool("force", "-f").
		Bool("dry-run", "-n").
		Value("version")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}
	force, dry, want := f.has("force"), f.has("dry-run"), f.value("version")
	return selfupdate.Run(selfupdate.Options{
		Current: version,
		Version: want,
		Force:   force,
		DryRun:  dry,
		Out:     os.Stdout,
	})
}

// cmdConv 执行一条声明式格式转换。
// 固定输出名的规则（out 字段）可以不带输入文件，输出落在当前目录。
func cmdConv(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: grit conv <name> [file]")
	}
	name := args[0]
	file := ""
	if len(args) > 1 {
		file = args[1]
	}
	if len(args) > 2 {
		return fmt.Errorf("unexpected argument %q (usage: grit conv <name> [file])", args[2])
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	inExt := ""
	if file != "" {
		inExt = strings.TrimPrefix(filepath.Ext(file), ".")
	}
	cv, ok := cfg.ConvertFor(name, inExt)
	if !ok {
		// 名字存在但输入扩展名对不上时，说清楚要什么，不要甩一句 unknown。
		var want []string
		for _, c := range cfg.Converts {
			if c.Name == name && c.InExt != "" {
				want = append(want, "."+c.InExt)
			}
		}
		if len(want) > 0 {
			return fmt.Errorf("conversion %q needs one of these inputs: %s", name, strings.Join(want, ", "))
		}
		return fmt.Errorf("unknown conversion %q (see `grit list conv`)", name)
	}
	if !matchesOS(cv.OS) {
		return fmt.Errorf("%s is not available on this platform", name)
	}
	if file == "" && cv.NeedsInput() {
		return fmt.Errorf("usage: grit conv %s <file>", name)
	}
	return convert.Run(cv, file, os.Stdout)
}

// cmdComplete 输出某上下文下的候选值，由补全脚本在每次 TAB 时调用。
func cmdComplete(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: grit complete <%s>", strings.Join(complete.Contexts(), "|"))
	}
	context := args[0]

	// 每次 TAB 都调用本命令，按需加载：静态上下文连配置都不解析，
	// 只用内嵌配置的上下文跳过 custom.toml 的磁盘读取，
	// 只有 ports / julia-envs 才走完整的 resolveContext。
	var cfg *config.Config
	var cu *custom.Config
	if complete.NeedsConfig(context) {
		loaded, err := loadConfig()
		if err != nil {
			return err
		}
		cfg = loaded
	}
	if complete.NeedsCustom(context) {
		ctx, err := resolveContext("")
		if err != nil {
			return err
		}
		cu = ctx.cu
	}

	sh, err := resolveShell("")
	if err != nil {
		return err
	}
	vals, err := complete.CandidatesFor(context, cfg, cu, sh.Name() == "pwsh", args[1:]...)
	if err != nil {
		return err
	}
	for _, v := range vals {
		fmt.Println(v)
	}
	return nil
}

// cmdCompletion 输出指定 shell 的补全脚本。
func cmdCompletion(args []string) error {
	f := newFlagSet().Value("shell", "-s")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}
	sh, err := resolveShell(f.value("shell"))
	if err != nil {
		return err
	}
	s, err := complete.Script(sh.Name())
	if err != nil {
		return err
	}
	_, err = os.Stdout.WriteString(s)
	return err
}

// runner 名取自 [run] 表的 runner 字段，是内部标识，不出现在命令树里。
const (
	runnerJulia  = "julia"
	runnerVSCode = "vscode"
)

// cmdRun 是 L2 的统一入口：所有「参数变换无法用静态模板表达」的动作都从这里进来。
//
// 命令树里因此不再有工具名 —— julia / vscode 只是插件名，
// 新增同类工具时改配置即可，不必再加一个子命令。
func cmdRun(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: grit run <plugin> <action> [args...]")
	}
	pluginName, action, rest := args[0], args[1], args[2:]

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	p, ok := cfg.Plugin(pluginName)
	if !ok {
		return fmt.Errorf("unknown plugin %q", pluginName)
	}
	return dispatchRun(p, action, rest)
}

// dispatchRun 把一条声明路由到 [run] 执行器或 [actions] 转发模板。
// grit run 与 grit state（eval 通道里标了 state 的 run 条目）共用它，
// 后者因此不必再走一遍 cmdRun 的 loadConfig。
func dispatchRun(p *config.Plugin, action string, rest []string) error {
	if r, ok := p.Run[action]; ok {
		switch r.Runner {
		case runnerJulia:
			return runJulia(r.Op, rest)
		case runnerVSCode:
			return runVSCode(r.Op, rest)
		}
		return fmt.Errorf("%s/%s: unknown runner %q", p.Name, action, r.Runner)
	}

	// 纯转发模板也接受从这个入口调用：占位符替换规则与 state 通道一致，
	// 区别只在输出——这里直接执行，state 通道交给父 shell eval。
	// 环境槽位类动作（init 生成 `grit run <plugin> <key> {0}` 的那些）也从这里走，
	// 所以模板解析必须带 custom 的 [env.<tool>] 表。
	tmpl, ok := p.Actions[action]
	if !ok {
		return fmt.Errorf("plugin %q has no action %q", p.Name, action)
	}
	ctx, err := resolveContext("")
	if err != nil {
		return err
	}
	cmdline, err := renderPluginTemplate(ctx.sh, p, ctx.cu, ctx.isWin, tmpl, rest)
	if err != nil {
		return err
	}
	return runShell(ctx.sh, cmdline)
}

// pathHit 把 exec.LookPath 包成 config 需要的判定函数。
func pathHit(name string) bool {
	_, err := lookPath(name)
	return err == nil
}

// renderPluginTemplate 是 [actions] / [state] 模板的统一渲染入口：
// 先解后端与环境槽位，再交给 renderTemplate 处理 {shell} / {self} / {0}。
func renderPluginTemplate(sh shell.Shell, p *config.Plugin, cu *custom.Config, isWin bool, tmpl string, args []string) (string, error) {
	tmpl, err := expandBackend(tmpl, p)
	if err != nil {
		return "", err
	}
	tmpl, args, err = expandEnvArgs(sh, p, cu, isWin, tmpl, args)
	if err != nil {
		return "", err
	}
	return renderTemplate(sh, tmpl, args)
}

// requirementLabel 给出「这个插件缺什么命令」的文案：多后端列全表，单后端列 requires。
func requirementLabel(p *config.Plugin) string {
	if p.Backend != nil {
		return strings.Join(p.Backend.Probe, " / ")
	}
	return p.Requires
}

// expandBackend 把 {backend} / {backend:act} 换成实际程序名。
// 探测发生在生成或渲染的当下，与 oxidizer 在 shell 启动时写 $Global:OX_CONDA
// 是同一件事，只是结果不必再存成环境变量。
func expandBackend(tmpl string, p *config.Plugin) (string, error) {
	if !strings.Contains(tmpl, "{backend}") && !strings.Contains(tmpl, "{backend:act}") {
		return tmpl, nil
	}
	manage, act, _ := p.BackendPair(pathHit)
	if manage == "" || act == "" {
		return "", fmt.Errorf("plugin %q: backend probe resolved to an empty program name", p.Name)
	}
	// {backend:act} 是 {backend} 的前缀扩展，必须先替换，否则剩 "act}" 残段。
	out := strings.ReplaceAll(tmpl, "{backend:act}", act)
	return strings.ReplaceAll(out, "{backend}", manage), nil
}

// envName 把一个命令行参数解析成工具认得的真实环境名。
// 口径照搬 oxidizer：长度小于 2 视为短名，查 [env.<tool>] 展开；否则原样交给工具。
// 短名不在表里时报错而不是拼一个空环境名——`conda activate ”` 会激活 base，
// 用户以为切到了 kaggle 实际没有，比直接失败更糟。
func envName(p *config.Plugin, cu *custom.Config, isWin bool, arg string) (string, error) {
	if p.Env == nil || len(arg) > 1 {
		return arg, nil
	}
	table := map[string]string{}
	if cu != nil {
		table = cu.EnvShortcuts(p.Env.Tool, isWin)
	}
	if name, ok := table[arg]; ok && name != "" {
		return name, nil
	}
	return "", fmt.Errorf("no [env.%s] shortcut %q; pass a full environment name or add it to custom.toml", p.Env.Tool, arg)
}

// expandEnvArgs 替换 {env} 与 {envarg}，这两个占位符吃掉第一个参数。
// 其余占位符交给 renderTemplate：它负责 {0} / {shell} / {self} 与引号。
func expandEnvArgs(sh shell.Shell, p *config.Plugin, cu *custom.Config, isWin bool, tmpl string, args []string) (string, []string, error) {
	if !config.NeedsEnv(tmpl) {
		return tmpl, args, nil
	}
	// {env} / {envarg} 与 {0} 争的是同一个参数，配置校验已经拒绝这种模板。
	// 两个占位符对「没有参数」的处理不同，照搬 oxidizer 的分支：
	//   {env}    无参用 [env].default（ceat 不带参数就是 activate base）
	//   {envarg} 无参整段消失（cls 无参是 `conda list`，不是 `conda list -n base`）
	resolved := ""
	flagged := ""
	arg := ""
	if len(args) > 0 {
		arg, args = args[0], args[1:]
	}
	if arg != "" {
		name, err := envName(p, cu, isWin, arg)
		if err != nil {
			return "", nil, err
		}
		resolved = sh.Quote(name)
		flagged = resolved
	} else if p.Env.Default != "" {
		resolved = sh.Quote(p.Env.Default)
	}
	if strings.Contains(tmpl, "{envarg}") {
		segment := ""
		if flagged != "" {
			segment = p.Env.Flag + " " + flagged
		}
		tmpl = strings.ReplaceAll(tmpl, "{envarg}", segment)
	}
	if strings.Contains(tmpl, "{env}") {
		if resolved == "" {
			return "", nil, fmt.Errorf("template %q needs an environment name but no argument was given", tmpl)
		}
		tmpl = strings.ReplaceAll(tmpl, "{env}", resolved)
	}
	// 无参数时 {envarg} 展开为空串，会留下多余的空格（runShell 走 shell，不受影响），
	// 但 grit 自己切词的路径要干净，这里统一收敛连续空格。
	return strings.ReplaceAll(tmpl, "  ", " "), args, nil
}

// renderTemplate 把 {shell} / {self} / {0} 替换成目标 shell 的等价写法。
// 若模板用了 {self} 却定位不到当前可执行文件，返回错误而不是把 "{self}"
// 原样留在要交给 shell 执行的命令里——那会产生一条无效命令。
func renderTemplate(sh shell.Shell, tmpl string, args []string) (string, error) {
	cmdline := strings.ReplaceAll(tmpl, "{shell}", sh.Interpreter())
	if strings.Contains(cmdline, "{self}") {
		self, e := os.Executable()
		if e != nil {
			return "", fmt.Errorf("template uses {self} but the running binary cannot be located: %w", e)
		}
		// Windows 上的 posix shell（Git Bash / MSYS2）不接受 `D:\dir\grit.exe`
		// 这种带反斜杠的形式——反斜杠在 bash 里是转义符。斜杠形式两边都能跑。
		// 只改分隔符，不做 /mnt/ 之类映射：WSL 有它自己的 Linux 二进制，
		// 拿 Windows 路径去 WSL 里执行本来就不该工作。
		if runtime.GOOS == "windows" && sh.Name() != "pwsh" {
			self = ospath.ToSlash(self)
		}
		// PowerShell 里 `'C:\path\grit.exe' shell profile` 是「一个字符串后面
		// 跟了个陌生记号」，必须用调用运算符 & 才是执行命令（实测报
		// Unexpected token 'shell'）。bash 系不需要。
		// 代价是 {self} 只能出现在命令位置——所有内置模板都如此，
		// 把它放进参数位置在 pwsh 下会多出 &，这条约束写进注释而不是再加机制。
		quoted := sh.Quote(self)
		if sh.Name() == "pwsh" {
			quoted = "& " + quoted
		}
		cmdline = strings.ReplaceAll(cmdline, "{self}", quoted)
	}
	if len(args) > 0 {
		quoted := make([]string, len(args))
		for i, a := range args {
			quoted[i] = sh.Quote(a)
		}
		return strings.ReplaceAll(cmdline, "{0}", strings.Join(quoted, " ")), nil
	}
	// 无参数时移除 {0}：先去掉带前导空格的形式（模板通常是 "cmd ... {0}"），
	// 再清掉残留的无空格占位符，避免把字面量 "{0}" 留在命令里。
	cmdline = strings.ReplaceAll(cmdline, " {0}", "")
	return strings.ReplaceAll(cmdline, "{0}", ""), nil
}

// runJulia 管理 Julia 环境（L3）与包操作（L2）。
//
// 环境动作把 JULIA_PROJECT 写回父 shell；包操作把参数渲染成 Pkg 表达式
// 交给 julia 子进程。这一层之所以留在 Go 里，是因为
// 「包名列表变成 Julia 数组字面量」无法用静态模板表达。
func runJulia(op string, args []string) error {
	if !juliamgr.Valid(op) {
		return fmt.Errorf("unknown julia operation %q (want one of %s)",
			op, strings.Join(juliamgr.Ops, ", "))
	}

	ctx, err := resolveContext("")
	if err != nil {
		return err
	}
	sh, isWin, cu := ctx.sh, ctx.isWin, ctx.cu

	// --env 可以出现在任意位置：jlis --env t A B
	f := newFlagSet().Value("env", "-e")
	if err := f.parse(args); err != nil {
		return err
	}
	env := f.value("env")
	pkgs := f.Pos

	switch op {
	case juliamgr.OpActivate:
		name := env
		if len(pkgs) > 0 {
			name = pkgs[0]
		}
		spec, err := juliamgr.Resolve(name, cu, isWin)
		if err != nil {
			return err
		}
		// 只有这一行会被父 shell eval，提示信息不能混进 stdout。
		fmt.Println(sh.Export("JULIA_PROJECT", spec))
		return nil
	case juliamgr.OpDeactivate:
		fmt.Println(sh.Unset("JULIA_PROJECT"))
		return nil
	case juliamgr.OpCurrent:
		if v := os.Getenv("JULIA_PROJECT"); v != "" {
			fmt.Println(v)
			return nil
		}
		if spec, err := juliamgr.Resolve("", cu, isWin); err == nil {
			fmt.Printf("(unset; julia falls back to %s)\n", spec)
		} else {
			fmt.Println("(unset)")
		}
		return nil
	case juliamgr.OpEnvs:
		names := juliamgr.ShortcutNames(cu, isWin)
		if len(names) == 0 {
			fmt.Printf("no [env.julia] shortcuts in %s\n", cu.Path)
			return nil
		}
		for _, n := range names {
			spec, err := juliamgr.Resolve(n, cu, isWin)
			if err != nil {
				fmt.Printf("%-6s %v\n", n, err)
				continue
			}
			fmt.Printf("%-6s %s\n", n, spec)
		}
		return nil
	}

	if juliamgr.NeedsPackages(op) && len(pkgs) == 0 {
		return fmt.Errorf("%s needs at least one package", op)
	}
	if juliamgr.TakesNoPackages(op) && len(pkgs) > 0 {
		return fmt.Errorf("%s takes no package arguments", op)
	}

	// 优先级：--env > 当前 shell 已激活的 JULIA_PROJECT > 版本默认环境。
	spec := env
	switch {
	case spec != "":
		if spec, err = juliamgr.Resolve(spec, cu, isWin); err != nil {
			return err
		}
	case os.Getenv("JULIA_PROJECT") != "":
		spec = os.Getenv("JULIA_PROJECT")
	default:
		if spec, err = juliamgr.Resolve("", cu, isWin); err != nil {
			return err
		}
	}

	switch op {
	case juliamgr.OpLeaves:
		names, err := juliamgr.Leaves(spec)
		if err != nil {
			return err
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	case juliamgr.OpMaturity:
		m, err := juliamgr.CheckMaturity(spec)
		if err != nil {
			return err
		}
		fmt.Printf("total: %d\nimmature: %d\nmaturity: %d %%\n", m.Total, m.Immature, m.Rate())
		return nil
	}

	return juliamgr.RunPackage(op, pkgs, juliamgr.Options{
		Spec:  spec,
		Stdin: os.Stdin,
		Out:   os.Stdout,
		Err:   os.Stderr,
	})
}

// runVSCode 定位或清理 VS Code 的缓存。
// 默认只清无状态缓存；workspaceStorage 需要 -a 明确要求。
func runVSCode(op string, args []string) error {
	f := newFlagSet().
		Bool("all", "-a").
		Bool("dry-run", "-n").
		Value("data-dir")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}
	all, dry, dataDir := f.has("all"), f.has("dry-run"), f.value("data-dir")

	dir, err := vscode.ResolveDataDir(dataDir)
	if err != nil {
		return err
	}

	switch op {
	case "dir":
		fmt.Println(dir)
		return nil
	case "clean":
	default:
		return fmt.Errorf("unknown vscode operation %q (want dir or clean)", op)
	}

	entries, err := vscode.Clean(vscode.Options{DataDir: dataDir, All: all, DryRun: dry})
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Printf("nothing to clean in %s\n", dir)
		return nil
	}

	var total int64
	failed := 0
	for _, e := range entries {
		mark := "removed"
		if dry {
			mark = "[dry] would remove"
		}
		if e.Err != nil {
			mark = "error"
			failed++
		}
		fmt.Printf("%s %s (%s, %s)\n", mark, e.Path, e.Desc, humanBytes(e.Size))
		if e.Err != nil {
			fmt.Printf("  %v\n", e.Err)
		}
		total += e.Size
	}

	verb := "removed"
	if dry {
		verb = "would remove"
	}
	fmt.Printf("%s %d item(s), %s\n", verb, len(entries), humanBytes(total))
	if failed > 0 {
		return fmt.Errorf("%d of %d item(s) failed", failed, len(entries))
	}
	return nil
}

// cmdDoctor 输出启动期体检报告。
// 默认即使缺命令也返回 0：缺命令是可预期状态（brew 在 Windows 上就是没有），
// 需要门控时加 --strict。
func cmdDoctor(args []string) error {
	f := newFlagSet().Bool("strict")
	if err := f.parse(args); err != nil {
		return err
	}
	if err := f.rejectPositional(); err != nil {
		return err
	}
	strict := f.has("strict")

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, err := resolveContext("")
	if err != nil {
		return err
	}

	rep := doctor.Check(cfg, ctx.cu, ctx.root, defaultsFS)
	printDoctor(rep, ctx.root)

	plugins := 0
	for _, e := range rep.Entries {
		if e.Scope == "plugin" {
			plugins++
		}
	}
	if len(rep.Missing) == 0 {
		fmt.Printf("\nchecked %d plugin(s): all required commands available.\n", plugins)
		return nil
	}
	fmt.Printf("\n%d of %d plugin(s) miss a required command; `grit init --only-installed` skips them.\n",
		len(rep.Missing), plugins)
	if strict {
		return fmt.Errorf("%d required command(s) missing: %s",
			len(rep.Missing), strings.Join(rep.Missing, ", "))
	}
	return nil
}

func printDoctor(rep doctor.Report, root string) {
	fmt.Printf("grit doctor — %s\n", root)
	width := 0
	for _, e := range rep.Entries {
		width = max(width, len(e.Name))
	}
	scope := ""
	for _, e := range rep.Entries {
		if e.Scope != scope {
			scope = e.Scope
			fmt.Printf("\n%s\n", scope)
		}
		fmt.Printf("  %-5s %-*s  %s\n", e.Level, width, e.Name, e.Detail)
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
