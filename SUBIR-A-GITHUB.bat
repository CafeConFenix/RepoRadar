@echo off
chcp 65001 >nul
cd /d "%~dp0"
where git >nul 2>&1 || (echo Instala Git desde https://git-scm.com y vuelve a ejecutar esto. & pause & exit /b 1)
echo Crea antes un repositorio VACIO en https://github.com/new (sin README ni licencia).
set /p URL=Pega la direccion del repositorio (https://github.com/usuario/RepoRadar.git): 
if not exist .git git init -b main
git add -A
git commit -m "RepoRadar 1.0.0" || (echo No se pudo crear el commit. Configura git config user.name y user.email. & pause & exit /b 1)
git remote remove origin >nul 2>&1
git remote add origin "%URL%"
git push -u origin main || (echo No se pudo subir. & pause & exit /b 1)
echo.
echo Subido. En unos minutos el release aparecera en la pestana Releases.
pause
