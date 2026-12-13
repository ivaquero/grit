# Grit

> 取自 grit（砂砾）：磨料自己不上台面，却决定上层工具的锋利度。这个工具做的是同一件事——把 shell 装配这层磨平，日常敲击直接落在原生命令上。
>
> 前身是 `oxidizer` 的 v2 重写版，曾用名 `goboot`；CLI 名即 `grit`。入口是 shell 启动时执行 `eval "$(grit init)"`，与 Go 的 `init()` 同一个语义：包被加载时自动装配。

目标：**消灭 `.sh` / `.ps1` 双实现**。逻辑只存在 Go 里，shell 代码全部由 `grit init` 生成。

## 日常开发全景

装配只发生在 shell 启动那一刻：`grit init` 把 TOML 一次性翻成纯 shell 代码，之后命令都在启动脚本内部展开，不再逐次读配置。

```mermaid
flowchart LR
    subgraph decl["声明式配置 · 全部内嵌进二进制"]
        d1["defaults/*.toml<br/>alias / registry / oxygen / convert / plugins"]
        d2["custom.toml<br/>oxides / 代理端口 / 平台开关"]
    end

    g["grit init --shell bash / zsh / pwsh"]

    d1 --> g
    d2 --> g
    g --> s["shell 启动脚本<br/>eval 一次，此后不再变"]

    s --> l1["L1 原生 alias"]
    s --> l2["L2 命令短名<br/>epf / ipf / jlis / vscl / back_conda"]
    s --> l3["L3 state 包装<br/>ceat / jleat / pxy / frf"]

    l1 --> u1["直接 exec 原生工具<br/>零额外进程"]
    l2 --> u2["短名展开为 grit 子命令<br/>file / conv / manifest"]
    l3 --> u3["取回 shell 代码再 eval<br/>环境 / 工作目录 / 代理"]

    classDef hot fill:#fde68a,stroke:#b45309,color:#111827
    classDef cold fill:#e0e7ff,stroke:#4338ca,color:#111827
    class g,s cold
    class u1,u2,u3 hot
```

日常开发分两条时间线：

1. **冷路径** —— 改了 `custom.toml` 或 `defaults/*.toml`、跑过 `grit self-update` 之后，重跑一次 `grit init`。不重生成，改动就不生效。
2. **热路径** —— `ll`（L1，纯 alias，零额外进程）、`epf g`（L2，一次短命 `grit file`）、`ceat kaggle`（L3，一次 `grit state` + `eval`）。日常敲击绝大多数落在 L1。

## 边界：什么必须留在 shell 里

子进程无法修改父进程的环境变量、工作目录与 alias。所以下面这些**永远**是 shell 代码：

| 能力 | 原因 |
|---|---|
| `cd` / `Set-Location` | 改父进程工作目录 |
| `export` / `$env:` | 改父进程环境 |
| `alias` / `function` 定义 | 注册进父进程 |
| `source` / `.` | 在当前 shell 执行 |
| `history` 清理 | shell 内建状态 |

这部分收敛为每平台一个生成物，人工不再维护。

## 三层结构

| 层 | 形式 | 例子 |
|---|---|---|
| L1 纯转发 | TOML `[[alias]]` → native alias | `ll` `bis` `cis` `edf` `brf` |
| L2 计算型 | `grit run <plugin> <action>` / `grit file` / `grit manifest`，子进程执行 | `epf` `ipf` `jlis` `vscl` `back_conda` `up_scoop` |
| L3 状态型 | `eval "$(grit state ...)"` | `ceat` `ceq` `jleat` `pxy` `frf` |

判定标准只有两条：**是否改变当前 shell 状态**决定进不进 L3；**静态模板能否表达**决定留在 L1 还是走 `grit run`。
顶层子命令一律是动作名（`file` / `conv` / `manifest` / `list`），工具名只作参数出现，因此新增一个包管理器不需要动命令树。

## 目录

```text
├── main.go                     CLI：init / state / run / file / manifest / conv / shell / doctor / migrate / self-update / list
├── internal/complete/           shell 补全脚本与候选
├── internal/config/             TOML 模型、加载、冲突校验
├── internal/convert/            格式转换执行器
├── internal/custom/             用户配置 custom.toml（含 [elements] 覆盖）
├── internal/doctor/             启动期体检：依赖、配置、引用
├── internal/filemgr/            L2 文件动作：四个复制动作 + 按 key 打开
├── internal/juliamgr/           Julia 环境激活与包操作
├── internal/manifest/           软件清单的导出 / 装回 / 反向清理
├── internal/migrate/            custom.json → custom.toml
├── internal/ospath/             路径展开、拼接、风格归一、`{conf}` / `${VAR}` 记号
├── internal/selfupdate/         从 Release 更新本体（不依赖 git）
├── internal/shell/              bash/zsh 与 pwsh 的语法渲染（含 eval 守卫）
├── internal/vscode/             VS Code 缓存定位与清理
├── .goreleaser.yaml            发布配置：六目标 / 归档 / checksum / changelog
├── .github/workflows/          ci.yml（测试 + snapshot 构建）、release.yml（tag 发布）
├── .github/dependabot.yml      依赖与 Action 的版本升级 PR（每周日，限量 5）
├── install.sh / install.ps1     二进制安装器（--bootstrap / -Bootstrap 顺带写 rc 与 PATH）
├── docs/                        参考手册：README / commands / plugins / services / systems
└── defaults/
    ├── aliases.toml             L1 别名（含 L2 的短名）与 [[export]]
    ├── registry.toml            GRIT_ELEMENT 平台路径
    ├── manifest.toml            软件清单族：每个工具的导出 / 装回 / 清理模板
    ├── oxygen.toml              catalyze 的默认模板表
    ├── convert.toml             格式转换规则
    ├── files/                   模板本体：.gitconfig / .condarc / .gitignore / wezterm.lua
    └── plugins/*.toml           包管理器与工具的能力矩阵（含 [init] 集成片段）
```

