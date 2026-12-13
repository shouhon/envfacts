#Requires -Version 7.0

param(
    [string] $Version = '',
    [string] $Repo = 'shouhon/envfacts'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $IsWindows) {
    throw 'この配布物確認は Windows 用です。'
}

$projectRoot = Split-Path -Parent $PSScriptRoot
if (-not $Version) {
    $versionSource = Get-Content -LiteralPath (Join-Path $projectRoot 'internal/cli/version.go') -Raw
    $versionMatch = [regex]::Match($versionSource, 'const Version = "([0-9]+\.[0-9]+\.[0-9]+)"')
    if (-not $versionMatch.Success) {
        throw 'internal/cli/version.go から版番号を取得できませんでした。'
    }
    $Version = $versionMatch.Groups[1].Value
}
if ($Version -cnotmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "版番号の形式が不正です: $Version"
}

$tag = "v$Version"
$archiveName = "envfacts-$Version-windows-amd64.zip"
$cacheRoot = [IO.Path]::GetFullPath((Join-Path $projectRoot '.cache'))
$work = Join-Path $cacheRoot ("verify-release-$Version-" + [guid]::NewGuid().ToString('N'))

function Assert-Verify([bool] $Condition, [string] $Message) {
    if (-not $Condition) { throw $Message }
}

function Invoke-Gh([string[]] $Arguments) {
    $output = & gh @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw ('gh コマンドの実行に失敗しました: gh ' + ($Arguments -join ' '))
    }
    return $output
}

