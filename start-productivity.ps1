Set-Location -LiteralPath $PSScriptRoot

Start-Job -ScriptBlock {
    Start-Sleep -Seconds 2
    Start-Process "http://127.0.0.1:8080/"
} | Out-Null

go run .