测试与被测包同目录（Go 惯例），`xxx_test.go` 可以直接验证未导出实现。跨包复用的路径逻辑集中在 `ospath`：`Join`（按目标 shell 风格拼接）与 `Within`（路径包含判断），`filemgr` 与 `vscode` 共用，不再各自实现一份。

`defaults/` 通过 `//go:embed` 编进二进制，`grit` 因此可独立分发。模板那条 pattern 写成 `all:defaults/files`：带通配符的 `defaults/files/*` 其实也能收录点号文件（实测两种写法收录相同），用 `all:` 是为了以后往这个目录加子目录时不踩 Go 的点号排除规则。真正要紧的是 `oxygen.toml` 里的路径必须和目录里的实际文件名完全一致，差一个前导点 `grit doctor` 就会报 `template ... is not embedded`。

## 四张表

L2 的全部逻辑就是这四张表之间怎么配对。键带各自前缀，动作决定方向：

| 动作 | 源 | 目标 | 短名 |
|---|---|---|---|
| `backup` | `element[key]` | `backup/oxides[bk+key]` | `epf` |
| `restore` | `backup/oxides[bk+key]` | `element[key]` | `ipf` |
| `catalyze` | `oxygen[gr+key]` | `element[key]` | `iif` |
| `propagate` | `oxygen[gr+key]` | `backup/oxides[bk+key]` | `ppgf` |

- `element` 来自 `registry.toml`（真实配置路径，平台相关）。路径里可用两种记号：`{conf}` 展开成本次 `init` 使用的配置目录，`${NAME}` 展开成环境变量；任一记号解不开时该 element 整条不导出，避免生成半截路径。`custom.toml` 的 `[elements]` 可按 key 覆盖 registry（应对 VS Code portable / scoop persist 之类的多安装布局），覆盖成空串表示本机禁用。
- `oxides` 来自 `custom.toml`（备份相对路径）

- `oxygen` 来自 `oxygen.toml`（默认模板，key 同样是 `gr` + element key）。路径必须落在 `defaults/files/` 里，因为模板是 `//go:embed` 进二进制的——二进制脱离仓库也能 catalyze。出厂带四份：`.gitconfig` / `.condarc` / `.gitignore` / `wezterm.lua`，前三份保留点号名，与 oxidizer 的 `defaults/` 一致。
- 备份根来自 `custom.toml` 的 `oxide_folder` / `oxide_folder_win`

```mermaid
flowchart LR
    o["oxygen<br/>oxygen.toml<br/>默认模板"]
    e["element<br/>registry.toml<br/>真实配置路径"]
    x["oxides<br/>备份根 + bk 前缀"]

    o -->|"catalyze · iif"| e
    e -->|"backup · epf"| x
    x -->|"restore · ipf"| e
    o -->|"propagate · ppgf"| x
```

四条边就是四个动作，方向即语义：`oxygen` 只出不进，`element` 是唯一的落地点，`oxides` 只做归档。

目录与文件由 `os.Stat` 判定，不依赖 `_` 后缀约定；目录复制前会清空目标。
同一套键还支撑两个「不复制文件」的动作，它们只解析路径再交给外部程序：

| 动作 | 键的取法 | 打开方式 | 短名 |
|---|---|---|---|
| `edit` | `element[key]` 或 `oxides[bk*]` | `$EDITOR`，缺省 `code` | `edf` |
| `edit -t` | 同上 | `$EDITOR_T`，缺省 `vi` | `tedf` |
| `browse` | 同上 | 文件走 `bat/most/less/more`，目录走 `lsd/exa/ls` | `brf` |

`gr*` 前缀的键指向内嵌模板，磁盘上没有对应文件，因此 `Path` 会回答「先 `grit file catalyze <key>`」而不是打开一个不存在的路径。

## 插件矩阵

23 个插件。`[actions]` 的命令名 = `abbr` + key；`[run]` 与 `[state]` 的 key 就是完整命令名。

| 插件 | abbr | 平台 | 覆盖 |
|---|---|---|---|
| `brew` | `b` | — | install / uninstall / upgrade / list / leaves / search / info / cleanup |
| `scoop` | `s` | windows | 21 项：装删更新 + bucket 增删查 + hold / config / depends / cat |
| `conda` | `c` | `[backend]` + `[env]` | 17 项动作 + `ceat` / `ceq` / `cerat` 环境激活（L3）；后端 micromamba → mamba → conda |
| `npm` | `n` | — | 17 项，含 project 动作 |
| `tlmgr` | `tl` | — | TeXLive 11 项 |
| `cargo` | `cg` | — | 16 项，含 build / run / test / publish |
| `rustup` | `rs` | — | component add / remove / list / update |
| `julia` | `jl` | — | 3 项纯转发 + 13 项 `grit run` + `jleat` / `jeq` 环境激活（L3） |
| `winget` | `w` | windows | 12 项，含 source 管理 |
| `wsl` | `wsl` | windows | install / uninstall / list / list-online |
| `apt` | `a` | linux | 13 项，含 depends 与 source 管理 |
| `mas` | `m` | darwin | 7 项 |
| `ollama` | `ol` | — | 10 项 + `ol_host` / `ol_origns` / `ol_max_models` / `ol_num_parallel` 四个会话变量（L3，无参走 `-d` 默认值） |
| `vscode` | `vs` | — | 扩展 install / uninstall / list（纯转发）+ `vsdir` / `vscl` 走 `grit run` |
| `proxy` | `p` | — | `pxy` 设置/清除代理（L3） |
| `bitwarden` | `bw` | — | 12 项：item 增删改查 + password / username / notes 取值 + status / config |
| `espanso` | `es` | — | 10 项：start / stop / restart / status + package 装删更新 + 配置编辑 |
| `ros` | `r2` | linux | 55 项：oxidizer 的 31 条 `ros2` 子命令包装逐条对齐（同名同义）+ colcon 工作区扩展 |
| `zoxide` | `z` | — | add / remove / query / init / help，并在 `init` 末尾接 `eval "$(zoxide init …)"` |
| `starship` | `ss` | — | 无子命令，只贡献 `[init]` 片段与 `STARSHIP_CONFIG` 指向的 element |
| `fzf` | `fz` | — | 无子命令，只贡献 `[init]` 片段（bash `eval` / zsh `source <()`）；上游没有 PowerShell 集成，pwsh 刻意留空 |
| `utils_shell` | `ux` | — | `frf` 重载配置、`ccc` 清空命令历史（均 L3，必须父 shell eval） |
| `demo` | `d` | — | state 通道的验证样例 |

