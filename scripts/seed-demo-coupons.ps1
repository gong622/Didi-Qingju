# 演示优惠券种子脚本（幂等）：向本地网关补齐演示用优惠券模板
# 背景：2026-12-16 曾用内联命令以 e2e-cap-10yuan 等编码名造数据，前端直接展示 title 导致不友好；
#       本脚本统一使用中文标题，清库/重置演示环境后重跑即可，已存在的标题自动跳过。
# 用法：powershell -File scripts/seed-demo-coupons.ps1 [-BaseUrl http://127.0.0.1:8088/api/v1] [-Phone 13800001111] [-Password secret123]
# 注意：本文件含中文，必须保存为 UTF-8 with BOM，否则 PowerShell 5.1 按 ANSI 解析会乱码。
param(
  [string]$BaseUrl = 'http://127.0.0.1:8088/api/v1',
  [string]$Phone = '13800001111',
  [string]$Password = 'secret123'
)

$ErrorActionPreference = 'Stop'

# PS 5.1 坑：Invoke-RestMethod 对无 charset 的响应按 Latin-1 解码、对中文请求体按默认编码转 ?。
# 统一处理：响应取原始字节按 UTF-8 解码；请求体显式编码为 UTF-8 字节再发送。
function Invoke-JsonUtf8 {
  param([string]$Method, [string]$Uri, [object]$Body, [hashtable]$Headers = @{})
  $params = @{ Method = $Method; Uri = $Uri; Headers = $Headers; UseBasicParsing = $true; ContentType = 'application/json' }
  if ($null -ne $Body) { $params.Body = [System.Text.Encoding]::UTF8.GetBytes(($Body | ConvertTo-Json)) }
  $resp = Invoke-WebRequest @params
  return [System.Text.Encoding]::UTF8.GetString($resp.RawContentStream.ToArray()) | ConvertFrom-Json
}

# 期望存在的演示券模板（title 与面额一一对应，与 2026-12-21 线上演示数据保持一致）
$wanted = @(
  @{ title = '1元无门槛券';  amount_cent = 100;  threshold_cent = 0; valid_days = 7; stock = 10 },
  @{ title = '10元无门槛券'; amount_cent = 1000; threshold_cent = 0; valid_days = 7; stock = 10 }
)

# 登录拿 token（创建券需登录；演示账号）
$login = Invoke-JsonUtf8 -Method Post -Uri "$BaseUrl/auth/login" -Body @{ phone = $Phone; password = $Password }
if (-not $login.token) { throw "login failed: no token in response" }
$H = @{ Authorization = "Bearer $($login.token)" }

# 现有模板标题集合（券列表为公开接口）
$list = Invoke-JsonUtf8 -Method Get -Uri "$BaseUrl/coupons?page.page_num=1&page.page_size=100" -Headers $H
$existing = @{}
foreach ($c in $list.coupons) { $existing[$c.title] = $true }

foreach ($w in $wanted) {
  if ($existing.ContainsKey($w.title)) {
    Write-Output "skip: $($w.title) 已存在"
    continue
  }
  $c = Invoke-JsonUtf8 -Method Post -Uri "$BaseUrl/coupons" -Body $w -Headers $H
  Write-Output "created: $($c.title) id=$($c.coupon_id) amount_cent=$($c.amount_cent) stock=$($c.stock)"
}
