# 会话状态与服务动作

oxidizer 的 `docs/services.md` 用两张矩阵描述「服务 / 容器」的统一接口：
`bs` / `es` / `bw` 三个服务族共享 `*h *cf *df *cl *ls *st *s *rs *pa *upa *q *a *rm *ed *if *rt`
后缀，`cic` / `cti` 两个容器族再加 `*r *at *ii *up *b *sc *pl *ps`。

grit 把这一层拆成两件不同的事：

1. **会话状态**——会改变当前 shell 环境的东西，收进 `grit state` 与 `grit shell`。
2. **工具动作族**——只是把某个 CLI 的子命令包成短名，收进插件表，
   与包管理器（`scoop` / `brew` / `winget`）用同一套机制，不再单列「服务」概念。

## 会话状态

| 入口 | 覆盖 oxidizer 的 | 说明 |
| --- | --- | --- |
| `grit shell proxy <on\|off\|status\|port>` | `$OX_PROXY_PORTS` + 手写 proxy 函数 | 端口名到号数的映射来自 `custom.toml`；输出待 eval 的代码 |
| `grit shell env <key> [value]` | 散落的 `$env:X = ...` | 会话变量 |
| `grit shell export [-d <default>] <key> [value...]` | 各脚本里重复的 if/else 赋值 | 空值回落 `-d`，ollama 四个 setter 靠它 |
| `grit shell profile` | `oxidizer.sh` 里的 source 行推导 | rc 不存在时**返回非零**并说明原因，不伪造成功 |
| `grit shell history [-a]` | `ccc` | 清历史；`-a` 连文件一起截断 |
| `grit state <plugin> <action>` | 所有 `function xx { ... }` 里改状态的那批 | 输出待 eval，命令本身无副作用 |

关键不变量：`state` / `shell` 只**打印** shell 代码。所以
`grit state ... && <下一步>` 的短路如实反映状态有没有变，脚本里可以安全试。

## 服务动作族（grit 实际提供的）

| oxidizer 后缀 | espanso `es*` | bitwarden `bw*` | brew services `bs*` |
| --- | --- | --- | --- |
| `*h` help | `esh` | `bwh` | 未覆盖 |
| `*ls` list | `esls` | `bwls` | 未覆盖 |
| `*st` status | `esst` | `bwst` | 未覆盖 |
| `*s` start | `ess` | —— | 未覆盖 |
| `*rs` restart | `esr` | —— | 未覆盖 |
| `*q` kill / stop | `esq` | —— | 未覆盖 |
| `*a` add / create | `esis`（package install） | `bwa` | 未覆盖 |
| `*cf` config | —— | `bwcf` | 未覆盖 |
| `*ed` edit | `esed` | `bwe` | 未覆盖 |
| `*if` info | —— | `bwsc`（get item --pretty） | 未覆盖 |
| `*rm` remove | `esus` | `bwrm` | 未覆盖 |
| `*cl` clean | —— | —— | 未覆盖 |
| `*df` `*pa` `*upa` `*rt` | —— | —— | 未覆盖 |
| （grit 额外） | `esup` package update | `bwsu` `bwsp` `bwsn` `bwup` `bwh` | —— |

espanso 与 bitwarden 两个族在 `defaults/plugins/cli_espanso.toml` /
`cli_bitwarden.toml` 里，`requires` 分别是 `espansod` 与 `bw`。

**`bs`（brew services）与 `cic`/`cti`（容器 / 镜像）两族 grit 没有提供。**
这不是遗漏，而是两个具体原因：

- 本机 oxidizer 检出里 **没有 `plugins/` 目录**，这两族的函数定义拿不到源码，
  只能从其 `docs/services.md` 的文字矩阵推形状——在没有真实现可对照的情况下照抄
  一套后缀表，会得到一份「看起来对齐但行为未知」的别名集，比不做更糟。
- grit 侧 `defaults/registry.toml` 已经管住 docker / podman 的**配置文件**
  （`dr`、`dcf`、`cc` 三个 element，备份 `~/.docker/daemon.json` 与
  `~/.config/containers/containers.conf`），这是本仓库对容器唯一的一等支持。
  原先的 `dc` 键（docker-compose 副本）因与 oxidizer 语义无法核对而删除，
  注册表现在是 30 个 element 键。

要补这两族，正确顺序是：拿到 oxidizer 的 `plugins/`（或任何一份可运行实现）
→ 把每条命令的实际行为记下来 → 写成 `defaults/plugins/cli_docker.toml`
（`[actions]` 表 + `requires = "docker"`）。动作表结构允许原样表达矩阵，不需要改 Go 代码。

## 命名让位规则

短名冲突时按「谁更常被敲」决定归属，冲突结果固定如下，移植 oxidizer 脚本时注意：

| 短名 | 归属 | 未采用的候选 |
| --- | --- | --- |
| `r2` | ros2 包装前缀 | rustup 让位（rustup 用 `rs*`） |
| `z` | zoxide | zsh 相关别名让位 |
| `w` | winget | wsl 用完整前缀 `wsl*` |
| `c` | conda | cargo 用 `cg*` |

cli_ros 里共有 7 个撞名短名让位，`grit list plugins` 打出来的是最终结果。