`zoxide` / `starship` / `fzf` 的 `[init]` 片段由 `grit init` 包一层「命令存在才执行」的守卫，因此装了才生效、没装不报错。

### 软件清单族

`defaults/manifest.toml` 声明「怎么导出、怎么装回、怎么反选」，`grit manifest backup|apply|clean <tool>` 执行它，并自动生成同名的 `back_*` / `up_*` / `clean_*` 别名。清单文件的位置仍由 `oxides` 表决定，因此它与 dotfile 备份共用同一套目录约定。

| 工具 | 别名 stem | oxides 键 | 备注 | 反向清理 |
|---|---|---|---|---|
| scoop | `scoop` | `bks` | verbatim：JSON 原样读写，`scoop import` 连 bucket 一起恢复 | — |
| conda | `conda` | `bkce{slot}` | 槽位 = 环境名，经 `[env.conda]` 展开 | `clean_conda` |
| julia | `julia` | `bkjl{slot}` | 走 Go：`Project.toml` 的 `[deps]` | `clean_julia` |
| npm | `node` | `bknjx` | 解析 `npm ls --json` 的 dependencies | — |
| tlmgr | `texlive` | `bktlx` | 只留 `collection-*`，排除 `basic` | — |
| vscode | `vscode` | `bkvsx` | 逐扩展安装 | — |
| winget | `winget` | `bkwx` | 导出限定 `-s winget` 源 | — |

`{slot}` 让同一工具的多套环境各占一份清单（`bkcek` / `bkceb`…），真实环境名由 `custom.toml` 的 `[env.<tool>]` 展开；未声明 `slot = true` 的工具传参会被加载期拒绝。

平台过滤用 `runtime.GOOS`（命令是否存在由宿主决定），与路径风格用目标 shell 决定是两件事。
默认生成全部插件 —— 命令暂时不在 PATH 不等于用户不需要那个别名（`conda` 常出现在非标准安装路径）。`--only-installed` 按同一个口径过滤：插件写了 `[backend]` 就看探测族里是否有任一程序在 PATH 上，否则看 `requires`；这个口径集中在 `config.Plugin.Available`，`grit init` 与 `grit doctor` 共用，跳过原因打到 stderr。因此 `custom.toml` 的 `plugins_load` 已弃用，只作为迁移数据保留。

## 格式转换

`grit conv <name> [file]`：输出与输入同目录，扩展名替换。规则全在 `convert.toml`，加一条转换不需要碰代码。

| 命令 | 输出 | 工具 |
|---|---|---|
| `tohtml` | `.html` | pandoc |
| `todocx` | `.docx` | pandoc |
| `totyp` | `.typ` | pandoc |
| `topdf` | `.pdf` | pandoc + 引擎探测 |
| `tomd` | `.md` | pandoc（`.ipynb` 走 jupytext） |
| `toipynb` | `.ipynb` | jupytext |
| `topng` / `tojpg` | `.png` / `.jpg` | magick |
| `tomp3` / `tomp4` | `.mp3` / `.mp4` | ffmpeg |
| `ipynb2py` / `py2html` | `.py` / `.html` | marimo |
| `pdref` | 固定名 `custom-reference.docx` | pandoc |

四个字段表达差异，不需要为此写分支代码：

- `in_ext`：同名多条规则时按输入扩展名精确匹配（`tomd` 对 `.ipynb` 切到 jupytext）
- `engine`：按 tectonic → xelatex → lualatex → pdflatex 顺序探测
- `stdout`：工具把结果写到 stdout，由 grit 落盘（marimo / pdref 属于这种）
- `out`：固定输出文件名。参数里没有 `{in}` 时可以不传输入文件，输出落在当前目录；
  传了 `<file>` 则落在该文件所在目录（`grit conv pdref` 就是 `pandoc --print-default-data-file reference.docx`）

输出路径与原文件同名时直接拒绝 —— 否则 pandoc 这类工具会吃掉源文件。

## Shell 补全

```sh
eval "$(grit completion --shell "${SHELL##*/}")"
```

```powershell
grit completion --shell pwsh | Out-String | Invoke-Expression
```

**补全脚本是静态的，候选值是动态的**：脚本只生成一次，每次按 TAB 调 `grit complete <context>` 取当前配置。新增转换、element 或插件之后不需要重新生成脚本。

