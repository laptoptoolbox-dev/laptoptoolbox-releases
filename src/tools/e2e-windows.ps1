# E2E على ويندوز حقيقي: بيشغّل الملف التنفيذي المبني فعلًا ويتعامل معاه من الـAPI
# بتاعه على 127.0.0.1 — فحص صحة حقيقي، نسخة احتياطية في مجلد صريح مع التأكد إن
# الملفات نفسها وصلت، ورفض القرص D:، وفحص تحديث على المانيفست الحي مع تحقق
# مستقل من التوقيع والبصمة (مش بكلام البرنامج عن نفسه).
#
# كل خطوة بتطبع PASS أو FAIL، والسكربت بيرجع 1 لو فيه أي FAIL.

param(
  [Parameter(Mandatory = $true)][string]$Exe,
  [Parameter(Mandatory = $true)][string]$ExpectVersion,
  [string]$Work = "C:\ltb-e2e"
)

$ErrorActionPreference = "Stop"
$script:fail = 0
function Pass($m) { Write-Host "PASS: $m" }
function Fail($m) { Write-Host "FAIL: $m"; $script:fail++ }
function Note($m) { Write-Host "INFO: $m" }

if (Test-Path $Work) { Remove-Item -Recurse -Force $Work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $Work | Out-Null

# ---------- 0) مجلد مستخدم معزول: مفيش لمس لبيانات المستخدم الحقيقي ----------
$home2 = Join-Path $Work "user"
$appdata = Join-Path $home2 "AppData\Roaming"
$local = Join-Path $home2 "AppData\Local"
$docs = Join-Path $home2 "Documents"
foreach ($d in @($home2, $appdata, $local, $docs)) { New-Item -ItemType Directory -Force -Path $d | Out-Null }
$env:USERPROFILE = $home2
$env:APPDATA = $appdata
$env:LOCALAPPDATA = $local
Note "مجلد مستخدم معزول: $home2"

$stdout = Join-Path $Work "app-stdout.txt"
$stderr = Join-Path $Work "app-stderr.txt"

# ---------- 1) تشغيل البرنامج الحقيقي ----------
$p = Start-Process -FilePath $Exe -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
Note "started pid $($p.Id)"

$url = $null; $port = $null
for ($i = 0; $i -lt 60; $i++) {
  Start-Sleep -Milliseconds 500
  if (Test-Path $stdout) {
    $m = [regex]::Match((Get-Content $stdout -Raw), "http://127\.0\.0\.1:(\d+)/t/([A-Za-z0-9]+)")
    if ($m.Success) { $url = $m.Value; $port = $m.Groups[1].Value; break }
  }
  if ($p.HasExited) { break }
}
if (-not $url) {
  Fail "البرنامج ما طبعش رابط اللوحة؛ مفيش طريقة نتعامل بيها معاه"
  if (Test-Path $stdout) { Get-Content $stdout -Raw | Write-Host }
  if (Test-Path $stderr) { Get-Content $stderr -Raw | Write-Host }
  exit 1
}
Pass "البرنامج اشتغل وطبع رابط اللوحة (منفذ $port)"

$base = "http://127.0.0.1:$port"
$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession
try {
  Invoke-WebRequest -Uri $url -WebSession $session -UseBasicParsing -TimeoutSec 30 | Out-Null
  Pass "الدخول بالتكيت نجح"
} catch {
  Fail "الدخول بالتكيت فشل: $($_.Exception.Message)"
  exit 1
}

function Api([string]$method, [string]$path, $body = $null) {
  $a = @{ Uri = "$base$path"; Method = $method; WebSession = $session; UseBasicParsing = $true; TimeoutSec = 180 }
  if ($null -ne $body) {
    $a.Body = ($body | ConvertTo-Json -Compress)
    $a.ContentType = "application/json"
  }
  return Invoke-RestMethod @a
}

# ---------- 2) النسخة اللي بنختبرها هي اللي اتوقعت ----------
try {
  $notice = Api "GET" "/api/update/notice"
  if ($notice.current -eq $ExpectVersion) {
    Pass "الملف اللي بنختبره بيقول إنه $($notice.current) زي المتوقع"
  } else {
    Fail "الملف اللي بنختبره بيقول $($notice.current) والمتوقع $ExpectVersion"
  }
} catch { Fail "قراءة نسخة البرنامج: $($_.Exception.Message)" }

# ---------- 3) فحص صحة حقيقي ----------
try {
  $scanAt = Get-Date
  $scan = Api "POST" "/api/scan" @{}
  Note "scan: $($scan | ConvertTo-Json -Compress)"
  $deadline = (Get-Date).AddMinutes(8)
  $finished = $false
  $sawTotal = $false
  while ((Get-Date) -lt $deadline) {
    Start-Sleep -Seconds 5
    $pr = Api "GET" "/api/scan/progress"
    if ([int]$pr.total -gt 0) { $sawTotal = $true }
    # لازم الفحص يبدأ فعلًا (total>0) وبعدين يخلص. مجرد running=false مش دليل.
    if ($sawTotal -and (-not $pr.running) -and [int]$pr.done -ge [int]$pr.total) { $finished = $true; break }
  }
  if (-not $sawTotal) { Fail "الفحص ما بدأش خالص (total فضل صفر)" }
  elseif (-not $finished) { Fail "الفحص ما خلصش في 8 دقايق" }
  else { Pass "الفحص بدأ وخلص فعلًا ($($pr.done)/$($pr.total) قياس)" }

  $rep = (Invoke-WebRequest -Uri "$base/report.txt" -WebSession $session -UseBasicParsing -TimeoutSec 60).Content
  if ($rep -notmatch "تقرير صحة اللابتوب") { Fail "تقرير الفحص مش جاهز أو مش مفهوم" }
  else {
    Pass "تقرير الفحص اتقرا ($($rep.Length) حرف)"
    # لازم التقرير يكون بتاع الفحص اللي شغّلناه دلوقتي، مش تقرير قديم.
    $tm = [regex]::Match($rep, "(\d{4}-\d{2}-\d{2} \d{2}:\d{2})")
    if (-not $tm.Success) { Fail "التقرير مفيهوش وقت، مش قادر أتأكد إنه بتاع الفحص ده" }
    else {
      $repTime = [datetime]::ParseExact($tm.Groups[1].Value, "yyyy-MM-dd HH:mm", $null)
      if ($repTime -ge $scanAt.AddMinutes(-2)) { Pass "التقرير بتاع الفحص ده (وقته $($tm.Groups[1].Value))" }
      else { Fail "التقرير قديم (وقته $($tm.Groups[1].Value) والفحص بدأ $($scanAt.ToString('yyyy-MM-dd HH:mm')))" }
    }
  }
} catch { Fail "مسار الفحص: $($_.Exception.Message)" }

# ---------- 4) النسخة الاحتياطية ----------
try {
  $dst = Join-Path $Work "backup-dst"
  New-Item -ItemType Directory -Force -Path $dst | Out-Null
  $f1 = Join-Path $docs "e2e-one.txt"; $f2 = Join-Path $docs "e2e-two.txt"
  "e2e file one" | Set-Content $f1
  "e2e file two" | Set-Content $f2

  $r = Api "POST" "/api/backup/dest" @{ dst = "D:\Backups" }
  if ($r.ok -eq $false -and $r.why -match "مستثنى") { Pass "القرص D: اترفض كمكان نسخة" }
  else { Fail "القرص D: ما اترفضش: $($r | ConvertTo-Json -Compress)" }

  $r = Api "POST" "/api/backup/dest" @{ dst = $dst }
  if ($r.ok -eq $true) { Pass "مكان النسخة الصريح اتحفظ" } else { Fail "مكان النسخة اترفض: $($r | ConvertTo-Json -Compress)" }

  $plan = Api "GET" "/api/backup/plan"
  if ($plan.ok -eq $true -and [int]$plan.files -gt 0) { Pass "الخطة شافت $($plan.files) ملف" } else { Fail "الخطة مش سليمة: $($plan | ConvertTo-Json -Compress)" }

  $run = Api "POST" "/api/backup/run" @{}
  if ($run.ok -eq $true) { Pass "النسخة اتنفذت وتحققت" } else { Fail "النسخة فشلت: $($run | ConvertTo-Json -Compress)" }

  $made = Get-ChildItem -Path $dst -Directory -Filter "LaptopToolbox-backup-*" -ErrorAction SilentlyContinue
  if (-not $made) { Fail "مفيش مجلد نسخة في المكان اللي اخترناه" }
  else {
    $copied = Get-ChildItem -Path $made[0].FullName -Recurse -File
    foreach ($want in @("e2e-one.txt", "e2e-two.txt")) {
      $hit = $copied | Where-Object { $_.Name -eq $want }
      if ($hit) {
        $orig = Get-FileHash (Join-Path $docs $want) -Algorithm SHA256
        if ($hit.Count -eq 1 -and (Get-FileHash $hit[0].FullName -Algorithm SHA256).Hash -eq $orig.Hash) {
          Pass "الملف $want وصل نسخة مطابقة بالبصمة"
        } else { Fail "الملف $want موجود بس مش مطابق أو مكرر" }
      } else { Fail "الملف $want مش موجود في النسخة" }
    }
  }
} catch { Fail "مسار النسخة الاحتياطية: $($_.Exception.Message)" }

# ---------- 5) التحديث: تحقق مستقل من التوقيع والبصمة ----------
try {
  $chk = Api "POST" "/api/update/check" @{}
  Note "check: $($chk | ConvertTo-Json -Compress)"
  # التحقق المستقل من المانيفست الحي بيحصل في الحالتين: سواء فيه تحديث أحدث
  # أو النسخة الحالية هي الأحدث. الحالة التانية هي حالة المرشح نفسه، وكانت
  # بتعدي من غير أي تحقق من التوقيع.
  if ($chk.ok -eq $true -or $chk.upToDate -eq $true) {
    $man = Join-Path $Work "manifest.b64"
    Invoke-WebRequest -Uri "https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/manifest.json" -OutFile $man -UseBasicParsing -TimeoutSec 120
    $dl = $null
    if ($chk.ok -eq $true) {
      Pass "فيه تحديث أحدث معلن: $($chk.version)"
      $dl = Join-Path $Work "manifest-exe.exe"
      Invoke-WebRequest -Uri $chk.url -OutFile $dl -UseBasicParsing -TimeoutSec 600
    } else {
      Note "النسخة الحالية هي الأحدث: $($chk.why)"
    }
    # الوحدة (go.mod) جوه src، فلازم go run يتنفّذ من هناك.
    Push-Location (Join-Path $PSScriptRoot "..")
    if ($dl) {
      $vout = & go run ./tools/verify-manifest -manifest $man -exe $dl -source update.go 2>&1
    } else {
      $vout = & go run ./tools/verify-manifest -manifest $man -source update.go 2>&1
    }
    $vcode = $LASTEXITCODE
    Pop-Location
    $vout | ForEach-Object { Write-Host $_ }
    if ($vcode -eq 0) { Pass "تحقق مستقل: توقيع المانيفست صحيح وصلاحيته سارية" }
    else { Fail "التحقق المستقل فشل (كود $vcode)" }
  } else {
    Fail "فحص التحديث فشل: $($chk | ConvertTo-Json -Compress)"
  }
} catch { Fail "مسار التحديث: $($_.Exception.Message)" }

# ---------- 6) قفل البرنامج ----------
try { Api "POST" "/api/quit" @{} | Out-Null } catch {}
Start-Sleep -Seconds 2
if (-not $p.HasExited) { try { Stop-Process -Id $p.Id -Force } catch {} }

Write-Host "---- summary: $($script:fail) failure(s) ----"
if ($script:fail -gt 0) { exit 1 }
exit 0
