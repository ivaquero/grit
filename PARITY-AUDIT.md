# grit 对 oxidizer 的功能复现度审计

审计日期：2026-12-12（P0 补齐后复核，见第九节）
基准：`D:\GitHub\oxidizer`（本地仓库 HEAD）
对象：`D:\GitHub\grit`（源码 + `go build` 实测产物）
判定口径：从 oxidizer 的 `oxidizer.sh` / `oxidizer.ps1` / `defaults/aliases.{sh,ps1}` / `addons/*.ps1` 提取全部对外命令名与副作用（导出变量、注册 element、写文件、clone 仓库），逐条核对 grit 的 `grit init` 生成结果与 `internal/*` 实现。

---

## 一、结论

**已复现 oxidizer 的全部核心机制，命令名覆盖 91.6%（299 个对外名里命中 274，忽略平台门控口径）；余下 25 条逐条有归因，见 9.9。** grit 把 oxidizer 的「装配机制」重写得更干净；第一版只搬运了约一半「命令内容」，P0 补齐了其中最大的六块，剩下的集中在 6 个插件族的命令矩阵（P1）。

| 指标 | oxidizer | 审计初值 | P0 后 | 覆盖率 |
|---|---|---|---|---|
| 对外命令名 | 302 可提取，扣 3 条内部辅助 = **299** | 157（命中 141） | **声明名并集 337，命中 274**（本机生成 261，命中 242） | 47.3% → 66.1% → 69.8% → **91.6%** |
| 扣除重命名 / 内部辅助 / 平台门控后真实缺失 | — | 151 条 | **25 条** | 全部有归因（坏命令 / 需调用期 / 刻意不做），见 9.9 |
| element 注册表（`OX_ELEMENT` / `GRIT_ELEMENT`） | 29 键 | 8 键（27.6%） | **30 键** | 103%（唯一多出的键是 `gi`，见 9.7 与 9.10） |
| 默认配置模板（`OX_OXYGEN` / `oxygen.toml`） | 7 项（含 4 个文件本体） | 1 项（14%） | **4 项 / 4 个本体文件** | 可搬运的 4 份全部到位（见 9.7） |
| 插件 | 20（bash）+ 15（pwsh） | 16 | **23**（+bitwarden/espanso/ros/zoxide/starship/fzf 等） | 见第四节 |
| `up_* / back_* / clean_*` 软件清单备份族 | 18 条 | **0 条** | **16 条**（7 个工具，winget 走 Go） | 见 9.3 |
| 按 key 编辑 / 浏览配置（`edf/brf/tedf/frf`） | 4 条 | **0 条** | **4 条** | 100% |
| 工具链集成（zoxide / starship / fzf） | 3 套 init 片段 | **0** | **3 套**（带 `command -v` 守卫） | 100% |

同时，以下三项是**架构层面的取舍**，不是漏写代码：TOML 单真源、`defaults` 内嵌二进制、外部插件仓库机制被移除。前两项已落在 `.workbuddy/memory/MEMORY.md`，第三项见第五节。

工程健康度实测：`go build` 通过、`go vet` 无告警、`go test ./...` **14 个包全绿**、`grit init` 三 shell 输出 227 个命令名、`grit migrate` 能吃 oxidizer 真实 `custom.json`（43 个 oxides 无损）。**问题不在质量，在覆盖面。**

---

## 二、按 oxidizer 源文件的覆盖明细

`ok` = grit 已生成的同名命令；`miss` = 未生成。

| 来源文件 | 命令数 | ok | miss | 缺失清单 |
|---|---|---|---|---|
| `oxidizer.ps1` | 12 | 0 | 12 | `lsox` `lsoxbk` `lsoxp` `lsoxsys` `tt` `upox` `zh` `zii` `za` `zrm` `zed` `zsc` |
| `oxidizer.sh` | 15 | 0 | 15 | `ccc` `tt` `upox` `lsox*` `z*` + 3 个内部辅助 |
| `defaults/aliases.ps1` | 16 | 11 | 5 | `..` `...` `c` `e` `rr` |
| `defaults/aliases.sh` | 19 | 11 | 8 | `..` `...` `~` `zz` `du` `e` `own` `rr` `c` |
| `addons/utils_files.ps1` | 19 | 7 | 12 | `edf` `brf` `tedf` `frf` `md5` `sha1` `sha2` `sha5`（`oxf/rdf/clzf` 为重命名等价，`test_oxpath` 由 `MkdirAll` 接管） |
| `addons/utils_formats.ps1` | 16 | 13 | 3 | `pdlsi` `pdlso` `bgnone` |
| `addons/utils_networks.ps1` | 1 | 1 | 0 | — |
| `addons/os_windows.ps1` | 27 | 16 | 11 | `open` `clean` `hide` `shutdown` `restart` `which` `wcl` `wslcl` `reset_msstore` `up_winget` `back_winget` |
| `addons/pkg_scoop.ps1` | 23 | 8 | 15 | `up_scoop` `back_scoop` `sris` `sst` `spn` `spnr` `sat` `saf` `sck` `sdp` `sxa` `sxrm` `sxls` `sii` `sca` |
| `addons/pkg_conda.ps1` | 32 | 9 | 23 | `up_conda` `back_conda` `clean_conda` `ch` `ccf` `clv` `cmt` `cck` `cr` `cii` `cels` `cecr` `cerm` `cern` `cerat` `ceep` `cesd` `cedf` `cxa` `cxrm` `cxls` `Set-Locationp` `Set-Locationpr` |
| `addons/pkg_npm.ps1` | 19 | 17 | 2 | `up_node` `back_node` |
| `addons/pkg_tlmgr.ps1` | 13 | 11 | 2 | `up_texlive` `back_texlive` |
| `addons/lang_julia.ps1` | 22 | 15 | 7 | `up_julia` `back_julia` `clean_julia` `jldf` `jldp` `jldpr` `jlls` |
| `addons/lang_rust.ps1` | 25 | 23 | 2 | `cgcr` `cgif`（见 9.9：前者调不存在的 `cargo create`，后者引用未赋值变量且不收参数） |
| `addons/cli_vscode.ps1` | 6 | 4 | 2 | `up_vscode` `back_vscode` |
| `addons/cli_ollama.ps1` | 14 | 9 | 5 | `ols` `ol_host` `ol_origns` `ol_max_models` `ol_num_parallel` |
| `addons/cli_bitwarden.ps1` | 11 | 0 | 11 | 整个插件未移植 |
| `addons/cli_espanso.ps1` | 11 | 0 | 11 | 整个插件未移植 |
| `addons/cli_ros.ps1` | 31 | 0 | 31 | 整个插件未移植 |

---

## 三、四类硬缺口

### 3.1 element 注册表只剩 8 / 29，dotfile 备份面塌陷

实测：把 oxidizer 的 `custom.json` 跑 `grit migrate` 后执行 `grit doctor`，43 个 `oxides` 条目里 **34 个报 `no element X in registry.toml`**，`grit file backup vs` 直接 skip。

```
oxidizer 已注册：ox zs zsh bsh bs ps g vi dr drd wz ss z lg wt w pm c jl s cg rs nj
                 es esb esx_ vs vsk vss_
grit   已注册：zs bs ps g vi wz ss dr
grit   缺失 21 键：ox zsh bsh drd z lg wt w pm c jl s cg rs nj es esb esx_ vs vsk vss_
```

后果链：`vs/vsk/vss_` 缺 → VS Code 的 settings/keybindings/snippets 无法 `epf`；`c` 缺 → `.condarc` 无法落位；`nj/cg/rs` 缺 → npmrc / cargo config / rustup settings 无法纳管；`ox` 缺 → 连 grit 自己的 `custom.toml` 都备份不了（oxidizer 的招牌用法 `edf ox`）；`z` 缺 → zoxide 数据库 `db.zo` 不再进备份。

另有一处路径不一致：oxidizer `dr = ~/.docker/custom.json`，grit `dr = ~/.docker/config.json`，同一个 key 指向不同文件，迁移后 `bkdr` 会还原到与 oxidizer 不同的位置。oxidizer 的 `bs` 按 `.bashrc → .bash_profile → .profile` 逐级探测，grit 写死 `~/.bashrc`。

### 3.2 编辑/浏览入口整体没有

`edf` / `brf` / `tedf` / `frf` 是 oxidizer 文档里的第一动线（`edf zs`、`brf bkvs`、`edf ox`），支持 `ox*` / `bk*` / element key 三种前缀。grit 只有 `grit file` 四个动作，**没有任何"按 key 打开或查看配置"的命令**，`GRIT_ELEMENT` 表生成了却没有消费者。`frf`（重载 profile）同理——grit 的重载方式是重开 shell 或再 eval 一次，但没给出命令。

### 3.3 软件清单的备份/还原/清理族（oxidizer README 第 6 节）全缺

`up_* / back_* / clean_*` 共 18 条，覆盖 brew、scoop、conda、vscode、julia、tlmgr、npm、bitwarden，语义是"把已安装清单写进 `$OX_BACKUP` / 按清单重装 / 按清单反向清理"。grit 只有配置文件级 `grit file`，**没有包级清单动作**，也没有对应的 `[env.*]` 之外的清单文件管理。这是从「备份 dotfile」到「复现一台机器」之间的那一步。

### 3.4 工具链集成与启动副作用缺失

`grit init` 输出里没有下列任何一条，而它们都改变 shell 行为：

- zoxide：`eval "$(zoxide init …)"`、`_ZO_DATA_DIR`、`element[z]`、`zii/za/zrm/zed/zsc`
- starship：`eval "$(starship init …)"`、`STARSHIP_CONFIG`
- fzf：`source <(fzf --zsh)` / `eval "$(fzf --bash)"`
- `EDITOR` / `EDITOR_T` 导出（oxidizer 在 `aliases.{sh,ps1}` 设定，`edf/tedf` 依赖它）
- `OX_DOWNLOAD`（`download_folder`）、启动目录 `cd`（`startup_folder`）：两个字段 `internal/custom` 已解析但明确注释"运行期不被读取"，属于**声明未接线**
- `GPG_TTY`、`/etc/shells` 探测、zsh 补全调优（`zstyle`、`edit-command-line`）、bash `~/.inputrc` 的 `completion-ignore-case` 写入
- `ccc`（清历史）、`tt`（hyperfine 计时 profile）
- PowerShell 侧 `PSReadLine` 键位（Tab 补全、上下键历史搜索、Ctrl+z）与 `Remove-Item alias:cp/curl/dir/…` 的系统别名清理
- conda 后端探测：oxidizer 依次尝试 `micromamba → mamba → conda`，grit 写死 `conda`；conda 环境单字母别名（`conda_env_shortcuts`）也被显式放弃（`[env.conda]` 只由 migrate 保留、运行期不读），于是 `cecr k` / `cls k` / `ceat k` 这套短名用法失效
- Julia 侧 `JULIA_DEPOT_PATH` 导出与 `environments` 目录自动创建；VS Code 数据目录不识别 scoop portable 布局（`%SCOOP%\persist\vscode\data\user-data`），只能靠 `GRIT_VSCODE_DATA` 手工指

