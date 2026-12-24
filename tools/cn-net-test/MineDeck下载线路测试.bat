@echo off & set "MD_SELF=%~f0" & "%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -Command "$t=[IO.File]::ReadAllText($env:MD_SELF,[Text.Encoding]::UTF8); iex $t.Substring($t.IndexOf([char]10)+1)" & pause & exit /b
# 上面第一行给 cmd 看：用 Windows 自带的 PowerShell 读这个文件第二行往后的内容来跑。下面全是 PowerShell，可以用记事本打开逐行看。
#
# MineDeck 下载线路测试（脚本版本 线路 1，2026-12-07）
# 给在中国大陆的 MineDeck 用户双击运行，结果发回给作者。
# 用来挑线路：frp（自建 frps 用的那个官方包）、AI 价格数据、Java 这三样，在大陆从哪里下最快、最稳。
#
# 它做的事：用 Windows 自带的 curl 去连一批候选的下载站，每个站只下一小段（3MB），
# 记下连没连上、用了多久、速度多少、最后被分到了哪台下载服务器（只记服务器的名字）。
# 这些站里有 MineDeck 现在就在用的（GitHub、gh-proxy.com、清华镜像、Adoptium），
# 也有还没采用、这次想比一比的：别的 GitHub 加速站、GitCode、jsDelivr 和它的镜像、Gitee、
# 几所高校和阿里云、腾讯云、华为云的镜像站，还有别家的 Java（Azul、Amazon、微软、BellSoft、阿里 Dragonwell）。
# 它不做的事：不记你的 IP、电脑名、用户名、系统版本；不读你电脑上的任何文件；
# 下载下来的数据直接丢掉，不存到硬盘上。唯一写下的文件是桌面上的结果文件，内容和窗口里显示的一样。
# 测试时这些站会像平时有人下载一样看到你的连接。

$ScriptVer = '线路 1'
$UA = 'MineDeck/1.0 (Minecraft server setup tool; Windows)'   # 和 MineDeck 下载时用的一样
$Curl = Join-Path $env:SystemRoot 'System32\curl.exe'
$Quick = ($env:MD_NETTEST_QUICK -eq '1')                      # 作者自己试脚本时用的省流量模式，用户不用管

Write-Host ''
Write-Host 'MineDeck 下载线路测试' -ForegroundColor Cyan
Write-Host '会去连一批下载站（有 MineDeck 现在在用的，也有还没采用、这次想比一比的），每个站只下一小段。'
Write-Host '记下连没连上、速度多少、被分到了哪台下载服务器。'
Write-Host '不记你的 IP、电脑名、用户名，不读你电脑上的文件；下载的数据直接丢掉。'
Write-Host '一共会下载大约 130MB，一般 5 到 15 分钟跑完，网络不好时会更久。中途想停就直接关掉这个窗口。'
Write-Host '测试前请先关掉加速器、VPN 和代理，不然测出来的不是你平时的网络。' -ForegroundColor Yellow
Write-Host ''

if (-not (Test-Path $Curl)) {
  Write-Host '这台电脑上没有 Windows 自带的 curl（Windows 10 1803 以前的版本没有），这个脚本测不了。' -ForegroundColor Red
  exit
}

# 两个可以跳过的问题：只是你自己选的答案，脚本不会去查
$ispMap = @{ '1' = '电信'; '2' = '联通'; '3' = '移动'; '4' = '广电'; '5' = '教育网或校园网'; '6' = '其他' }
$ans = Read-Host '你的宽带是哪家？ 1 电信  2 联通  3 移动  4 广电  5 教育网/校园网  6 其他  （直接回车跳过）'
$isp = $ispMap["$ans".Trim()]; if (-not $isp) { $isp = '没说' }
$ans = Read-Host '现在开着加速器、VPN 或代理吗？ y 开着  n 没开  （直接回车跳过）'
switch ("$ans".Trim().ToLower()) { 'y' { $vpn = '开着' } 'n' { $vpn = '没开' } default { $vpn = '没说' } }

