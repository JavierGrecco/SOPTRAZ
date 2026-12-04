# Informe local de servicios

**Comando:** `soptraz service-report`  
**Estado:** integrada en `main` por PR #133. Consulta servicios por API nativa donde está soportada; macOS permanece explícitamente `unsupported`.  
**Modo:** exclusivamente de lectura.

## Uso

```sh
go run ./cmd/soptraz service-report
go run ./cmd/soptraz service-report --limit 50
go run ./cmd/soptraz service-report --json
```

El límite de salida es configurable entre 1 y 500; el valor predeterminado es 100. Los adaptadores inspeccionan como máximo 4.096 entradas por captura, con timeout CLI de 12 segundos. JSON usa el contrato versionado `servicereport.Report` y declara timestamp, fuente, estado de recolección, cantidad inspeccionada, límite, truncamiento, advertencias y `mutations_applied=false`.

## Cobertura real por plataforma

| Plataforma | Fuente | Cobertura |
|---|---|---|
| Windows | Service Control Manager, `EnumServicesStatusEx` | Servicios Win32 visibles para el usuario actual; estado, tipo, nombre/descripción y PID cuando existe |
| Linux con systemd | Bus D-Bus de sistema (`ListUnits` y `ListUnitFiles`) | Unidades `.service` cargadas e instaladas; el estado operativo solo se completa cuando systemd devuelve una unidad cargada |
| macOS | Sin adaptador general | `unsupported`; no se enumeran LaunchAgents/Daemons con APIs privadas ni se infieren servicios por procesos |

### Windows

El proveedor abre el SCM únicamente con `SC_MANAGER_ENUMERATE_SERVICE` y enumera exclusivamente `SERVICE_WIN32` con `SERVICE_STATE_ALL`. La llamada usa `EnumServicesStatusEx`, gestiona `ERROR_MORE_DATA` y el resume handle, y cierra el handle del SCM.

No abre servicios para consultar su configuración, no pide `SERVICE_QUERY_CONFIG`, no consulta startup type, cuenta, ruta ejecutable ni argumentos. No llama `StartService`, `ControlService`, `ChangeServiceConfig`, no modifica registro, ACL, drivers ni inicio automático. El PID corresponde al proceso anfitrión informado por SCM; servicios compartidos pueden mostrar el mismo PID.

Windows omite silenciosamente los servicios para los que el usuario no tiene `SERVICE_QUERY_STATUS`. Por ese motivo el adaptador marca siempre la captura como `partial` y agrega una advertencia fija: el informe contiene servicios visibles, no prueba que los ausentes no estén instalados. El comando no eleva privilegios ni abre cada servicio para consultar configuración; si el SCM deniega la enumeración, informa `permission_denied`.

### Linux

El adaptador se comunica con systemd mediante el bus de sistema D-Bus. No ejecuta `systemctl`, no crea un daemon y no abre conexiones de red. Combina unidades actualmente cargadas con archivos de unidad instalados. Las unidades instaladas que no están cargadas quedan con estado `unknown`; no se convierten en `stopped` por inferencia.

Si el host no usa systemd, el bus no está disponible o la consulta falla, el informe lo expresa mediante estado no disponible/advertencias. No se supone que todas las distribuciones Linux usan systemd.

### macOS

No se declara soporte de inventario general del estado de servicios. `SMAppService` permite gestionar y consultar el estado de los elementos auxiliares asociados a la propia aplicación (por ejemplo, sus Login Items, LaunchAgents y LaunchDaemons); no ofrece un inventario general de servicios de terceros. La salida de diagnóstico de `launchctl` está destinada a administración humana y no constituye una interfaz estable para automatización. Por eso el adaptador devuelve `unsupported` explícito: no usa APIs privadas de launchd, no parsea la salida de `launchctl` ni deduce estados a partir de nombres de procesos.

La alternativa investigada para una capacidad futura y separada es inventariar **definiciones configuradas** de LaunchAgents/LaunchDaemons usando el proyecto upstream osquery (tabla `launchd`). Eso no equivale a conocer el estado runtime del servicio. Además, sus columnas pueden incluir rutas, programas, argumentos y cuentas; cualquier integración deberá seleccionar una allowlist mínima y mantener la separación entre configuración y estado. Ver [investigación de inventario de servicios macOS](../research/macos-service-inventory.md).

## Contrato y privacidad

Cada servicio informa nombre interno, descripción visible cuando existe, estado normalizado, estado nativo acotado, tipo y PID anfitrión cuando el proveedor lo ofrece. Los estados normalizados son:

- `running`, `active`, `stopped`, `paused`;
- `start_pending`, `stop_pending`, `continue_pending`, `pause_pending`;
- `failed`, `unknown`.

Los estados nativos no reconocidos permanecen en una extensión breve; el dominio común devuelve `unknown` si no hay equivalencia clara. Los errores nativos se convierten en advertencias fijas. Se eliminan controles y caracteres Unicode bidireccionales de los nombres antes de mostrarlos.

No se recopilan rutas de ejecutables, argumentos, cuenta de servicio, variables de entorno, archivos de configuración, secretos ni SDDL. Tampoco se modifican servicios. El informe es evidencia de observación; no determina que un servicio sea seguro o prescindible y no recomienda deshabilitarlo automáticamente.

## Estados de recolección

- `ok`: el proveedor terminó sin advertencias ni límites.
- `partial`: faltan datos, hubo advertencias o se alcanzó un límite.
- `unavailable`: el proveedor no pudo completar la consulta.
- `unsupported`: no existe adaptador revisado para la plataforma.
- `permission_denied`: el sistema denegó permisos explícitamente.
- `timed_out`: venció el límite temporal.

Un resultado parcial sigue siendo útil, pero debe mostrarse como parcial. Campos desconocidos nunca se reemplazan por cero ni por `stopped`.

## Pruebas y aceptación de esta vertical

- Normalizador común: estados, orden estable, redacción bidi/control, límites, truncamiento y estados de error.
- Windows: consulta nativa SCM acotada, tipos/estados válidos, ningún método mutante.
- Linux: normalización systemd y prueba D-Bus opcional que se omite si el runner no tiene systemd system bus.
- macOS: prueba de que el proveedor devuelve `unsupported`, no una lista simulada.
- CLI: JSON/TXT, argumentos y estados de plataforma.
- CI: Windows/macOS/Linux, vet, Race Detector, fuzzing cuando corresponda y branch hygiene.

La compilación cruzada no sustituye la prueba nativa. No declarar soporte de una plataforma solamente porque el paquete compila.

**No habilita reparaciones ni runner externo.** La utilidad no inicia, detiene, pausa, reanuda o reconfigura servicios.
