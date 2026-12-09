# Informe de inicio de Windows

**Estado:** prototipo read-only en PR #142; incluye correlación conservadora con StartupApproved.  
**Comando:** `soptraz windows-startup-report [--json]`.

## Qué consulta

La primera y segunda fase enumeran nombres y metadatos de las siguientes fuentes de inicio:

- `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
- `HKCU\Software\Microsoft\Windows\CurrentVersion\RunOnce`
- `HKLM\Software\Microsoft\Windows\CurrentVersion\Run`
- `HKLM\Software\Microsoft\Windows\CurrentVersion\RunOnce`

En Windows x64 y ARM64, las claves de equipo se consultan en las vistas de registro de 64 y 32 bits. Las claves HKCU se tratan como compartidas. En otros targets se inspecciona la vista nativa disponible.

## Estado registrado en StartupApproved

Para entradas `Run` y elementos de las carpetas Startup, el informe intenta correlacionar el nombre con `Explorer\\StartupApproved\\Run`, `Run32` o `StartupFolder`, según hive, alcance y vista. No lo interpreta como prueba de que Windows haya ejecutado el elemento ni como una evaluación completa de todas las políticas del usuario.

El formato binario no está publicado como contrato estable por Microsoft. Solo acepta `REG_BINARY` de exactamente 12 bytes, con los tres bytes reservados conocidos en cero y un primer byte observado reconocido: `0x02` o `0x06` significa habilitado; `0x03` o `0x07`, deshabilitado. Esos marcadores se admiten para las fuentes `Run` y `StartupFolder`/`Run32`; no se asignan códigos diferentes según el tipo de entrada. Cualquier otro tamaño, tipo, byte reservado o código queda como `unknown`. El resto del valor, incluida la marca temporal FILETIME, se descarta y nunca se incluye en el JSON. La interpretación está contrastada con observaciones comunitarias/forenses, no con un contrato binario publicado por Microsoft.

El campo `approval_state` puede ser `enabled`, `disabled`, `not_recorded`, `unknown` o `not_applicable`. `not_recorded` significa que la clave consultada no contiene un valor con ese nombre; **no equivale a habilitado**. La correlación HKLM/vistas de 32 bits requiere fixtures reales adicionales, por lo que se presenta como observación de registro y no como verdad universal de inicio.

Referencias: [Microsoft Learn — Run and RunOnce Registry Keys](https://learn.microsoft.com/en-us/windows/win32/setupapi/run-and-runonce-registry-keys) (documenta Run/RunOnce, no StartupApproved); [Electron issue #20122](https://github.com/electron/electron/issues/20122) (observación del estado en Windows 10); [unknownutility — decisiones sobre StartupApproved](https://github.com/unknownaimer/unknownutility/blob/main/docs/DECISIONS.md#10-startup-entries-and-debloat), [Windows Incident Response — StartupApproved Run](https://windowsir.blogspot.com/2022/07/startupapprovedrun-pt-ii.html) y [Windows Forensics — Startup Programs](https://www.windowsforensics.app/en/artifacts/run-keys-startup-folders) (referencias comunitarias, no contratos de Microsoft).

El adaptador abre las claves con permiso `KEY_QUERY_VALUE`. Enumera nombres y usa la consulta de tipo de valor sin buffer de datos; no lee el contenido que Windows ejecutaría. Las claves con más de 512 valores se omiten y el informe pasa a `partial`.

También resuelve `FOLDERID_Startup` (usuario actual) y `FOLDERID_CommonStartup` (equipo) con `windows.KnownFolderPath`, que utiliza `SHGetKnownFolderPath`. La API devuelve la ubicación configurada en Windows, por lo que se respetan carpetas redirigidas; SOPTRAZ no construye rutas ni crea directorios. Antes de abrir cada ubicación se comprueba que pertenezca a una unidad local: carpetas UNC, unidades de red mapeadas y tipos de unidad desconocidos se omiten para evitar actividad de red. Se enumera solo el primer nivel, hasta 512 archivos regulares por carpeta y hasta el límite global de 512 entradas del informe. Se omiten directorios, enlaces simbólicos y elementos no regulares. No se leen contenidos ni se resuelven accesos directos (`.lnk`/`.url`).

El adaptador consulta el Task Scheduler 2.0 local mediante `Schedule.Service` y COM. Recorre la raíz y subcarpetas hasta 128 carpetas y 4096 intentos de inspección de tareas, e incluye tareas ocultas (`TASK_ENUM_HIDDEN`). Solo agrega tareas con triggers `BOOT` (arranque del equipo) o `LOGON` (inicio de sesión), hasta 512 tareas incluidas y 256 triggers revisados por tarea. De cada tarea lee solo `Name` y `IRegisteredTask.Enabled`; de cada trigger consulta `ITrigger.Type` y `ITrigger.Enabled`. No se incluye la ruta interna de la carpeta ni se inspeccionan acciones/XML/principal. Si una tarea no se puede clasificar o algún trigger no se puede leer, queda contada como no clasificada o parcial y no se supone que esté deshabilitada.

La inicialización COM queda restringida a un hilo de SO bloqueado y balancea cada inicialización exitosa con `CoUninitialize`; intenta STA si el hilo rechaza MTA por un apartamento previo incompatible. La enumeración comprueba cancelación entre llamadas COM, pero una llamada COM nativa individual no puede interrumpirse a mitad de ejecución. No se conecta a servidores remotos ni aporta credenciales.

## Cómo interpretar el resultado

- `Run` identifica una entrada declarada para iniciar repetidamente al iniciar sesión.
- `RunOnce` identifica una entrada declarada de ejecución única.
- La presencia de un valor **no demuestra** que esté habilitado efectivamente, que Windows haya llegado a ejecutarlo, ni que el programa continúe activo.
- En tareas programadas, `Enabled` de la tarea y `Enabled` de cada trigger son estados distintos. Una tarea deshabilitada no se interpreta como activa aunque su trigger individual esté habilitado.
- Los campos `boot_trigger_enabled_known` y `logon_trigger_enabled_known` distinguen un cero confirmado de un estado desconocido. Un error al consultar un trigger nunca se convierte en “deshabilitado”.
- `unclassified_tasks` cuenta tareas cuya definición, nombre o triggers no pudieron consultarse lo suficiente para saber si corresponden a inicio.
- `BOOT` y `LOGON` se obtienen del tipo real del trigger, no del nombre de la tarea. Otras clases de triggers no se listan en este informe.
- La enumeración no revela el orden efectivo de ejecución ni resuelve variables de entorno, aplicaciones dependientes o la política de inicio de la organización.
- Un tipo de valor inesperado se muestra como metadato; no se interpreta como comando válido.
- Una clave ausente no equivale a un error. Los permisos denegados, metadatos no disponibles, cancelaciones y límites se conservan como cobertura parcial o desconocida.

## Privacidad y seguridad

No se consulta la identidad de la cuenta ni se leen comandos, argumentos, variables de entorno, rutas ejecutables, acciones, XML de tareas, principal/usuario configurado, historial, datos de valor de Run/RunOnce o contenido de archivos. Solo se leen y descartan 12 bytes de estado de StartupApproved cuando el tamaño y tipo coinciden exactamente. La llamada COM se realiza localmente con el contexto actual; no se establecen credenciales ni servidor remoto. Los nombres de entradas, archivos y tareas son texto arbitrario y podrían incluir información personal; se muestran saneados y limitados a 128 caracteres. No se publican las rutas internas de tareas ni rutas completas de archivos. Revisar el informe antes de compartirlo. No se usa PowerShell, `cmd.exe`, `reg.exe`, shell ni ejecutables de tareas. El adaptador no llama a `Run`, `RegisterTask`, `DeleteTask`, `Stop` ni a setters de estado; no inicia, detiene, deshabilita ni elimina tareas. `execution_enabled=false` y `mutations_applied=false`.

## Qué queda fuera

Esta fase no cubre:

- El estado efectivo cuando intervienen otras cuentas, políticas de dominio/MDM, paquetes o fuentes que no se correlacionan con estas claves.
- Tareas programadas con triggers que no sean `BOOT` o `LOGON`.
- El estado de ejecución, la última ejecución, la próxima ejecución y los resultados de tareas.
- Aplicaciones UWP/StartupTask, servicios por usuario ni extensiones de inicio.
- Procesos residentes, consumo de CPU/I/O por intervalo, duración de arranque ni impacto medido.

La siguiente fase será el inventario específico de aplicaciones empaquetadas UWP/StartupTask (sin asumir que la API por aplicación permite enumerar todas las tareas del equipo), y luego los procesos residentes y las mediciones por intervalo. Las recomendaciones de deshabilitación o eliminación requieren además M1.4, supervisor M1.5, estado previo y rollback verificable; este informe no habilita esas acciones.

## Pruebas pendientes

La nueva matriz CI debe compilar el adaptador COM en Windows y ejecutar una prueba de humo local de solo lectura; los tests portables cubren normalización, saneamiento y estados desconocidos. Antes de declarar cobertura completa hacen falta VM/fixtures Windows reales para servicio Task Scheduler detenido, permisos parciales en carpetas/tareas, tareas ocultas, tareas con múltiples triggers, estados de habilitación mixtos, tipos desconocidos, colecciones grandes y cambios durante la enumeración. La cancelación se comprueba entre llamadas COM, pero una llamada COM nativa individual no puede interrumpirse a mitad de ejecución. La matriz automatizada no sustituye esas pruebas de instalación ni demuestra qué programas se ejecutaron al iniciar sesión.