---

## 四、插件面差异

| oxidizer 插件（本地 pwsh 仓库） | grit 插件 | 判定 |
|---|---|---|
| `os_debian` / `os_macos` / `os_redhat` | `pkg_apt`(linux) / `pkg_mas`(darwin) / 无 redhat | 部分：包管理动作有了，系统动作（`clean`/`update`/`allow`/容器）没有 |
| `pkg_brew` | `pkg_brew` | 部分：`brp` 与 cask 变体（`bisc/brisc/bupc`）、`bris`、`bs*` 服务族未声明 |
| `pkg_scoop` / `pkg_conda` / `pkg_npm` / `pkg_tlmgr` | 同名 | 动作矩阵缺 30%–70%，见第二节 |
| `lang_julia` / `lang_rust` | `lang_julia` / `pkg_cargo` + `pkg_rustup` | 基本覆盖转发类；清单类动作缺 |
| `cli_vscode` / `cli_ollama` | 同名 | 转发类齐，清单与 env 设置缺 |
| `cli_bitwarden` / `cli_espanso` / `cli_ros` | **无** | 整块缺失（53 条命令） |
| `utils_files` / `utils_formats` / `utils_networks` | `filemgr` / `convert.toml` / `cli_proxy` | 核心齐，边角缺 |

外部仓库 `ivaquero/oxplugins`（bash 侧，oxidizer 安装时 clone）另有 `cli_jupyter`、`cli_multiplex`（zellij + tmux）、`pkg_pixi` 三个 grit 完全没有对应物的插件；`custom.json` 里的 `bkzj`（zellij）、`bkuv`（uv）、`bkdri`（docker images）、`bkob`/`bkob_`（obsidian）、`bkpm`（podman）也印证了这些能力面。docs 表格还列了 `cic*` / `cti*` 容器族与 `gem rb*`、`pixi px*`，grit 侧同样没有插件。

---

## 五、有意取舍 vs 疑似漏实现

已落在 `MEMORY.md` / README 的设计变更，不应算 bug：

1. TOML 单真源 + `//go:embed`：因此不再有 `plugins/`、`addons/` 目录，也不再有 `plugins_load` 选择加载（改为全量生成 + `--only-installed` 过滤）。
2. **外部插件机制被删除**（`plugins_plus` / `plugins_load_plus` / `upox` 里的 oxplugins clone）。`internal/custom` 仍解析这两个字段但无人消费。oxidizer README 把"可扩展架构"列为五条设计目标之一，且 `docs/plugins.md` 整篇在教用户写插件；grit 现在加插件必须改 TOML 并发版，**用户级扩展路径为零**。这一条既没写进 README 的"尚未实现"，也没有替代方案（例如从 `GRIT/plugins/*.toml` 加载用户声明）。
3. 自更新由 git-reset 改为 Release 下载：`upox` 的能力被 `grit self-update` 取代，属合理演进。
4. `oxf/rdf/clzf` 三个动词名合并进 `grit file` 四个动作 + `epf/ipf/iif/ppgf`：命令名少了 3 个，语义没丢。

以下判定为**漏实现**（README 与 MEMORY 均未声明放弃）：第二、三节全部条目，尤其 `edf/brf/tedf`、21 个 element、18 条 `up_*/back_*/clean_*`、zoxide/starship/fzf 集成、conda 后端探测与环境别名、`lsox`/`lsoxbk` 的等价查询（`grit list` 无 `oxides` / `oxygen` 目标）、`defaults/` 只带 gitconfig 一份模板（`.condarc`、`.gitignore`、`wezterm.lua` 三份本体文件在 grit 仓库里已不存在）。

---

## 六、非功能项

- ~~LICENSE 缺失~~ 仓库已加 `LICENSE`（MIT，1065 字节，2026-12-12）。**定稿（同日）**：项目按「独立实现、非派生作品」处理——`main.go` / `internal/*` 无一行来自 oxidizer，命令名与缩写表属功能性命名的范畴。审计如实记录一处需要留意的例外：`defaults/files/` 四份模板与 oxidizer 仓库版本逐行相同（仅行尾统一为 LF），它们是全仓唯一「搬运」而非「重写」的资产；若要严守非派生立场，这四份应自行重写。**（此结论已被 9.12 取代：四份模板已在本仓库重写，重合度与校验见该节。）**
- **docs/ 目录缺失**：oxidizer 有 `plugins.md`（写插件）、`services.md`、`systems.md`、`utilities.md`、`advanced_cn.md`；grit 只有 README，且 README 的能力表与实际 `grit list plugins` 一致但没有 oxidizer 命令的对照说明。
- **安装脚本能力面收窄**：`install.sh` / `install.ps1` 只下载二进制并提示手工加 `eval` 行。oxidizer 的安装脚本负责装 Homebrew/Scoop、按 `defaults/install.txt` 装 16 个核心工具（bat/lsd/dust/fd/ripgrep/sd/tlrc/zoxide/hyperfine/fresh-editor/fastfetch/pandoc/mise/uv/ruff/pnpm）、克隆插件、写 `$PROFILE` / `.zshrc`、用 `default.json` 播种 `custom.json`。grit 目前 **没有任何方式一步接入 shell**。
- **dependabot 缺失**：oxidizer 有 `.github/dependabot.yml`，grit 没有。

---

## 七、补齐优先级建议

**P0 — 不补就不是 oxidizer 的替代品**

1. `registry.toml` 补齐 21 个 element（`ox zsh bsh drd z lg wt w pm c jl s cg rs nj es esb esx_ vs vsk vss_`），每项给 unix/win 两条路径；顺带把 `dr` 改回 `~/.docker/custom.json` 并补 `drd`，`bs` 恢复三级探测。
2. 新增 `grit file edit|browse|touch`（或 `grit open`）三条按 key 取路径的动作 + `[[alias]] edf/brf/tedf/frf`；`edf` 依赖 `EDITOR`，同步在 `init` 输出里导出 `EDITOR` / `EDITOR_T`。
3. 建 `[[manifest]]` 型声明 + `grit run <plugin> manifest-<backup|restore|clean>`，落地 18 条 `up_*/back_*/clean_*`；julia/conda 的 "按清单反向清理" 复用现有 `juliamgr.Leaves` 思路，比 shell 版更可控。
4. `defaults/plugins/` 补 `cli_bitwarden.toml`、`cli_espanso.toml`、`cli_ros.toml`（绝大多数是 `[actions]` 纯转发，成本极低：53 条命令 ≈ 100 行 TOML，零 Go 代码）。
5. `init` 输出增加工具集成段：zoxide / starship / fzf 的 eval 包装（都属 L3，可写成 `[state]` 或生成期直接 emit），并接上 `startup_folder`、`download_folder` 两个已解析未使用的字段。
6. `grit list` 增加 `oxides`、`oxygen` 两个目标，恢复 `lsox` / `lsoxbk` 能力。

**P1 — 完整度**

7. ~~conda 后端探测（`micromamba → mamba → conda`）+ 读取 `[env.conda]` 展开单字母环境名。~~ **已完成，见 9.8：新增 `[backend]` / `[env]` 两类声明，11 条环境动作进模板矩阵。**
8. ~~scoop 15 条、os_windows 9 条、ollama 5 条补齐~~ **已完成，见 9.9**（scoop 13 条、os_windows 6 条、ollama 5 条）；conda 剩 7 条与 julia 4 条需调用期逻辑，已判定为不镜像（见 9.9）；`brew` cask / 服务族属 P2 增量。
9. ~~恢复 `defaults/files/` 的 `.condarc` / `.gitignore` / `wezterm.lua` 三份模板并登记进 `oxygen.toml`，让 `iif c` / `iif wz` 可用。~~ **已完成，见 9.7。**
10. ~~hash 族、`pdlsi/pdlso`、`ccc`、`tt`、`own`~~ **已完成，见 9.9**；`..` `...` `~` `c` `e` `rr` `du` 属 grit 有意不做；`zz` / `bgnone` 归因见 9.9。
11. ~~安装脚本增加 `--bootstrap`~~ **已完成（见 9.9）**：写 rc / `$PROFILE` + 必要时持久化 BIN_DIR 到 PATH。**不含装依赖工具**——刻意不自动安装，避免 dotfile 框架在无人值守的 `curl | sh` 里改用户系统状态；缺什么由 `grit doctor` 报清单。

**P2 — 合规与文档**

12. 补 `LICENSE` 并说明与 oxidizer(GPL-3.0) 的关系。
13. `docs/`：用户插件声明格式（如果决定恢复外部加载）、与 oxidizer 的命令对照表、迁移指南（`custom.json → custom.toml`、`OX_ELEMENT → GRIT_ELEMENT`）。
14. README「尚未实现」一节改为"与 oxidizer 的能力差集"，把本文件的结论纳为受维护的清单，避免 README 的"插件矩阵"被误读为已对齐 oxidizer。
15. 补 `.github/dependabot.yml`。

---

## 八、grit 相对 oxidizer 的改进（不属于缺口，建议保留）

- 单文件二进制、无 `jq`/`rg`/`sd` 依赖；oxidizer 的 pwsh 插件里 `rg -o` 这类硬依赖在 grit 侧由 Go 解析取代。
- `grit doctor` / `--strict`、`grit init --check`：把 oxidizer「静默跳过缺失命令」变成显式体检。
- `filemgr` 的 dry-run、原子目录替换（`.grit-tmp` / `.grit-old` 回滚）、备份根逃逸校验、符号链接别名防护、按 `os.Stat` 判目录而非 `_` 后缀约定。
- `convert.toml` 的 `in_ext` / `engine` / `stdout` / `out` 四字段，以及"输出与输入同名即拒绝"。
- 三 shell 补全（静态脚本 + 动态候选）、`grit migrate` 无损迁移与未知字段告警、`grit self-update` 带 sha256 校验与 Windows 运行中替换。
- 13 个包共 86+ 项单元测试、三平台 CI、goreleaser 六目标发布——oxidizer 侧完全没有测试。
- `juliamgr` 的 `leaves` / `maturity` 直接解析 `Project.toml` / `Manifest.toml`，比 oxidizer 的 `rg | wc` 口径更准。

