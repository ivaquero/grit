# 子命令参考

grit 只有 17 个子命令，其余能力全部是「数据 + 已有子命令」的组合。

```
grit help                 # 总用法
grit <子命令> -h          # 单命令用法（含开关说明，退出码 0）
```

## 退出码约定

| 退出码 | 含义 | 例子 |
| --- | --- | --- |
| 0 | 成功，或 `help` 这类查询 | `grit help`、`grit file -h` |
| 1 | 运行期失败：参数值不认识、前置文件缺失、`grit init --check` 缺 required 命令 | `grit file bogus`、`grit bench`（无 hyperfine） |
| 2 | 用法错误：子命令名不存在 | `grit not-a-command` |

这套约定的意义在于**可以被脚本安全使用**：`grit state ... && ...` 的短路真实反映
状态是否改变；`grit init --check` 缺命令时非零退出，能直接当 CI 门禁。

## 输出通道

`init` / `completion` / `state` / `run` 的**结果走 stdout，诊断走 stderr**，
因此 `grit init --shell bash > ~/.bashrc.d/grit.bash` 这种重定向不会把警告混进
rc 文件。唯一例外是 `manifest -n` 这类刻意打印「将要执行什么」的命令，
它们属于结果而非诊断。

## 命令一览

### grit init

生成 shell 集成片段（别名、element 解析、`proxy` 函数、插件 `[init]`、启动导出）。

```bash
grit init --shell bash --only-installed >> ~/.bashrc
grit init --shell zsh  --check          # 不打印片段，只校验环境齐不齐，CI 用
```

- `--shell <bash|zsh|pwsh>`：省略时先看 `$GRIT_SHELL`，再回退 bash。
- `--only-installed`：跳过 `requires` 里声明的命令不存在的条目。
- `--check`：不打印片段，只在 stderr 汇报 required 命令是否齐备；缺失时退出码 1。

片段头部会写明生成来源与命令，方便发现「谁改了它」。

### grit state \<plugin\> \<action\> [args…]

「状态通道」：输出需要被 `eval` 的 shell 代码。别名表里 `state` 型动作
（`ze`、`pxy`、`ceat`、`jlenvs`…）走的都是这条路。

关键点：**命令本身不改状态**，效果来自 shell `eval $(grit state ...)`
（pwsh 里是 `grit state ... | Invoke-Expression`）。所以失败时你的会话一定没被动过，
这让 `grit state` 可以安全地在脚本里试。

### grit run \<plugin\> \<action\> [args…]

执行声明中 `runner = "run"` 的动作：需要 Go 侧逻辑、但不产生 shell 代码的一次性
操作（`grit run julia jlcl`、`grit run vscode vsdir`…）。`grit list plugins` 会标出
每个动作属于 `exec` / `run` / `state` 哪一类。

### grit shell

会话级设置的统一入口，全部按目标 shell 的语法输出。

| 子命令 | 作用 |
| --- | --- |
| `proxy [port\|alias]` | 会话代理；无参数清除，别名查 `custom.toml` 的 `proxy_ports` |
| `export [-d <default>] <key> [value...]` | 打印一条 export；值为空时回落到 `-d` |
| `profile` | 打印当前 shell 的 rc source 行 |
| `history` | 清理历史，连同历史文件一起截断 |

`export -d` 存在的理由是 ollama 的四个 setter（`ol_host` 等）需要
「不传参数就用默认值」，而 oxidizer 是在脚本里手写 `$env:X = if (...)`。
`profile` 在文件不存在时返回非零并说明原因，**不会**伪造一个成功——
`frf` / `grit bench` 依赖这一点来判断 rc 是否真的存在。

### grit file \<backup|restore|catalyze|propagate|edit|browse\> [-n] [-t] \<key\>…

围绕注册表操作配置文件。`<key>` 取 element 键（`g`、`grc`、`gi`）；
未知键跳过并说明原因，不会被猜成路径。