$inv = [Globalization.CultureInfo]::InvariantCulture
function Num([string]$s) { $d = 0.0; if ([double]::TryParse("$s".Trim(), [Globalization.NumberStyles]::Float, $inv, [ref]$d)) { return $d } return 0.0 }
function Size([double]$b) { if ($b -ge 1MB) { return ('{0:N1} MB' -f ($b / 1MB)) } if ($b -ge 1KB) { return ('{0:N0} KB' -f ($b / 1KB)) } return ('{0:N0} B' -f $b) }

$why = @{ 6 = '域名解析失败'; 7 = '连不上'; 28 = '超时'; 35 = '加密连接没建立起来'; 56 = '传到一半连接断了'; 52 = '服务器什么都没回';
          18 = '没传完连接就断了'; 47 = '跳转太多'; 60 = '证书校验没过'; 16 = 'HTTP/2 出错'; 92 = 'HTTP/2 出错'; 55 = '发送失败'; 63 = '文件比预期大' }

$lines = New-Object System.Collections.Generic.List[string]
$all = New-Object System.Collections.Generic.List[object]
$script:n = 0

function Add-Row([string]$Group, [string]$Name, [bool]$Ok, [string]$Res, [double]$Speed, [double]$Total, [string]$SrvHost, [string]$Line) {
  $lines.Add($Line)
  $all.Add([pscustomobject]@{ Group = $Group; Name = $Name; Ok = $Ok; Res = $Res; Speed = $Speed; Total = $Total; Host = $SrvHost })
  $color = if ($Ok) { 'Gray' } else { 'Red' }
  Write-Host ("({0}) {1}" -f $script:n, $Line) -ForegroundColor $color
}

