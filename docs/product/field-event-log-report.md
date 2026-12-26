# Informe local de eventos del sistema

Comando: soptraz event-log-report [--hours 1..168] [--limit 1..500] [--json]  
Integración: pc-check incorpora el resumen de eventos del sistema.  
Estado: integrada en `main` por PR #133. Los adaptadores son read-only y la cobertura varía por sistema; no se interpretan todos los formatos históricos.  
Modo: exclusivamente de lectura.

## Qué consulta por plataforma

El adaptador utiliza la API pública Windows Event Log (EvtQuery, EvtNext, EvtRender, EvtClose) para consultar los canales System y Application. Aplica una ventana temporal predeterminada de 24 horas, configurable hasta siete días, y un límite de 150 eventos por defecto (máximo 500). La consulta utiliza el reloj del sistema para aplicar el filtro relativo; la hora recogida es evidencia operativa, no un ancla temporal de confianza.

El handle de consulta que devuelve EvtQuery tiene afinidad con el hilo del sistema operativo que lo creó. Por eso, el adaptador fija la goroutine Go a ese hilo desde antes de EvtQuery hasta después de cerrar el handle; EvtNext, EvtRender y EvtClose permanecen en el mismo hilo. Esta garantía corresponde a la lectura de canales activos y no habilita la lectura offline de archivos.

Se incluyen eventos de nivel crítico, error y advertencia, además de identificadores seleccionados de inicio/apagado en System. No se ejecutan wevtutil, PowerShell, Event Viewer ni comandos arbitrarios.

En macOS utiliza `OSLogStore.localStoreAndReturnError`, `positionWithDate` y `OSLogEnumerator` de los frameworks públicos OSLog/Foundation. Lee únicamente `OSLogEntryLog` de nivel error/fault y conserva fecha, nivel, subsistema y categoría. La enumeración inversa se acota por resultados y por cantidad inspeccionada. No lee `composedMessage`, componentes del mensaje, argumentos, sender, proceso, PID ni datos de hilo. El acceso depende de los permisos que macOS conceda a la aplicación; no se amplían permisos ni se desactiva la privacidad.

Además lee informes `.ips` desde `/Library/Logs/DiagnosticReports` y `~/Library/Logs/DiagnosticReports`, sin seguir enlaces simbólicos y sin elevar privilegios. El parser exige dos objetos JSON y reconoce dos contratos concretos: `bug_type=309` con `platform=1` para cierres de aplicaciones (nombre corto del proceso, fecha, tipo de excepción y señal); y `bug_type=210` con `panicString` (Apple Silicon) o `macOSPanicString` (Intel) para kernel panic; exige `platform=1` o un `os_version` que identifique macOS, y usa la fecha del encabezado o el campo `date` del cuerpo. Solo conserva la etiqueta fija `kernel_panic` y la fecha. El texto completo del panic, backtraces, direcciones, extensiones, datos SoC y nombres de procesos no se exportan. Los informes de stackshot, otras plataformas y estructuras inválidas se omiten. La búsqueda está limitada por ventana temporal, tamaño individual, presupuesto total de bytes y cantidad de archivos; no es recursiva.

En Linux utiliza la API nativa `sd-journal` de `libsystemd.so.0`, cargada en tiempo de ejecución mediante `purego`. No requiere CGO ni encabezados de desarrollo, no enlaza `libsystemd` durante la compilación y no ejecuta `journalctl`. Abre el journal local con `SD_JOURNAL_LOCAL_ONLY | SD_JOURNAL_SYSTEM`, que cubre los registros del sistema y del kernel, y recorre las entradas más recientes hacia atrás. Lee solo `PRIORITY`, `SYSLOG_IDENTIFIER`, `_TRANSPORT` y la marca temporal; conserva eventos de prioridad 0 a 4 (emergencia, alerta, crítico, error y advertencia). No solicita ni exporta `MESSAGE`, PID, usuario, rutas ni argumentos. Si `libsystemd.so.0` no está disponible, el proveedor informa `unsupported`.

## Señales que clasifica

La clasificación combina los campos nativos disponibles según la plataforma (proveedor + ID en Windows; subsistema/categoría en macOS; proveedor/transporte en Linux). Nunca diagnostica por un identificador aislado:

| Área | Ejemplos de fuente/ID | Interpretación |
|---|---|---|
| Reinicio inesperado | Kernel-Power 41; EventLog 6008 | Reinicio/apagado inesperado; no identifica causa raíz |
| BugCheck | WER-SystemErrorReporting 1001 | Registro de pantalla azul y posible volcado |
| Apagado solicitado | User32 1074 | Proceso o usuario solicitó apagar/reiniciar |
| Servicios | Service Control Manager 7000, 7001, 7009, 7011, 7023, 7024, 7031, 7034 | Inicio fallido, timeout o terminación de un servicio |
| PnP/controladores | Kernel-PnP y UserPnp | Incidente de dispositivo/controlador para correlacionar con device-errors-report |
| Hardware | WHEA-Logger | Evento reportado por WHEA; no demuestra por sí solo avería física |
| Almacenamiento | Disk, Stor*, Ntfs, volmgr y IDs seleccionados | Errores de I/O, filesystem, timeout o desconexión |
| Aplicaciones | Application Error 1000, Application Hang 1002, .NET Runtime 1026; macOS `.ips` bug_type 309 | Bloqueos o cierres anormales |
| Kernel panic | macOS `.ips` bug_type 210 | Reinicio tras pánico del kernel; no identifica por sí solo la causa |
| Actualizaciones | WindowsUpdateClient 19 | Instalación completada para correlación temporal |
| Inicio/apagado | Kernel-General 12/13; EventLog 6005/6006/6009 | Secuencia de inicio y apagado |