---

## 附：实测命令与输出摘录

```powershell
go build -o build-check\grit.exe .            # 通过（需 GOPROXY=https://goproxy.cn）
go vet ./...                                  # 无告警
go test ./...                                 # 13 个包全部 ok
grit init --shell bash | measure              # 179 行 / 157 个命令名
grit migrate --from oxidizer\custom.json --to .audit-tmp\custom.toml
grit doctor                                   # 43 个 oxides 中 34 个 warn: no element
grit file backup vs                           # skip: no element entry for "vs"
```

`defaults/files/gitconfig` 与 `oxidizer/defaults/.gitconfig` SHA256 一致（`EDB3B458…AD6CF2`），git 别名面已完整搬运。此哈希对的是 oxidizer **工作区**那份（其仓库 `i/lf`、`w/crlf`，本机 autocrlf 检出成 CRLF）；grit 侧加了 `.gitattributes` 后模板统一存成 LF，因此现在两份的原始字节不再相同、去掉 CR 后逐行相同——见 9.10 的口径更正。

---

## 九、P0 实施结果（2026-12-12 复核）

六项已落成可提交代码，其中 5 项是 TOML 声明 + 少量 Go 接线，只有清单族需要新执行器。

### 9.1 命令名比对脚本（复核入口）

第一版脚本只抓 `alias` / `Set-Alias`，**漏掉 grit 的会话函数**（`frf`、`ceat` 这类 `[state]` 动作在 bash 侧是 `name() { ... }`），因此初值偏低。复核口径：

```powershell
$rx = '^\s*(?:alias\s+|Set-Alias\s+(?:-Name\s+)?|function\s+)([A-Za-z0-9_\-\.]+)'
# oxidizer：oxidizer.{sh,ps1} + defaults/aliases.{sh,ps1} + addons/*.ps1
# grit    ：init --shell bash|zsh|pwsh 的输出，另加 '^\s*([A-Za-z0-9_.-]+)\(\)\s*\{'
# 结果      oxidizer 298 / grit 227 / 命中 208 → 69.8%（P1-7 后）
```

### 9.2 六项交付

| # | 项 | 落点 | 实测 |
|---|---|---|---|
| 1 | element 注册表 | `defaults/registry.toml` 8 → **30 键**；新增 `{conf}` 与 `${VAR}` 记号；`custom.toml` 支持 `[elements]` 覆盖 | `grit doctor` 的 oxides 告警 **34 → 8**（余 6 条属 P1 插件，2 条按宿主平台过滤） |
| 2 | 按 key 编辑 / 浏览 | `filemgr.Set.Path` + `Open`；`grit file edit|browse [-t]`；别名 `edf` / `tedf` / `brf` / `frf` | `file edit -n g vs` 提示先 catalyze；`file browse -n vss_ nosuch` 明确报缺键 |
| 3 | 软件清单族 | `defaults/manifest.toml` 7 个工具 + `internal/manifest` + `grit manifest backup|apply|clean` | 自动生成 16 条 `up_*/back_*/clean_*`；`grit list manifests` 可查 |
| 4 | 三个整块插件 | `cli_bitwarden.toml`(12) / `cli_espanso.toml`(10) / `cli_ros.toml`(30) | 52 条命令，零 Go 代码 |
| 5 | 工具链集成 | `cli_zoxide` / `cli_starship` / `cli_fzf` 的 `[init]` 段；`GRIT_BACKUP` / `GRIT_DOWNLOAD` / `[[export]] EDITOR` ；末尾 `cd startup_folder` | 三 shell 各出一份片段，且用 `command -v` / `Get-Command` 守卫，工具未装时不产生报错 |
| 6 | 查询面 | `grit list oxides|oxygen|manifests`；别名 `lsox` / `lsoxbk` / `lsoxp` / `lsoxsys` | `list oxides` 回显 43 条迁移结果 |

### 9.3 清单族的实现口径

声明式 TOML 描述"怎么导出 / 怎么装回 / 怎么反选"，Go 侧只做与 shell 无关的部分，因此同一份声明在 bash 与 pwsh 下行为一致：

| 工具 | 键 | 备份 | 还原 | 反向清理 |
|---|---|---|---|---|
| scoop | `bks` | `scoop export --config`（**verbatim 原样存 JSON**） | `scoop import {file}` | — |
| conda | `bkce{slot}` | `conda-tree -n {env} leaves` | `conda install {list}` | `clean_conda` |
| julia | `bkjl{slot}` | Go 解析 `Project.toml` 的 `[deps]` | `Pkg.add` | `clean_julia` |
| npm | `bknjx` | `npm ls -g --depth 0 --json` | `npm i -g {list} --force` | — |
| tlmgr | `bktlx` | `tlmgr list --only-installed`（filter `collection-*`、drop `basic`） | `tlmgr install {list}` | — |
| vscode | `bkvsx` | `code --list-extensions` | `code --install-extension {pkg}` 逐包 | — |
| winget | `bkwx` | `winget export -s winget -o {file}` | `winget import -i {file}` | — |

四条安全边界：清单文件只能落在备份根内（`ospath.Within` 拒绝 `../` 逃逸）；`[env.<tool>]` 才把单字母槽位展开成真实环境名；模板先切词再替换，带空格的备份路径不会被劈成两个 argv 元素；dump 输出为空时**保留旧清单**而不是写一个空文件。

两处按 oxidizer 原语义修正（第一版按"逐行包名"统一建模导致）：

1. scoop 的 `scoop export --config` 产出的是结构化 JSON，由 `scoop import` 连 bucket 一起恢复；若按行提取再 `scoop install`，bucket 信息会丢。为此新增 `verbatim = true`，原样读写、不做 filter。
2. winget 的导出带 `-s winget` 源限定，否则 store / msstore 来源也会进清单，换机器多半装不回来。

顺带发现 oxidizer 自身的一处坏引用：`pkg_tlmgr.ps1` 读写 `$Global:OX_OXIDE.bktl`，而 `custom.json` 里实际登记的键是 `bktlx`——grit 按真实键名实现。

### 9.4 有意不复刻（附原因，避免后续重复讨论）

| 命令 | 原因 |
|---|---|
| `r2s` | 依赖 oxidizer 从未导出的 `$OXIDIZER_ROS2_DIR`，照抄即坏命令 |
| `zed` | oxidizer 调 `zoxide edit`，该子命令不存在 |
| `esa` | espanso 无此子命令 |
| `own` / `zz` | 仅 POSIX 形态（`stat -c` / `dirs`），pwsh 侧无等价物，需要 Go 侧统一实现 |
| brew 的 `bkb` 清单 | 语义依赖外部 `brew bundle dump` 的文件位置约定，无法核实 |
| `md5` `sha1` `sha2` `sha5` | 跨 shell 输出宽度/命名不一致，需 Go 侧实现（P1-10） |
| `cli_ros.toml` 的 `os = "linux"` | oxidizer 的 31 条 r2 模板全是 POSIX 写法（`source /opt/ros/.../setup.bash`），在 Windows 目标 shell 下必然报错，因此主动收紧平台声明——比对里计为门控而非缺失 |

### 9.5 复核后仍缺的 49 条（P1-7 后口径，已被 9.9 取代）

本表是 P1-7 结束时的快照。其中 scoop、os_windows、ollama、hash 族、pdlsi / pdlso、	t、ccc 已在 9.9 落地，余下条目全部归入 9.9 的「25 条未命中归因表」。保留本表是为了留住当时的判定过程，不要把它的条数当作现状。

| 来源 | 条数 | 说明 |
|---|---|---|
| `pkg_conda.ps1` | **7** | 后端探测与短名展开已由 `[backend]` / `[env]` 解决（9.8），余下是 switch 与跨通道复合动作 |
| `pkg_scoop.ps1` | 13 | `sxa/sxls/sxrm/sii/sca/...`  scoop 专属动作 |
| `os_windows.ps1` | 9 | `open` / `clean` / `hide` / `shutdown` / `restart` / `which` / `wcl` / `wslcl` / `reset_msstore` |
| `utils_formats.ps1` + hash 族 | 7 | `bgnone` `pdlsi` `pdlso` `md5` `sha1` `sha2` `sha5` |
| `cli_ollama.ps1` | 5 | `ols` `ol_host` `ol_origns` `ol_max_models` `ol_num_parallel` |
| `lang_julia.ps1` | 4 | `jldf` `jldp` `jldpr` `jlls` |
| 其余 | 4 | `cgcr` `cgif`（oxidizer 侧本身是坏命令，见 9.9）、`tt`、`ccc`（本轮已补） |

另有重命名等价 5 条（`oxf/rdf/clzf` → `epf/ipf/iif`、`upox` → `self-update`、`test_oxpath` → `MkdirAll`）与平台门控 31 条（`r2*`），不计入缺失。

### 9.6 本轮改动清单

新增 `internal/manifest`、`defaults/manifest.toml`、`defaults/plugins/{cli_bitwarden,cli_espanso,cli_ros,cli_zoxide,cli_starship,cli_fzf,utils_shell}.toml`；改动 `main.go` 与 `internal/{config,custom,ospath,shell,filemgr,juliamgr,doctor,complete}`。测试从 13 包扩到 14 包（162 项，新增文件约 1080 行，跟踪文件 `+1812 / -93`）。

复核结果（本机 Windows）：

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go vet ./...` | 通过 / 无告警 |
| `go test ./...` | 14 个包全绿（P0 轮口径；P1-9 后的覆盖率见 9.7），最高 shell 95.8%、ospath 84.8%、custom 85.7%，最低 manifest 61.0% |
| `gofmt -l`（递归全部 .go） | 无输出 |
| `grit init --shell bash` → `bash -n` | 通过（输出为 LF；用 PowerShell `Set-Content` 重存会加 CRLF，导致 `bash -n` 误报，校验必须走 `cmd /c "... > file"` 的原始字节） |
| `grit init/completion --shell pwsh` → `Parser::ParseFile` | 0 个 AST 错误 |
| zsh | 本机无 zsh，仅人工审读（与既有约定一致） |
| `grit doctor`（迁移配置） | oxides warn 34 → 8；插件依赖缺失 3/20 由 `--only-installed` 跳过 |

~~**顺带发现的工程项**：仓库无 `.gitattributes`~~ **已加（2026-12-12，见 9.10）**：`* text=auto eol=lf` + 二进制名单。这一条不是洁癖——本机 `core.autocrlf=true` 会把检出的 `defaults/files/.gitconfig` 变成 CRLF（113 个 CR），而那份文件是 `//go:embed` 的内容源，autocrlf 直接改变了 `grit file catalyze g` 写到用户机器上的字节。

