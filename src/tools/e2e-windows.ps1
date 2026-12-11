# E2E على ويندوز حقيقي: بيشغّل الملف التنفيذي المبني فعلًا وبيتعامل معاه من الـAPI
# بتاعه على 127.0.0.1 — فحص صحة حقيقي، نسخة احتياطية حقيقية في مجلد صريح، ورفض
# القرص D:، وفحص تحديث حقيقي على المانيفست الحي مع تنزيل والتحقق من البصمة.
#
# كل خطوة بتطبع PASS أو FAIL، والسكربت بيرجع 1 لو فيه أي FAIL.
param(
  [Parameter(Mandatory = $true)][string]$Exe,
  [string]$Work = "C:\ltb-e2e"
)

$ErrorActionPreference = "Stop"
$script:fail = 0
function Pass($m) { Write-Host "PASS: $m" }
function Fail($m) { Write-Host "FAIL: $m"; $script:fail++ }
function Note($m) { Write-Host "INFO: $m" }

New-Item -ItemType Directory -Force -Path $Work | Out-Null
$stdout = Join-Path $Work "app-stdout.txt"
$stderr = Join-Path $Work "app-stderr.txt"

# ---------- 1) تشغيل البرنامج الحقيقي ----------
$p = Start-Process -FilePath $Exe -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
Note "started pid $($p.Id)"