## Secuencia de inicio y reinicios Windows

El mismo informe genera una secuencia resumida cuando la fuente es el adaptador nativo Windows Event Log. Se procesan únicamente marcadores estructurados del canal System:

- Inicio: `Kernel-General 12` y `EventLog 6005`.
- Apagado normal: `Kernel-General 13` y `EventLog 6006`.
- Solicitud planificada: `User32 1074`.
- Reinicio inesperado: `Kernel-Power 41` y `EventLog 6008`.
- BugCheck: `WER-SystemErrorReporting 1001`.

Cuando `Kernel-Power 41` y `EventLog 6008` aparecen separados por no más de dos minutos se cuentan como un mismo marcador de reinicio para evitar duplicar la señal. El informe señala un patrón repetido cuando hay al menos dos reinicios inesperados distintos dentro de una ventana móvil de 24 horas. No lo denomina “bucle confirmado”.

Para cada marcador de reinicio se muestran hasta cinco señales cercanas en ±30 minutos de las categorías servicio, PnP/controlador, almacenamiento, hardware, actualización o aplicación. Se limita a doce marcadores en la respuesta. La cercanía temporal es solo una pista para revisar, no demuestra que el evento haya causado el reinicio ni que pertenezca a un componente específico.

El estado puede ser parcial o indicar evidencia insuficiente. Una captura truncada, permisos limitados o falta de marcadores no se convierten en un diagnóstico sano. Esta secuencia se incorpora tanto a `event-log-report` como al resumen de eventos de `pc-check` y la vista Desktop.

Los eventos no contienen por sí solos el diagnóstico definitivo. El técnico debe correlacionar sus marcas de tiempo con procesos, servicios, dispositivos PnP, SMART, temperatura, actualizaciones y síntomas relatados.

## Datos, privacidad y límites

El contrato guarda únicamente canal, proveedor/subsistema, categoría nativa, Event ID cuando existe, nivel nativo, severidad normalizada, número de registro cuando existe y hora. Para crash reports `.ips` de aplicaciones conserva el nombre corto del proceso y el tipo/señal de excepción; para kernel panic solo conserva etiqueta fija y fecha, nunca el texto del panic. Los XML de Windows se procesan en memoria y no se guardan. En macOS se descartan incident IDs, bundle IDs, mensajes, argumentos, rutas, nombres de usuario, PID, hilos, backtraces, binarios, cadenas de panic, códigos de excepción crudos y direcciones de memoria. En Linux solo se consultan los campos estructurados de prioridad, identificador de origen y transporte; se descarta el mensaje original y los metadatos de identidad. También se descartan EventData, UserData, SIDs, nombres de equipo, usuarios y rutas.

Cada canal informa su estado; permisos insuficientes, datos parciales, truncamiento o timeout no se presentan como captura completa. La ausencia de eventos dentro del filtro no demuestra que el equipo esté sano. No se limpian, exportan, habilitan ni modifican registros.

## Cobertura por plataforma

| Plataforma | Estado |
|---|---|
| Windows | Adaptador nativo inicial para System y Application |
| macOS | Unified Logging error/fault y parser de `.ips` bug_type 309 (apps) + bug_type 210 (kernel panic); los archivos `.panic` históricos y subdirectorios siguen pendientes. Sin CGO, los `.ips` siguen disponibles y Unified Logging se declara unsupported |
| Linux | Adaptador inicial de systemd journal para registros locales del sistema y kernel; cobertura siempre parcial porque systemd puede omitir archivos inaccesibles |

La compilación cruzada no acredita la consulta nativa. Antes de declarar la utilidad lista para el trabajo real deben completarse pruebas nativas en Windows, macOS y distribuciones Linux con registros representativos; validar permisos, disponibilidad de `libsystemd.so.0`, filtros y límites de lectura; y revisar la privacidad. En Linux la API no puede certificar que todos los archivos locales fueran accesibles y la iteración solo comprueba la cancelación entre llamadas nativas, no impone un timeout duro a una llamada individual. El parser `.ips` no cubre archivos `.panic` históricos, informes antiguos `.crash`, spin reports, stackshots, informes anidados (por ejemplo ProxiedDevice-Bridge) ni todos los formatos de Diagnostic Reports. La ausencia de informes no demuestra que nunca haya ocurrido un crash.

## Integración con pc-check

El informe inicial agrega los conteos y hasta cinco eventos recientes, y crea hallazgos por categoría para reinicios inesperados, BugCheck, kernel panic, fallos de servicios, PnP, almacenamiento, hardware y aplicaciones. Los hallazgos son orientativos; no se afirma causalidad por proximidad temporal.

No repara ni cambia configuración. No reinicia servicios, actualiza drivers, limpia registros, modifica Windows Update, toca discos ni ejecuta herramientas externas.