| 补全点 | 候选来源 |
|---|---|
| `grit <TAB>` | 子命令 |
| `grit file <TAB>` | backup / restore / catalyze / propagate |
| `grit file backup <TAB>` | 当前平台的 element key |
| `grit state <plugin> <TAB>` | 该插件的 state 动作（`jleat` / `jeq`） |
| `grit run <TAB>` | 声明了 `[run]` 的插件名 |
| `grit run julia <TAB>` | 该插件的 `[run]` 命令名（`jlis` / `jlmt` …） |
| `jleat <TAB>` | `[env.julia]` 的短名 |
| `grit conv <TAB>` | 转换名（去重后） |
| `epf` / `ipf` / `iif` / `ppgf <TAB>` | element key |
| `pxy <TAB>` | `proxy_ports` 的别名 |

PowerShell 的原生命令补全（`grit` 本身）需要 6+；`epf` 这类函数形式的补全在 5.1 上可用。

## 数据模型

### L1：一条别名

```toml
[[alias]]
name = "ll"
cmd = "lsd -l"
os = ""            # 可省略；windows / linux / darwin 限定平台
```

生成 `alias ll='lsd -l'`（bash/zsh）或 `function ll { lsd -l @args }`（pwsh）。

### L2：用同一张表接短名

```toml
[[alias]]
name = "epf"
cmd = "grit file backup"
```

生成的是原生 alias，参数由 shell 自动追加，不额外包一层函数。

### L3：一个包管理器

```toml
name = "conda"
abbr = "c"
[backend]                      # 一族等价后端，按顺序探测
probe = ["micromamba", "mamba", "conda"]
[backend.activate]             # 激活端要换程序的例外（mamba 的 shell hook 不完整）
mamba = "conda"
[env]                          # 参数是环境槽位
tool = "conda"                 # 查 custom.toml 的 [env.conda]
flag = "-n"                    # {envarg} 用；无参数时整段消失
default = "base"               # {env} 用；无参数即 base

[actions]              # exec：生成 alias，命令名 = abbr + key
is = "{backend} install {0}"
ls = "{backend} list {envarg}"
up = "{backend} update --all {envarg}"

[state]                # state：生成 eval 包装，key 即完整命令名
ceat = "{backend:act} shell.{shell} activate {env}"
```
`{backend}` 在生成期解成实际程序名（本机装了 micromamba 就是 `micromamba`），
所以 `cis` 是直接写死的别名。而 `cls` / `cup` 的 `-n <环境名>` 依赖调用期才拿得到的
参数，别名无法预先写死——`grit init` 会把这类动作生成成 `grit run conda ls "$@"`，
模板仍只有一份，执行时由 `grit run` 渲染。短名规则沿用 oxidizer：长度小于 2 的参数
查 `[env.conda]` 展开，否则原样传给工具；查不到时报错而不是拼一个空环境名
（`conda activate ''` 会静默落到 base，比直接失败更糟）。
`{envarg}` 与 `{env}` 的无参行为不同：前者整段消失（`cls` 是 `micromamba list`，
不是 `micromamba list -n base`），后者落到 `default`（`ceat` 就是激活 base）。
占位符：`{0}` 用户参数，`{shell}` 目标 shell 名，`{self}` 二进制自身路径，
`{backend}` / `{backend:act}` 后端程序名，`{env}` 环境名，`{envarg}` 带 flag 的环境参数。
无参数时 `{0}` 连同前导空格一起移除。模板里出现未声明的占位符会在加载期报错。

> `[state]` 的 key 是完整命令名而非后缀，因为前缀不规则 —— `conda` 的 `abbr` 是 `c`，但环境动作叫 `ceat` 不是 `cat`。骨架第一版把这两者拼在一起，装配器当场撞上 `cat` 别名。

**`[run]`：模板算不出来的动作。** 参数需要现算时（例如包名列表要变成 Julia 数组），静态模板无能为力，改为声明一个执行器：

```toml
[run]                  # run：生成 alias，命令名 = key（完整名）
jlis = { runner = "julia", op = "add" }
jleat = { runner = "julia", op = "activate", state = true }  # state = true 走 eval 包装
```

`runner` 由二进制里的执行器注册表分派，`op` 是执行器内部的动作名。
生成的命令都是 `grit run <plugin> <key> [args]`，所以命令树里不出现工具名 ——
再加一个同类工具不必新增子命令。

### Julia：环境是变量，包是子进程

`lang_julia.toml` 是唯一同时用满两条通道的插件：

```toml
name = "julia"
abbr = "jl"
requires = "julia"

# 模板能完整表达的动作，纯转发。

[actions]
h = "julia --help"

# 需要现算的动作：key 是完整命令名，统一由 grit run 路由。

[run]
jlis = { runner = "julia", op = "add" }      # 参数渲染成 Pkg.add([...])，子进程
jllv = { runner = "julia", op = "leaves" }   # 纯 Go 读 Project.toml

# state = true：执行器只打印 shell 代码，必须由父 shell eval。

jleat = { runner = "julia", op = "activate", state = true }
jeq = { runner = "julia", op = "deactivate", state = true }
```

命令树里没有 `julia` 这个子命令 —— `grit run <plugin> <action>` 是唯一的 L2 入口。
工具名只活在配置里，所以再加一个同类工具（例如另一个语言的包管理器）不需要动 CLI：
写 `[run]` 声明即可，`grit init` 会生成对应的短名。

环境名按四条规则解析，顺序固定：