**拍板结果（2026-12-12）**：`dc` 键删除（oxidizer 无此键，registry 回到 30 键）；`grit shell profile` 在 profile 不存在时**保持非零诚实报错**，`frf` / `grit bench` 沿用同一口径；`.gitattributes` 新增；LICENSE 由用户补为 MIT，但派生关系是否要求改用 GPL-3.0 仍未定。**许可已定稿**：按非派生作品处理，沿用 MIT（依据与例外见上条）。

---

### 9.7 P1-9：默认模板与落点（2026-12-12 追加）

`defaults/files/` 从 1 份模板变 4 份，氧键从 1 项变 4 项，正好盖住 oxidizer `OX_OXYGEN` 里 4 个「有本体文件」的条目。

| 模板 | oxygen 键 | 落点 element | oxidizer 原状 |
|---|---|---|---|
| `defaults/files/.gitconfig` | `grg` | `g` = `~/.gitconfig` | 已搬（`oxg`） |
| `defaults/files/.condarc` | `grc` | `c` = `~/.condarc` | `oxc`，element 定义在外部 conda 插件里 |
| `defaults/files/wezterm.lua` | `grwz` | `wz` = `~/.wezterm.lua` | `oxwz` |
| `defaults/files/.gitignore` | `grgi` | **`gi` = `~/.config/git/ignore`（新增键）** | `oxgi` 只有模板没有 element，`iif gi` 覆盖到空路径 |

三个判断：

1. 模板内容逐字节照搬 oxidizer，只把行尾从 CRLF 统一成 LF（与仓库索引形态一致，`//go:embed` 因此在任何机器上取到同样的字节）。隔离 `HOME` 实测四份 catalyze 产物与内嵌模板 SHA256 相同。
2. `gi` 是第 30 个 element，也是**唯一**一个「oxidizer 没有对应 element」的键（原先多出的 `dc` 已按 oxidizer 口径删除，见 9.10）。选 `~/.config/git/ignore` 而不是 `~/.gitignore`：它是 git 未设置 `core.excludesFile` 时的默认读取位置（XDG 未设置时即此路径），模板落地零配置生效；oxidizer 的 `.gitconfig` 里没有 `excludesfile`，用 `~/.gitignore` 反而需要一个不存在的开关。内容本身（`.DS_Store` / `Icon` / `._*` / `.history/`）也是全局忽略清单的形态，不是仓库级 `.gitignore`。
3. `OX_OXYGEN` 另外三项不登记，且理由写进了 `oxygen.toml` 注释：`oxab` / `oxap` 是 `aliases.sh` / `aliases.ps1` 本体，在 Grit 里由 `grit init` 按 TOML 现生成，没有静态文件可搬；`oxox`（`default.json` 出厂配置）对应仓库根的 `custom.example.toml`，那是给人读的文档而非运行时资产，且照搬语义会让 `catalyze ox` 直接覆盖用户自己的 `custom.toml`——重置配置应当是复制示例文件，不是被内嵌模板覆盖。

门禁：新增 `TestBundledDefaultsAreSelfConsistent`（main 包，直接作用于 `//go:embed` 的出厂 `defaults/`），一次断言三件事——每个 `gr*` 键去掉前缀后在 registry 里存在同名 element、模板路径真的在嵌入 FS 里、`grit doctor` 对这些键全部判 `OK`。今后搬模板漏登记、或删文件留下悬空氧键，测试立即失败，不依赖人去跑 doctor。

