-- grit 的 wezterm 起点配置。由 `grit file catalyze wz` 生成，已存在时先备份再覆盖。
--
-- 结构上没有一件事是「按平台写 if 链」：所有随平台变化的东西（默认 shell、
-- launch menu、字体回退）都收进 hosts 表，加一个平台就是加一行。
-- 键位走 leader 风格（类似 tmux），因为终端里 Ctrl/Alt 的组合早就被 shell
-- 和输入法占满，而 Cmd 在 Windows 上不存在。

local wezterm = require 'wezterm'
local config = wezterm.config_builder()
local act = wezterm.action

---------------------------------------------------------------- 平台
local hosts = {
	['x86_64-pc-windows-msvc'] = {
		default_prog = { 'pwsh.exe', '-NoLogo' },
		launch_menu = {
			{ label = 'PowerShell 7', args = { 'pwsh.exe', '-NoLogo' } },
			{ label = 'Windows PowerShell', args = { 'powershell.exe', '-NoLogo' } },
			{ label = 'Git Bash', args = { 'bash.exe', '-l' } },
			{ label = 'WSL', args = { 'wsl.exe' } },
			{ label = 'cmd', args = { 'cmd.exe' } },
		},
		fonts = { 'Cascadia Mono', 'JetBrainsMono Nerd Font', 'Microsoft YaHei Mono' },
	},
	['aarch64-apple-darwin'] = {
		default_prog = { 'zsh', '-l' },
		launch_menu = {
			{ label = 'zsh', args = { 'zsh', '-l' } },
			{ label = 'bash', args = { 'bash', '-l' } },
		},
		fonts = { 'JetBrainsMono Nerd Font', 'Menlo', 'PingFang SC' },
	},
	['x86_64-unknown-linux-gnu'] = {
		default_prog = { 'zsh', '-l' },
		launch_menu = {
			{ label = 'zsh', args = { 'zsh', '-l' } },
			{ label = 'bash', args = { 'bash', '-l' } },
			{ label = 'fish', args = { 'fish' } },
		},
		fonts = { 'JetBrainsMono Nerd Font', 'DejaVu Sans Mono', 'Noto Sans CJK SC' },
	},
}
local host = hosts[wezterm.target_triple] or {}

config.default_prog = host.default_prog or { 'bash', '-l' }
config.launch_menu = host.launch_menu or {}
-- 有中文输出时，等宽拉丁字体必须配一个中文字体兜底，否则汉字按半宽渲染会错位。
config.font = wezterm.font_with_fallback(host.fonts or { 'JetBrainsMono Nerd Font', 'DejaVu Sans Mono' })
config.font_size = 13.0
config.line_height = 1.15
config.freetype_load_target = 'LightHR'
config.warn_on_missing_glyphs = false

---------------------------------------------------------------- 外观
config.color_scheme = 'Default (dark)'
-- 自己写调色板而不是引用内置主题名：内置主题的可用性随版本变，
-- 而一份显式 palette 在任何 wezterm 版本上渲染都一致。
config.colors = {
	background = '#1b1d23',
	foreground = '#d8dee9',
	cursor_bg = '#d8dee9',
	cursor_fg = '#1b1d23',
	cursor_border = '#d8dee9',
	selection_bg = '#3b4252',
	selection_fg = '#eceff4',
	-- 分隔线：SplitPane 的边框色，不显眼但要看得见面板边界
	split = '#434c5e',
	quick_select_labels = { 'a', 's', 'd', 'f', 'g', 'h', 'j', 'k', 'l' },
	ansi = {
		'#4c566a', -- 黑（写深一点，避免与背景糊在一起）
		'#bf616a', -- 红
		'#a3be8c', -- 绿
		'#ebcb8b', -- 黄
		'#81a1c1', -- 蓝
		'#b48ead', -- 洋红
		'#88c0d0', -- 青
		'#e5e9f0', -- 白
	},
	brights = {
		'#5e81ac', -- 加亮黑改成蓝：diff 里新增行更醒目
		'#bf616a',
		'#a3be8c',
		'#ebcb8b',
		'#81a1c1',
		'#b48ead',
		'#8fbcbb',
		'#eceff4',
	},
}
config.use_fancy_tab_bar = false
config.tab_bar_at_bottom = true
config.hide_tab_bar_if_only_one_tab = false
config.show_tab_index_in_tab_bar = false
config.window_padding = { left = 6, right = 6, top = 4, bottom = 4 }
config.window_background_opacity = 0.96
config.inactive_pane_hsb = { saturation = 0.85, brightness = 0.8 }
config.window_decorations = 'RESIZE | TITLE'
config.native_macos_fullscreen_mode = true
config.exit_behavior = 'Close'

