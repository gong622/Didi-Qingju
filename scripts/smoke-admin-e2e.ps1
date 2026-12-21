# Admin e2e smoke test for Didi-Qingju backend (acceptance checklist of
# docs/design-2026-12-18-admin-feature-completion).
# Usage: powershell -File scripts/smoke-admin-e2e.ps1 [-Gateway http://127.0.0.1:8088]
# Prereq: make infra (mysql/redis/kafka/emqx/nginx) and services user/bike/order/operation
#         running (HTTP 8100/8101/8102/8105). All requests go through nginx gateway.
# Exit code: 0 = all PASS, 1 = at least one FAIL.

param(
    [string]$Gateway = "http://127.0.0.1:8088"
)

$script:results = New-Object System.Collections.Generic.List[object]

function Add-Result {
    param([string]$Name, [bool]$Passed, [string]$Detail)
    $script:results.Add([pscustomobject]@{ Name = $Name; Passed = $Passed; Detail = $Detail })
    if ($Passed) { Write-Host ("[PASS] " + $Name) } else { Write-Host ("[FAIL] " + $Name + " -> " + $Detail) }
}

function Invoke-Api {
    param([string]$Method, [string]$Path, $Body = $null, [string]$Token = "")
    $headers = @{}
    if ($Token -ne "") { $headers["Authorization"] = "Bearer " + $Token }
    try {
        if ($null -ne $Body) {
            $json = $Body | ConvertTo-Json -Compress -Depth 8
            $resp = Invoke-WebRequest -UseBasicParsing -Uri ($Gateway + $Path) -Method $Method `
                -Headers $headers -ContentType "application/json" -Body $json -TimeoutSec 15
        } else {
            $resp = Invoke-WebRequest -UseBasicParsing -Uri ($Gateway + $Path) -Method $Method `
                -Headers $headers -TimeoutSec 15
        }
        return @{ Status = [int]$resp.StatusCode; Body = $resp.Content }
    } catch {
        $status = 0
        $errBody = ""
        if ($_.Exception.Response) {
            $status = [int]$_.Exception.Response.StatusCode
            try {
                $sr = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
                $errBody = $sr.ReadToEnd()
            } catch { $errBody = $_.Exception.Message }
        } else { $errBody = $_.Exception.Message }
        return @{ Status = $status; Body = $errBody }
    }
}

function Get-Json {
    param($R)
    if ($R.Body) { try { return $R.Body | ConvertFrom-Json } catch { return $null } }
    return $null
}

function Test-Port {
    param([int]$Port)
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $task = $client.ConnectAsync("127.0.0.1", $Port)
        if ($task.Wait(500) -and $client.Connected) { return $true }
        return $false
    } catch { return $false } finally { $client.Close() }
}

Write-Host "=== Admin e2e smoke against $Gateway ==="

# --- Step 0: service port pre-check (warn only, do not abort) ---
foreach ($p in 8100, 8101, 8102, 8105) {
    if (-not (Test-Port $p)) {
        Write-Host ("[WARN] port " + $p + " not reachable; following steps may fail. Start services first (bin/<svc> -conf app/<svc>/configs).")
    }
}

# --- Step 1: admin login (seed account) ---
$stamp = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$adminLogin = Invoke-Api -Method "POST" -Path "/api/v1/auth/login" -Body @{ phone = "13800000000"; password = "admin123" }
$admin = Get-Json $adminLogin
$ok = ($adminLogin.Status -eq 200) -and ($admin -ne $null) -and ($admin.role -eq "admin")
Add-Result "1. admin login role=admin (13800000000)" $ok ("status=" + $adminLogin.Status + " body=" + $adminLogin.Body)
$adminToken = ""
$adminUid = 0
if ($ok) { $adminToken = $admin.token; $adminUid = $admin.user_id }

# --- Step 2: normal user registers/logs in and gets 403 on admin endpoints ---
$userPhone = "139" + ("{0:d8}" -f ($stamp % 100000000))
$reg = Invoke-Api -Method "POST" -Path "/api/v1/auth/register" -Body @{ phone = $userPhone; password = "user12345"; nickname = "smoke-user" }
if ($reg.Status -ne 200) {
    Add-Result "2a. register normal user ($userPhone)" $false ("status=" + $reg.Status + " body=" + $reg.Body)
}
$userLogin = Invoke-Api -Method "POST" -Path "/api/v1/auth/login" -Body @{ phone = $userPhone; password = "user12345" }
$user = Get-Json $userLogin
$ok = ($userLogin.Status -eq 200) -and ($user -ne $null) -and ($user.role -eq "user")
Add-Result "2b. normal user login role=user" $ok ("status=" + $userLogin.Status + " body=" + $userLogin.Body)
$userToken = ""
if ($ok) { $userToken = $user.token }

