# Informe local de eventos del sistema

Comando: soptraz event-log-report [--hours 1..168] [--limit 1..500] [--json]  
Integración: pc-check incorpora el resumen de eventos del sistema.  
Estado: implementación inicial en revisión dentro del PR #133; no está aún en main.  
Modo: exclusivamente de lectura.

## Qué consulta por plataforma

El adaptador utiliza la API pública Windows Event Log (EvtQuery, EvtNext, EvtRender, EvtClose) para consultar los canales System y Application. Aplica una ventana temporal predeterminada de 24 horas, configurable hasta siete días, y un límite de 150 eventos por defecto (máximo 500). La consulta utiliza el reloj del sistema para aplicar el filtro relativo; la hora recogida es evidencia operativa, no un ancla temporal de confianza.

Se incluyen eventos de nivel crítico, error y advertencia, además de identificadores seleccionados de inicio/apagado en System. No se ejecutan wevtutil, PowerShell, Event Viewer ni comandos arbitrarios.

En macOS utiliza `OSLogStore.localStoreAndReturnError`, `positionWithDate` y `OSLogEnumerator` de los frameworks públicos OSLog/Foundation. Lee únicamente `OSLogEntryLog` de nivel error/fault y conserva fecha, nivel, subsistema y categoría. La enumeración inversa se acota por resultados y por cantidad inspeccionada. No lee `composedMessage`, componentes del mensaje, argumentos, sender, proceso, PID ni datos de hilo. El acceso depende de los permisos que macOS conceda a la aplicación; no se amplían permisos ni se desactiva la privacidad.

En Linux utiliza la API nativa `sd-journal` de `libsystemd.so.0`, cargada en tiempo de ejecución mediante `purego`. No requiere CGO ni encabezados de desarrollo, no enlaza `libsystemd` durante la compilación y no ejecuta `journalctl`. Abre el journal local con `SD_JOURNAL_LOCAL_ONLY | SD_JOURNAL_SYSTEM`, que cubre los registros del sistema y del kernel, y recorre las entradas más recientes hacia atrás. Lee solo `PRIORITY`, `SYSLOG_IDENTIFIER`, `_TRANSPORT` y la marca temporal; conserva eventos de prioridad 0 a 4 (emergencia, alerta, crítico, error y advertencia). No solicita ni exporta `MESSAGE`, PID, usuario, rutas ni argumentos. Si `libsystemd.so.0` no está disponible, el proveedor informa `unsupported`.

## Señales que clasifica

La clasificación considera siempre proveedor + identificador, no el ID aislado:

| Área | Ejemplos de fuente/ID | Interpretación |
|---|---|---|
| Reinicio inesperado | Kernel-Power 41; EventLog 6008 | Reinicio/apagado inesperado; no identifica causa raíz |
| BugCheck | WER-SystemErrorReporting 1001 | Registro de pantalla azul y posible volcado |
| Apagado solicitado | User32 1074 | Proceso o usuario solicitó apagar/reiniciar |
| Servicios | Service Control Manager 7000, 7001, 7009, 7011, 7023, 7024, 7031, 7034 | Inicio fallido, timeout o terminación de un servicio |
| PnP/controladores | Kernel-PnP y UserPnp | Incidente de dispositivo/controlador para correlacionar con device-errors-report |
| Hardware | WHEA-Logger | Evento reportado por WHEA; no demuestra por sí solo avería física |
| Almacenamiento | Disk, Stor*, Ntfs, volmgr y IDs seleccionados | Errores de I/O, filesystem, timeout o desconexión |
| Aplicaciones | Application Error 1000, Application Hang 1002, .NET Runtime 1026 | Bloqueos o cierres anormales |
| Actualizaciones | WindowsUpdateClient 19 | Instalación completada para correlación temporal |
| Inicio/apagado | Kernel-General 12/13; EventLog 6005/6006/6009 | Secuencia de inicio y apagado |

Los eventos no contienen por sí solos el diagnóstico definitivo. El técnico debe correlacionar sus marcas de tiempo con procesos, servicios, dispositivos PnP, SMART, temperatura, actualizaciones y síntomas relatados.

## Datos, privacidad y límites

El contrato guarda únicamente canal, proveedor/subsistema, categoría nativa, Event ID cuando existe, nivel nativo, severidad normalizada, número de registro cuando existe y hora. Los XML de Windows se procesan en memoria y no se guardan. En macOS se descartan mensajes renderizados, componentes, argumentos, sender, procesos, PID y datos de hilo. En Linux solo se consultan los campos estructurados de prioridad, identificador de origen y transporte; se descarta el mensaje original y los metadatos de identidad. También se descartan EventData, UserData, SIDs, nombres de equipo, usuarios y rutas.

Cada canal informa su estado; permisos insuficientes, datos parciales, truncamiento o timeout no se presentan como captura completa. La ausencia de eventos dentro del filtro no demuestra que el equipo esté sano. No se limpian, exportan, habilitan ni modifican registros.

## Cobertura por plataforma

| Plataforma | Estado |
|---|---|
| Windows | Adaptador nativo inicial para System y Application |
| macOS | Adaptador inicial de Unified Logging para error/fault; Diagnostic Reports y Kernel Panic siguen pendientes |
| Linux | Adaptador inicial de systemd journal para registros locales del sistema y kernel; cobertura siempre parcial porque systemd puede omitir archivos inaccesibles |

La compilación cruzada no acredita la consulta nativa. Antes de declarar la utilidad lista para el trabajo real deben completarse pruebas nativas en Windows, macOS y distribuciones Linux con registros representativos; validar permisos, disponibilidad de `libsystemd.so.0`, filtros y límites de lectura; y revisar la privacidad. En Linux la API no puede certificar que todos los archivos locales fueran accesibles y la iteración solo comprueba la cancelación entre llamadas nativas, no impone un timeout duro a una llamada individual. Unified Logging no reemplaza los informes `.ips`/CrashReporter, los panic logs ni un historial completo de reinicios.

## Integración con pc-check

El informe inicial agrega los conteos y hasta cinco eventos recientes, y crea hallazgos por categoría para reinicios inesperados, BugCheck, fallos de servicios, PnP, almacenamiento, hardware y aplicaciones. Los hallazgos son orientativos; no se afirma causalidad por proximidad temporal.

No repara ni cambia configuración. No reinicia servicios, actualiza drivers, limpia registros, modifica Windows Update, toca discos ni ejecuta herramientas externas.