| 输入 | 含义 |
|---|---|
| 空 | 当前 Julia 版本的共享环境 `@vX.Y`（向 `julia` 询问 `VERSION`） |
| `@name` / `@.` | 原样交给 Julia |
| `[env.julia]` / `[env.julia_win]` 的键 | 展开成路径 |
| 其余 | 当路径处理；相对路径基于主目录 |

激活只写一个环境变量 —— Julia 自己认 `JULIA_PROJECT`，不需要每次 `--project=`。
包操作的环境优先级是 `--env` → 已激活的 `JULIA_PROJECT` → 版本默认环境。
`leaves` / `maturity` 是纯 Go 读 `Project.toml` 与 `Manifest.toml`，不启动 Julia。

## 命令

```sh
grit init --shell bash            # 生成 shell 集成，供 eval / source
grit init --shell bash --only-installed   # 只生成依赖已安装的插件
grit init --shell bash --check    # 不打印片段，required 命令缺失时退出码 1（CI 门禁）
grit init --shell pwsh
grit state conda ceat kaggle      # 打印 shell 代码，由调用方 eval
grit state proxy pxy c            # 按别名设置代理；无参数则清除
grit state julia jleat t          # 激活 Julia 环境（写 JULIA_PROJECT）
grit file backup zs               # L2：备份
grit file restore zs -n           # L2：恢复（dry-run）
grit file edit vs                 # L2：用 $EDITOR 打开 element 路径（edf）
grit file edit -t bkvsx           # L2：终端编辑器打开备份文件（tedf）
grit file browse bks              # L2：分页器 / 目录列表器查看（brf）
grit manifest backup conda k      # L2：导出环境清单到 bkcek
grit manifest apply scoop         # L2：按清单重装
grit manifest clean julia t       # L2：按清单反向清理
grit run julia jlenvs             # L2：列出 [env.julia] 短名与展开后的路径
grit run julia jlis Example --env t   # L2：在指定环境装包
grit run julia jllv               # L2：直接依赖，读 Project.toml
grit run julia jlmt               # L2：Manifest 里 0.x 版本的比例
grit run vscode vsdir             # L2：打印 VS Code 数据目录
grit run vscode vscl -n           # L2：预演缓存清理；-a 才动 workspaceStorage
grit shell profile                # 打印当前 shell 的配置文件的 source 语句（frf 的后端）
grit shell history                # 打印清空命令历史需要的语句（ccc 的后端）
grit shell export -d 8080 HTTPS_PROXY   # 无值时落到 -d 的默认值（ol_* 的后端）
grit hash sha256 a.tar.gz         # 文件摘要：md5 / sha1 / sha224 / sha256 / sha384 / sha512
grit bench --runs 5               # hyperfine 计时当前 shell 加载配置的耗时（tt 的后端）
grit doctor                       # 体检：依赖、配置、引用
grit doctor --strict              # 缺命令时返回非零，便于 CI
grit migrate -n                   # 预演 custom.json -> custom.toml
grit migrate                      # 实际转换
grit self-update                  # 从 Release 更新本体
grit self-update -n               # 预演：只报告版本与目标路径
grit self-update --version 0.2.0  # 装指定 tag；-f 同版本也重装
grit conv tohtml notes.md         # 格式转换
grit conv pdref                   # 固定输出名：./custom-reference.docx
grit completion --shell bash      # 生成补全脚本
grit list plugins                 # 查看能力矩阵
grit list keys                    # 当前平台的 element key
grit list elements                # element key -> 展开后的真实路径（lsoxsys）
grit list oxides                  # oxides key -> 备份路径（lsoxbk）
grit list oxygen                  # 默认模板表（lsox）
grit list manifests               # 软件清单族：工具 / 键 / 动作
grit list conv                    # 查看转换表
```

接入方式（每个 shell 各一次，之后不再修改）：

```sh
eval "$(grit init --shell "${SHELL##*/}")"
```

```powershell
grit init --shell pwsh | Out-String | Invoke-Expression
```

## 已验证

