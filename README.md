<p align="center"><img src="docs/logo.svg" width="128" alt="Logo de RepoRadar"></p>
<h1 align="center">RepoRadar</h1>
<p align="center">Un panel que analiza tus repositorios de GitHub y te dice cuáles necesitan atención.</p>

![Panel de RepoRadar con datos de ejemplo](docs/captura.png)

## Qué detecta

- **Proyectos abandonados**: más de 6 meses sin cambios es «parado»; más de un año, «abandonado».
- **Código duplicado**: bloques de 10 líneas o más repetidos dentro de un repositorio o entre varios.
- **Dependencias obsoletas**: npm, PyPI, Go, crates.io, NuGet y Packagist, con avisos de seguridad de [OSV](https://osv.dev).
- **Errores**: claves a la vista, archivos `.env`, conflictos de Git sin resolver, JSON y Go mal escritos.
- **Mejoras**: README, licencia, pruebas, `.gitignore`, descripción, archivos grandes y tareas pendientes.

La lista se puede copiar entera, línea a línea o guardar como `.md`.

No compila ni ejecuta tu código: los errores de lógica o de sintaxis en lenguajes distintos de Go y JSON no se detectan.

## Instalar (Windows 10 y 11)

1. Descarga `RepoRadar-Instalar.exe` desde [Releases](../../releases/latest).
2. El instalador no está firmado. Si Windows avisa, pulsa **Más información** y **Ejecutar de todas formas**.
3. Se abre en tu navegador predeterminado. Sigue los dos pasos para conectar tu cuenta con un token de solo lectura.

Al cerrar la pestaña, el programa se apaga solo (tarda menos de un minuto). Durante un análisis sigue en marcha.

## Privacidad

- El análisis se hace en tu PC; el código se procesa en memoria y no se guarda.
- El token se guarda cifrado con tu cuenta de Windows y solo se envía a GitHub.
- Para revisar versiones y fallos de seguridad se envían **nombres y versiones de paquetes** (también de repositorios privados) a sus registros públicos y a OSV.
- El último informe se guarda en `%APPDATA%\RepoRadar`.

## Publicar una versión

Cambia el número del archivo `VERSION` y súbelo a `main`. GitHub compila, pasa las pruebas y crea el release.

## Compilar a mano

Con Go 1.24, MinGW (`windres`) y NSIS, en Linux o WSL:

```sh
sh compilar.sh
```

## Licencia

[MIT](LICENSE)
