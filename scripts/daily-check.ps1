# 青桔单车（qingju-bike）日检脚本
# 用法: powershell -File scripts/daily-check.ps1 [-WithPublish]
# -WithPublish: 追加 MQTT 模拟上报写库测试（会真实更新 QJ0001 状态，默认关闭）
# 输出: 每项 PASS / FAIL / WARN，末尾汇总
param(
    [switch]$WithPublish
)

$ErrorActionPreference = 'SilentlyContinue'
# 修复重定向输出下的中文乱码（PowerShell 5.1 默认按控制台 OEM 编码写出）
$OutputEncoding = [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$results = New-Object System.Collections.Generic.List[string]

function Add-Result([string]$name, [string]$status, [string]$detail) {
    $results.Add("[$status] $name :: $detail")
    Write-Output ("[$status] {0} :: {1}" -f $name, $detail)
}

# ---------- 0. 基础设施容器 ----------
$expectContainers = 'qingju-mysql','qingju-redis','qingju-nginx','qingju-emqx','qingju-kafka'
$bad = @()
foreach ($c in $expectContainers) {
    $line = docker ps --filter "name=^$c$" --format '{{.Names}} {{.Status}}' 2>$null
    if (-not $line) { $bad += "$c(不在运行)" }
    elseif ($line -notmatch 'healthy|Up') { $bad += $line }
}
if ($bad.Count -eq 0) { Add-Result '基础设施容器' 'PASS' ("{0} 个容器全部在线" -f $expectContainers.Count) }
else { Add-Result '基础设施容器' 'FAIL' ($bad -join '; ') }

# ---------- 1. 网关 IPv6 502 回归 ----------
$nginxErr = docker logs --tail 300 qingju-nginx 2>&1 |
    Select-String -Pattern 'no live upstreams|Network unreachable'
if ($nginxErr) {
    Add-Result '网关错误日志' 'FAIL' ("发现 {0} 条 IPv6/上游失联错误" -f $nginxErr.Count)
} else {
    Add-Result '网关错误日志' 'PASS' '无 no live upstreams / IPv6 Network unreachable'
}

# 路由矩阵：判定 502/超时为 FAIL，其余（200/401/404 等）视为网关转发正常
$routes = @(
    @{ u = '/api/v1/bikes/nearby?lat=34.78&lng=113.68'; m = 'GET'  }
    @{ u = '/api/v1/orders';                            m = 'GET'  }
    @{ u = '/api/v1/coupons';                           m = 'GET'  }
    @{ u = '/api/v1/work-orders';                       m = 'GET'  }
    @{ u = '/api/v1/assistant/conversations';           m = 'GET'  }
    @{ u = '/api/v1/auth/login';                        m = 'POST' }
)
$gwFail = @()
foreach ($r in $routes) {
    $code = 'ERR'
    try {
        $resp = Invoke-WebRequest -Uri ("http://127.0.0.1:8088" + $r.u) -Method $r.m `
            -TimeoutSec 3 -UseBasicParsing -ContentType 'application/json'
        $code = [int]$resp.StatusCode
    } catch {
        if ($_.Exception.Response) { $code = [int]$_.Exception.Response.StatusCode }
    }
    if ($code -eq 'ERR' -or $code -eq 502) { $gwFail += ("{0}->{1}" -f $r.u, $code) }
}
if ($gwFail.Count -eq 0) { Add-Result '网关路由矩阵' 'PASS' ("{0} 条路由全部到达上游（无 502/超时）" -f $routes.Count) }
else { Add-Result '网关路由矩阵' 'FAIL' ("502/超时: " + ($gwFail -join ', ')) }

# ---------- 2. 后端服务 8100~8106 ----------
$svcPorts = [ordered]@{
    'user' = 8100; 'bike' = 8101; 'order' = 8102; 'payment' = 8103
    'location' = 8104; 'operation' = 8105; 'activity' = 8106; 'ai' = 8107
}
$svcFail = @()
foreach ($k in $svcPorts.Keys) {
    $p = $svcPorts[$k]
    $listening = Get-NetTCPConnection -LocalPort $p -State Listen -ErrorAction SilentlyContinue
    $health = ''
    if ($listening) {
        try {
            $resp = Invoke-WebRequest -Uri "http://127.0.0.1:$p/healthz" -TimeoutSec 3 -UseBasicParsing
            $health = [int]$resp.StatusCode
        } catch { $health = 'ERR' }
    }
    if (-not $listening) { $svcFail += ("{0}:{1} 端口未监听(需手动拉起 bin/{0}-service.exe)" -f $k, $p) }
    elseif ($health -ne 200) { $svcFail += ("{0}:{1} healthz={2}" -f $k, $p, $health) }
}
if ($svcFail.Count -eq 0) { Add-Result '后端服务(8个)' 'PASS' '端口监听且 healthz 全 200' }
else { Add-Result '后端服务(7个)' 'FAIL' ($svcFail -join '; ') }

# ---------- 3. MySQL 连接健康 ----------
$tw = (netstat -an | Select-String -Pattern ':3306\s' | Select-String 'TIME_WAIT').Count
if ($tw -gt 1000) { Add-Result 'TIME_WAIT->3306' 'FAIL' ("{0} 条，超过阈值 1000，疑似连接池回退(max_idle_conns 应为 20)" -f $tw) }
elseif ($tw -gt 200) { Add-Result 'TIME_WAIT->3306' 'WARN' ("{0} 条" -f $tw) }
else { Add-Result 'TIME_WAIT->3306' 'PASS' ("{0} 条" -f $tw) }

$threads = docker exec qingju-mysql mysql -uroot -proot123 -N -e "SHOW STATUS LIKE 'Threads_connected'" 2>$null
$threadsVal = if ($threads) { [int](($threads -split "`t")[-1].Trim()) } else { -1 }
if ($threadsVal -gt 200) { Add-Result 'MySQL 活跃连接' 'WARN' ("Threads_connected={0}，压测后未回落，查连接泄漏" -f $threadsVal) }
else { Add-Result 'MySQL 活跃连接' 'PASS' ("Threads_connected={0}" -f $threadsVal) }

$debugBad = Get-ChildItem "$PSScriptRoot\..\app\*-service\configs\config.yaml" |
    Select-String -Pattern 'debug:\s*true'
if ($debugBad) { Add-Result 'database.debug' 'FAIL' ("排查开关未关: " + (($debugBad | ForEach-Object { $_.Path }) -join ', ')) }
else { Add-Result 'database.debug' 'PASS' '全部服务 debug=false' }

# ---------- 4. MQTT/EMQX 链路 ----------
try {
    $login = Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:18083/api/v5/login' `
        -ContentType 'application/json' -Body '{"username":"admin","password":"public"}' -TimeoutSec 5
    $clients = Invoke-RestMethod -Uri 'http://127.0.0.1:18083/api/v5/clients' `
        -Headers @{ Authorization = "Bearer $($login.token)" } -TimeoutSec 5
    $consumer = $clients.data | Where-Object { $_.clientid -eq 'qingju-bike-service' }
    if ($consumer) { Add-Result 'EMQX 消费者' 'PASS' 'qingju-bike-service 已连入' }
    else { Add-Result 'EMQX 消费者' 'FAIL' 'bike-service 未连接（先拉服务，停机期间消息会丢）' }
} catch {
    Add-Result 'EMQX 消费者' 'FAIL' ("管理台 API 不可达: " + $_.Exception.Message)
}

if ($WithPublish -and $consumer) {
    $before = docker exec qingju-mysql mysql -uroot -proot123 qingju_bike -N -e "SELECT updated_at FROM bikes WHERE bike_no='QJ0001'" 2>$null
    $payload = '{"bike_no":"QJ0001","status":0,"battery":80,"lat":34.7869,"lng":113.6871}'
    Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:18083/api/v5/publish' `
        -Headers @{ Authorization = "Bearer $($login.token)" } -ContentType 'application/json' `
        -Body ('{"topic":"bike/lock/QJ0001/status","payload":' + ($payload | ConvertTo-Json) + ',"qos":1}') | Out-Null
    Start-Sleep -Seconds 2
    $after = docker exec qingju-mysql mysql -uroot -proot123 qingju_bike -N -e "SELECT updated_at FROM bikes WHERE bike_no='QJ0001'" 2>$null
    if ($after -and $after -ne $before) { Add-Result 'MQTT 上报落库' 'PASS' ("updated_at {0} -> {1}" -f $before, $after) }
    else { Add-Result 'MQTT 上报落库' 'FAIL' ("updated_at 未变化({0} -> {1})，查 bike-service 日志" -f $before, $after) }
} elseif ($WithPublish) {
    Add-Result 'MQTT 上报落库' 'WARN' '消费者不在线，跳过写库测试（先拉起 bike-service 再重跑）'
}

# ---------- 5. 压测数据卫生（qingju_location.location_points）----------
$rows = docker exec qingju-mysql mysql -uroot -proot123 qingju_location -N -e "SELECT COUNT(*) FROM location_points" 2>$null
$rowsVal = if ($rows) { [int]($rows | Select-Object -First 1) } else { -1 }
if ($rowsVal -lt 0) { Add-Result 'location_points' 'FAIL' '查询失败，确认 qingju_location 库可达' }
elseif ($rowsVal -gt 1000) { Add-Result 'location_points' 'FAIL' ("{0} 行，压测垃圾数据未清理（按 id 区间定向删除，勿全表删，保留约 95 行种子数据）" -f $rowsVal) }
elseif ($rowsVal -gt 200) { Add-Result 'location_points' 'WARN' ("{0} 行，可能存在压测残留" -f $rowsVal) }
else { Add-Result 'location_points' 'PASS' ("{0} 行（基线约 95）" -f $rowsVal) }

# ---------- 汇总 ----------
Write-Output ''
$fail = ($results | Where-Object { $_ -match '^\[FAIL\]' }).Count
$warn = ($results | Where-Object { $_ -match '^\[WARN\]' }).Count
$pass = ($results | Where-Object { $_ -match '^\[PASS\]' }).Count
Write-Output ("汇总: PASS={0} WARN={1} FAIL={2}" -f $pass, $warn, $fail)
if ($fail -gt 0) { exit 1 } else { exit 0 }