| 项 | 结果 |
|---|---|
| 编译 | 3.5 MB 单文件（`-s -w -trimpath`），`CGO_ENABLED=0` |
| bash / zsh 输出 | alias + 关联数组 + eval 包装语法正确 |
| pwsh 输出 | `function` + `$Global:` hashtable 语法正确 |
| 平台过滤 | Windows 宿主不生成 `ais` / `mis`，生成 `wis` / `wslis` |
| 全量生成 | 261 个命令名（Windows 宿主，bash / zsh / pwsh 三者一致；含清单别名与转换短名）+ eval 包装，`ceat` / `jleat` / `pxy` / `frf` / `ccc` / `ol_host` 齐全。忽略平台门控后声明名并集 337 个 |
| 按需生成 | `--only-installed` 跳过项在 stderr 各报一次，不重复 |
| `eval` 通道 | 变量回写成功；`ceat` / `pxy` 均走通 |
| Julia 环境 | `jleat @v1.13` 后 `JULIA_PROJECT` 生效，`jeq` 清空；短名 / 绝对路径 / `@named` 三种输入均正确解析 |
| Julia 数据 | 真实 v1.13 环境 `maturity` 给出 total=3 / immature=1 / 67%，`leaves` 读 Project.toml 一致 |
| 代理三态 | 别名 `pxy c`、直给端口 `pxy 8080`、无参清除均正确 |
| L2 四个动作 | backup / restore / catalyze / propagate 全部通过 |
| L2 短名 | `epf g` 正确落到 `grit file backup g`；`edf` / `tedf` / `brf` / `back_*` / `up_*` 同名生成 |
| 目录复制 | 目标先清空，陈旧文件不残留 |
| 错误隔离 | 单个 key 失败后其余 key 继续 |
| guard | 拒绝以主目录为目标 |
| dry-run | 不产生任何文件 |
| VSCode 清理 | 临时数据目录 5 个目标全部命中；无 `-a` 时 `workspaceStorage` 保留；`-n` 不删除任何东西 |
| doctor | 20 个适用插件中 brew / tlmgr 缺失被报出；`--strict` 返回 1；`bkzs` 在 Windows 上无路径被标记 warn；迁移来的 43 个 oxides 只剩 8 条 warn（6 条属 P1 插件，2 条按宿主平台无路径） |
| L2 按 key 打开 | `file edit -n g vs` 提示先 catalyze；`file browse -n vss_ <未登记键>` 明确报缺键；`$EDITOR` 带参数与空格路径能正确拆成 argv |
| 软件清单 | `manifest backup winget -n` 打印命令且不谎报已写文件；`manifest apply scoop -n` 在无清单时报「先 backup」；`manifest backup conda base` 折叠回缺省槽位 `bkceb`；`manifest backup julia t -n` 经 `[env.julia]` 解析出真实环境名 |
| 清单安全边界 | oxides 写成 `../` 指向备份根外时拒绝执行；模板先切词再替换，含空格的 `{file}` 路径保持为一个 argv 元素 |
| 工具集成 | zoxide / starship / fzf 三套 `[init]` 片段在三种 shell 下语法正确，且命令不存在时不产生报错 |
| 启动副作用 | `GRIT_BACKUP` / `GRIT_DOWNLOAD` / `[[export]] EDITOR` 正确导出；`startup_folder` 存在时在输出末尾生成 `cd` |
| migrate | 真实 custom.json 无损转换：43 个 oxides、代理端口、两组环境别名全部保留 |
| migrate 往返 | 写出的 TOML 读回与转换结果一致 |
| self-update | httptest 模拟 release：tar.gz / zip 两条归档、校验和、版本比较、dry-run 全部通过；真实 API 在无 release 时给出 `no stable release` |
| 格式转换 | md→html、md→ipynb、ipynb→md、wav→mp3 实测通过 |
| in_ext 选择 | `tomd` 对 `.ipynb` 正确切到 jupytext |
| 固定输出名 | `grit conv pdref` 无输入生成 11 KB 的 `custom-reference.docx` |
| 覆盖保护 | 输出与输入同名时拒绝执行 |
| 补全 | bash 全部补全点实测通过；`state` / `run` 两层上下文候选正确；bash `-n` 与 pwsh Parser 语法检查通过 |
| 交叉编译 | `goreleaser release --snapshot` 复现六目标，归档名 `grit_<ver>_<os>_<arch>`；tar 内为 `grit`，zip 内为 `grit.exe` |
| 发布配置 | `goreleaser check` 通过（v2.18.3）；`sha256sums.txt` 为 `<hash>  <name>`，与 release workflow 的解析一致 |
| 版本注入 | 归档内 `grit.exe version` 输出 `grit 0.0.1-next`，与 snapshot 版本一致 |
| 默认模板 | `defaults/files/` 四份（`.gitconfig` / `.condarc` / `.gitignore` / `wezterm.lua`）在隔离 `GRIT` + `HOME` 下 catalyze 到 `~/.gitconfig`、`~/.condarc`、`~/.config/git/ignore`、`~/.wezterm.lua`，四份与源模板 SHA256 逐一相同、CR 均为 0（2448 / 5787 / 1587 / 9833 字节）。**内容是本仓库自己写的**，不再取自 oxidizer（详见 PARITY-AUDIT 9.12）。校验：`git config --file` 解析 `.gitconfig` 得 58 条 / 31 个别名；`conda config --file` 读 `.condarc` 退出码 0；`wezterm.lua` 通过 Lua 语法解析；`grit list oxygen` 回显 4 条；`grit doctor` 四条 `gr*` 全 `ok` |
| 独立分发 | 二进制脱离仓库可 `propagate`：模板来自内嵌 FS，内容与仓库模板一致 |
| 安装脚本 | `sh -n` 与 PowerShell `Parser::ParseFile` 均通过；`--bootstrap` / `-Bootstrap` 实测：首次写入 rc、第二次报「已有…未重复写入」且不产生第二行，BINDIR 不在 PATH 时同批追加；`install.test.ps1`（8 组 20 条断言）在 pwsh 7.6.4 与 Windows PowerShell 5.1 下全部通过，并已进 CI |
| 后端探测与环境短名 | 本机装有 micromamba 与 conda 时别名渲染成 `micromamba`；把 PATH 削成只剩 System32 后 `--only-installed` 生成 0 条 conda 别名、doctor 报 `miss conda  micromamba / mamba / conda`；含空格的 `[env.conda]` 值仍是一个 argv 元素（`conda-tree -n "has space" leaves`）；未知短名报错而非激活 base |
| 单元测试 | 190 个测试函数 / 15 个包（189 通过 + 1 项按环境跳过），`go test ./...` 全绿 |
| 文件摘要 | `grit hash` 的 md5 / sha1 / sha256 / sha512 与 `Get-FileHash` 逐一相等；无参数读 stdin 打印 `<hex>  -`；坏路径报错但继续算其余文件并返回非零。bash 里 `md5 f` 与 coreutils `md5sum f` 输出逐字节相同 |
| 会话变量默认值 | `ol_host` 无参得 `127.0.0.1`、`ol_origns` 无参得 `*`（模板里加引号，否则 `*` 被 bash 展成目录清单）、`ol_num_parallel 16` 覆盖 `-d 4`；bash 与 pwsh 各生成 `export K='v'` / `$env:K = 'v'` |
| `{self}` 跨 shell | PowerShell 侧必须带调用运算符，生成 `& ''C:\path\grit.exe'' shell ...`；Windows 宿主 + posix shell 时路径改斜杠形式。修复前 `frf` / `pxy` / `ccc` 在 pwsh 里全部报 Unexpected token |
| 摘要与计时 | `tt` 在缺 `~/.bashrc` 的机器上如实报 `profile ... does not exist`，不谎报耗时；`grit bench` 找不到 hyperfine 时给出安装建议 |
| os 限定门禁 | 别名 / 转换 / 插件的 `os` 写 `all` 或 `macos` 在加载期即被拒绝；同名别名允许 `linux` + `darwin` 两条互不重叠的限定，同名同平台仍拒绝 |

