# merge_project.ps1
# Usage: .\merge_project.ps1 -RootDir "C:\path"
# Default extensions: go, mod, work, md
param(
    [string]$RootDir = ".",
    [string]$Ext = "go,mod,work,sum,md"
)

$RootDir = (Resolve-Path $RootDir).Path
$RootName = Split-Path $RootDir -Leaf
$OutputFile = "merged.txt"
$OutputPath = Join-Path (Get-Location) $OutputFile
$ScriptName = Split-Path $PSCommandPath -Leaf

# Common directories to skip (noise / build artifacts / vcs)
$ExcludeDirs = @(".git", "node_modules", "vendor", "__pycache__", ".venv", "venv", "dist", "build", ".idea", ".vscode")
# Files to skip (the output file itself and this script)
$ExcludeFiles = @($OutputFile, $ScriptName)

if (Test-Path $OutputPath) { Remove-Item $OutputPath }

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$sb = New-Object System.Text.StringBuilder

# ---------- Part 1: Project tree structure ----------
[void]$sb.AppendLine("*** Project Structure ***")
[void]$sb.AppendLine()
[void]$sb.AppendLine("$RootName/")

function Build-Tree {
    param(
        [string]$Dir,
        [string]$Prefix
    )
    $entries = Get-ChildItem -LiteralPath $Dir -Force |
        Where-Object {
            ($ExcludeDirs -notcontains $_.Name) -and
            (-not ($_.PSIsContainer -eq $false -and $ExcludeFiles -contains $_.Name))
        } |
        Sort-Object { -not $_.PSIsContainer }, Name

    $count = $entries.Count
    $i = 0
    foreach ($entry in $entries) {
        $i++
        $isLast = ($i -eq $count)
        $connector = if ($isLast) { "+-- " } else { "|-- " }
        $newPrefix = if ($isLast) { "$Prefix    " } else { "$Prefix|   " }

        if ($entry.PSIsContainer) {
            [void]$sb.AppendLine("$Prefix$connector$($entry.Name)/")
            Build-Tree -Dir $entry.FullName -Prefix $newPrefix
        } else {
            [void]$sb.AppendLine("$Prefix$connector$($entry.Name)")
        }
    }
}

Build-Tree -Dir $RootDir -Prefix ""

[void]$sb.AppendLine()
[void]$sb.AppendLine()

# ---------- Part 2: File contents ----------
# Build a regex pattern to exclude noise directories
$excludeDirPattern = ($ExcludeDirs | ForEach-Object { [regex]::Escape($_) }) -join '|'
$excludeDirRegex = "\\($excludeDirPattern)\\"

# Get all files, filtered by extension list (default: go, mod, work, md)
if ($Ext -eq "*") {
    $files = Get-ChildItem -Path $RootDir -Recurse -File
} else {
    $extList = $Ext -split ',' | ForEach-Object { $_.Trim().TrimStart('.') }
    $files = Get-ChildItem -Path $RootDir -Recurse -File | Where-Object {
        $extList -contains $_.Extension.TrimStart('.')
    }
}

$files = $files | Where-Object {
    ($_.FullName -notmatch $excludeDirRegex) -and
    ($ExcludeFiles -notcontains $_.Name)
} | Sort-Object FullName

foreach ($file in $files) {
    $relPath = $file.FullName.Substring($RootDir.Length + 1) -replace '\\', '/'
    $content = Get-Content -Path $file.FullName -Raw -Encoding UTF8

    [void]$sb.AppendLine("*** ~ $RootName/$relPath ***")
    [void]$sb.AppendLine()
    [void]$sb.Append($content)
    [void]$sb.AppendLine()
    [void]$sb.AppendLine()
}

[System.IO.File]::WriteAllText($OutputPath, $sb.ToString(), $utf8NoBom)

Write-Host "Done. Output written to: $OutputFile"