# 测一个地址。
#   Range   只要文件的这一段（例如 0-3145727）。回 206、大小正好是这一段才算成功。
#   Full    整个文件应该有多大。站不支持只下一段、把整个文件回过来时，大小对得上也算成功。
#   MinBytes 整个取的小文件至少该有多大。
#   Gzip    像 MineDeck 那样说明自己收压缩过的数据（价格数据用，压缩以后只有三百来 KB）。
# 回来的是一张网页（挑战页、广告页、报错页）或者大小对不上的，记成「回的不是这个文件」，不算成功。
function Test-Url {
  param([string]$Group, [string]$Name, [string]$Url, [int]$Max = 45, [string]$Range = '', [long]$Full = 0, [long]$MinBytes = 0, [switch]$Gzip)
  $script:n++
  $a = @('-s', '-o', 'NUL', '--http1.1', '--ssl-no-revoke', '-L', '--max-redirs', '8', '--connect-timeout', '12', '-m', "$Max", '-A', $UA,
         '-w', '%{http_code}|%{time_connect}|%{time_starttransfer}|%{time_total}|%{size_download}|%{speed_download}|%{num_redirects}|%{url_effective}|%{content_type}')
  if ($Range) { $a += @('-r', $Range) }
  if ($Gzip) { $a += @('-H', 'Accept-Encoding: gzip') }
  $a += $Url
  $out = & $Curl @a 2>$null
  $exit = $LASTEXITCODE
  $f = ("$out").Split([char[]]'|', 9)
  while ($f.Count -lt 9) { $f += '' }
  $http = $f[0].Trim(); $bytes = [long](Num $f[4]); $speed = Num $f[5]; $total = Num $f[3]
  $redir = if ((Num $f[6]) -gt 0) { '跳转 {0:N0} 次' -f (Num $f[6]) } else { '没跳转' }
  $finalHost = ''
  try { $finalHost = ([uri]$f[7].Trim()).Authority } catch { }   # 只留服务器名，地址后面的参数不要
  $isHtml = ($f[8] -match 'text/html')
  $want = 0
  if ($Range) { $p = $Range.Split('-'); $want = [long]$p[1] - [long]$p[0] + 1 }
  $ok = $false
  if ($exit -ne 0) {
    $res = if ($why.ContainsKey($exit)) { $why[$exit] } else { "出错（curl 代码 $exit）" }
    if ($exit -eq 28 -and $bytes -gt 0) { $res = "超时（$Max 秒只下了 $(Size $bytes)）" }   # 连上了但太慢，没在时限里下完
  } elseif ($http -ne '200' -and $http -ne '206') { $res = "服务器回了 HTTP $http" }
  elseif ($isHtml) { $res = '回的不是这个文件（是一张网页）' }
  elseif ($Range) {
    if ($http -eq '206' -and $bytes -eq $want) { $ok = $true; $res = '成功' }
    elseif ($http -eq '200' -and $Full -gt 0 -and $bytes -eq $Full) { $ok = $true; $res = '成功（这个站不肯只给一段，整个下了）' }
    elseif ($http -eq '200' -and $Full -eq 0 -and $bytes -ge $want) { $ok = $true; $res = '成功（这个站不肯只给一段，整个下了）' }
    else { $res = '回的不是这个文件（大小对不上）' }
  }
  elseif ($Full -gt 0 -and $bytes -ne $Full) { $res = '回的不是这个文件（大小对不上）' }
  elseif ($MinBytes -gt 0 -and $bytes -lt $MinBytes) { $res = '回的不是这个文件（太小）' }
  else { $ok = $true; $res = '成功' }
  $line = '[{0}] {1}：{2}；HTTP {3}；连上 {4:N2} 秒；首字节 {5:N2} 秒；共 {6:N1} 秒；{7}；{8}/秒；{9}；下载服务器 {10}' -f `
    $Group, $Name, $res, $http, (Num $f[1]), (Num $f[2]), $total, (Size $bytes), (Size $speed), $redir, $(if ($finalHost) { $finalHost } else { '-' })
  Add-Row $Group $Name $ok $res $speed $total $finalHost $line
}

# 读一个镜像站的目录页，在里面找文件名（镜像站上的文件名带版本号，会变，所以现找）。返回找到的最新一个文件名，没找到返回空。
function Get-Listing([string]$Group, [string]$Name, [string]$Url, [string]$Pattern) {
  $script:n++
  $a = @('-s', '--http1.1', '--ssl-no-revoke', '-L', '--max-redirs', '8', '--connect-timeout', '12', '-m', '25', '-A', $UA,
         '-w', '\n@@MD@@%{http_code}|%{time_total}|%{url_effective}', $Url)
  $raw = & $Curl @a 2>$null
  $exit = $LASTEXITCODE
  $txt = (@($raw) -join "`n")
  $body = $txt; $stat = ''
  $i = $txt.LastIndexOf('@@MD@@')
  if ($i -ge 0) { $body = $txt.Substring(0, $i); $stat = $txt.Substring($i + 6) }
  $f = ("$stat").Split([char[]]'|', 3)
  while ($f.Count -lt 3) { $f += '' }
  $http = $f[0].Trim(); $total = Num $f[1]
  $finalHost = ''
  try { $finalHost = ([uri]$f[2].Trim()).Authority } catch { }
  $found = ''
  $names = @([regex]::Matches($body, $Pattern) | ForEach-Object { $_.Value } | Sort-Object -Unique)
  if ($names.Count -gt 0) { $found = $names[$names.Count - 1] }
  $ok = ($exit -eq 0 -and $http -eq '200' -and $found -ne '')
  if ($ok) { $res = "找到 $found" }
  elseif ($exit -ne 0) { $res = if ($why.ContainsKey($exit)) { $why[$exit] } else { "出错（curl 代码 $exit）" } }
  elseif ($http -ne '200') { $res = "服务器回了 HTTP $http" }
  else { $res = '目录页打开了，里面没找到要的文件' }
  $line = '[{0}] {1}：{2}；HTTP {3}；共 {4:N1} 秒；下载服务器 {5}' -f $Group, $Name, $res, $http, $total, $(if ($finalHost) { $finalHost } else { '-' })
  Add-Row $Group $Name $ok $res 0 $total $finalHost $line
  return $found
}

