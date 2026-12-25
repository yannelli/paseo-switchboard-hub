$ErrorActionPreference = 'Stop'
$file = Join-Path $PSScriptRoot '../setup.ps1'
$source = Get-Content -Raw -LiteralPath $file
$script = [scriptblock]::Create($source)
$target = $script.Ast.Find({
    param($node)
    $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Get-WindowsTarget'
}, $true)
. ([scriptblock]::Create($target.Extent.Text))

function Check-Target($Machine, $Native, $Process, $Expected) {
    $actual = Get-WindowsTarget $Machine $Native $Process
    if ($actual -ne $Expected) { throw "Expected $Expected, got $actual" }
}

Check-Target 'AMD64' $null 'x86' 'amd64'
Check-Target 'ARM64' $null 'AMD64' 'arm64'
Check-Target $null 'AMD64' 'x86' 'amd64'
Check-Target $null 'ARM64' 'AMD64' 'arm64'
Check-Target $null $null 'AMD64' 'amd64'
Check-Target $null $null 'arm64' 'arm64'
foreach ($arch in @('x86', 'ARM', $null)) {
    try {
        Get-WindowsTarget $null $null $arch
        throw "Accepted unsupported architecture: $arch"
    } catch {
        if ($_.Exception.Message -notlike 'Unsupported Windows architecture*') { throw }
    }
}
Write-Output 'Windows architecture checks passed.'
