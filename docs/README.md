# grit 文档索引

命令细节分散在三个入口，本文档系列是其中一处的**完整展开**：

- `grit help` / `grit <子命令> -h` —— 终端里的速查，永远与二进制同版本。
- 根 [README.md](../README.md) —— 安装、配置模型、日常动线。
- 本目录 —— 按能力域展开的参考手册（对标 oxidizer 的 `docs/`）。

| 文档 | 覆盖的 grit 子命令 | 对应 oxidizer 文档 |
| --- | --- | --- |
| [commands.md](commands.md) | 全部 17 个子命令、通用开关、退出码约定 | 无直接对应（oxidizer 的入口文档在 `utils/README.md`） |
| [plugins.md](plugins.md) | `list plugins` `run` `conv` `doctor`、TOML 插件语法、`custom.toml [aliases]` | `plugins.md`（`OX_OXYGEN` / `OX_PLUGINS` / `OX_ELEMENT` 三表） |
| [services.md](services.md) | `state`、`shell`（含 `proxy` / `env` / `profile` / `history` / `export`） | `services.md`（`bs/es/bw` 服务矩阵 + `cic/cti` 容器矩阵） |
| [systems.md](systems.md) | `manifest`、`hash`、`bench`、`self-update`、`migrate` | `systems.md` + `utilities.md`（`update` / `clean` / 工具族） |
| （本文） | —— | `advanced_cn.md` 的等价内容并入了根 README 的「日常动线」与「配置模型」 |

## 术语对照

oxidizer 用「全局变量的名字」表达的概念，grit 全部换成了数据表。写文档、读配置、
移植老脚本时需要这一张表：

| oxidizer | grit | 载体 |
| --- | --- | --- |
| `$OX_ELEMENT`（关联数组：键 → 元素名） | `[element]` 的 `[[element]]` 条目 | `defaults/registry.toml` + `custom.toml` |
| `$OX_OXIDE`（键 → 备份路径） | 同名条目的 `backup = "..."` | 同上 |
| `$OX_OXYGEN`（键 → 生成命令） | 同名条目的 `cmd = "..."` | 同上 |
| `$OX_PLUGINS.plugin_load`（插件开关） | `custom.toml` 的 `[plugins]` | 用户配置 |
| 点号命名约定（`.condarc` ← `condarc`） | 同一约定，键为 `grc` 等 | `defaults/oxygen.toml` 的 `file` 路径 |
| `$OX_PROXY_PORTS` | `custom.toml` 的 `proxy_ports` | 用户配置 |
| `$OX_STARTUP_EXPORTS` | `[startup] exports` | `defaults/registry.toml` |
| `$OX_JULIA_ENV_ACTIVE` 等内部变量 | `[env]` 声明块 | `defaults/plugins/*.toml` |
| 函数别名（`function bs { ... }`） | `[[alias]]` | `defaults/aliases.toml` + `custom.toml [aliases]` |
| `plugins_load` 里的 `plugins_plus` 注入 | 不再需要（`list plugins` 直接扫目录） | —— |

## 一条贯穿全部文档的规则

`custom.toml` 的**键名是唯一的真源**。`grit file <key>`、`grit state <key> ...`、
`grit doctor` 检查的备份位置、`grit list oxides` 列出的条目——全部来自
`[element.<key>]` 这一张表。表里少写一个键，这些命令会一起失效，
不会各说各话；这也是 oxidizer 三表并列时最容易出错的地方（见
[plugins.md](plugins.md#与-oxidizer-三表并列的区别)）。

## 许可与来源

**grit 是 MIT 许可的独立实现，不是 oxidizer 的派生作品**（依据记在根 README 的
「许可」一节）。命令名、缩写表与 shell 语法属功能性命名的范畴；
`main.go` 与 `internal/*` 没有一行代码来自 oxidizer。

曾经唯一的例外是 `defaults/files/` 下 `.condarc` / `.gitconfig` / `.gitignore` /
`wezterm.lua` 四份纯文本模板——它们最初是从 oxidizer 原样搬来的。**这四份已在本仓库内
重写**：分节顺序、键名选取、注释语言与理由、功能侧重（例如 git 的 `rerere` /
`push.autoSetupRemote` / `diff.algorithm=histogram`，conda 的 `solver` /
`repodata_fns` / `pip_interop_enabled=false`，wezterm 的显式调色板与 leader 键位）
均为自主决定。与 oxidizer 对应文件的行级重合只剩下 `channels:` 这类通用语法行。

重写后的校验：`git config --file` 解析 `.gitconfig` 得 58 条配置、31 个别名；
`conda config --file` 读 `.condarc` 退出码 0 并正确回显 `solver: libmamba`；
`wezterm.lua` 通过 Lua 语法解析（46 条顶层语句）；`grit file catalyze c|g|gi|wz`
在隔离环境下落盘的四份文件与源模板 SHA256 逐一相同。完整数据见 PARITY-AUDIT 9.12。
