@echo off
setlocal
cd /d "%~dp0" || goto failed
set "PORT=3100"
node -e "const [major,minor]=process.versions.node.split('.').map(Number); process.exit(major===24 && minor>=14 ? 0 : 1)"
if errorlevel 1 (
  echo Install Node.js 24.18 or a compatible Node.js 24 release first.
  goto failed
)
if not exist node_modules\@electric-sql\pglite\package.json goto install
if not exist node_modules\pg\package.json goto install
if not exist node_modules\@fontsource\ibm-plex-sans\package.json goto install
goto build
:install
call npm.cmd ci --include=dev || goto failed
:build
call npm.cmd run build || goto failed
echo Once the server is listening, open http://127.0.0.1:3100/ in your browser.
echo Keep this window open. Press Ctrl+C to stop GeoDispatch.
node app\server.js
if errorlevel 1 goto failed
exit /b 0
:failed
echo GeoDispatch could not start. Check the message above.
pause
exit /b 1
