# Informe de evidencia histórica de seguridad

**Estado:** primera implementación read-only para Windows en PR #142; todavía no integrada en `main`. macOS y Linux devuelven `unsupported` hasta contar con adaptadores nativos propios.
**Comando:** `soptraz security-evidence-report [--hours 1..168] [--limit 1..500] [--profile workstation-standard|workstation-shared|workstation-privileged|server|high-value] [--include-processes] [--json]`.
**Relacionada:** [postura de auditoría empresarial](field-security-posture-report.md) y [ADR-0027](../decisions/ADR-0027-windows-security-evidence-report.md).

## Objetivo

Ofrecer al técnico una cronología local de los eventos de seguridad que Windows efectivamente conservó, con campos permitidos, límites explícitos y recomendaciones de revisión. Es diferente del informe de postura: uno muestra políticas actuales; el otro consulta evidencia histórica disponible.

El informe no es un SIEM ni un sistema forense completo. No demuestra ausencia de actividad, no atribuye automáticamente un evento a una intrusión y no reconstruye hechos que no fueron registrados.

## Fuentes y alcance inicial

El adaptador Windows consulta exclusivamente el canal `Security`, con una ventana temporal máxima de siete días y un límite de resultados configurable. Se usa una lista fija de identificadores:

| Evento | Información que presenta | Interpretación prudente |
|---|---|---|
| `4608` | Inicio del sistema Windows | Marca una nueva sesión de arranque para acotar Logon IDs. No identifica a un usuario. |
| `4612` | Pérdida de mensajes de auditoría por saturación de la cola | Puede faltar evidencia histórica; investigar recursos y servicio Event Log. No indica qué eventos concretos se perdieron. |
| `4616` | Cambio de hora del sistema | Presentar hora anterior/nueva, actor y proceso; correcciones de Windows Time pueden ser normales. Un cambio no explicado afecta la cronología. |
| `1100` | Detención del servicio Windows Event Log | Puede ser parte de un apagado normal; correlacionar con el contexto del sistema. |
| `1102` | Limpieza del registro Security | Evento de alta importancia; el usuario se obtiene del nodo XML `UserData/LogFileCleared`. |
| `4624` | Inicio de sesión correcto | Mostrar tipo de inicio: interactivo, red, servicio, lote, desbloqueo, RDP, etc. No equivale siempre a presencia física. |
| `4625` | Intento de inicio fallido | Correlacionar la cuenta objetivo, tipo, origen y estados. Un fallo puede ser legítimo. |
| `4634` / `4647` | Sesión terminada / cierre iniciado por usuario | Son momentos diferentes; relacionar mediante Logon ID solo dentro del mismo arranque. |
| `4648` | Uso de credenciales explícitas | Puede corresponder a RunAs, tareas o herramientas legítimas. No significa por sí solo robo de credenciales. |
| `4672` | Asignación de privilegios especiales | Revisar la identidad y su pertenencia a administradores o cuentas de servicio autorizadas. |
| `4719` | Cambio de política de auditoría | Revisar categoría, subcategoría, autor y cambios. |
| `4720`, `4722`, `4725`, `4726` | Alta, habilitación, deshabilitación y eliminación de cuentas | Comparar con altas/bajas y cambios aprobados. |
| `4732`, `4733` | Miembro agregado o quitado de un grupo local de seguridad | Revisar grupo, miembro y responsable que hizo el cambio. |
| `4688` | Creación de proceso (opcional) | Activar la consulta solo mediante `--include-processes`; muestra ruta, PID nuevo, PID creador y nivel de elevación. |

`4612` significa que Windows descartó algunos mensajes porque se agotaron los recursos de la cola, normalmente cuando se generan eventos más rápido de lo que se escriben o cuando el servicio de eventos pierde conectividad. El informe marca una brecha de completitud, pero no conoce el contenido de los mensajes perdidos. `4616` aporta `PreviousTime`, `NewTime`, identidad y proceso. Las correcciones realizadas por `LOCAL SERVICE`/Windows Time suelen ser normales; se revisan cambios no explicados, no se etiquetan automáticamente como ataque. [Microsoft — 4612](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-10/security/threat-protection/auditing/event-4612) · [Microsoft — 4616](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4616).