---------------------------------------------------------------- 行为
config.check_for_updates = false
-- 滚动条会吃掉一格宽度；用 ShiftPageUp 与 CopyMode 翻历史更准。
config.enable_scroll_bar = false
config.scrollback_lines = 20000
-- 路径与域名要能整段选中，默认的 word 边界会把 . 和 / 切开。
config.selection_word_chars = ' \t\n{}[]()"\'`,;|'
-- 图像协议：训练时直接 in-terminal 看图（icat / chafa / matplotlib inline）
config.enable_kitty_graphics = true
-- 让 grit 的片段知道自己在 wezterm 里（将来可据此调 OSC 行为）
config.set_environment_variables = { GRIT_WEZTERM = '1' }
config.adjust_window_size_when_changing_font_size = false
config.allow_square_glyphs_to_overflow_width = 'WhenFollowedBySpace'

---------------------------------------------------------------- 标签页标题
local function basename(p)
	if not p then
		return ''
	end
	return (string.gsub(p, '^[\\/].*[\\/]([^\\/]*)$', '%1'))
end

wezterm.on('format-tab-title', function(tab, _tabs, _panes, _cfg, hover, _max_width)
	local pane = tab.active_pane
	local proc = basename(pane.foreground_process_name)
	local dir = basename(pane.current_working_dir and pane.current_working_dir.path or '')
	-- 目录名比完整的 cwd 有用：标签宽度有限，而「在哪个仓库」才是想看的。
	local title = (dir ~= '' and (proc .. ' ' .. dir)) or proc or pane.title
	return {
		{ Attribute = { Intensity = (hover and 'Bold' or 'Normal') } },
		{ Text = string.format(' %d %s ', tab.tab_index + 1, title) },
	}
end)

-- 新建窗口直接铺满，不要每次手动最大化。
wezterm.on('gui-startup', function(cmd)
	local _tab, _pane, window = wezterm.mux.spawn_window(cmd or {})
	window:gui_window():maximize()
end)

---------------------------------------------------------------- 键位
-- leader 用 Ctrl+A（tmux 同款）：Windows 上 Ctrl+B 会被部分程序吃掉，
-- Ctrl+A 在 shell 里是「行首」，但那是 readline 层的键，
-- wezterm 只在按下 leader 后的下一个键才解释，超时交还给 shell。
config.leader = { key = 'a', mods = 'CTRL', timeout_milliseconds = 1200 }
config.disable_default_key_bindings = false

