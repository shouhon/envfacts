#Requires -Version 7.0

param([switch] $Summary)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $IsWindows) {
    throw 'この検証手順は Windows 用です。'
}

$localGo = Join-Path $PSScriptRoot 'go-local.ps1'
$details = [Collections.Generic.List[string]]::new()
function Write-CheckDetail {
    process {
        if ($Summary) { $details.Add([string]$_) }
        else { $_ }
    }
}

$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $projectRoot
try {
    & (Join-Path $PSScriptRoot 'test-go-local.ps1')
    $releaseTest = Join-Path $PSScriptRoot 'test-release.ps1'
    if ($Summary) { & $releaseTest 6>&1 | Write-CheckDetail }
    else { & $releaseTest }

    $packageDirectories = @(& $localGo list -f '{{.Dir}}' ./... ./testdata/execution-probe)
    if ($LASTEXITCODE -ne 0) {
        throw 'Go パッケージの一覧を取得できませんでした。'
    }

    $goFiles = @($packageDirectories | ForEach-Object {
        Get-ChildItem -LiteralPath $_ -Filter '*.go' -File | ForEach-Object { $_.FullName }
    })
    if ($goFiles.Count -eq 0) {
        throw '検証する Go ファイルがありません。'
    }
    $unformattedFiles = @(& gofmt -l @goFiles)
    if ($LASTEXITCODE -ne 0) {
        throw 'gofmt の実行に失敗しました。'
    }
    if ($unformattedFiles.Count -gt 0) {
        $unformattedFiles | Write-Output
        throw '未整形のファイルがあります。表示されたファイルに gofmt -w を実行してください。'
    }

    & $localGo vet ./... ./testdata/execution-probe
    if ($LASTEXITCODE -ne 0) {
        throw 'go vet に失敗しました。'
    }

    & $localGo test ./... | Write-CheckDetail
    if ($LASTEXITCODE -ne 0) {
        throw 'go test に失敗しました。'
    }

    New-Item -ItemType Directory -Path 'bin' -Force | Out-Null
    & $localGo build -trimpath -buildvcs=false -o bin/envfacts.exe ./cmd/envfacts
    if ($LASTEXITCODE -ne 0) {
        throw 'ビルドに失敗しました。'
    }

    $actualVersion = & .\bin\envfacts.exe --version
    if ($LASTEXITCODE -ne 0) {
        throw 'ビルドした実行ファイルの起動に失敗しました。'
    }
    $versionSource = Get-Content -LiteralPath 'internal/cli/version.go' -Raw
    $versionMatch = [regex]::Match($versionSource, 'const Version = "([0-9]+\.[0-9]+\.[0-9]+)"')
    if (-not $versionMatch.Success -or $actualVersion -cne ('envfacts ' + $versionMatch.Groups[1].Value)) {
        throw '実行ファイルの版番号が正本と一致しません。'
    }
    Write-Output $actualVersion

    & (Join-Path $PSScriptRoot 'acceptance.ps1') | Write-CheckDetail

    Write-Output '整形・静的検査・テスト・ビルド・起動・受入確認が完了しました。'
}
catch {
    # 要約時も、失敗した検査の詳細を再実行なしで確認できるようにする。
    if ($Summary) { $details }
    throw
}
finally {
    Pop-Location
}