$start = Get-Date
$part = if ($Quick) { '0-262143' } else { '0-3145727' }     # 每个站只下这一段：平时 3MB，省流量模式 256KB

# ---------- 一、对照 ----------
Write-Host ''; Write-Host '一、对照（MineDeck 自己的下载镜像，软件更新现在走它）' -ForegroundColor Cyan
Test-Url '对照' 'MineDeck 官网下载镜像' 'https://dl.minedeck.cn/releases/v3.3.1/MineDeck.exe' 45 $part 24487424

# ---------- 二、frp 官方的包 ----------
# 自建 frps 用的 frpc 就从这个包里来。MineDeck 现在依次试自己的下载镜像（dl.minedeck.cn）、gh-proxy.com、GitHub 直连。
$frp = 'https://github.com/fatedier/frp/releases/download/v0.61.1/frp_0.61.1_windows_amd64.zip'
$frpSize = 13266299
Write-Host ''; Write-Host '二、frp 官方的包（约 13MB，每个站只下前 3MB）' -ForegroundColor Cyan
Test-Url 'frp' 'GitHub 直连' $frp 45 $part $frpSize
Test-Url 'frp' 'GitCode 上的镜像（不经 GitHub）' 'https://gitcode.com/gh_mirrors/fr/frp/releases/download/v0.61.1/frp_0.61.1_windows_amd64.zip' 45 $part $frpSize
# 下面这些是「在原地址前面加一段」的 GitHub 加速站。MineDeck 现在用的是 gh-proxy.com；ghfast.top 以前用过，已经不用了；其余是候选。
$ghSites = @(
  'ghfast.top', 'gh-proxy.com', 'gh-proxy.org', 'hk.gh-proxy.org', 'cdn.gh-proxy.org', 'edgeone.gh-proxy.org',
  'ghproxy.net', 'wget.la', 'gh.ddlc.top', 'g.blfrp.cn', 'fastgit.cc', 'gh.monlor.com'
)
foreach ($s in $ghSites) { Test-Url 'frp' "$s 加速" ("https://$s/" + $frp) 45 $part $frpSize }
Test-Url 'frp' 'cors.isteed.cc 加速' 'https://cors.isteed.cc/github.com/fatedier/frp/releases/download/v0.61.1/frp_0.61.1_windows_amd64.zip' 45 $part $frpSize
# 两所高校的镜像站只留 frp 最新的一版（不是 MineDeck 现在用的 0.61.1），顺带看看通不通、快不快
foreach ($m in @(@('南京大学', 'https://mirror.nju.edu.cn/github-release/fatedier/frp/LatestRelease/'), @('兰州大学', 'https://mirrors.lzu.edu.cn/github-release/fatedier/frp/LatestRelease/'))) {
  $fn = Get-Listing 'frp-目录' "$($m[0])镜像站 frp 目录" $m[1] 'frp_[0-9.]+_windows_amd64\.zip'
  if ($fn) { Test-Url 'frp-最新版' "$($m[0])镜像站 $fn" ($m[1] + $fn) 45 $part }
}