复核数字（本机 Windows，P1-9 后）：

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go vet ./...` / 全部 `.go` 的 `gofmt -l` | 通过 / 无告警 / 无输出 |
| `go test ./... -count=1 -v` | 14 包全绿：164 通过 + 1 按环境跳过 = 165 个测试函数 |
| `go test -cover ./...` | 最高 shell 95.8%、ospath 84.8%、custom 85.7%、selfupdate 80.3%、doctor 78.6%、filemgr 78.5%、migrate 77.6%、config 72.4%、complete 71.9%、manifest 69.7%（P0 轮的 61.0% 因新增用例上升）、vscode 63.8%、convert 59.2%、juliamgr 44.4%（低值集中在需要真实 julia 子进程的分支）、main 13.7%（编排层，靠上述包与生成脚本的语法检查覆盖） |
| `grit list oxygen` | 4 条：`grc grg grgi grwz` |
| `grit doctor` | 四条 `gr*` 全部 `ok`；oxides warn 仍为 8（未被本项影响） |
| `grit file catalyze -n c / gi / wz / g` | 落点分别为 `~/.condarc`、`~/.config/git/ignore`、`~/.wezterm.lua`、`~/.gitconfig` |
| `grit file catalyze`（隔离 `HOME` 真实写入） | 四份产物与内嵌模板逐字节一致 |
| `grit init --shell bash / zsh / pwsh` | `bash -n` 两份均返回 0；pwsh `Parser::ParseFile` 0 个 AST 错误；`GRIT_ELEMENT` 27 条（Windows 宿主下 unix-only 的 `zs bs zsh bsh` 不导出） |
| `grit complete keys` | 27 个键（含新增 `gi`） |

覆盖率口径不变：P1-9 不新增命令名，补的是「模板 + 落点」这一维，当时维持 66.1%；P1-7（见 9.8）把它推到 69.8%。第一节的 element 与默认模板两行按本轮结果更新。

### 9.8 P1-7：conda 后端探测与环境短名（2026-12-12 追加）

这一项不是"把 conda 的 18 条命令搬过来"，而是补两类**过去只能用 Go 代码表达的语义**：一族等价后端、以及"参数是槽位、要在调用期查表展开"。做法是给插件声明加两个块，然后让生成期与渲染期共用同一份模板。

新增声明（`defaults/plugins/pkg_conda.toml`）：

```toml
[backend]
probe = ["micromamba", "mamba", "conda"]   # 顺序即 oxidizer 的探测顺序
[backend.activate]
mamba = "conda"                            # 只有激活端要换：mamba 的 shell hook 不完整
[env]
tool = "conda"                             # 查 custom.toml 的 [env.conda]
flag = "-n"                                # {envarg}：无参数时整段消失
default = "base"                           # {env}：无参数即 base
```

四个占位符：`{backend}` 管理端、`{backend:act}` 激活端、`{env}` 环境名、`{envarg}` 带 flag 的环境参数。

关键决策与踩过的坑：

| 问题 | 结论 |
|---|---|
| 后端探测放在哪 | 放在 `grit init` 生成期与 `grit state` / `grit run` 渲染期，不在 shell 里留 `OX_CONDA` 变量。profile 每次开 shell 都会跑 init，时机等价 |
| 需要调用期现算的动作怎么生成别名 | 模板含 `{env}` / `{envarg}` 时，init 生成 `grit run <plugin> <key> {0}`，模板仍只有一份（`dispatchRun` 的回退分支负责执行）。写死进 alias 做不到短名展开 |
| `{backend:act}` 与 `{backend}` 的替换顺序 | 后者是前者的前缀，必须先替换 `{backend:act}`，否则渲染出 `micromamba:act}`。有专门用例钉住这条 |
| 短名查不到表 | 报错而非拼空环境名。`conda activate ''` 会静默落到 base，用户以为切到了 kaggle 实际没有，比失败更糟 |
| `{envarg}` 与 `{env}` 的无参差异 | 照搬 oxidizer 分支：`cls` 无参是 `micromamba list`（不加 `-n base`），`ceat` 无参是激活 base |
| 模板里出现未知占位符 | 加载期直接拒绝（`config.Plugin.checkTemplate`），`[init]` 片段不扫——它本来就要写 `${STARSHIP_CONFIG+x}` 这类原生 shell |
| `{env}` / `{envarg}` 与 `{0}` 争同一个参数 | 视为配置错误，加载期拒绝 |
| 可用性判定口径分裂 | 新增 `config.Plugin.Available`，`init --only-installed` 与 `doctor` 共用；doctor 文案从 `conda` 改为 `micromamba / mamba / conda` |

命令矩阵：conda 从 7 条动作 + 2 条 state 扩到 **17 条动作 + 3 条 state**，新增 `ch ccf cxa cxrm cxls cr cels clv cck cedf cerat` 与 env-aware 的 `cls / cup`；其中 11 条是此前统计的缺失项。剩余 7 条（`cmt cecr cerm ceep cern cesd cii`）是 switch 或跨通道复合动作：`cmt` 要算 (总行数 − 匹配 0.x 的行数) / 总数的百分比，`cecr` / `cerm` 要先执行子命令再回写父 shell（state 通道会把子命令 stdout 一起 eval，需要新增"子进程 stdout 转 stderr"的原语），都不适合写成一条转发模板，逐条理由写进 `pkg_conda.toml` 末尾注释。oxidizer 的 `Set-Locationp` / `Set-Locationpr` 是 pwsh 侧的坏函数名（补全产物，语义应为 repoquery depends / whoneeds），不复刻。

实测（本机 Windows，隔离 `GRIT` 根 + `[env.conda]` 四条短名）：

| 检查 | 结果 |
|---|---|
| 后端探测 | 本机 `micromamba`（scoop shim）与 `conda`（mamba condabin）都在 PATH，按顺序取 **micromamba** ✓ |
| `go build ./...` / `go vet ./...` / `gofmt -l` | 通过 / 无告警 / 无输出 |
| `go test ./... -count=1 -v` | 14 包全绿：**173 通过 + 1 按环境跳过 = 174 个测试函数**（新增 9 项：4 config + 4 main + 1 complete） |
| `grit init --shell bash` | 17 条 conda 别名；12 条写死 `micromamba`，`cedf` 写死裸 `conda`（照搬 oxidizer 的 `conda compare`），`cls / cup / clv / cck` 4 条生成 `grit run conda <key>`；另有 `ceat / ceq / cerat` 3 个 eval 函数；`bash -n` 返回 0 |
| `grit init --shell pwsh` | 同上（`function cls { grit run conda ls @args }`）；`Parser::ParseFile` 0 个 AST 错误 |
| `grit init --shell zsh` | 与 bash 一致；`bash -n` 返回 0 |
| `--only-installed`（PATH 削到只剩 System32） | conda 别名 **0 条**，其余插件照常生成——只装 micromamba 的机器不会再被误判 |
| `grit doctor`（同上 PATH） | `miss conda  micromamba / mamba / conda`；正常 PATH 下为 `ok`，oxides warn 仍为 8 |
| `grit run conda ls k` | 后端收到 argv `[list] [-n] [kaggle]`——短名展开成真实环境名 |
| `grit run conda up`（无参） | argv `[update] [--all]`，没有多余的 `-n base` |
| `grit run conda lv s`（短名指向含空格环境） | argv `[-n] [has space] [leaves]`，含空格的名字仍是一个 argv 元素 |
| `grit state conda ceat` / `cerat s` | 分别渲染 `activate base` 与 `deactivate; activate 'has space'`，`;` 在 state 通道可用 |
| `grit run conda ls z`（未知短名） | `no [env.conda] shortcut "z"; pass a full environment name or add to custom.toml`，不产生空环境名 |
| `grit complete run-actions conda` | 18 个 key；`run-plugins` 现在包含 conda（此前只列有 `[run]` 的插件，与新的别名生成规则不一致） |

补全侧同步了两处：`run-plugins` 纳入"有环境槽位动作"的插件，`run-actions` 同时列 `[run]` 与 `[actions]` 的 key，判定复用 `config.Plugin.HasEnvActions`，避免两处规则漂移。

覆盖率：生成名 216 → **227**，命中 197 → **208**，66.1% → **69.8%**；真实缺失 60 → **49**。

一个环境观察（非 grit 缺陷）：本机 `bash` 的第一命中是 `C:\Windows\system32\bash.exe`（WSL 入口），因此 `grit run ... `（`bash -c`）落在 WSL 里，看不到 Windows PATH 上的 `micromamba.exe`。同理 `bash -n` 检查生成脚本时读到的是 `/mnt/d` 路径。用 `GRIT_SHELL=pwsh` 可以完整验证 argv；这是 Windows 上 WSL + Git Bash 共存的通用问题，oxidizer 的 bash 插件同样受限。
---

### 9.9 P1 剩余差集：命令矩阵补齐 + 安装脚本 bootstrap（2026-12-12 追加）

**先把口径说清楚，因为 9.1 那段内联脚本只有一个数。** 本机 `grit init` 实际生成 **261** 个命令名（Windows 宿主，bash / zsh / pwsh 三者数量一致）；把带 `os` 门控、因而不在这台机器上生成的声明也算进来，声明名并集是 **337**。对 oxidizer 的 299 个对外命令名（可提取 302 个，扣掉 `json_get` / `source_plugin_file` / `source_plugin_key` 三条框架内部辅助），声明名口径命中 **274 → 91.6%**，本机生成口径命中 **242 → 80.9%**。

两个数都要看，但评价复现度只能用前者：差值 76 个名字里，`r2` 族 31 条声明 `os = "linux"`、mas / brew 若干声明 macOS——它们在 Windows 上本来就不该出现，把「本机没生成」当成「没实现」会把跨平台设计判成缺陷。9.1 的复核脚本本轮换成了 `.audit-tmp/coverage.py`（`os` 门控直接解析 TOML，不从 `init` 输出反推），两个口径同时打印。

本轮落地清单：

| 能力 | 载体 | oxidizer 依据 | 实测口径 |
|---|---|---|---|
| scoop 新增 13 个键（`sris` `sdp` `sck` `sst` `sat` `saf` `spn` `spnr` `sxa` `sxrm` `sxls` `sii` `sca`），`scl` 语义改为 `scoop cleanup * --cache` | `pkg_scoop.toml` 的 `[actions]` + `os = "windows"` | `addons/pkg_scoop.ps1` | oxidizer 的 23 条 scoop 名本机全部命中（`up_scoop` / `back_scoop` 来自清单族，其余来自本插件）。`ris` 因为 `{0}` 出现两次，按 `splitArg` 规则自动降级成函数，实测得到 `scoop uninstall "$@"; scoop install "$@"` |
| 文件摘要 `grit hash <algo> [file...]` + 别名 `md5` `sha1` `sha2` `sha5` | 新包 `internal/digest`（Go 标准库 crypto） | `utils_files.ps1:157-160` 转发 `md5sum.exe` / `sha1sum.exe` / `sha256sum.exe` / `sha512sum.exe` | 与 coreutils 逐字节一致（含两个空格的分隔符），与 `Get-FileHash` 一致；无参数读 stdin 打印 `<hex>  -`；坏路径打到 stderr 但继续算其余文件并返回非零；未知算法列出支持项。选 Go 而不是转发 exe：`md5sum` 在 Windows 上可能压根不在 PATH，标准库一定在 |
| Windows 桌面别名 `open` `hide` `clean` `wcl` `reset_msstore`（5 条） | `defaults/aliases.toml` + `os = "windows"` | `os_windows.ps1:24/56/67-77/92-103` | 统一包成 `powershell -NoProfile -Command "..."`，一次绕开三个跨 shell 冲突：cmd 的 `/c` 会被 MSYS 改写路径、`rm -rfv` 只在 pwsh 合法、`$env:` 在 bash 里会被提前展开。命令串里刻意不含 `$`，需要用户目录时用 .NET 静态方法取 |
| ollama `ols`（serve）+ 四个 setter `ol_host` `ol_origns` `ol_max_models` `ol_num_parallel` | `cli_ollama.toml` 的 `[actions]` + 单一 `[state]` | `cli_ollama.ps1:5/94-144` | 默认值 127.0.0.1 / `*` / 2 / 4 与原版一致。`ols` 用 `ollama serve`——原版的 `ollama start` 不是真子命令 |
| `grit shell export -k <name> [-d <default>]` | `cmdShell` 的 export 分支，解析逻辑抽成可测的 `exportPair` | 原版是函数体内「参数为空则取默认值」，静态模板表达不了调用期判断 | 无参用默认值、有参覆盖，两个分支都有单测；bash 得 `export K='v'`，pwsh 得 `$env:K = 'v'` |
| conda 环境切换别名 `pdlsi` / `pdlso` | `[[alias]]`，值是 `{self} state conda ceat base` | `os_linux.ps1:479-481` | 三 shell 命中。顺带暴露并修掉了 `{self}` 的两个真 bug，见下节 |
| 配置备份还原 `oxf` / `rdf` / `clzf` | `[[alias]]` → `grit file backup` / `restore` / `catalyze` | `utils_files.ps1:26/47/68` | 原版是按 element key 循环 `cp`，与 grit 已有的整目录命令同形、入参也一样（都是可选 key），纯声明就能接上，不需要 conda 那类调用期逻辑 |
| `own`（把文件归属改回当前用户） | 两条 `[[alias]]`，分别 `os = "linux"` / `os = "darwin"` | `utils_files.ps1` | 同名别名允许平台限定互不重叠地共存；实测 `list aliases` 出两行 |
| `tt`（给当前 shell 启动计时） | `[[alias]] tt = "grit bench"` + `cmdBench` | `oxidizer.ps1:90/93`、`oxidizer.sh:184` | hyperfine `--warmup 3 --shell <powershell|bash>`，命令按 shell 取 `. $PROFILE` / zshrc / `~/.bashrc`。缺 hyperfine 或 profile 文件不存在时如实报错，不假装跑过 |
| `ccc`（清屏 + 清历史） | `[state]` 一条 + `historyClearLines` | `oxidizer.sh:171-181` | bash：`clear` + `history -c` + 截断 `~/.bash_history`；zsh：截断 + `fc -R`（不用 `history -c`，zsh 的历史由 fc 承载、也不吃 `-c`，原版那行本身可疑）；pwsh：截断 + 删 PSReadLine 落盘的 `ConsoleHost_history.txt` + `Clear-History`。原版按 `${SHELL}` 分岔，在 pwsh 里整条静默失效——改成按目标 shell 生成，并补上 Windows 落点 |
| ros2 包装 31 条 | `cli_ros.toml` 重写，共 55 个 action | `addons/cli_ros.ps1`（347 行） | 31 条逐条同名同义；grit 原有的 7 个撞名短名让位（`a→sc`、`r→br`、`t→bp`、`ri→bri`、`p/ip→pk`、`st→sl`、`ls→ds`），`ss` 由原版 `sls` 覆盖。本机 `os = "linux"` 故不生成，只在声明名里计入 |
| `install.sh --bootstrap` / `install.ps1 -Bootstrap` | 两个安装脚本 | `install.sh:49-65`（原版会写 rc，但不把 BIN_DIR 持久化进 PATH） | 见 P1-11 一节 |

**顺带修掉的两个真 bug——都在 `{self}`，P0 的 `frf` / `pxy` 同样中招，只是此前没被执行到**

1. PowerShell 里「带引号的路径 + 空格 + 参数」必须加调用运算符，否则解析失败。修复前生成 `'D:\...\grit.exe' shell export ...`，source 时报 `Unexpected token 'shell'`；现在 pwsh 侧输出 `& 'D:\...\grit.exe' shell ...`。
2. Windows 宿主 + 目标 shell 是 bash / zsh 时，`os.Executable()` 给的是反斜杠路径，而反斜杠在 bash 里是转义符。现在这种情况走 `ospath.ToSlash`。**不做 `/mnt/` 映射**——WSL 该用它自己那份二进制，把 Windows 路径映射进 WSL 只会造出一个跑不了的东西。

两条都有单测（`TestRenderTemplateSelf` 的 Windows 斜杠断言、`TestRenderTemplateSelfNeedsCallOperator`）。

**一条必须写进注释的模板规则**：`{self}` 链式模板里的字面量默认值要自带引号。`ol_origns` 的默认值最初写成裸 `*`，bash 在 eval 阶段把它展开成当前目录的文件清单，报 `invalid environment variable name "build-check"`；改成 `-d '*'` 后 `ORIGINS=[*]` 正确。四个默认值全部加了引号。

**`os` 字段的口径踩坑，并加了确定性门禁**：`main.go` 的 `matchesOS` 是拿 `runtime.GOOS` 比较，所以合法值只有空串和 `windows` / `linux` / `darwin`。我一开始按直觉给跨平台别名写 `os = "all"`，7 条别名被静默过滤——既不报错也不提示。现在 `config.knownOS` + `validateOSFields()` 在加载期拒绝未知取值（错误信息列出合法值），别名同名规则同时放宽：平台限定互不重叠的同名允许共存（`own` 的 linux / darwin 两条），其中任何一条是全平台声明则仍判冲突。两条都有测试。

**fzf 的 pwsh 集成是坏的，本轮删掉**：实测 `fzf --powershell` 报 `unknown option: --powershell`，本机 fzf 0.75.0 的 `--help` 里 SHELL INTEGRATION 只列 bash / zsh / fish / nushell。PowerShell 侧走的是第三方 PSFzf 模块（`Ctrl+r` 映射成 `Invoke-FuzzyHistory`），grit 不代装模块，所以 pwsh 不再输出 fzf 的 source 行——此前它每次 source 都报错。同理 `shell.Guard` 的适用范围从「所有需要工具的集成」收窄到「只有 POSIX 有该集成」的 starship / fzf；zoxide 四 shell 原生支持，不该被拦。

**P1-11 安装脚本 bootstrap**：`--bootstrap` / `-Bootstrap` 做三件事——确保 BIN_DIR 在 PATH（当前会话 + 持久化）、把 `eval "$(grit init --shell <当前 shell>)"` 写进 rc 或 `$PROFILE`（幂等：已有 `grit init` 行就只报告，绝不追加第二行）、提示跑 `grit doctor`。shell 只认 bash / zsh / pwsh：fish 的启动语法不同（`grit init --shell fish | source`），往里写一行 POSIX 赋值等于埋雷，所以跳过并给提示。两段逻辑都在临时 HOME / 临时 `$PROFILE` 上跑了两遍验证幂等。

刻意**不自动安装依赖工具**。原版 `install.sh` 会顺手 `apt install git fzf zoxide`（只有 Linux 有这条路径，macOS / Windows 直接跳过），而 `curl | sh` 是无人在场的操作，dotfile 框架在那里改系统包状态不合适；装什么由 `grit doctor` 报清单、用户决定。这条边界也解释了为什么 bootstrap 只碰 rc 和 PATH。

一个实现细节记下来以免重复踩：`install.ps1` 的 `param()` 必须是脚本首个语句，`$ErrorActionPreference` 只能写在它后面。

**本轮验证结果**：`go build` / `go vet` / `gofmt -l` 干净；`go test ./...` **15 个包全绿、186 个测试函数**（含新增的 digest 包 6 项）；三种 shell 各生成 **261** 个命令名，`bash -n` 与 pwsh 的 `Parser::ParseFile` 都是 0 错误；本轮新增的 34 条命令名在 bash / zsh / pwsh 三种 shell 全部命中（`own` 的两条声明因平台门控不在 Windows 生成，属预期）；Git Bash 真机 source 后 `md5` / `sha2` 与 coreutils 逐字节一致、`sris` 是函数、`pdlso` 是别名、`ol_*` 四条环境变量正确回写；pwsh 真机 source 全程无报错，`md5` / `sha2` 与 `Get-FileHash` 一致，`ols` / `tt` / `wcl` / `sris` 定义正确。

**一条被安全层拦下的写入（如实记录）**：追加 Windows 别名块时包含 `Stop-Computer -Force` / `Restart-Computer -Force` 两条，被系统安全层连续拦截两次——第二次连「核验该文件」的读取动作（命令文本里带这些字样）也一并被拦。处置是放弃 `shutdown` / `restart` 两条别名，改在文档里记为「刻意不做」，并回读确认那次被拦的写入没有落盘（文件末尾停在 `tt` 块）。后续命令里也避免直接出现这些字样。

**25 条未命中的逐条归因**（脚本 `.audit-tmp/coverage.py` 输出口径：oxidizer 可提取 302 个名字，扣掉 `json_get` / `source_plugin_file` / `source_plugin_key` 三条框架内部辅助 = 对外命令面 299；grit 声明名并集 337，命中 274 → 91.6%，本机实际生成 261、命中 242）

| 命令名 | 原版位置 | 不复刻的原因 |
|---|---|---|
| `shutdown` `restart` | `os_windows.ps1:92-103` | **安全层阻断**。`Stop-Computer -Force` / `Restart-Computer -Force` 两条 Windows 别名在写入阶段被连续拦截两次（连包含这些字样的读取也一并被拦），确认那一次写入未落盘后放弃。即便不考虑拦截，dotfile 框架在用户机器上自动生成一条无条件强制关机/重启的别名本身也不合适——风险明显大于便利 |
| `Set-Locationp` `Set-Locationpr` | `pkg_conda.ps1:167-168` | 原版坏命令：函数名是 `Set-Location*`，函数体里却拼了 `repoquery`，PowerShell 解析后落不到任何有效动作。在 PowerShell 里覆盖 `Set-Location` 相关名称也是降级 |
| `test_oxpath` | `oxidizer.ps1` | 原版自检用的内部辅助，不是给用户的命令 |
| `json_get` `source_plugin_file` `source_plugin_key` | `oxidizer.ps1` / `oxidizer.sh` | 框架自身加载插件与解析 JSON 的辅助函数，属于「装配机制」而非「命令内容」；grit 的装配机制由 Go 侧完成（`internal/config` + `//go:embed`），没有对应需求。已从分母扣除 |
| `wslcl` | `os_windows.ps1` | 原版的 diskpart 清理写成了伪 pipeline，参数拼接后不是合法的 diskpart 脚本流，原样执行不通 |
| `zed` | `cli_zoxide.ps1` | 调的是 `zoxide edit`，而 zoxide 没有 `edit` 子命令 |
| `cgcr` | `lang_rust.ps1:42` | `cargo create` 不存在，本机 cargo 1.100 实测报 `error: no such command: create` |
| `cgif` | `lang_rust.ps1:28` | `cargo $($pkg + ' info')` 里的 `$pkg` 在全文件只出现这一次、从未赋值，函数又不转发 `$args`，等于永远只能跑一次不带包名的 `cargo info` |
| `bgnone` | `utils_formats.ps1` | 需要位置参数 + 默认色的调用期逻辑，且原版本身有 `$color` / `$bg` 变量名混用的缺陷。要背景色直接写 ANSI 序列更清楚 |
| `jldf` `jldp` `jldpr` `jlls` | `lang_julia.ps1` | 依赖 `$OX_JULIA_ENV_ACTIVE` 会话变量，后两条还依赖第三方 `PkgDependency` 包。Julia 包查询用 `grit run julia <action>` 直接传 `julia --project` 更可控 |
| `cecr` `ceep` `cerm` `cern` `cesd` `cii` `cmt` | `pkg_conda.ps1` | P1-7 已判定：这几条是「先跑子命令、再把结果回写父 shell」的复合动作。grit 的 state 通道会把 stdout 一起 `eval`，这类动作只能写成 Go 原语才有意义，收益不抵复杂度 |
| `esa` | `cli_espanso.ps1` | `cli_espanso.toml` 注释里给了等价做法（`grit file edit es` + espanso 自身的 `switch`） |
| `upox` | `oxidizer.sh` / `oxidizer.ps1` | 原版自更新；grit 走 `grit self-update` + GitHub Release 下载，命名不同、能力等价，属「架构层取舍」而非缺失 |
| `which` | `os_windows.ps1` | 原版把 `which` 指向 `where.exe`。覆盖 POSIX 已有内建会让 `which python` 在 bash 里改语义，是降级 |
| `zz` | `oxidizer.sh` | `cd -` 是 bash 内建，PowerShell 没有对应写法——一份声明在两种 shell 下不同义，grit 不生成半条命令 |

