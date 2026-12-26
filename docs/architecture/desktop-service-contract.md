# Contrato del servicio de diagnóstico de Field Desktop

**Estado:** servicio de aplicación y adaptador Wails integrados en `main` por PR #133. CI validó `go vet` y `go test` en Windows, Ubuntu, macOS Apple Silicon e Intel; Ubuntu también ejecutó Race Detector. La GUI y el host Wails siguen pendientes.

## Responsabilidad

`internal/app/desktop.PCCheckService` es el límite de aplicación entre la futura ventana Field Desktop y el caso de uso compartido `internal/usecases/pccheck`. El servicio no duplica los adaptadores, umbrales, parsers ni la evaluación del módulo `pccheck`.

El servicio entrega una interfaz asíncrona pequeña porque la captura incluye siete fuentes independientes con timeouts y puede tardar varios segundos. La UI no debe quedar bloqueada mientras espera la recolección.

## API de aplicación

| Método | Resultado | Responsabilidad |
|---|---|---|
| `StartPCCheck()` | `PCCheckJob` | Inicia la captura y devuelve inmediatamente un ID |
| `GetPCCheckJob(id)` | `PCCheckJob` | Devuelve el estado y, cuando termina, el informe |
| `CancelPCCheck(id)` | error o éxito | Solicita cancelar solo la ejecución indicada |
| `Close()` | error o éxito | Cierra el servicio y solicita cancelar el trabajo activo |

Estados del trabajo: `running`, `completed` y `cancelled`. Un resultado interrumpido puede conservar evidencia parcial, pero siempre queda marcado como cancelado. Un trabajo terminado no puede cancelarse nuevamente.

El servicio permite una sola captura activa por instancia y retiene como máximo diez resultados recientes en memoria. No persiste historiales ni contiene datos entre reinicios; los mecanismos de sesiones e informes exportables se implementarán por separado.

## Seguridad y concurrencia

- La dependencia se inyecta mediante la interfaz `PCCheckRunner`; en producción se proporciona `pccheckusecase.New()`.
- El trabajo se ejecuta en una goroutine Go y recibe un contexto cancelable.
- El estado se protege con un mutex porque un servicio Wails es una instancia compartida entre ventanas y sus métodos pueden recibir llamadas concurrentes.
- Las operaciones disponibles son estrictamente de diagnóstico local y solo lectura. Este servicio no ejecuta shell, binarios externos, reparación, escritura de discos ni pruebas activas de red.
- No se expone un servidor HTTP ni un puerto localhost para comunicar la UI con Go. Cuando se incorpore el host, se registrará mediante bindings tipados del framework.
- El cierre del servicio cancela el contexto de la aplicación y la captura activa; los recolectores nativos deben respetar el contexto. El cierre no finge que un proveedor bloqueado que ignore cancelación ya terminó.

## Integración con Wails v3.1.0

Wails v3 registra servicios Go que exponen métodos exportados como bindings del frontend. Su documentación advierte que los servicios son singletons compartidos entre ventanas y exige proteger el estado compartido; también ofrece hooks de inicio y apagado. SOPTRAZ registrará una fachada controlada sobre este servicio, no expondrá métodos internos de mantenimiento al frontend.

La versión fijada para el host es **Wails v3.1.0**, en el módulo aislado `desktop/go.mod`; no se añade al `go.mod` raíz. El adaptador Wails `desktop/internal/bindings` registra `PCCheckBinding`, pasa el contexto de ciclo de vida de Wails al servicio compartido y expone únicamente iniciar, consultar y cancelar. Los hooks `ServiceStartup`, `ServiceShutdown` y `ServiceName` son internos al framework y no se generan como métodos del frontend. No se usa un nightly v3.2 ni se añade una dependencia gráfica al CLI. El entrypoint nativo y la interfaz visual todavía están pendientes.

Referencias upstream:
- [Wails v3.1.0 release](https://github.com/wailsapp/wails/releases/tag/v3.1.0)
- [Wails services](https://v3.wails.io/features/bindings/services/)
- [Wails release policy](https://v3.wails.io/contributing/release-policy/)


## Módulo de integración

`desktop/go.mod` separa la dependencia Wails del módulo principal. El módulo puede importar el caso de uso y el servicio internos del núcleo porque su ruta es hija de `github.com/JavierGrecco/SOPTRAZ`; el CLI no hereda las dependencias nativas de WebView.

El adaptador `desktop/internal/bindings.PCCheckBinding` implementa los hooks de ciclo de vida de Wails. Recibe el contexto de `ServiceStartup`, construye el servicio de aplicación con ese contexto y lo cierra en `ServiceShutdown`. Wails excluye explícitamente los métodos de ciclo de vida y nombre del conjunto de bindings del frontend. Los únicos métodos de la fachada que se ofrecen a la UI son `StartPCCheck`, `GetPCCheckJob` y `CancelPCCheck`.

La fachada aún no se registra porque el host nativo y la interfaz visual no están implementados. No se expone `Close`, no se abre un listener de localhost para esta comunicación y no se habilitan acciones mutantes. El módulo queda validado independientemente con la matriz nativa.


## Cronología USN en Field Desktop

`USNJournalBinding` expone el mismo lector `internal/modules/ntfsread` utilizado por la CLI. Desktop abre el archivo/dispositivo indicado con acceso de solo lectura, limita la lectura al desplazamiento y tamaño elegidos y devuelve un resultado acotado (16 MiB/1.000 eventos por defecto; máximo 32 MiB/5.000 eventos). La llamada Wails es cancelable desde la interfaz y dispone de un timeout de 90 segundos. La interfaz no monta el volumen ni cambia el diario; el proveedor no demuestra exclusividad ni protección física. La ruta indicada debe ser accesible al usuario de la aplicación; el soporte físico estable continúa separado por plataforma.


## Inspección transaccional NTFS en Field Desktop

El servicio LogFileBinding expone el mismo escáner ScanLogFile usado por CLI. Abre una imagen o rango de partición en modo lectura, limita el tamaño de $LogFile a 64 MiB en Desktop y conserva hasta 2.500 registros por defecto (máximo 10.000). La llamada Wails se puede cancelar y tiene un timeout de 90 segundos. El panel muestra LSN, operaciones redo/undo, agrupación transaccional y correlación de identidad MFT actual; no transforma LSN en hora, no expone payloads ni aplica replay.
