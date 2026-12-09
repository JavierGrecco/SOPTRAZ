# Informe de inicio de Windows

**Estado:** prototipo read-only en PR #142.  
**Comando:** `soptraz windows-startup-report [--json]`.

## Qué consulta

La primera y segunda fase enumeran nombres y metadatos de las siguientes fuentes de inicio:

- `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
- `HKCU\Software\Microsoft\Windows\CurrentVersion\RunOnce`
- `HKLM\Software\Microsoft\Windows\CurrentVersion\Run`
- `HKLM\Software\Microsoft\Windows\CurrentVersion\RunOnce`

En Windows x64 y ARM64, las claves de equipo se consultan en las vistas de registro de 64 y 32 bits. Las claves HKCU se tratan como compartidas. En otros targets se inspecciona la vista nativa disponible.

El adaptador abre las claves con permiso `KEY_QUERY_VALUE`. Enumera nombres y usa la consulta de tipo de valor sin buffer de datos; no lee el contenido que Windows ejecutaría. Las claves con más de 512 valores se omiten y el informe pasa a `partial`.

También resuelve `FOLDERID_Startup` (usuario actual) y `FOLDERID_CommonStartup` (equipo) con `windows.KnownFolderPath`, que utiliza `SHGetKnownFolderPath`. La API devuelve la ubicación configurada en Windows, por lo que se respetan carpetas redirigidas; SOPTRAZ no construye rutas ni crea directorios. Antes de abrir cada ubicación se comprueba que pertenezca a una unidad local: carpetas UNC, unidades de red mapeadas y tipos de unidad desconocidos se omiten para evitar actividad de red. Se enumera solo el primer nivel, hasta 512 archivos regulares por carpeta y hasta el límite global de 512 entradas del informe. Se omiten directorios, enlaces simbólicos y elementos no regulares. No se leen contenidos ni se resuelven accesos directos (`.lnk`/`.url`).

## Cómo interpretar el resultado

- `Run` identifica una entrada declarada para iniciar repetidamente al iniciar sesión.
- `RunOnce` identifica una entrada declarada de ejecución única.
- La presencia de un valor **no demuestra** que esté habilitado efectivamente, que Windows haya llegado a ejecutarlo, ni que el programa continúe activo.
- La enumeración no revela el orden efectivo de ejecución ni resuelve variables de entorno, aplicaciones dependientes o la política de inicio de la organización.
- Un tipo de valor inesperado se muestra como metadato; no se interpreta como comando válido.
- Una clave ausente no equivale a un error. Los permisos denegados, metadatos no disponibles, cancelaciones y límites se conservan como cobertura parcial o desconocida.

## Privacidad y seguridad

No se consulta la identidad de la cuenta ni se leen comandos, argumentos, variables de entorno, rutas ejecutables, datos de valor o contenido de archivos. Los nombres de las entradas del registro y de los archivos son texto arbitrario y podrían incluir información personal; se muestran saneados, limitados a 128 caracteres y sin rutas completas. Revisar el informe antes de compartirlo. Los valores del registro nunca se convierten en procesos. No se usa PowerShell, `cmd.exe`, `reg.exe`, shell, ni tareas externas. No se inicia, detiene, deshabilita ni elimina nada; `execution_enabled=false` y `mutations_applied=false`.

## Qué queda fuera

Esta fase no cubre:

- `StartupApproved` ni el estado de habilitación efectivo que muestra la interfaz de Windows.
- Tareas programadas (incluidos triggers de inicio de sesión/arranque).
- Aplicaciones UWP/StartupTask, servicios por usuario ni extensiones de inicio.
- Procesos residentes, consumo de CPU/I/O por intervalo, duración de arranque ni impacto medido.

La etapa siguiente es agregar tareas programadas mediante Task Scheduler COM de solo lectura, leyendo `Enabled` y los tipos reales de trigger `BOOT`/`LOGON` sin deducirlos por el nombre de la tarea. Las recomendaciones de deshabilitación o eliminación requieren además M1.4, supervisor M1.5, estado previo y rollback verificable; este informe no habilita esas acciones.

## Pruebas pendientes

La CI compila y ejecuta tests en Windows y otras plataformas. Antes de declarar cobertura completa hacen falta fixtures/VM de Windows para claves ausentes, permisos limitados, valores con tipos inesperados, vistas WOW64, carpetas redirigidas o inaccesibles, rutas UNC/unidades remotas, enlaces/reparse points y límites de enumeración. La CI verde no prueba una matriz de políticas corporativas ni demuestra qué programas se ejecutaron al iniciar sesión.