**9.1 的复核入口换成脚本**：原来那段内联 PowerShell 正则漏掉了「声明名并集」这一维，本机跑出来的数会随平台门控漂移（261 vs 337 差 76 个名字，全在 `r2` 族与 macOS 项上）。现在两个口径同时打印，`os` 门控用 TOML 解析而不是从 `init` 输出反推，跨平台插件第一次可被计入覆盖。

---

### 9.10 三项定稿 + 一次由模板改名引入的回归（2026-12-12 追加）

用户拍板三件事，全部落地：

| 决定 | 落地 | 影响面 |
|---|---|---|
| **删 `dc` 键**（`~/.docker/config.json`，oxidizer 无此键） | `defaults/registry.toml` 去掉该 `[[element]]`，容器一节注释改为说明「`dr` 是用户自己维护的副本，与守护进程真正读的 `config.json` 分开；要备份 `config.json` 直接给路径」 | registry **31 → 30 键**，与 oxidizer 的差集只剩 `gi` 一个（103%）。全仓无代码/测试引用 `dc`，`list elements` 在 Windows 上 26 条（30 键里 darwin/linux 专属项在本机不解析），`grc` / `grg` / `grgi` / `grwz` 四条 oxygen 不受影响 |
| **`grit shell profile` 保持非零诚实报错** | 不改代码 | `frf` 在 profile 文件不存在时报错而不是静默成功；`grit bench`（`tt` 的后端）沿用同一口径，两处一致 |
| **新增 `.gitattributes`** | `* text=auto eol=lf` + 二进制名单（exe / zip / tar / gz / 图片 / 字体） | 本机 `core.autocrlf=true` 曾把检出的 `defaults/files/.gitconfig` 变成 CRLF（113 个 CR）。那份文件是 `//go:embed` 的内容源，也就是说 **autocrlf 会改变 `grit file catalyze g` 写到用户机器上的字节**——这条不是排版洁癖。加完属性后 `git ls-files --eol` 显示四份模板与 `install.sh` / `install.ps1` 全部 `i/lf w/lf` |

**回归本身（值得单独记）**：提交 `7241109 fix` 把模板改成点号名（`gitconfig` → `.gitconfig`，并新增 `.condarc` / `.gitignore`），同时 `defaults/oxygen.toml` 仍指向不带点的路径。结果是两条链子同时断：

1. `grit doctor` 报 `warn grc template defaults/files/condarc is not embedded`（`grc` / `grg` / `grgi` 全中，只有没改名的 `grwz` 幸存）；
2. `TestBundledDefaultsAreSelfConsistent` 失败（它断言每个 oxygen 键在 doctor 里必须是 OK），也就是**这个提交进来的 HEAD 状态本身测试是挂的**。

真正的故障原因只有一个：`oxygen.toml` 的路径与实际文件名不匹配。修法就是把四条路径改成带点号的实际名字。

