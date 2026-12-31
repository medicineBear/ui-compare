@echo off
setlocal
pushd "%~dp0" || exit /b 1
where go >nul 2>nul || (echo Go 1.26 is required. & goto fail)
where pnpm >nul 2>nul || (echo Node.js and pnpm are required. & goto fail)
set "GOOS=windows"
set "GOARCH=amd64"
set "CGO_ENABLED=0"
if not exist bin mkdir bin || goto fail
echo [1/3] Building the frontend...
call pnpm --dir frontend install --frozen-lockfile || goto fail
call pnpm --dir frontend build || goto fail
call pnpm --dir frontend test || goto fail
echo [2/3] Testing local examples and browser scripts...
node tests\probe.cjs || goto fail
go test -mod=readonly -count=1 -tags production ./... || goto fail
go test -mod=readonly -count=1 -run TestDevProxyKeepsScenarioAPI . || goto fail
echo [3/3] Building Windows x64...
go build -mod=readonly -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin\UICompare.exe . || goto fail
for %%F in (bin\UICompare.exe) do echo Built: "%%~fF" (%%~zF bytes)
echo Verify Edge binding, preview, offline comparison and reports on Windows with WebView2 before distribution.
popd
exit /b 0
:fail
echo Build failed. Do not distribute an earlier EXE.
popd
exit /b 1