# ---------- 三、AI 价格数据 ----------
# 一份 JSON，压缩以后三百来 KB，整份取。MineDeck 现在依次试自己的下载镜像（dl.minedeck.cn）、gh-proxy.com、GitHub 直连。
$raw = 'https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json'
$jsd = '/gh/BerriAI/litellm@main/model_prices_and_context_window.json'
$jsonMin = 150000
Write-Host ''; Write-Host '三、AI 价格数据（一份三百来 KB 的数据，整份取）' -ForegroundColor Cyan
Test-Url '价格数据' 'GitHub 直连' $raw 30 -MinBytes $jsonMin -Gzip
foreach ($h in @('cdn.jsdelivr.net', 'fastly.jsdelivr.net', 'gcore.jsdelivr.net', 'testingcf.jsdelivr.net', 'quantil.jsdelivr.net', 'originfastly.jsdelivr.net')) {
  Test-Url '价格数据' "jsDelivr（$h）" ("https://$h" + $jsd) 30 -MinBytes $jsonMin -Gzip
}
foreach ($h in @('cdn.jsdmirror.com', 'cdn.jsdmirror.cn', 'jsd.onmicrosoft.cn', 'jsdelivr.b-cdn.net')) {
  Test-Url '价格数据' "jsDelivr 的镜像（$h）" ("https://$h" + $jsd) 30 -MinBytes $jsonMin -Gzip
}
Test-Url '价格数据' 'Gitee 上的镜像' 'https://gitee.com/mirrors/litellm/raw/main/model_prices_and_context_window.json' 30 -MinBytes $jsonMin -Gzip
Test-Url '价格数据' 'raw.githack.com' 'https://raw.githack.com/BerriAI/litellm/main/model_prices_and_context_window.json' 30 -MinBytes $jsonMin -Gzip
foreach ($s in @('ghfast.top', 'gh-proxy.com', 'gh-proxy.org', 'hk.gh-proxy.org', 'cdn.gh-proxy.org', 'edgeone.gh-proxy.org', 'ghproxy.net', 'wget.la', 'g.blfrp.cn', 'fastgit.cc')) {
  Test-Url '价格数据' "$s 加速" ("https://$s/" + $raw) 30 -MinBytes $jsonMin -Gzip
}

# ---------- 四、Java ----------
# MineDeck 下的是 Adoptium（Eclipse Temurin）的 Java：先试清华镜像，再试 Adoptium 官方（文件在 GitHub 上）。
# 校验值只认 Adoptium 的接口给的，所以那个接口通不通也要测。
Write-Host ''; Write-Host '四、Java（每个站先读目录页找到文件，再下前 3MB）' -ForegroundColor Cyan
Test-Url 'Java-官方' 'Adoptium 的校验值接口' 'https://api.adoptium.net/v3/assets/latest/21/hotspot?os=windows&architecture=x64&image_type=jre' 25 -MinBytes 300
Test-Url 'Java-官方' 'Adoptium 官方下载 Java 21（会跳到 GitHub）' 'https://api.adoptium.net/v3/binary/latest/21/ga/windows/x64/jre/hotspot/normal/eclipse' 45 $part

# 和清华同样摆法的镜像站。{0} 是 Java 的大版本。清华是现在在用的，其余是候选；重庆大学那个从国外连不上，没核实过。
$jmirrors = @(
  @('清华', 'https://mirrors.tuna.tsinghua.edu.cn/Adoptium/{0}/jre/x64/windows/'),
  @('南京大学', 'https://mirror.nju.edu.cn/adoptium/{0}/jre/x64/windows/'),
  @('兰州大学', 'https://mirrors.lzu.edu.cn/adoptium/{0}/jre/x64/windows/'),
  @('河南教育网', 'https://mirrors.ha.edu.cn/Adoptium/{0}/jre/x64/windows/'),
  @('南阳理工', 'https://mirror.nyist.edu.cn/Adoptium/{0}/jre/x64/windows/'),
  @('沈阳航空航天', 'https://mirrors.sau.edu.cn/Adoptium/{0}/jre/x64/windows/'),
  @('重庆大学', 'https://mirrors.cqu.edu.cn/adoptium/{0}/jre/x64/windows/')
)
$alive = New-Object System.Collections.Generic.List[object]
foreach ($m in $jmirrors) {
  $dir = $m[1] -f 21
  $fn = Get-Listing 'Java-目录' "$($m[0])镜像站 Java 21 的目录" $dir 'OpenJDK21U-jre_x64_windows_hotspot_[0-9A-Za-z._-]+?\.zip'
  if ($fn) { $alive.Add($m); Test-Url 'Java-镜像站' "$($m[0])镜像站 $fn" ($dir + $fn) 45 $part }
}
# 目录页打得开的站，再看看 Java 8、17、25 在不在（只读目录页，不下载）
foreach ($m in $alive) {
  foreach ($v in @(8, 17, 25)) {
    $null = Get-Listing 'Java-目录' "$($m[0])镜像站 Java $v 的目录" ($m[1] -f $v) ('OpenJDK' + $v + 'U-jre_x64_windows_hotspot_[0-9A-Za-z._-]+?\.zip')
  }
}