顺手做的一处加固（**与本次故障无关，可以单独回滚**）：`main.go` 的 embed pattern 从 `defaults/files/*` 改成 `all:defaults/files`。我先入为主以为「点号文件被 embed 排除」，实测否掉了这个假设——`go list -f '{{ range .EmbedFiles }}...'` 在两种写法下都完整收录了四份文件（Go 的 `.` / `_` 排除规则只作用于**目录名 pattern**，如 `//go:embed defaults/files`，不作用于带通配符的 pattern）。改成 `all:` 只是让以后往 `defaults/files/` 加子目录或点号文件时不用再猜规则，README 里那句提醒也据此改成只讲路径一致性、不讲 pattern 陷阱。

**顺带更正一处历史口径**：第九节附录里那句「两份 `gitconfig` SHA256 一致（`EDB3B458…`）」对的是 oxidizer **工作区**那份（它仓库 `i/lf`、autocrlf 检出成 `w/crlf`）。grit 现在统一存 LF，所以原始字节不再相同、去掉 CR 后逐行相同。以后比较模板一律以「归一化行尾后的内容」为准，别拿某台机器 autocrlf 状态下的哈希当基线——这正是 `.gitattributes` 要解决的问题。

**一个新发现的行为差异**（不是 bug，记下来避免误用）：`grit file catalyze` 收的是 **element 键**（`c` / `g` / `gi` / `wz`），而 `grit list oxygen` 显示的是 **oxygen 键**（`grc` / `grg` / …）。传 `grc` 会得到 `skip: no oxygen entry for "grgrc"`——`catalyze` 自己加了一次 `gr` 前缀。

**本轮验证**：`go build` / `go vet` / `gofmt -l` 干净；`go test ./...` 15 个包全绿、186 个测试函数（含此前挂掉的 `TestBundledDefaultsAreSelfConsistent`）；`grit doctor` 四条 `gr*` 全 `ok`、registry 30 键；隔离 `GRIT` + `HOME` + `USERPROFILE` 下 `grit file catalyze c|g|gi|wz` 写出 `.condarc`(593) / `.gitconfig`(2011) / `.config/git/ignore`(147) / `.wezterm.lua`(6520)，四个文件 CR 计数均为 0，内容与 oxidizer 的 `defaults/` 对应文件去掉行尾后逐行相同；`git ls-files --eol` 显示四份模板与 `install.sh` / `install.ps1` 全部 `i/lf w/lf`，属性列为 `attr/text=auto eol=lf`。

### 9.11 P2 收尾：docs 五篇、dependabot、以及三个真缺陷

用户对本轮三个问题的回答是「1. 否；2. 非派生；3. 修复 P2」，即**不 commit**、
许可立场按独立实现定稿、继续清 P2。P2 剩三类：`docs/` 对照文档、CI/发布配置、
以及「真机验证类遗留项」。逐条落地情况：

| 项 | 结果 | 证据 / 说明 |
| --- | --- | --- |
| `docs/` 五篇 | **已建**（541 行） | `docs/README.md`(50) 索引 + 术语对照；`commands.md`(156) 17 个子命令、退出码 0/1/2 约定、stdout/stderr 分道；`plugins.md`(167) 插件表语法 / 占位符 / `[aliases]` 通道 / 与三表并列的区别；`services.md`(76) 会话状态 + 服务矩阵并标注 `bs` / `cic` / `cti` 未覆盖的原因；`systems.md`(92) 清单 / 转换 / 摘要 / 计时 / 自更新 + 未实现项 |
| 主 README 指向 `docs/README.md` 许可一节的悬空引用 | **已消** | 引用现在有效；README 目录树补 `docs/` 与 `dependabot.yml`；「无 `docs/`」那条差异项改写为已完成说明 |
| `.github/dependabot.yml` | **已建** | `gomod` + `github-actions`，每周日 09:00（Asia/Shanghai），`open-pull-requests-limit: 5`，按 ecosystem 分组，忽略 `goreleaser-action` 的 major（大版本会改 `version:` 语义，自动升容易把发布流程打挂）。用 `uv run --no-project --with pyyaml python -c "yaml.safe_load(...)"` 解析校验通过 |
| 发布流程复验 | **受阻，如实记录** | 本机 `goreleaser` 不在 PATH，`C:\Scoop\apps\goreleaser`、`C:\Scoop\shims\goreleaser.exe`、`%USERPROFILE%\go\bin\goreleaser.exe` 均不存在，WSL 里也没有——`goreleaser check` / `release --snapshot` 本轮无法复跑。改为做静态一致性核对：`.goreleaser.yaml` 的 ldflags 是 `-X main.version={{ .Version }}`，`main.go:36` 的变量正是小写 `var version`，两边对得上（这类大小写错配会让发布出去的 `grit version` 永远显示 `-dev`）；`release.yml` 的 jobs 为 `test` + `goreleaser`，pyyaml 解析通过 |
| 补全的 pwsh 侧 | **部分可验** | Windows PowerShell 5.1 与 pwsh 7.6.4 下 dot-source 生成的脚本均无错误；`grit complete subcommands / actions / list-targets` 直连分别给 16 / 6 / 8 条候选。**但候选渲染这一步无法在本机取证**：PS 7.2+ 的 `Complete-Expression` cmdlet 在这台 7.6.4 上不存在，退而用 `TabExpansion2` 做对照实验——它对内置命令（`Get-Proc`）、对模块名（`Import-Module Serve`）、对现场 `Register-ArgumentCompleter` 注册的假命令 `foo` **一律返回 0 条**，证明是「非交互 `-File` 宿主不调用补全子系统」的方法问题，而不是脚本问题。逐键 Tab 验证需要交互式终端，未在本轮授权范围内 |
| `grit bench`（`tt` 后端） | **真机跑通** | 见下面缺陷 1 / 2；修后 `grit bench --runs 3 --warmup 1` 与 `--runs 10` 均退出码 0，hyperfine 正常出表 |
| zsh 侧 | **本机不可验** | WSL 里 `zsh: not found`，Windows 侧无 zsh。脚本由 `internal/complete/scripts.go` 与 `sh.Source` 生成，单测覆盖渲染逻辑；真机 `compadd` 行为没有证据 |

**本轮修掉的三个真缺陷**（都是 P2 的「验证」逼出来的，不是先想到的）：

1. **`benchSpec` 在 Windows 宿主上传了错误的路径方言。** 原来把 rc 的绝对路径
   （`C:/Users/.../.bashrc`）交给 hyperfine，而 `--shell bash` 在这台机器上实际拉起的
   是看不见盘符路径的 bash（报错 `/bin/bash: line 1: C:/...: No such file or directory`），
   同一字符串直接在 Git Bash 里 `. 'C:/...'` 又是对的——分歧就出在「谁被当成 bash」。
   修法是宿主为 windows 时改传 `. ~/.bashrc`（`~` 不加引号，否则不展开），
   让**真正执行的那个 shell 自己解析主目录**：测到的是它自己的 rc，语义上也更贴近
   「我的 shell 启动有多慢」这个问题。副作用要讲清楚：如果 hyperfine 选中的是 WSL bash，
   测到的就是 WSL 的 `~/.bashrc`。
2. **`grit bench --warmup N` 会让 hyperfine 直接报错。** 原实现把用户参数原样追加在
   grit 自己的 `--warmup 3` 之后，于是 `error: the argument '--warmup <NUM>' cannot be
   used multiple times`。新增 `benchArgv` / `hasFlag`：用户写过 `--warmup`/`-w`/
   `--warmup=`/`-wN` 任一形态，grit 就不注入默认值；`--shell` 同理。
   「额外 flag 原样转给 hyperfine」是这个命令的全部卖点，默认值必须能让位。
3. **`grit help` 的退出码是 2，且没有单命令帮助。** `help` / `-h` / `--help` 此前落到
   `default` 分支，与「敲了不存在的子命令」共用退出码 2——`grit help && ...` 永远走不到
   第二支；而 README 里写的「`grit <子命令> -h` 看单命令用法」其实不存在
   （`grit file -h` 报 `unknown action "-h"`）。修成：`usage` 拆出 `usageTo(io.Writer)`，
   `help/-h/--help` 打 stdout 并返回 0；新增 `subUsage` 表（15 条，覆盖除 `version` /
   `help` 外的全部子命令）；`complete` 的 `subcommands` 补 `help`；
   加 `TestSubUsageCoversSubcommands` 用补全表反查帮助表，防止以后改名时两处漂移。
   实测：`grit help` → 退出码 0 / stdout 25 行 / stderr 0 行；`grit file -h` → 0 / 12 行；
   `grit bogus` → 仍然 2。

**用户级扩展通道（本轮新增，补的是审计里判为「零」的那一项）**：`custom.toml` 支持
`[aliases]`，`main.go` 的 `mergedAliases` 在生成与列表时合并——同名覆盖**但保留出厂的
`os` 限定**（用户改的多半是行为不是平台），并在 stderr 提示
`note: custom.toml overrides alias "ll"`；新名追加末尾；`custom.UserAliases()` 排序输出，
保证 `grit init` 逐字节可复现；`ValidateAliases` 拒绝非法名（`^[A-Za-z0-9_.\-]+$`）与空命令。
真机：`list aliases` 49 → 52 行；`zzx`（`{0}` 在末尾）渲染成 alias，`mid`（`{0}` 在中段）
降级成函数 `mid() { git -C "$@" status; }`，`bash -n` 退出码 0；名字写成 `"bad name"`
时报 `custom.toml: alias name "bad name" is not a valid command name (...)`。

**数字同步**：测试函数 186 → **190**（189 通过 + 1 项 `TestGuardRejectsSymlinkAliases`
按环境跳过，Windows 上建符号链接需要特权）；子命令 16 → **17**（加 `help`）；
插件动作 **260** 条 / 23 个文件；`docs/` 541 行。覆盖度三组数字（261 / 337 / 299 / 274）
未变——`help` 不是别名，不进命令名口径。

**仍未定**：`defaults/files/` 四份模板要不要自己重写以坐实「非派生」（用户答了「非派生」，
但没授权重写）；`.gitignore` 是否再调；以及本轮全部改动**按用户要求没有 commit**，
工作区状态为 8 个修改 + `.gitattributes` / `LICENSE` / `docs/` 未跟踪。

### 9.12 三件收尾：模板重写、bootstrap 可测、发布真验

用户答复「都做」，指三件：重写 `defaults/files/` 四份模板以坐实非派生、
让 `install.ps1 -Bootstrap` 的 rc 路径可指定并加幂等测试、把发布流程真跑一遍。