try {
    New-Item -ItemType Directory -Path $work -Force | Out-Null

    $release = (Invoke-Gh @('release', 'view', $tag, '--repo', $Repo, '--json', 'tagName,isDraft,targetCommitish,url,assets')) | ConvertFrom-Json
    Assert-Verify ($release.tagName -ceq $tag) "Releaseのタグが一致しません: $($release.tagName)"
    Assert-Verify (-not $release.isDraft) "Release $tag は下書きのままです。"

    $null = Invoke-Gh @('release', 'download', $tag, '--repo', $Repo, '--dir', $work, '--clobber')

    $zipPath = Join-Path $work $archiveName
    $manifestPath = Join-Path $work 'envfacts.json'
    $checksumsPath = Join-Path $work 'checksums.txt'
    foreach ($required in @($zipPath, $manifestPath, $checksumsPath)) {
        Assert-Verify (Test-Path -LiteralPath $required -PathType Leaf) "公開ファイルが不足しています: $(Split-Path -Leaf $required)"
    }

    $zipHash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
    $manifestHash = (Get-FileHash -LiteralPath $manifestPath -Algorithm SHA256).Hash.ToLowerInvariant()

    $zipAsset = @($release.assets | Where-Object { $_.name -ceq $archiveName })[0]
    $manifestAsset = @($release.assets | Where-Object { $_.name -ceq 'envfacts.json' })[0]
    Assert-Verify ($null -ne $zipAsset -and $null -ne $manifestAsset) 'Release の添付ファイル一覧に ZIP または envfacts.json がありません。'
    Assert-Verify ($zipAsset.digest -ceq "sha256:$zipHash") "ZIP の SHA-256 が Release の報告値と一致しません。"
    Assert-Verify ($manifestAsset.digest -ceq "sha256:$manifestHash") "envfacts.json の SHA-256 が Release の報告値と一致しません。"

    $checksumLines = @(Get-Content -LiteralPath $checksumsPath | Where-Object { $_.Trim() -ne '' })
    Assert-Verify ($checksumLines -ccontains "$zipHash  $archiveName") 'checksums.txt の ZIP ハッシュが一致しません。'
    Assert-Verify ($checksumLines -ccontains "$manifestHash  envfacts.json") 'checksums.txt の envfacts.json ハッシュが一致しません。'

    $manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
    Assert-Verify ($manifest.version -ceq $Version) "envfacts.json の版番号が一致しません: $($manifest.version)"
    Assert-Verify ($manifest.architecture.'64bit'.hash -ceq $zipHash) 'envfacts.json の ZIP ハッシュが一致しません。'
    Assert-Verify ($manifest.architecture.'64bit'.url -ceq "https://github.com/$Repo/releases/download/$tag/$archiveName") 'envfacts.json の URL が一致しません。'

    $mainBucketEncoded = (Invoke-Gh @('api', "repos/$Repo/contents/bucket/envfacts.json?ref=main", '--jq', '.content')) -join ''
    $mainBucketText = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String(($mainBucketEncoded -replace '\s+', '')))
    $mainBucket = $mainBucketText | ConvertFrom-Json
    if ($mainBucket.version -ceq $Version) {
        Assert-Verify ($mainBucket.architecture.'64bit'.hash -ceq $zipHash) 'main の bucket/envfacts.json のハッシュが公開 ZIP と一致しません。'
        $bucketSyncStatus = 'main の bucket/envfacts.json と一致'
    }
    else {
        $bucketSyncStatus = "main の bucket/envfacts.json は別版（$($mainBucket.version)）"
    }

    $extractDir = Join-Path $work 'extracted'
    Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir
    $files = @(Get-ChildItem -LiteralPath $extractDir -Recurse -File | Sort-Object Name | ForEach-Object Name)
    Assert-Verify (($files -join ',') -ceq 'envfacts.exe,LICENSE,README.md') ('ZIP の収録ファイルが想定外です: ' + ($files -join ', '))

    $exe = Join-Path $extractDir 'envfacts.exe'
    $exeHash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLowerInvariant()
    $actualVersion = (& $exe --version | Out-String).Trim()
    Assert-Verify ($LASTEXITCODE -eq 0 -and $actualVersion -ceq "envfacts $Version") "公開実行ファイルの --version が一致しません: $actualVersion"
    $null = & $exe --help
    Assert-Verify ($LASTEXITCODE -eq 0) '公開実行ファイルの --help が失敗しました。'

    $probeDir = Join-Path $work 'probe'
    $probeBin = Join-Path $probeDir 'bin'
    New-Item -ItemType Directory -Path $probeBin -Force | Out-Null
    New-Item -ItemType File -Path (Join-Path $probeBin 'sample.ps1') -Force | Out-Null
    $recordPath = Join-Path $probeDir 'scan.json'
    $oldPath = $env:PATH
    $oldExt = $env:PATHEXT
    try {
        $env:PATH = $probeBin
        $env:PATHEXT = ''
        $scanOut = & $exe scan --path-only --command sample --output $recordPath --json
        $scanCode = $LASTEXITCODE
        Assert-Verify ($scanCode -eq 0) "公開実行ファイルの scan が失敗しました: 終了コード $scanCode"
        $scan = $scanOut | ConvertFrom-Json
        Assert-Verify ($scan.status -ceq 'complete' -and $scan.commands[0].candidates[0].extension_priority -eq 1) '公開実行ファイルの scan 結果が不正です。'
    }
    finally {
        $env:PATH = $oldPath
        $env:PATHEXT = $oldExt
    }
    $diffOut = & $exe diff --before $recordPath --after $recordPath --json
    $diffCode = $LASTEXITCODE
    Assert-Verify ($diffCode -eq 0) "公開実行ファイルの diff が失敗しました: 終了コード $diffCode"
    $diff = $diffOut | ConvertFrom-Json
    Assert-Verify ($diff.status -ceq 'unchanged') "公開実行ファイルの diff 状態が不正です: $($diff.status)"

    Write-Output "公開配布物の検証に成功しました: $actualVersion（タグ: $tag、対象コミット: $($release.targetCommitish)）"
    Write-Output "ZIP: $archiveName（$((Get-Item -LiteralPath $zipPath).Length) バイト、SHA-256: $zipHash）"
    Write-Output "実行ファイル SHA-256: $exeHash"
    Write-Output "Scoop定義: $bucketSyncStatus"
}
finally {
    $cleanupPath = [IO.Path]::GetFullPath($work)
    if ([IO.Path]::GetDirectoryName($cleanupPath) -cne $cacheRoot -or -not [IO.Path]::GetFileName($cleanupPath).StartsWith('verify-release-')) {
        throw '一時ディレクトリの除去先が想定範囲外です。'
    }
    if (Test-Path -LiteralPath $cleanupPath) {
        Remove-Item -LiteralPath $cleanupPath -Recurse -Force
    }
}