- `catalyze` = 用 `defaults/files/` 的内置模板生成文件（等价 oxidizer 的 `OXYGEN` 生成命令）。
- `propagate` = 备份区 → 用户目录的「同步」；`restore` 是「还原」，两者方向相同、语义不同。
- `-t` 仅 edit：改用终端编辑器 `$EDITOR_T`（默认 vi），而不是 `$EDITOR`。
- `-n` 全程 dry-run。

`restore` / `propagate` / `catalyze` 直接覆盖用户目录里的目标，**不会**先自动快照——
怕覆盖的内容还有用，就先 `grit file backup <key>` 一次再操作。

### grit manifest \<backup|apply|clean\> \<tool\> [slot] [-n]

软件清单的备份与还原，工具与清单槽位定义在 `defaults/manifest.toml`
（`conda julia npm scoop tlmgr vscode winget`）。

```bash
grit manifest backup vscode          # 导出安装列表
grit manifest apply winget -n        # 打印将要装的，不装
grit manifest clean conda            # 清缓存
```

`grit doctor` 会检查备份文件的归属是否与 `manifest.toml` 一致（`manifestOwner`），
避免两个工具抢同一份清单文件。

### grit hash \<md5|sha1|sha256|sha512\> [file…]

摘要计算，输出格式与 coreutils 的 `md5sum` / `sha256sum` 逐字节一致
（`<hex>` 两个空格 `<name>`）。别名 `md5 / sha1 / sha2 / sha5`。
省略文件时读标准输入。三个平台不需要额外装 coreutils。

### grit bench [hyperfine flags…]

用 hyperfine 计「当前 shell 加载它的 rc 要多久」，即 `tt` 的实现。
额外参数原样转给 hyperfine，**并且以你传的为准**（grit 的 `--warmup 3`
会自动让位，否则 hyperfine 会因重复开关报错）。需要 PATH 上有 hyperfine。

Windows 宿主上有个必须知道的语义选择：被 `--shell bash` 拉起来的可能是
Git Bash，也可能是 WSL 的入口，两者对 `C:/...` 的可读性不同。因此 grit 传的是
`. ~/.bashrc` 形式，让**实际执行的那个 shell 自己解析主目录**——测到的是
它自己的 rc，而不是一个恰好同名的 Windows 路径。

### grit doctor [--strict]

三类检查：`requires` 命令是否在 PATH、注册表引用的文件是否可达、
清单备份归属是否一致。缺失项报 `warn`，`--strict` 把 warning 也判失败（退出码 1）。

### grit conv \<name\> [file]

文档转换，名字见 `grit list conv`：`todocx tohtml topdf totyp tomp3 tomp4 toipynb
tomd tojpg topng py2html ipynb2py pdref`。声明式定义在 `defaults/convert.toml`，
所以加一个新转换器不需要改 Go 代码。

### grit list

| 目标 | 内容 |
| --- | --- |
| `aliases` | 出厂 49 条 + `custom.toml [aliases]` 合并结果（同名以用户为准） |
| `plugins` | 每个动作及其 `exec` / `run` / `state` 类型 |
| `elements` / `keys` | 注册表键（30 个 element 键） |
| `conv` | 可用转换器 |
| `oxides` | 每个键的备份路径 |
| `oxygen` | 每个键的生成命令 |
| `manifests` | 工具与清单槽位 |

### 自更新与迁移

`grit self-update [-f] [--version <tag>] [-n]` 从 GitHub Release 下载对应平台二进制并
替换自身（oxidizer 的 `upox` 是 `git pull` + 重跑安装脚本；这里换成纯 Release 下载，
不再要求用户机器上有 git 和源码树）。

`grit migrate [--from <json>] [--to <toml>] [-n] [-f]` 把 oxidizer 的 `config.json`
转成 `custom.toml`，`-n` 先看会发生什么。

### 补全

`grit completion --shell <bash|zsh|pwsh>` 打印脚本；候选项**实时**向二进制查询，
所以新增别名或插件后不需要重新生成任何东西。底层 `grit complete <context>` 的
上下文见 `grit complete -h`。