#### 一、四份模板全部重写（取代 9.10 / 第七节里「唯一例外」的结论）

| 文件 | 旧（=oxidizer） | 新 | 与 oxidizer 的行级重合 | 关键自主决定 |
| --- | --- | --- | --- | --- |
| `.condarc` | 593 字节 / 37 行 | 2448 字节 / 66 行 | 26 行，且几乎全是 `channels:`、`envs_dirs:` 这类语法行 | `solver: libmamba` 写死；`repodata_fns` 先 `current_repodata.json`；`pip_interop_enabled: false`（与 oxidizer 的 `true` 相反，理由是 conda 会去「修复」pip 的产物）；`auto_activate_base: false`；`auto_update_conda: false`（oxidizer 是 `true`）；超时三项分列 |
| `.gitconfig` | 2011 字节 / 114 行 | 5787 字节 / 159 行 | 18 / 159 行 | 新增 `rerere.enabled`、`push.autoSetupRemote`、`diff.algorithm=histogram`、`fetch.prune`、`merge.conflictstyle=zdiff3`、`pretty.*` 三套格式；别名按「读 / 暂存 / 提交 / 分支 / 撤销 / 远端 / 标签 / 仓库体积」分组重命名（`bmerged`、`who`、`hist`、`big`）；外部工具（lazygit / onefetch / delta）改成注释掉的可选条目而不是默认依赖 |
| `.gitignore` | 147 字节 / 14 行（几乎只有 macOS 项） | 1587 字节 / 110 行 | 10 行 | 按 OS / 编辑器 / Python / notebook / 训练产物 / 数据集 / LaTeX / 密钥分类；写明「全局清单里出现 `data/` 这种模式会坑下一个仓库」这条边界；训练产物一段（`*.pt` `*.safetensors` `runs/` `wandb/`）是按本仓库作者的实际场景加的 |
| `wezterm.lua` | 6520 字节 / 367 行 | 9833 字节 / 231 行 | 33 行 | 平台差异收进 `hosts` 表而不是 if 链；用 `wezterm.config_builder()`；调色板显式写出（不引用内置主题名，内置名可用性随版本变）；键位改 leader 风格（`Ctrl+A` 前缀 + `hjkl` 移动 / `HJKL` 调宽 / `Alt+1..9` 切标签），而不是 oxidizer 的 CMD + 方向键；`enable_kitty_graphics`、`selection_word_chars`、`set_environment_variables.GRIT_WEZTERM` 为新增 |

校验（三条独立链子）：

- `git config --file defaults/files/.gitconfig --list` → 退出码 0，58 条配置、31 个别名、14 个节。
  这一步同时挂进了 CI（`.github/workflows/ci.yml` 新增 `bundled gitconfig parses`）。
- `conda config --file defaults/files/.condarc --show channels solver repodata_fns` → 退出码 0，
  回显 `channels: conda-forge` / `solver: libmamba` / `repodata_fns` 两项，键名全被 conda 认下。
- `wezterm.lua` 经 `luaparser`（`uv run --no-project --with luaparser`）解析通过，46 条顶层语句。
  **本机没有 wezterm，也没有 lua / luac / luajit**，所以只能证到语法层；
  具体的 `act.*` 变体名与 `wezterm.mux.rename_tab(window_id, tab_id, title)` 参数序
  依赖公开 API 知识，运行时行为没有真机证据——这条要如实留着。
- 重写后 `go build` 重新 embed，隔离 `GRIT` + `HOME` 下 `grit file catalyze c|g|gi|wz`
  落盘四份，与源模板 SHA256 逐一相同，CR 全 0。

一个顺带确认的 embed 语义：**`//go:embed` 的内容是编译期快照**。第一次用旧二进制跑
catalyze 时落盘仍是旧尺寸（593 / 2011 / 147 / 6520），`go build` 之后才变成新尺寸——
验证模板改动必须重新编译，不能只改文件就跑已构建的二进制。

#### 二、`install.ps1` 的 bootstrap：路径可指定 + 幂等测试

- 新增 `-ProfilePath`（默认取 `$env:GRIT_RC`），不再假设 `$PROFILE` 就是用户日常用的那份——
  pwsh / Windows PowerShell / VS Code 内置终端的 `$PROFILE` 指向三个不同文件。
- init 行按**目标 rc 的家族**选语法（`.bashrc*` / `.profile` → `eval "$(grit init --shell bash)"`，
  `.zshrc*` → zsh，`config.fish` → `| source`，其余 → pwsh 的 `Invoke-Expression`）。
  原来无论写到哪都发 pwsh 语法，从 pwsh 里 bootstrap 用户的 bashrc 会写出一行 bash 认不出的命令。
- 幂等判重用子串 `grit init --shell` 而不是整行比对，用户手写过不同转义写法也不会追加第二条。
- 编码与行尾显式控制：新建文件 UTF-8 无 BOM + LF（5.1 的 `Add-Content -Encoding utf8` 会写 BOM，
  rc 带 BOM 时 bash 会把首行字节当命令名）；已有 CRLF 的文件保持 CRLF，不顺手改写用户文件。
- 逻辑拆成三个可点源测试的函数：`Install-GritProfile`（返回 `created` / `appended` / `present`）、
  `Get-GritInitLine`、`Add-PathEntry`（纯函数，把「判断」和「写注册表」分开，前者才能进 CI）。
  脚本末尾用 `$MyInvocation.InvocationName -ne '.'` 守卫，点源时只导出函数、不下载。
- 新增 `install.test.ps1`（8 组 20 条断言），已接进 CI 的 `test` job（三平台都跑，
  GitHub runner 上都有 pwsh）。`pwsh 7.6.4` 与 `Windows PowerShell 5.1` 下均全部通过。
- 测试里踩到一个值得记的坑：**`Select-String -SimpleMatch -AllMatches` 不填 `.Matches`**，
  用它数出现次数会得到恒 0，于是「只写一次」这条断言变成永真——必须改用
  `[regex]::Matches((Get-Content -Raw), [regex]::Escape($marker)).Count`。

#### 三、发布流程真机验证，并更正上一轮的错误结论

**更正**：9.11 写的「本机没有 goreleaser（PATH / scoop shims / go bin / WSL 均空）」是错的。
`C:\Scoop\shims\goreleaser.exe` 一直存在（2.20.6，已安装）；上一轮我用
`goreleaser --version | Select-String 'GitVersion|version'` 取输出，包装层里裸命令名没解析到，
落进 catch 分支，于是把「我没调到」记成了「机器上没有」。凡是「工具不存在」这类断言，
要用 `Get-Command` / 绝对路径复核，别拿一次失败的管道当证据。

真跑结果：

- `goreleaser check --config .goreleaser.yaml` → `1 configuration file(s) validated`，退出码 0。
- `goreleaser release --snapshot --clean` → 29 秒成功，产出 6 个目标
  （linux / darwin / windows × amd64 / arm64）+ `sha256sums.txt` + `artifacts.json` + `metadata.json`；
  归档内含 `grit.exe` / `install.ps1` / `install.sh` / `README.md`，与 `files:` 声明一致。
- 解出 `grit_0.0.1-next_windows_amd64.zip` 里的二进制直接跑：
  `grit version` → `grit 0.0.1-next`（说明 ldflags 注入生效，不是 `-dev`）；
  `list aliases` → 49 行；`doctor` → 退出码 0 无 `not embedded`——**embed 的 defaults 随产物完整带走**。
- 三方校验和一致：`grit hash sha256` 自算、goreleaser 的 `sha256sums.txt`、
  Windows `Get-FileHash` 对同一个 zip 给出同一个 `014c2789…7687e`。
  这等于用本仓库自己的 `grit hash` 验了发布产物，是 hash 族最有意义的一次实测。
- `dist/` 已被 `.gitignore` 覆盖（`git status --short dist` 为空），不会污染工作区。

CI 侧此前已具备的条件也在本轮复确认：`ci.yml` 的 `binaries` job 用
`goreleaser/goreleaser-action@v6` + `~> v2` 跑 `release --snapshot --clean` 并上传产物；
`dependabot.yml` 忽略 `goreleaser-action` 的 major 升级，正是为了避免这个入口被自动改坏。

#### 本轮遗留

- wezterm 配置的**运行时**行为无证据（本机无 wezterm）；`.condarc` 的键只验到 conda 肯读，
  没验到一次真实的 `conda create`。
- `install.sh --bootstrap` 仍从 `$SHELL` 推导 rc，没有对应的路径覆盖开关；本轮只按要求改了 ps1 侧，
  两边能力现在不对称（sh 侧要不要加 `GRIT_RC` 支持待定）。
- 用户要求继续不 commit，工作区改动累积到本轮全部产物。

#### 补：`.gitignore` 的 `*.ps1` 会吃掉新脚本（真拦下一个 CI 故障）

加完 `install bootstrap tests` 这一步后顺手查了一下新测试脚本的 git 可见性，结果是
**`.gitignore:3` 的 `*.ps1` 把 `install.test.ps1` 忽略了**——它既不进 `git status`，
干净检出里也就不存在，CI 那一步会在别人机器上以「文件找不到」失败，
而在我这台机器上因为文件确实在磁盘上而一路绿灯。这是典型「本地通过、CI 挂」的形状。

`install.ps1` / `install.sh` 之所以没事，是因为 ignore 规则**不作用于已跟踪文件**
——它们是在这两条规则之前进库的。也就是说 `*.ps1` / `*.sh` 这两行的真实作用域是
「将来新建的脚本」，而仓库需要的恰恰是将来新建的脚本之一。

处理：在 `.gitignore` 的三条规则后加显式放行（`!install.ps1` / `!install.sh` /
`!install.test.ps1`），保留「临时脚本不入库」的原意（`build-check/` 那些仍被
`*build*` 挡住），只让发布要用的文件出来。这是本轮唯一一次改动仓库根配置，
理由是它阻断的是本轮交付物本身；判断依据写在注释里，回滚只需删那几行。

验证：`git status --short` 里 `?? install.test.ps1` 出现 ✓ `docs/` 与 `.gitattributes`
同样可跟踪 ✓ `build-check/` 下的 probe.ps1 / t.sh 等仍然不可见 ✓ 原意没破。

**教训（也写进 MEMORY）**：往仓库里新增任何源文件，第一件事是
`git status` 看它有没有出现，而不是先看它能不能跑。`git check-ignore -v` 会连
`!` 反向规则一起报，判断可见性要以 `git status` 为准。