$url = $null
for ($i = 0; $i -lt 60; $i++) {
  Start-Sleep -Milliseconds 500
  if (Test-Path $stdout) {
    $txt = Get-Content $stdout -Raw
    $m = [regex]::Match($txt, "http://127\.0\.0\.1:(\d+)/t/([A-Za-z0-9]+)")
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
  Pass "الدخول بالتكيت نجح (الكوكي اتظبط)"
} catch {
  Fail "الدخول بالتكيت فشل: $($_.Exception.Message)"
  exit 1
}

function Api([string]$method, [string]$path, $body = $null) {
  $args = @{ Uri = "$base$path"; Method = $method; WebSession = $session; UseBasicParsing = $true; TimeoutSec = 120 }
  if ($null -ne $body) {
    $args.Body = ($body | ConvertTo-Json -Compress)
    $args.ContentType = "application/json"
  }
  return Invoke-RestMethod @args
}

# ---------- 2) فحص صحة حقيقي ----------
try {
  $scan = Api "POST" "/api/scan" @{}
  Note "scan: $($scan | ConvertTo-Json -Compress)"
  $deadline = (Get-Date).AddMinutes(6)
  $done = $false
  while ((Get-Date) -lt $deadline) {
    Start-Sleep -Seconds 5
    $pr = Api "GET" "/api/scan/progress"
    if (-not $pr.running) { $done = $true; break }
  }
  if (-not $done) { Fail "الفحص ما خلصش في 6 دقايق" } else { Pass "الفحص خلص" }

  $rep = (Invoke-WebRequest -Uri "$base/report.txt" -WebSession $session -UseBasicParsing -TimeoutSec 60).Content
  if ($rep -match "تقرير صحة اللابتوب") {
    Pass "تقرير الفحص الحقيقي اتقرا ($($rep.Length) حرف)"
  } else {
    Fail "تقرير الفحص مش جاهز أو مش مفهوم: $($rep.Substring(0, [Math]::Min(120, $rep.Length)))"
  }
  # لازم يكون فيه قياسات فعلية، مش تقرير فاضي.
  if ($rep -match "القياسات:") { Pass "التقرير فيه قسم القياسات" } else { Fail "التقرير مفيهوش قسم قياسات" }
} catch {
  Fail "مسار الفحص: $($_.Exception.Message)"
}

# ---------- 3) النسخة الاحتياطية: مكان صريح، ورفض D: ----------
try {
  $dst = Join-Path $Work "backup-dst"
  New-Item -ItemType Directory -Force -Path $dst | Out-Null
  $docs = Join-Path $env:USERPROFILE "Documents"
  New-Item -ItemType Directory -Force -Path $docs | Out-Null
  "e2e file one" | Set-Content (Join-Path $docs "e2e-one.txt")
  "e2e file two" | Set-Content (Join-Path $docs "e2e-two.txt")

  $r = Api "POST" "/api/backup/dest" @{ dst = "D:\Backups" }
  if ($r.ok -eq $false -and $r.why -match "مستثنى") {
    Pass "القرص D: اترفض كمكان نسخة: $($r.why)"
  } else {
    Fail "القرص D: ما اترفضش زي المتوقع: $($r | ConvertTo-Json -Compress)"
  }

  $r = Api "POST" "/api/backup/dest" @{ dst = $dst }
  if ($r.ok -eq $true) { Pass "مكان النسخة الصريح اتحفظ: $dst" } else { Fail "مكان النسخة اترفض: $($r | ConvertTo-Json -Compress)" }

  $plan = Api "GET" "/api/backup/plan"
  Note "plan: $($plan | ConvertTo-Json -Compress)"
  if ($plan.ok -eq $true -and [int]$plan.files -gt 0) { Pass "الخطة شافت $($plan.files) ملف للنسخ" } else { Fail "الخطة مش سليمة" }

  $run = Api "POST" "/api/backup/run" @{}
  if ($run.ok -eq $true) { Pass "النسخة الاحتياطية اتنفذت وتحققت" } else { Fail "النسخة فشلت: $($run | ConvertTo-Json -Compress)" }

  $made = Get-ChildItem -Path $dst -Directory -Filter "LaptopToolbox-backup-*" -ErrorAction SilentlyContinue
  if ($made) {
    $n = (Get-ChildItem -Path $made[0].FullName -Recurse -File | Measure-Object).Count
    if ($n -gt 0) { Pass "الملفات وصلت فعلًا: $n ملف في $($made[0].Name)" } else { Fail "مجلد النسخة موجود بس فاضي" }
  } else {
    Fail "مفيش مجلد نسخة في المكان اللي اخترناه"
  }
} catch {
  Fail "مسار النسخة الاحتياطية: $($_.Exception.Message)"
}

# ---------- 4) التحديث: مانيفست حي، تنزيل، وبصمة ----------
try {
  $notice = Api "GET" "/api/update/notice"
  Note "notice: $($notice | ConvertTo-Json -Compress)"
  if ($notice.current) { Pass "البرنامج بيقول نسخته الحالية: $($notice.current)" } else { Fail "مفيش رقم نسخة من البرنامج" }

  $chk = Api "POST" "/api/update/check" @{}
  Note "check: $($chk | ConvertTo-Json -Compress)"
  if ($chk.ok -eq $true) {
    Pass "فيه تحديث أحدث معلن: $($chk.version) (الحالي $($chk.current))"
    $tmp = Join-Path $Work "manifest-exe.exe"
    Invoke-WebRequest -Uri $chk.url -OutFile $tmp -UseBasicParsing -TimeoutSec 300
    $h = (Get-FileHash -Path $tmp -Algorithm SHA256).Hash.ToLower()
    $size = (Get-Item $tmp).Length
    if ($h -eq $chk.sha256.ToLower() -and $size -eq [int64]$chk.size) {
      Pass "الملف اللي المانيفست بيشاور عليه اتنزّل وبصمته وحجمه مطابقين"
    } else {
      Fail "بصمة/حجم الملف المنزّل مش مطابق للمانيفست ($h / $size)"
    }
  } elseif ($chk.upToDate -eq $true) {
    Pass "المانيفست الحي اتحقق والنسخة الحالية مش أقدم منه: $($chk.why)"
  } else {
    Fail "فحص التحديث فشل: $($chk | ConvertTo-Json -Compress)"
  }
} catch {
  Fail "مسار التحديث: $($_.Exception.Message)"
}

# ---------- 5) قفل البرنامج ----------
try { Api "POST" "/api/quit" @{} | Out-Null } catch {}
Start-Sleep -Seconds 2
if (-not $p.HasExited) { try { Stop-Process -Id $p.Id -Force } catch {} }

Write-Host "---- summary: $($script:fail) failure(s) ----"
if ($script:fail -gt 0) { exit 1 }
exit 0