# 阿里云、腾讯云、华为云的镜像站上另有一份 Temurin（比 Adoptium 最新的落后一个小版本）
$cloudPath = '/eclipse/temurin-compliance/temurin/21/jdk-21.0.12.1+1/OpenJDK21U-jre_x64_windows_hotspot_21.0.12.1_1.zip'
foreach ($c in @(@('阿里云', 'mirrors.aliyun.com'), @('腾讯云', 'mirrors.cloud.tencent.com'), @('华为云', 'mirrors.huaweicloud.com'))) {
  Test-Url 'Java-镜像站' "$($c[0])镜像站 Java 21（落后一版）" ("https://$($c[1])" + $cloudPath) 45 $part 48999141
}

# Adoptium 官方的文件在 GitHub 上，所以 GitHub 加速站也能下
$jgh = 'https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.13.1%2B2/OpenJDK21U-jre_x64_windows_hotspot_21.0.13.1_2.zip'
$jghSize = 49108427
Test-Url 'Java-GitHub' 'GitHub 直连' $jgh 45 $part $jghSize
foreach ($s in @('ghfast.top', 'gh-proxy.com', 'hk.gh-proxy.org', 'edgeone.gh-proxy.org', 'ghproxy.net')) {
  Test-Url 'Java-GitHub' "$s 加速" ("https://$s/" + $jgh) 45 $part $jghSize
}

# 别家的 Java（MineDeck 现在不用，只是比一比它们在大陆快不快）
Test-Url 'Java-别家' 'Azul Zulu 21' 'https://cdn.azul.com/zulu/bin/zulu21.54.201-ca-jre21.0.13.1-win_x64.zip' 45 $part 49379113
Test-Url 'Java-别家' 'Amazon Corretto 21' 'https://corretto.aws/downloads/latest/amazon-corretto-21-x64-windows-jdk.zip' 45 $part
Test-Url 'Java-别家' '微软 OpenJDK 21' 'https://aka.ms/download-jdk/microsoft-jdk-21-windows-x64.zip' 45 $part
Test-Url 'Java-别家' 'BellSoft Liberica 21' 'https://download.bell-sw.com/java/21.0.13.1+5/bellsoft-jre21.0.13.1+5-windows-amd64.zip' 45 $part 58975424
Test-Url 'Java-别家' '阿里 Dragonwell 21（阿里云上海）' 'https://dragonwell.oss-cn-shanghai.aliyuncs.com/21.0.13.1.14%2B2/Alibaba_Dragonwell_Extended_21.0.13.1.14.2_x64_windows.zip' 45 $part

