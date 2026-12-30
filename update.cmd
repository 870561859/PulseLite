@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
set "next=PulseLite-build-%RANDOM%-%RANDOM%.exe"
set "onMain="
for /f "delims=" %%B in ('git symbolic-ref --quiet --short HEAD') do if "%%B"=="main" set "onMain=1"
rem Parse the complete command group before pull can replace this script.
(
    if not defined onMain (
        echo Please switch to the main branch first.
        goto failed
    )
    git diff --quiet HEAD -- || (
        echo Please commit or stash your changes first.
        goto failed
    )
    for /f "delims=" %%F in ('git ls-files --others --exclude-standard') do (
        echo Please move or commit untracked files first.
        goto failed
    )
    go version || goto failed
    git pull --ff-only origin main || goto failed
    git diff --quiet HEAD origin/main -- || (
        echo Local code differs from origin/main. Please review it first.
        goto failed
    )
    go test -mod=readonly ./... || goto failed
    if exist "%next%" goto failed
    go build -mod=readonly -trimpath -ldflags="-s -w -H windowsgui" -o "%next%" . || goto failed
    move /y "%next%" PulseLite.exe >nul || (
        del /q "%next%"
        echo Close PulseLite.exe and try again.
        goto failed
    )
    echo PulseLite.exe is ready.
    git log -1 --oneline
    if /i not "%~1"=="--no-pause" pause
    exit /b 0
)
:failed
echo Update failed. Check the messages above.
if /i not "%~1"=="--no-pause" pause
exit /b 1