`4688` no se consulta por defecto. Aunque Windows pueda incluir una línea de comandos, SOPTRAZ no la captura ni la conserva: puede contener contraseñas, tokens, rutas privadas o datos sensibles. Los campos desconocidos o duplicados se descartan.

## Ejecución y permisos

```bash
go run ./cmd/soptraz security-evidence-report
go run ./cmd/soptraz security-evidence-report --hours 72 --limit 300 --profile workstation-shared
go run ./cmd/soptraz security-evidence-report --include-processes --json
```

La lectura se realiza mediante Windows Event Log API. Puede requerir permisos de lectura del canal `Security`; si Windows devuelve acceso denegado, SOPTRAZ informa `permission_denied`. No eleva privilegios, no cambia ACL y no modifica políticas.

## Correlación y límites

- Los Logon IDs se reutilizan entre reinicios; el informe asigna un límite de arranque a partir de `4608`. Si ese evento no se conserva, el límite queda `unknown` y no se correlaciona a través de reinicios.
- `4624` puede corresponder a un servicio, sesión de red, desbloqueo o RDP. El tipo de inicio debe leerse antes de atribuir una actividad a una persona frente al equipo.
- Un `1102` limpia el registro Security. El parser usa únicamente los campos de identidad de `LogFileCleared`; el resto de `UserData` se omite.
- `1100` puede aparecer durante un apagado normal; no es una conclusión de manipulación por sí solo.
- La consulta es limitada por tiempo, cantidad y presupuesto de inspección. Si se alcanza un límite o se omiten registros no conformes, el estado queda `partial`.
- La ausencia de eventos puede indicar que la auditoría no estaba activa, que el log rotó o fue limpiado, que se consultó otro período o que faltan permisos. No significa “equipo limpio”.

## Datos que no se capturan todavía

Esta primera entrega no consulta eventos de acceso a objetos `4663`, conexión de dispositivos `6416`, WFP `5156/5157`, historial de navegador, correo, WhatsApp Web, contenido de archivos ni telemetría de DLP/EDR. Tampoco prueba qué datos se copiaron a USB o se enviaron por red.

Las próximas ampliaciones deberán vincular la auditoría de objetos con SACL seleccionadas y la presencia previa de políticas; distinguir conexión USB, lectura y escritura; y solo entonces evaluar correlación por usuario, dispositivo, ruta y tiempo. No se intentará reconstruir retroactivamente actividad que no se registró.

## Privacidad y organización

El informe puede contener nombres de cuenta, SID, dominios, direcciones IP, nombres de estaciones y rutas de ejecutables. Se procesa localmente. No se exporta ni sincroniza de forma automática. Antes de compartirlo con una empresa, el técnico debe revisar destinatarios, propósito, retención y datos personales incluidos.

En una futura versión organizacional, el resultado podrá integrarse con el activo, el usuario responsable, los cambios aprobados y la evidencia de intervención. La primera entrega no emite una puntuación global de riesgo ni declara cuentas como maliciosas por no ser reconocidas por el dueño.

## Fuentes técnicas

- [Microsoft — Event 4624: An account was successfully logged on](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4624).
- [Microsoft — Event 4625: An account failed to log on](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4625).
- [Microsoft — Event 4634: An account was logged off](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4634).
- [Microsoft — Event 4647: User initiated logoff](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4647).
- [Microsoft — Event 4648: A logon was attempted using explicit credentials](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4648).
- [Microsoft — Event 4672: Special privileges assigned to new logon](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4672).
- [Microsoft — Event 4688: A new process has been created](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4688).
- [Microsoft — Event 4719: System audit policy was changed](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4719).
- [Microsoft — Event 1102: The audit log was cleared](https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-10/security/threat-protection/auditing/event-1102).
- [Microsoft — Windows Event Log API](https://learn.microsoft.com/en-us/windows/win32/wes/windows-event-log).

**Estado de validación:** el parser incluye pruebas para canales/proveedores, allowlist, XML especial de 1102, campos de proceso sin argumentos, duplicados y límites; la validación de CI sobre la nueva cabeza será necesaria antes de considerar la capacidad integrada.