## 安装

```sh
curl -fsSL https://raw.githubusercontent.com/ivaquero/grit/master/install.sh | sh
```

```powershell
irm https://raw.githubusercontent.com/ivaquero/grit/master/install.ps1 | iex
```

两者都从 GitHub Release 下载对应二进制，装到 `~/.local/bin`（Windows 为 `~/bin`）。`GRIT_VERSION` 可指定版本，`GRIT_BINDIR` 可改安装位置。

加 `--bootstrap` / `-Bootstrap` 时装完顺手把接入行写进配置（bash / zsh 的 rc、pwsh 的 `$PROFILE`），并在 BIN_DIR 不在 PATH 时一并持久化。已有 `grit init` 行时只报告不重复写，重复执行安全：

```sh
curl -fsSL https://raw.githubusercontent.com/ivaquero/grit/master/install.sh | sh -s -- --bootstrap
```

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/ivaquero/grit/master/install.ps1))) -Bootstrap
```

pwsh 侧可以用 `-ProfilePath`（或环境变量 `GRIT_RC`）指定要写哪个文件——`$PROFILE` 在
pwsh / Windows PowerShell / VS Code 内置终端下指向三个不同文件，脚本不该替你选。
接入行的语法按**目标文件所属的 shell 家族**决定：写到 `.bashrc` 就是
`eval "$(grit init --shell bash)"`，写到 `*.ps1` 才是 `Invoke-Expression` 形式。
这段逻辑由 `install.test.ps1` 覆盖（幂等、既有内容不改写、CRLF 跟随、
父子目录创建、PATH 去重），已接进 CI 的 `test` job。

它不装依赖工具——装什么由用户决定，`grit doctor` 负责给出缺什么。

安装后只需一行接入，`defaults/` 全部内嵌在二进制里，所以不需要克隆仓库：

```sh
eval "$(grit init --shell ${SHELL##*/})"
```

用户配置放在系统配置目录（`~/.config/grit/custom.toml`）。若设置了 `GRIT`，则回到仓库模式，配置从仓库根读取。

## 自更新

`grit self-update` 不依赖 git，也不要求安装目录是仓库：从 GitHub Release 取最新正式版，
下载对应平台的归档，用 `sha256sums.txt` 校验后替换当前二进制。

```sh
grit self-update              # 有新版才下载
grit self-update -n           # 预演：只报告版本、归档名与目标路径
grit self-update --version 0.2.0
grit self-update -f           # 同版本也重装
```

- 仓库默认 `ivaquero/grit`，fork 用 `GRIT_REPO=owner/name`；私有仓库或触发限流时读 `GITHUB_TOKEN`。
- 版本比较只看前三段数字；`-dev` / `-next` / `-rc` 低于同号正式版，所以 `0.1.0-dev` 会被 `v0.1.0` 覆盖。
- 替换走同目录临时文件 + rename（保证不跨文件系统）。Windows 不允许覆盖运行中的 exe，
  实现是先把旧文件改名为 `.old` 再落位，`.old` 留给下一次更新清理。
- 插件声明已 `//go:embed` 进二进制，磁盘上没有需要同步的插件目录，所以没有 `--no-plugins`。

## 构建与发布

本地验证：

```sh
go vet ./...
go test ./...
go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always)" -o grit .
goreleaser release --snapshot --clean   # 复现 CI 的六目标归档，不发布
```

发布完全由 `.goreleaser.yaml` 声明，workflow 只负责调用：

| workflow | 触发 | 产物 |
|---|---|---|
| `ci.yml` | push / PR / 手动 | 三平台 `go vet` + `go test`；随后 `goreleaser release --snapshot` 产出六目标归档，作为 artifact 保留 7 天 |
| `release.yml` | 推 `v*` 标签 | `goreleaser release --clean`：建 Release、上传归档与 `sha256sums.txt`，再由 checksums 反推补发 `grit.json`（Scoop manifest） |
| 目标 | 归档 |
|---|---|
| linux/amd64、linux/arm64 | `grit_<ver>_linux_<arch>.tar.gz` |
| darwin/amd64、darwin/arm64 | `grit_<ver>_darwin_<arch>.tar.gz` |
| windows/amd64、windows/arm64 | `grit_<ver>_windows_<arch>.zip` |

snapshot 与正式发布共用同一套命名模板，所以 PR 上验收到的产物结构与 Release 完全一致。二进制 `CGO_ENABLED=0` + `-s -w -trimpath`，约 3.5 MB（压缩后 1.3–1.5 MB）；版本号经 `-X main.version={{ .Version }}` 注入，`grit version` 可核对。

发版方式是纯标签驱动：

```sh
git tag v0.1.0
git push origin v0.1.0
```

## 尚未实现

以下是与 oxidizer 的能力差集（完整对照与判定依据见 `PARITY-AUDIT.md`），不是"还没想到的功能"。