# ---------- 汇总：每一样从快到慢排 ----------
$sum = New-Object System.Collections.Generic.List[string]
function Add-Rank([string]$Title, [string[]]$Groups, [switch]$ByTime) {
  $rows = @($all | Where-Object { $Groups -contains $_.Group })
  if ($rows.Count -eq 0) { return }
  $sum.Add($Title)
  $okRows = @($rows | Where-Object { $_.Ok })
  if ($ByTime) { $okRows = @($okRows | Sort-Object Total) } else { $okRows = @($okRows | Sort-Object Speed -Descending) }
  $k = 0
  foreach ($r in $okRows) {
    $k++
    if ($ByTime) { $sum.Add(('  {0}. {1}：共 {2:N1} 秒' -f $k, $r.Name, $r.Total)) }
    else { $sum.Add(('  {0}. {1}：{2}/秒，共 {3:N1} 秒' -f $k, $r.Name, (Size $r.Speed), $r.Total)) }
  }
  foreach ($r in @($rows | Where-Object { -not $_.Ok })) { $sum.Add(('  没成：{0}（{1}）' -f $r.Name, $r.Res)) }
}
Add-Rank '对照' @('对照')
Add-Rank 'frp 的包，从快到慢' @('frp')
Add-Rank 'frp 最新版（两所高校的镜像站）' @('frp-最新版')
Add-Rank 'AI 价格数据，从快到慢（按总用时）' @('价格数据') -ByTime
Add-Rank 'Java：Adoptium 官方（按总用时）' @('Java-官方') -ByTime
Add-Rank 'Java：镜像站，从快到慢' @('Java-镜像站')
Add-Rank 'Java：GitHub 和加速站，从快到慢' @('Java-GitHub')
Add-Rank 'Java：别家，从快到慢' @('Java-别家')
$dirRows = @($all | Where-Object { $_.Group -eq 'Java-目录' -or $_.Group -eq 'frp-目录' })
$dirBad = @($dirRows | Where-Object { -not $_.Ok })
$sum.Add(('镜像站的目录页：一共 {0} 个，没打开或者里面没找到文件的 {1} 个' -f $dirRows.Count, $dirBad.Count))
foreach ($r in $dirBad) { $sum.Add(('  没成：{0}（{1}）' -f $r.Name, $r.Res)) }
$failAll = @($all | Where-Object { -not $_.Ok }).Count
$sum.Add(('全部 {0} 项，没成 {1} 项，用时 {2:N0} 秒' -f $all.Count, $failAll, ((Get-Date) - $start).TotalSeconds))

$head = @(
  "MineDeck 下载线路测试结果（脚本版本 $ScriptVer$(if ($Quick) { '，省流量模式' })）",
  ('测试时间：{0}（电脑上的时间）' -f (Get-Date -Format 'yyyy-MM-dd HH:mm')),
  "宽带：$isp；加速器/VPN：$vpn",
  ''
)
$text = ($head + @('汇总') + $sum + @('', '明细') + $lines) -join "`r`n"

Write-Host ''; Write-Host '汇总' -ForegroundColor Cyan
$sum | ForEach-Object { Write-Host $_ }

$desk = [Environment]::GetFolderPath('Desktop')
if ($env:MD_NETTEST_OUT) { $desk = $env:MD_NETTEST_OUT }   # 作者试脚本时不往桌面写，也不碰剪贴板
if (-not $desk -or -not (Test-Path $desk)) { $desk = Split-Path $env:MD_SELF }
$outFile = Join-Path $desk 'MineDeck下载线路测试结果.txt'
$saved = $false
try { [IO.File]::WriteAllText($outFile, $text, (New-Object Text.UTF8Encoding $true)); $saved = $true } catch { }
$copied = $false
if (-not $Quick -and -not $env:MD_NETTEST_OUT) { try { Set-Clipboard -Value $text; $copied = $true } catch { } }

Write-Host ''
if ($saved) { Write-Host '结果已经存到桌面上的「MineDeck下载线路测试结果.txt」，请把这个文件发给作者。' -ForegroundColor Green }
else { Write-Host '结果文件没存成，请把这个窗口里的内容截图发给作者。' -ForegroundColor Yellow }
if ($copied) { Write-Host '结果也已经复制好了，可以直接粘贴到聊天窗口里。' -ForegroundColor Green }
Write-Host '谢谢！'
