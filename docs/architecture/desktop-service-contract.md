# Contrato del servicio de diagnóstico de Field Desktop

**Estado:** servicio de aplicación independiente del framework, en revisión dentro del PR #133. No significa que la GUI o el host Wails estén disponibles.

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

## Integración prevista con Wails

Wails v3 registra servicios Go que exponen métodos exportados como bindings del frontend. Su documentación advierte que los servicios son singletons compartidos entre ventanas y exige proteger el estado compartido; también ofrece hooks de inicio y apagado. SOPTRAZ registrará una fachada controlada sobre este servicio, no expondrá métodos internos de mantenimiento al frontend.

La versión de referencia para el futuro host será la última release estable fijada, **Wails v3.1.0**. No se usará un nightly v3.2 como dependencia de producción. Wails todavía no forma parte de `go.mod` y el CLI no importa módulos de escritorio: primero se validará el servicio Go sin framework y después el host nativo.

Referencias upstream:
- [Wails v3.1.0 release](https://github.com/wailsapp/wails/releases/tag/v3.1.0)
- [Wails services](https://v3.wails.io/features/bindings/services/)
- [Wails release policy](https://v3.wails.io/contributing/release-policy/)