**命令矩阵：oxidizer 的 299 个对外命令名里 274 个已覆盖（91.6%，按声明名并集口径；本机实际生成 261 个，命中 242）**

本机生成数比声明数少 76 个名字，差值几乎全是 `os` 门控（`r2` 族 31 条只在 Linux 生成、mas / brew 只在 macOS 生成），不是缺口。余下 25 条也全部有明确归因，不是待办：

- 原版自身是坏命令，照抄只会把故障搬过来：`cgcr`（`cargo create` 不存在，实测报 no such command）、`cgif`（引用从未赋值的 `$pkg`，又不收 `$args`，永远查不到指定包）、`Set-Locationp` / `Set-Locationpr`（conda 那两行把 `repoquery` 拼进了 `Set-Location`）、`zed`（`zoxide edit` 不是 zoxide 的子命令）、`wslcl`（diskpart 写成伪 pipeline，原样执行不通）、`test_oxpath`（内部辅助函数，不是用户命令）
- 需要调用期判断，静态模板做不到，且收益不抵复杂度：`bgnone`（位置参数 + 默认色）、`jldf` / `jldp` / `jldpr` / `jlls`（依赖 `$OX_JULIA_ENV_ACTIVE` 会话变量，后两条还依赖第三方 `PkgDependency`）、conda 的 `cmt` / `cecr` / `cerm` / `ceep` / `cern` / `cesd` / `cii`（先跑子命令再回写父 shell，state 通道会把 stdout 一起 eval）
- 同名不同义，grit 让位给更好的写法：`which`（POSIX 已有内建，覆盖成 `where.exe` 是降级）、`esa`（等价做法见 `cli_espanso.toml` 注释）、`upox`（grit 叫 `grit self-update`，见「架构层取舍」）
- 一份声明在两种 shell 下不同义：`zz`（`cd -` 是 bash 内建，PowerShell 没有对应写法）
- 刻意不做：`restart` / `shutdown`。dotfile 框架在用户机器上自动生成一条「无条件强制关机 / 重启」的别名，风险明显大于便利；需要时用 `grit` 之外的一次性命令

**默认模板与 element**

- `defaults/files/` 已带 `.gitconfig` / `.condarc` / `.gitignore` / `wezterm.lua` 四份本体，`grit file catalyze c|g|gi|wz` 可用（注意入参是 element 键，不是 `gr` 前缀的 oxygen 键）。oxidizer 的 `oxab` / `oxap`（aliases 本体）在 Grit 里由 `grit init` 现生成，没有静态文件可搬；`oxox`（出厂 `default.json`）对应仓库根的 `custom.example.toml`，属文档而非运行时资产，也不该被 catalyze 覆盖到用户的 `custom.toml` 上，因此三项都不登记

- `bkb`（brew bundle）、`bkzj`、`bkuv`、`bkdri`、`bkob` 等键依赖尚未移植的插件，注册表里暂不收录
**架构层取舍（有意为之）**

- 外部插件**文件**加载机制已移除：`custom.toml` 仍解析 `plugins_load` / `plugins_plus` / `plugins_load_plus`，但无人消费。新增一整个插件动作族必须改 `defaults/plugins/*.toml` 并发版。用户级扩展通道是 `custom.toml` 的 `[aliases]`（追加或覆盖别名，同名以用户为准但保留出厂 `os` 限定，见 `docs/plugins.md`），所以「用户改不了命令表」这个说法已不成立；仍然成立的是「不重编译就装不进新插件族」

- 自更新走 Release 下载，不再是 `upox` 的 git-reset

- 平台分支看目标 shell 而非宿主 OS，因此 `cli_ros` 声明 `os = "linux"` 后在 Windows 宿主整块过滤（31 条 `r2*` 不计入缺失）
**工程项**

- 许可：仓库用 MIT（见 `LICENSE`），项目立场是**独立实现、非 oxidizer 的派生作品**——命令名、缩写表与 shell 语法本身不受版权保护，`main.go` 与 `internal/*` 没有一行代码来自 oxidizer。此前唯一的例外是 `defaults/files/` 那四份配置模板（曾与 oxidizer 仓库版本逐行相同），**现已在本仓库内自行重写**：分节顺序、命名、注释、取值与功能侧重全部另起，`git config --file` / `conda config --file` / Lua 解析三重校验通过（见 PARITY-AUDIT 9.12）。至此全仓不再有「搬运」而非「重写」的资产（见 `docs/README.md` 的「许可与来源」一节）

- `docs/` 已建，五篇：`README.md`（索引 + 术语对照）、`commands.md`（17 个子命令与退出码约定）、`plugins.md`（插件表语法、占位符、`[aliases]` 扩展通道、与 oxidizer 三表并列的区别）、`services.md`（会话状态 + 服务动作矩阵，并标明 `bs` / `cic` / `cti` 未覆盖及其原因）、`systems.md`（清单 / 转换 / 摘要 / 计时 / 自更新 + 未实现项）。oxidizer 侧的 `utilities.md` 与 `advanced_cn.md` 没有单独对应篇，内容分别并入 `systems.md` 与根 README

- 安装脚本的 `--bootstrap` 只写 rc 与 PATH，不装依赖工具（`grit doctor` 给清单），这是有意的边界

- 无 `.github/dependabot.yml`

- 发布流水线尚未跑过真实 tag：`goreleaser` 建 Release 与 Scoop manifest 补发这两步待首次 `v*` 验证
- zsh 补全只做了人工语法审读（本机没有 zsh 可做逐键验证）；pwsh 补全已过 `Parser::ParseFile` 语法检查，仍未在真实交互式会话里逐键验证
