@echo off
setlocal

set "MAKE_SHORTCUT=0"
for %%A in (%*) do (
  if /I "%%~A"=="--shortcut" set "MAKE_SHORTCUT=1"
  if /I "%%~A"=="-shortcut" set "MAKE_SHORTCUT=1"
)

for %%I in ("%~dp0..") do set "ROOT=%%~fI"
set "OUT=%ROOT%\ScrcpyApps.exe"
set "DEX_JAVA=%ROOT%\android\IconHelper.java"
set "DEX_TMP=%ROOT%\android\_dex_tmp"
set "DEX_OUT=%ROOT%\internal\scrcpy\icon-helper.dex"

if not defined JAVAC if defined JAVA_HOME if exist "%JAVA_HOME%\bin\javac.exe" set "JAVAC=%JAVA_HOME%\bin\javac.exe"
if not defined JAVA if defined JAVA_HOME if exist "%JAVA_HOME%\bin\java.exe" set "JAVA=%JAVA_HOME%\bin\java.exe"
if not defined JAR if defined JAVA_HOME if exist "%JAVA_HOME%\bin\jar.exe" set "JAR=%JAVA_HOME%\bin\jar.exe"

if not defined JAVAC for /f "delims=" %%I in ('where javac 2^>nul') do if not defined JAVAC set "JAVAC=%%~fI"
if not defined JAVA for /f "delims=" %%I in ('where java 2^>nul') do if not defined JAVA set "JAVA=%%~fI"
if not defined JAR for /f "delims=" %%I in ('where jar 2^>nul') do if not defined JAR set "JAR=%%~fI"

set "ANDROID_SDK="
if defined ANDROID_HOME if exist "%ANDROID_HOME%" set "ANDROID_SDK=%ANDROID_HOME%"
if not defined ANDROID_SDK if defined ANDROID_SDK_ROOT if exist "%ANDROID_SDK_ROOT%" set "ANDROID_SDK=%ANDROID_SDK_ROOT%"
if not defined ANDROID_SDK if defined LOCALAPPDATA if exist "%LOCALAPPDATA%\Android\Sdk" set "ANDROID_SDK=%LOCALAPPDATA%\Android\Sdk"

if not defined ANDROID_JAR if defined ANDROID_SDK if exist "%ANDROID_SDK%\platforms" (
  for /d %%D in ("%ANDROID_SDK%\platforms\android-*") do (
    if exist "%%~fD\android.jar" set "ANDROID_JAR=%%~fD\android.jar"
  )
)

if not defined D8_JAR if defined ANDROID_SDK if exist "%ANDROID_SDK%\build-tools" (
  for /d %%D in ("%ANDROID_SDK%\build-tools\*") do (
    if exist "%%~fD\lib\d8.jar" set "D8_JAR=%%~fD\lib\d8.jar"
  )
)

where go >nul 2>nul
if errorlevel 1 (
  if exist "%LOCALAPPDATA%\Programs\go\bin\go.exe" (
    set "PATH=%LOCALAPPDATA%\Programs\go\bin;%PATH%"
  ) else (
    echo Go toolchain not found in PATH or "%LOCALAPPDATA%\Programs\go\bin".
    exit /b 1
  )
)

set "CAN_BUILD_DEX=0"
if defined JAVAC if defined JAVA if defined JAR if defined ANDROID_JAR if defined D8_JAR (
  if exist "%DEX_JAVA%" if exist "%JAVAC%" if exist "%JAVA%" if exist "%JAR%" if exist "%ANDROID_JAR%" if exist "%D8_JAR%" (
    set "CAN_BUILD_DEX=1"
  )
)

if "%CAN_BUILD_DEX%"=="1" (
  if exist "%DEX_TMP%" rmdir /s /q "%DEX_TMP%"
  mkdir "%DEX_TMP%\classes"
  "%JAVAC%" -source 8 -target 8 -encoding UTF-8 -cp "%ANDROID_JAR%" -d "%DEX_TMP%\classes" "%DEX_JAVA%"
  if errorlevel 1 (
    echo IconHelper Java compile failed.
    rmdir /s /q "%DEX_TMP%"
    exit /b 1
  )
  "%JAR%" cf "%DEX_TMP%\icon-helper.jar" -C "%DEX_TMP%\classes" .
  if errorlevel 1 (
    echo IconHelper jar failed.
    rmdir /s /q "%DEX_TMP%"
    exit /b 1
  )
  "%JAVA%" -cp "%D8_JAR%" com.android.tools.r8.D8 --min-api 24 --output "%DEX_TMP%" "%DEX_TMP%\icon-helper.jar"
  if errorlevel 1 (
    echo IconHelper d8 failed.
    rmdir /s /q "%DEX_TMP%"
    exit /b 1
  )
  copy /y "%DEX_TMP%\classes.dex" "%DEX_OUT%" >nul
  rmdir /s /q "%DEX_TMP%"
  echo Built: %DEX_OUT%
) else (
  echo Reusing prebuilt %DEX_OUT%; set JAVA_HOME and ANDROID_HOME to rebuild.
)

if not exist "%DEX_OUT%" (
  echo Missing %DEX_OUT%
  exit /b 1
)

pushd "%ROOT%"
call go tool mygo build -skip-installer
set "BUILD_ERR=%errorlevel%"
popd
if not "%BUILD_ERR%"=="0" (
  echo MyGo build failed.
  exit /b %BUILD_ERR%
)

set "BUILT_EXE=%ROOT%\build\windows-amd64\ScrcpyApps.exe"
if not exist "%BUILT_EXE%" (
  echo Missing expected artifact: %BUILT_EXE%
  exit /b 1
)

copy /y "%BUILT_EXE%" "%OUT%" >nul
if errorlevel 1 (
  echo Failed to copy %BUILT_EXE% to %OUT%. Is ScrcpyApps.exe running?
  exit /b 1
)

echo Built: %OUT%
if not "%MAKE_SHORTCUT%"=="1" exit /b 0

powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$ErrorActionPreference='Stop'; $sm=[Environment]::GetFolderPath('Programs'); $lnk=Join-Path $sm 'ScrcpyApps.lnk'; $w=New-Object -ComObject WScript.Shell; $s=$w.CreateShortcut($lnk); $s.TargetPath=$env:OUT; $s.WorkingDirectory=$env:ROOT; $s.IconLocation=$env:OUT + ',0'; $s.Description='ScrcpyApps'; $s.Save(); Write-Host ('Start Menu shortcut updated: ' + $lnk)"
if errorlevel 1 exit /b 1