-- 先清掉与 leader 方案冲突的默认绑定，否则 Ctrl+B 之类的默认动作会抢走前缀。
local keys = {
	-- 面板与标签页
	{ key = 'c', mods = 'LEADER', action = act.SpawnTab('CurrentPaneDomain') },
	{ key = 'x', mods = 'LEADER', action = act.CloseCurrentPane({ confirm = true }) },
	{ key = 'X', mods = 'LEADER', action = act.CloseCurrentTab({ confirm = true }) },
	{ key = '|', mods = 'LEADER', action = act.SplitHorizontal({ domain = 'CurrentPaneDomain' }) },
	{ key = '-', mods = 'LEADER', action = act.SplitVertical({ domain = 'CurrentPaneDomain' }) },
	{ key = 'z', mods = 'LEADER', action = act.TogglePaneZoomState },
	{ key = 'r', mods = 'LEADER', action = act.PromptInputLine({
		description = '重命名标签页',
		action = wezterm.action_callback(function(win, pane, line)
			if line then
				wezterm.mux.rename_tab(pane:tab().window_id, pane:tab().tab_id, line)
			end
		end),
	}) },
	-- 面板间移动（hjkl，不依赖方向键）
	{ key = 'h', mods = 'LEADER', action = act.ActivatePaneDirection('Left') },
	{ key = 'l', mods = 'LEADER', action = act.ActivatePaneDirection('Right') },
	{ key = 'k', mods = 'LEADER', action = act.ActivatePaneDirection('Up') },
	{ key = 'j', mods = 'LEADER', action = act.ActivatePaneDirection('Down') },
	-- 调宽窄
	{ key = 'H', mods = 'LEADER', action = act.AdjustPaneSize({ 'Left', 5 }) },
	{ key = 'L', mods = 'LEADER', action = act.AdjustPaneSize({ 'Right', 5 }) },
	{ key = 'K', mods = 'LEADER', action = act.AdjustPaneSize({ 'Up', 5 }) },
	{ key = 'J', mods = 'LEADER', action = act.AdjustPaneSize({ 'Down', 5 }) },
	-- 复制模式与快速选择
	{ key = '[', mods = 'LEADER', action = act.CopyMode('MoveToStartOfFirstLineOfViewport') },
	{ key = ';', mods = 'LEADER', action = act.QuickSelect },
	{ key = 'q', mods = 'LEADER', action = act.CopyMode('Disable') },
	-- 搜索回滚缓冲
	{ key = '/', mods = 'LEADER', action = act.Search({ CaseInSensitiveString = '' }) },
	-- 字号与清晰度
	{ key = '=', mods = 'CTRL|SHIFT', action = act.IncreaseFontSize },
	{ key = '_', mods = 'CTRL|SHIFT', action = act.DecreaseFontSize },
	{ key = '0', mods = 'CTRL|SHIFT', action = act.ResetFontSize },
	-- 复制粘贴（Windows 上 Ctrl+C 是中断，因此走 Ctrl+Shift）
	{ key = 'c', mods = 'CTRL|SHIFT', action = act.CopyTo('Clipboard') },
	{ key = 'v', mods = 'CTRL|SHIFT', action = act.PasteFrom('Clipboard') },
	-- 常用但不占主键位
	{ key = 'f', mods = 'LEADER', action = act.ToggleFullScreen },
}

-- Alt+1..9 切标签页：与 shell 无关，且不经过 leader，日常更快。
for i = 1, 9 do
	table.insert(keys, { key = tostring(i), mods = 'ALT', action = act.ActivateTab(i - 1) })
end
table.insert(keys, { key = 't', mods = 'ALT', action = act.SpawnTab('CurrentPaneDomain') })
table.insert(keys, { key = 'w', mods = 'ALT', action = act.CloseCurrentTab({ confirm = true }) })
table.insert(keys, { key = 'LeftArrow', mods = 'ALT|SHIFT', action = act.MoveTabRelative(-1) })
table.insert(keys, { key = 'RightArrow', mods = 'ALT|SHIFT', action = act.MoveTabRelative(1) })

config.keys = keys

config.mouse_bindings = {
	-- 右键粘贴：Windows 终端的习惯，Linux/macOS 上也比选菜单快。
	{
		event = { Up = { streak = 1, button = 'Right' } },
		mods = 'NONE',
		action = act.PasteFrom('Clipboard'),
	},
	-- 拖选只选中，不顺手开链接（默认行为会在松手时打开 URL）。
	{
		event = { Up = { streak = 1, button = 'Left' } },
		mods = 'NONE',
		action = act.CompleteSelection('ClipboardAndPrimarySelection'),
	},
	-- 要看链接时按住 Ctrl 点，明确表达意图。
	{
		event = { Up = { streak = 1, button = 'Left' } },
		mods = 'CTRL',
		action = act.OpenLinkAtMouseCursor,
	},
	-- 中键不粘贴，避免误把剪贴板内容打进正在编辑的命令行。
	{
		event = { Down = { streak = 1, button = 'Middle' } },
		mods = 'NONE',
		action = act.ScrollToPrompt(-1),
	},
}

return config
