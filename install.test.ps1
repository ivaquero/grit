# install.ps1 的 bootstrap 逻辑测试。
#
# 为什么单独一个文件：安装脚本本体会联网下载二进制，测试里跑它既慢又不可靠。
# install.ps1 被点源时只导出函数、不执行安装（见文件末尾的 InvocationName 守卫），
# 所以这里 . 进来就能直接测幂等性。
#
# 跑法：pwsh -NoProfile -File install.test.ps1
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'install.ps1')

$fail = 0
function Assert-True($cond, $what) {
    if ($cond) { "  ok   $what" }
    else { $script:fail++; "  FAIL $what" }
}

$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('gritbootstrap' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    '1) 幂等：同一 rc 连挂三次，只写一次'
    $rc = Join-Path $tmp 'Microsoft.PowerShell_profile.ps1'
    $a = Install-GritProfile -Path $rc
    $b = Install-GritProfile -Path $rc
    $c = Install-GritProfile -Path $rc
    Assert-True ($a.Action -eq 'created') '第一次报告 created'
    Assert-True ($b.Action -eq 'present' -and $c.Action -eq 'present') '第二、三次不重复写'
    # 注意用 [regex]::Matches 而不是 Select-String -SimpleMatch：后者不填 .Matches，
    # 计数永远是 0，会把「只写一次」这条断言变成永真。
    $hits = [regex]::Matches(([IO.File]::ReadAllText($rc)), [regex]::Escape($Marker)).Count
    Assert-True ($hits -eq 1) '文件里只有一条 init 行'
    $bytes = [IO.File]::ReadAllBytes($rc)
    Assert-True (-not ($bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB)) '新文件不带 BOM'
    Assert-True ($bytes -notcontains 13) '新文件是 LF'
    Assert-True ((Get-Content -LiteralPath $rc -Raw) -match 'Invoke-Expression') '默认写 pwsh 语法'
    Assert-True (-not ([IO.File]::ReadAllText($rc)).StartsWith("`n")) '新建文件不以空行开头'

    '2) 既有内容不被改写'
    $keep = Join-Path $tmp '.bashrc'
    [IO.File]::WriteAllText($keep, "export A=1`n", (New-Object System.Text.UTF8Encoding($false)))
    $r = Install-GritProfile -Path $keep
    $after = [IO.File]::ReadAllText($keep)
    Assert-True ($r.Action -eq 'appended') '已存在的文件报告 appended'
    Assert-True $after.StartsWith("export A=1`n") '原内容原样在开头'
    Assert-True ($r.Line -eq 'eval "$(grit init --shell bash)"') 'rc 名为 *rc 时按 bash 家族给语法'

    '3) 目标 rc 不存在时创建父目录'
    $deep = Join-Path $tmp 'a\b\c\profile'
    $r = Install-GritProfile -Path $deep
    Assert-True ($r.Action -eq 'created' -and (Test-Path -LiteralPath $deep)) '多级父目录自动建出来'

    '4) 行尾跟随文件原样，不顺手改写用户文件'
    $crlf = Join-Path $tmp 'crlfprofile.ps1'
    [IO.File]::WriteAllText($crlf, "Set-Location D:`r`n", (New-Object System.Text.UTF8Encoding($false)))
    Install-GritProfile -Path $crlf | Out-Null
    $raw = [IO.File]::ReadAllText($crlf)
    Assert-True ($raw -split "`r`n").Count -gt 2 'CRLF 文件追加的也是 CRLF'

    '5) 语法按目标 rc 的家族选，而不是按当前宿主'
    Assert-True ((Install-GritProfile -Path (Join-Path $tmp 'zshrc') -Line (Get-GritInitLine -Path (Join-Path $tmp '.zshrc'))).Line -match 'zsh') '.zshrc -> --shell zsh'
    $bashLine = Get-GritInitLine -Path (Join-Path $tmp '.bashrc')
    Assert-True ($bashLine -eq 'eval "$(grit init --shell bash)"') '.bashrc -> eval 形式'
    $fishLine = Get-GritInitLine -Path (Join-Path $tmp 'config.fish')
    Assert-True ($fishLine -eq 'grit init --shell fish | source') 'config.fish -> fish 的 source'
    $psLine = Get-GritInitLine -Path (Join-Path $tmp 'Microsoft.PowerShell_profile.ps1')
    Assert-True ($psLine -match 'Invoke-Expression') 'ps1 -> pwsh 形式'

    '6) 手写过的不同写法也算已有'
    $hand = Join-Path $tmp 'handrc'
    [IO.File]::WriteAllText($hand, "eval ""`$(grit init --shell zsh)""`n", (New-Object System.Text.UTF8Encoding($false)))
    $r = Install-GritProfile -Path $hand
    Assert-True ($r.Action -eq 'present') '判重用子串，不同转义写法不会追加第二条'

    '7) PATH 追加是纯函数且去重'
    Assert-True ((Add-PathEntry -Current '' -Entry 'C:\bin') -eq 'C:\bin') '空 PATH 直接给目录'
    Assert-True ((Add-PathEntry -Current 'C:\a;C:\b' -Entry 'C:\a') -eq 'C:\a;C:\b') '已存在则原样返回'
    Assert-True ((Add-PathEntry -Current 'C:\a;' -Entry 'C:\a') -eq 'C:\a;') '尾部反斜杠视为同一路径'
    Assert-True ((Add-PathEntry -Current 'C:\a' -Entry 'C:\new') -eq 'C:\new;C:\a') '新目录排在最前'

    '8) 空路径与只读参数不会静默改错文件'
    $thrown = $false
    try { Install-GritProfile -Path '' | Out-Null } catch { $thrown = $true }
    Assert-True $thrown 'Path 传空字符串必须报错而不是往当前目录写'
}
finally {
    Remove-Item -Path $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

if ($fail) {
    Write-Host "install.test.ps1: $fail 项失败"
    exit 1
}
Write-Host 'install.test.ps1: 全部通过'