$forbidden = $true
if ($userToken -eq "") { $forbidden = $false; $detail = "no user token (register/login failed)" }
else {
    $checks = @(
        @{ M = "POST"; P = "/api/v1/operation/fences";     B = @{ name = "u-fence"; fence_type = "circle"; center_latitude = 39.996; center_longitude = 116.474; radius_m = 500 } },
        @{ M = "POST"; P = "/api/v1/bikes";                B = @{ bike_no = "DENY-$stamp"; battery = 80; latitude = 39.996; longitude = 116.474 } },
        @{ M = "PUT";  P = "/api/v1/order-configs/holiday-dates"; B = @{ dates = @("2027-01-01") } },
        @{ M = "PUT";  P = "/api/v1/order-configs/force-return-fee"; B = @{ fee_cent = 9999 } }
    )
    $detailParts = @()
    foreach ($c in $checks) {
        $r = Invoke-Api -Method $c.M -Path $c.P -Body $c.B -Token $userToken
        if ($r.Status -ne 403) {
            $forbidden = $false
            $detailParts += ($c.P + " status=" + $r.Status)
        }
    }
    $detail = "all admin endpoints returned 403"
    if (-not $forbidden) { $detail = ($detailParts -join "; ") }
}
Add-Result "2c. normal user gets 403 on all admin endpoints" $forbidden $detail

