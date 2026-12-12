# 插件与别名

grit 的「插件」就是一个 TOML 文件：`defaults/plugins/<name>.toml`。
不需要写 Go 代码、不需要注册表、不需要重启顺序——`//go:embed` 把整个目录带进二进制，
`grit init` 生成时全量扫描。这与 oxidizer 的 `plugins/*.ps1` + `plugins_load`
清单模式是同一个目标、不同机制（见[最后一节](#与-oxidizer-三表并列的区别)）。

当前 23 个插件文件、260 条动作声明、49 条出厂别名。

## 文件骨架

```toml
name = "conda"          # 插件名，grit run conda <action> 用的就是它
abbr = "c"              # 别名前缀，仅用于人读：动作名都以此开头
requires = "conda"      # 依赖的可执行文件；缺失时 --only-installed 跳过、doctor 报 miss
os = "windows"          # 可选：linux / darwin / windows，加载期校验

[actions]               # 动作表：键 = 别名名，值 = 命令模板
ls = "{backend} list {envarg}"
st = "state {self} shell export CONDA_ENV {0}"   # state 前缀 = 输出待 eval 的 shell 代码
cl = "run grit run conda cl"                     # run 前缀 = 由 Go 侧执行
```

值没有前缀时默认按 `exec` 处理（直接生成 alias/函数）。三类动作的区别只有一件事：

| runner | `grit init` 生成什么 | 典型用法 |
| --- | --- | --- |
| `exec` | `alias xx='cmd'`，或模板需要中置参数时降级为函数 | `sis` → `scoop install` |
| `state` | 同名包装函数，函数体 `eval $(grit state …)` | `ze`（切目录）、`pxy`（代理）、`jlenvs` |
| `run` | 包装函数调用 `grit run <plugin> <action>` | 需要 Go 侧判断的清理、探测类操作 |

## 模板占位符

| 占位符 | 渲染成 | 备注 |
| --- | --- | --- |
| `{0}` `{1}`… | 调用时传入的第 N 个参数 | `{0}` 在末尾 → 生成 alias；不在末尾 → 降级为函数，参数用 `"$@"` 回填 |
| `{self}` | 当前 grit 可执行文件路径 | 含空格时自动加引号；pwsh 侧带调用运算符 `&` |
| `{shell}` | 目标 shell 名（`bash`/`zsh`/`pwsh`） | 供 `shell.<name> activate` 这类命令使用 |
| `{backend}` | `[backend]` 探测出的程序名 | 见下 |
| `{backend:act}` | 经 `[backend.activate]` 映射后的激活端程序名 | mamba 退回 conda |
| `{env}` | 展开后的真实环境名 | 短名 → `custom.toml [env.<tool>]` → 默认值 |
| `{envarg}` | `<flag> <env>` 或整段消失 | 无参数时不留悬空 `-n` |

Windows 宿主 + posix shell 的组合下，`{self}` 会先转成斜杠路径再写入——
Git Bash 读不到 `C:\...` 这种带反斜杠的形式。

## 声明块

**`[backend] / [backend.activate]`** —— 同一族工具（micromamba / mamba / conda）命令形状
一致而程序名不同。oxidizer 在启动时探测并存进 `$OX_CONDA`；grit 在 `grit init`
生成期探测，profile 每次开 shell 都会重跑一遍 init，时机等价，但结果不必留在
shell 变量里。一个都没命中时取 `probe` 首项作占位，并把插件按「未安装」处理。

**`[env]`** —— 环境槽位规则：参数长度不足以构成环境名时查 `custom.toml` 的
`[env.<tool>]` 展开成真实名字，否则原样交给工具。`flag` 供 `{envarg}`、
`default` 供 `{env}`。

**`[init]`** —— 工具自带的 shell 集成（zoxide / starship / fzf 的 `init` 子命令）。
grit 直接把它的输出接进片段，而不是自己复刻一份。注意 fzf 只声明 posix 两种
shell：实测 fzf 0.75 没有 `--powershell` 参数，写上去会让 pwsh 用户的 profile 报错。

## 插件清单

| 文件 | 插件名 | 前缀 | 动作数 | requires | os 限定 |
| --- | --- | --- | --- | --- | --- |
| cli_bitwarden | cli_bitwarden | `bw` | 12 | `bw` | —— |
| cli_espanso | cli_espanso | `es` | 10 | `espansod` | —— |
| cli_fzf | cli_fzf | `fz` | 0（仅 `[init]`） | `fzf` | —— |
| cli_ollama | ollama | `ol` | 14 | `ollama` | —— |
| cli_proxy | proxy | `p` | 1 | —— | —— |
| cli_ros | cli_ros | `r2` | 54 | `ros2` | linux |
| cli_starship | cli_starship | `ss` | 0（仅 `[init]`） | `starship` | —— |
| cli_vscode | vscode | `vs` | 5 | `code` | —— |
| cli_zoxide | cli_zoxide | `z` | 5 + `[init]` | `zoxide` | —— |
| demo | demo | `d` | 2 | —— | —— |
| lang_julia | julia | `jl` | 18 | `julia` | —— |
| pkg_apt | apt | `a` | 13 | `apt` | linux |
| pkg_brew | brew | `b` | 8 | `brew` | —— |
| pkg_cargo | cargo | `cg` | 16 | `cargo` | —— |
| pkg_conda | conda | `c` | 20 | —— | —— |
| pkg_mas | mas | `m` | 7 | `mas` | darwin |
| pkg_npm | npm | `n` | 17 | `npm` | —— |
| pkg_rustup | rustup | `rs` | 7 | `rustup` | —— |
| pkg_scoop | scoop | `s` | 21 | `scoop` | windows |
| pkg_tlmgr | tlmgr | `tl` | 11 | `tlmgr` | —— |
| pkg_winget | winget | `w` | 13 | `winget` | windows |
| pkg_wsl | wsl | `wsl` | 4 | `wsl` | windows |
| utils_shell | utils_shell | `ux` | 2 | —— | —— |

`grit list plugins` 会连动作名与渲染后的模板一起打出来，那才是随时最新的一份。

## 别名表

`defaults/aliases.toml` 是与插件表并列的一等公民：跨插件的、纯 shell 层面的快捷方式
（`md5` / `sha2` / `own` / `oxf` / `pdlso` / `wcl` / `open` / `hide` …）。

```toml
[[alias]]
name = "oxf"
cmd  = "{self} file browse {0}"
os   = ["linux", "darwin", "windows"]
```

三条规则值得单独记：

1. **同一平台内的名字必须唯一**；`os` 限定互不重叠时允许同名（`own` 在
   linux 与 darwin 是两条不同实现），加载期由 `osScopesDisjoint` 把关。
2. **`os` 字段写错当场报错**，不会静默生成一份在别的平台上坏掉的 alias。
3. `{0}` 出现在中间位置时生成函数而不是 alias——shell 的 alias 无法在命令中段插参。

## 用户级扩展通道

出厂数据不可改（它嵌在二进制里），用户的补充写在 `custom.toml`：

| 段 | 作用 |
| --- | --- |
| `[elements]` / `[oxides]` | 增删 element 键与它的备份路径 |
| `oxide_folder` / `download_folder` / `startup_folder` | 改目录 |
| `[proxy_ports]` | 代理端口表 |
| `[env.conda]` / `[env.julia]` / `[env.julia_win]` | 环境短名 → 真实环境名 |
| `[aliases]` | **追加或覆盖别名**：`名字 = "命令模板"`，模板占位符与出厂表一致 |

`[aliases]` 的合并语义：同名时**用户的赢，但保留出厂的 `os` 限定**（你改的多半是
行为而不是平台），新名字追加到末尾；覆盖会在 stderr 提示一行
`note: custom.toml overrides alias "ll"`，因为「我的 alias 怎么变了」是最难自查的一类问题。
名字必须匹配 `^[A-Za-z0-9_.\-]+$`，否则直接报错而不是生成一段语法不合法的 rc。

```toml
# custom.toml
[aliases]
ll  = "exa -la"                 # 覆盖出厂条目
zzx = "echo hello"              # 新增，无参数
mid = "git -C {0} status"       # {0} 在中段 → 生成函数
```

**目前没有外部插件文件加载**：`custom.toml` 里的 `plugins_load` / `plugins_plus`
只为 `grit migrate` 保留读取能力，运行期不生效。要加一条命令请写 `[aliases]`；
要加一整个动作族，把 TOML 放进 `defaults/plugins/` 重新编译——这是刻意的设计取舍：
可复现性优先于「不重编就能装插件」。

## 与 oxidizer 三表并列的区别

oxidizer 把一个配置文件的信息拆到三张表里：`$OX_ELEMENT`（键 → 元素名）、
`$OX_OXIDE`（键 → 备份路径）、`$OX_OXYGEN`（键 → 生成命令），三者
**必须人工保持 key 一致**，漏一个就会出现「备份在 A、生成命令找不到、
还原时报未知键」这类分散在三处的错误。它靠 `plugins_load` 的约定与脚本注释来约束，
没有机器校验。

grit 的做法是把这三列并成一个表里的三个字段：

```toml
[[element]]
key    = "grc"
name   = "condarc"
backup = "$OXIDE/.condarc"
cmd    = "grit file catalyze grc"
```

于是「key 对不齐」在数据结构层面不可能存在——少写一个字段只是少一个能力，
不会产生互相矛盾的信息。代价是迁移时得逐键核对：本仓库就吃过这个亏
（`defaults/files/` 改成点号文件名后，`oxygen.toml` 里少了个点，
`grit doctor` 立刻报 `template ... is not embedded`，见 PARITY-AUDIT 9.10）。

顺带一条被实测证伪的假设：`//go:embed defaults/files/*` **能**收录点号文件——
Go 的 `.` / `_` 排除规则只作用于目录名 pattern。本仓库仍写成
`all:defaults/files`，是因为它同时保证空目录也能进 embed 集合，
不是为了让点号文件进得来。
