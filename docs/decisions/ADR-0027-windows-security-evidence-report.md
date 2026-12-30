# ADR-0027: Informe de evidencia histórica del canal Security de Windows

- Estado: **implementación inicial read-only en curso dentro del PR #142; aprobación e integración pendientes**.
- Fecha: 2026-12-11.
- Relacionada: ADR-0026 (postura de auditoría empresarial).

## Contexto

El informe de postura responde qué políticas de auditoría están configuradas ahora. No responde qué eventos existen en los registros. Para que SOPTRAZ permita revisar sesiones y cambios de cuenta, debe consultar el canal Security como un producto separado y mantener límites estrictos de extracción y privacidad.

## Decisión

Crear `security-evidence-report` con un adaptador nativo de Windows Event Log y un parser XML con allowlist por ID de evento y nombre de campo. La primera versión no se ampliará sobre el `event-log-report` operativo, cuyo objetivo y datos permitidos son distintos.

El lector inicial está limitado a `Security`, ventana de 1..168 horas, 1..500 resultados, inspección máxima acotada y lista cerrada: 4608, 4612, 4616, 1100, 1102, 4624, 4625, 4634, 4647, 4648, 4672, 4719, 4720, 4722, 4725, 4726, 4732, 4733. 4688 se suma solo con opción explícita. 4612 indica que se perdieron algunos mensajes de auditoría; 4616 registra cambios de la hora del sistema.

## Privacidad y minimización

- No almacenar XML original ni mensaje/renderizado completo.
- No leer ni almacenar `CommandLine`, aunque aparezca en 4688. Los argumentos pueden contener contraseñas, tokens y datos sensibles.
- En 1102, extraer solo identidad del nodo `UserData/LogFileCleared`; descartar el resto de UserData.
- Rechazar canal y proveedores que no correspondan al contrato del evento.
- No emitir credenciales, contenido de archivos, mensajes, correo, chats ni browser payloads.
- Mantener la consulta y el reporte local. No sincronizar automáticamente.

## Semántica

- Un 4624 no se interpreta automáticamente como presencia física; presentar el Logon Type.
- 4634 y 4647 se diferencian.
- 4648 no es una conclusión de robo de credenciales.
- 4672 no es una prueba de intrusión.
- 1100 se interpreta como detención del servicio Event Log y puede corresponder al apagado normal.
- 1102 se presenta como limpieza de Security y muestra autor solo si el dato está disponible.
- 4612 se considera una brecha de completitud: el informe no intenta reconstruir mensajes descartados.
- 4616 muestra hora anterior/nueva, actor y proceso cuando existen; las correcciones normales de Windows Time deben distinguirse de cambios no explicados.
- Los Logon IDs se correlacionan dentro del mismo arranque delimitado por 4608. Sin 4608, el alcance de correlación queda desconocido.
- No matching events, truncated data, access denied, unsupported y unknown se muestran explícitamente; no equivalen a ausencia de actividad.

## Fuera de alcance

4663 y SACL para archivos, 6416 y escrituras en medios extraíbles, WFP, actividad de correo/webmail/WhatsApp, DLP/EDR, correlación multi-host y los adaptadores macOS/Linux quedan fuera de esta primera entrega. Un USB conectado no demuestra una copia; una conexión TCP establecida no demuestra exfiltración.

## Evolución

El siguiente hito es validar eventos reales en distintas versiones de Windows y permisos. Después se incorporarán eventos de archivo/USB con política y SACL previas, y adaptadores independientes para auditd/journal de Linux y registros/Endpoint Security administrado de macOS. Ningún cambio de auditoría será automático; requerirá autoridad de la empresa, snapshot, aprobación, rollback y prueba real.