if ($adminToken -eq "") {
    Add-Result "SKIP steps 3-6 (admin login failed)" $false "cannot continue without admin token"
}
else {
    # --- Step 3: fence + park point, ValidateLocation inside/outside ---
    $fence = Invoke-Api -Method "POST" -Path "/api/v1/operation/fences" -Token $adminToken `
        -Body @{ name = "smoke-fence-$stamp"; fence_type = "circle"; center_latitude = 39.996; center_longitude = 116.474; radius_m = 2000 }
    $fenceOk = ($fence.Status -eq 200)
    Add-Result "3a. admin create fence" $fenceOk ("status=" + $fence.Status + " body=" + $fence.Body)

    $park = Invoke-Api -Method "POST" -Path "/api/v1/operation/park-points" -Token $adminToken `
        -Body @{ name = "smoke-park-$stamp"; latitude = 39.996; longitude = 116.474; radius_m = 100 }
    $parkOk = ($park.Status -eq 200)
    Add-Result "3b. admin create park point" $parkOk ("status=" + $park.Status + " body=" + $park.Body)

    $inside = Invoke-Api -Method "POST" -Path "/api/v1/operation/validate" -Token $adminToken `
        -Body @{ latitude = 39.996; longitude = 116.474 }
    $inJson = Get-Json $inside
    $ok = ($inside.Status -eq 200) -and ($inJson -ne $null) -and ($inJson.in_area -eq $true) -and ($inJson.parkable -eq $true)
    Add-Result "3c. validate center point: in_area=true parkable=true" $ok ("status=" + $inside.Status + " body=" + $inside.Body)

    $outside = Invoke-Api -Method "POST" -Path "/api/v1/operation/validate" -Token $adminToken `
        -Body @{ latitude = 40.096; longitude = 116.474 }
    $outJson = Get-Json $outside
    $ok = ($outside.Status -eq 200) -and ($outJson -ne $null) -and ($outJson.in_area -eq $false)
    Add-Result "3d. validate far point (11km): in_area=false" $ok ("status=" + $outside.Status + " body=" + $outside.Body)

    # --- Step 4: create bike, get/scan it ---
    $bikeNo = "SMOKE$stamp"
    $createBike = Invoke-Api -Method "POST" -Path "/api/v1/bikes" -Token $adminToken `
        -Body @{ bike_no = $bikeNo; battery = 95; latitude = 39.996; longitude = 116.474 }
    $bikeOk = ($createBike.Status -eq 200)
    Add-Result "4a. admin create bike ($bikeNo)" $bikeOk ("status=" + $createBike.Status + " body=" + $createBike.Body)

    $getBike = Invoke-Api -Method "GET" -Path ("/api/v1/bikes/" + $bikeNo) -Token $adminToken
    $bikeJson = Get-Json $getBike
    $ok = ($getBike.Status -eq 200) -and ($bikeJson -ne $null) -and ($bikeJson.bike_no -eq $bikeNo) -and ([int]$bikeJson.status -eq 0)
    Add-Result "4b. get bike: exists, status=0 (ridable)" $ok ("status=" + $getBike.Status + " body=" + $getBike.Body)

    # --- Step 5: workorder linkage -> bike status 2 then back to 0 ---
    $wo = Invoke-Api -Method "POST" -Path "/api/v1/work-orders" -Token $adminToken `
        -Body @{ bike_no = $bikeNo; type = 0; reporter_id = $adminUid; description = "smoke test fault report" }
    $woJson = Get-Json $wo
    $woId = 0
    $ok = ($wo.Status -eq 200) -and ($woJson -ne $null) -and ($woJson.work_order_id -gt 0)
    if ($ok) { $woId = [int64]$woJson.work_order_id }
    Add-Result "5a. create fault workorder (type=0)" $ok ("status=" + $wo.Status + " body=" + $wo.Body)

    Start-Sleep -Milliseconds 800   # gRPC linkage is async-ish; give it a moment
    $faultBike = Get-Json (Invoke-Api -Method "GET" -Path ("/api/v1/bikes/" + $bikeNo) -Token $adminToken)
    $ok = ($faultBike -ne $null) -and ([int]$faultBike.status -eq 2)
    Add-Result "5b. bike status=2 (fault) after workorder created" $ok ("bike status=" + $(if ($faultBike) { $faultBike.status } else { "?" }))

    if ($woId -gt 0) {
        $done = Invoke-Api -Method "PUT" -Path ("/api/v1/work-orders/" + $woId) -Token $adminToken `
            -Body @{ work_order_id = $woId; status = 2; handler_id = $adminUid; description = "smoke test done" }
        Add-Result "5c. update workorder to done (status=2)" ($done.Status -eq 200) ("status=" + $done.Status + " body=" + $done.Body)
        Start-Sleep -Milliseconds 800
        $idleBike = Get-Json (Invoke-Api -Method "GET" -Path ("/api/v1/bikes/" + $bikeNo) -Token $adminToken)
        $ok = ($idleBike -ne $null) -and ([int]$idleBike.status -eq 0)
        Add-Result "5d. bike status back to 0 (idle) after workorder done" $ok ("bike status=" + $(if ($idleBike) { $idleBike.status } else { "?" }))
    } else {
        Add-Result "5c/5d. skipped (no workorder id)" $false "workorder create failed"
    }

    # --- Step 6: order-config hot update ---
    $feeSet = Invoke-Api -Method "PUT" -Path "/api/v1/order-configs/force-return-fee" -Token $adminToken -Body @{ fee_cent = 1234 }
    $feeGet = Get-Json (Invoke-Api -Method "GET" -Path "/api/v1/order-configs" -Token $adminToken)
    $ok = ($feeSet.Status -eq 200) -and ($feeGet -ne $null) -and ([int64]$feeGet.force_return_fee_cent -eq 1234)
    Add-Result "6a. set force-return-fee=1234 and read back" $ok ("set status=" + $feeSet.Status + " read=" + $(if ($feeGet) { $feeGet.force_return_fee_cent } else { "?" }))

    $holSet = Invoke-Api -Method "PUT" -Path "/api/v1/order-configs/holiday-dates" -Token $adminToken -Body @{ dates = @("2027-01-01", "2027-01-02") }
    $holGet = Get-Json (Invoke-Api -Method "GET" -Path "/api/v1/order-configs" -Token $adminToken)
    $ok = ($holSet.Status -eq 200) -and ($holGet -ne $null) -and ($holGet.holiday_dates.Count -eq 2)
    Add-Result "6b. set holiday-dates and read back" $ok ("set status=" + $holSet.Status + " read=" + $(if ($holGet) { $holGet.holiday_dates -join "," } else { "?" }))

    # restore defaults so billing behaviour is not left altered
    Invoke-Api -Method "PUT" -Path "/api/v1/order-configs/force-return-fee" -Token $adminToken -Body @{ fee_cent = 1000 } | Out-Null
    Invoke-Api -Method "PUT" -Path "/api/v1/order-configs/holiday-dates" -Token $adminToken -Body @{ dates = @() } | Out-Null
    $restored = Get-Json (Invoke-Api -Method "GET" -Path "/api/v1/order-configs" -Token $adminToken)
    $ok = ($restored -ne $null) -and ([int64]$restored.force_return_fee_cent -eq 1000) -and ($restored.holiday_dates.Count -eq 0)
    Add-Result "6c. restore config defaults (fee=1000, no holidays)" $ok ("read=" + $(if ($restored) { "fee=" + $restored.force_return_fee_cent + " holidays=" + $restored.holiday_dates.Count } else { "?" }))
}

# --- Summary ---
Write-Host ""
Write-Host "=== Summary ==="
$fail = 0
foreach ($r in $script:results) {
    if (-not $r.Passed) { $fail++ }
}
$pass = $script:results.Count - $fail
Write-Host ("PASS " + $pass + " / FAIL " + $fail + " (total " + $script:results.Count + ")")
foreach ($r in $script:results) {
    if (-not $r.Passed) { Write-Host ("  FAIL: " + $r.Name + " -> " + $r.Detail) }
}
if ($fail -gt 0) { exit 1 } else { exit 0 }
