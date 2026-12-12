# Informe de postura de seguridad y auditoría empresarial

**Estado:** primera implementación read-only en PR #142; todavía no integrada en main y pendiente de validación en un Windows real.  
**Decisión rectora:** [ADR-0026 — Evaluación de postura de auditoría y recomendaciones organizacionales](../decisions/ADR-0026-enterprise-audit-posture.md).  
**Investigación técnica:** [Evidencia de accesos, actividad y posible extracción de datos](../research/security-evidence-cross-platform.md).

## Objetivo

Ayudar al técnico a evaluar si una computadora está preparada para registrar los hechos que la empresa necesita investigar. El informe debe explicar qué controles están activos, cuáles faltan, cuáles no se pueden comprobar y qué sería razonable habilitar para el rol de ese equipo.

No es un antivirus, un SIEM, un sistema de vigilancia ni un sustituto de EDR/DLP. No puede demostrar retroactivamente actividades que nunca generaron registros.

## Comando disponible en la rama de trabajo

`soptraz security-posture-report [--profile <id> | --organization-profile perfil.json] [--json]`

El comando está conectado al CLI en feat/macos-nvme-controller-identify. Windows tiene un adaptador nativo inicial; macOS y Linux devuelven unsupported hasta tener adaptadores revisados.


## Implementación inicial y límites

La primera entrega consulta en Windows 13 subcategorías de la política de auditoría del sistema mediante una API nativa de solo lectura. Presenta por separado los valores reales de auditoría exitosa y fallida, los valores orientativos propuestos y la cobertura respecto del perfil. Incluye cinco perfiles organizacionales.

Subcategorías: Logon, Logoff, Account Lockout, Special Logon, Other Logon/Logoff, User Account Management, Security Group Management, Audit Policy Change, Process Creation, File System, Removable Storage, Filtering Platform Connection y Detailed File Share.

La API requiere SeSecurityPrivilege o el permiso AUDIT_QUERY_SYSTEM_POLICY sobre el objeto de auditoría. Ejecutar como administrador no garantiza por sí solo que el token tenga el privilegio habilitado. Ante ERROR_ACCESS_DENIED el comando conserva los controles como unknown y muestra permission_denied; nunca habilita privilegios, se eleva o modifica la política. [Microsoft — AuditQuerySystemPolicy](https://learn.microsoft.com/en-us/windows/win32/api/ntsecapi/nf-ntsecapi-auditquerysystempolicy).

El buffer nativo contiene una matriz de punteros a AUDIT_POLICY_INFORMATION y las estructuras referidas; la asignación se libera con AuditFree. El parser valida punteros y GUID antes de aceptar resultados. El valor POLICY_AUDIT_EVENT_UNCHANGED (0) se representa como unknown; POLICY_AUDIT_EVENT_NONE (0x4) significa explícitamente que esa subcategoría no audita. Nunca se confunden ambos valores.

La salida incorpora una **prioridad de atención cualitativa**, no una puntuación de riesgo ni un ranking automático de equipos:

- `baseline`: control base recomendado para el perfil confirmado.
- `role_specific`: control recomendado por el rol privilegiado/de servicio o por la criticidad declarada.
- `scope_review`: primero debe definirse el alcance con la empresa (por ejemplo, medios USB permitidos, carpetas críticas o recursos compartidos); todavía no se propone una combinación de éxitos/fallos para activar.
- `optional`: ampliar cobertura solo cuando exista una necesidad operativa concreta.
- `not_applicable`: el control no aporta valor para ese perfil en la regla actual.

Esta prioridad no sustituye la decisión del responsable, no implica urgencia de incidente y no habilita cambios. Un control con estado `unknown` sigue siendo desconocido aunque tenga prioridad base.

Los controles se presentan agrupados en ese orden de atención y, dentro de cada grupo, por identificador estable. Así el técnico puede comenzar por la base y después revisar las decisiones específicas del rol y de la empresa; el orden no es una puntuación ni una declaración de incidente.

El informe separa:
- **Configuración actual:** qué banderas de éxito y fallo están activas.
- **Objetivo sugerido:** qué combinación propone la regla para el perfil.
- **Cobertura:** si el estado observado cumple, cumple parcialmente, deja una brecha o requiere que la empresa defina el alcance.

En Desktop, al desplegar un control se presentan por separado las banderas observadas para auditar operaciones exitosas y fallidas y las banderas sugeridas por el perfil. Un valor observado desconocido se muestra como no consultable, nunca como desactivado. Una bandera sugerida ausente se muestra como no definida por la regla, no como una orden de deshabilitarla. Esto evita convertir falta de evidencia o falta de alcance en una recomendación binaria. La vista es informativa y no modifica la política.

La lectura solo cubre la política del sistema. No consulta aún políticas por usuario, procedencia GPO/MDM, historial del canal Security, configuración/retención del canal, SACL de carpetas ni evidencia centralizada. Que una política esté activa no demuestra que el evento se haya generado y conservado. File System requiere SACL por objeto; la conexión de USB no demuestra una copia.

La primera versión no propone auditoría global de archivos ni conexiones WFP sin definir antes el alcance, volumen y privacidad. Creación de procesos se sugiere para puestos privilegiados, servidores y equipos de información crítica; la captura de línea de comandos permanece fuera de alcance. En macOS/Linux el comando devuelve unsupported hasta que existan adaptadores nativos.

## Flujo previsto

1. Identificar SO, versión/build, edición, arquitectura, permisos y fuentes de administración detectables.
2. Elegir o confirmar el perfil organizacional.
3. Capturar la configuración efectiva que el SO permite consultar, sin elevar privilegios por cuenta propia.
4. Evaluar la disponibilidad, retención y alcance de los registros existentes.
5. Comparar los hechos con controles recomendados y mostrar brechas.
6. Generar un plan de cambios con su beneficio, costo, privacidad, prerequisitos y validación.
7. Guardar el diagnóstico y la aprobación como parte de una intervención SOPTRAZ, sin aplicar cambios.

## Perfiles iniciales

| Perfil | Objetivo principal | Controles que merecen revisión |
|---|---|---|
| `workstation-standard` | Proteger un equipo de oficina individual | autenticación, cambios de cuentas y auditoría, retención del log, sincronización horaria, protección local |
| `workstation-shared` | PC de recepción, mostrador, caja o sala común | cuentas individuales, privilegios mínimos, sesiones, USB, acceso remoto, cambios de configuración |
| `workstation-privileged` | Equipo de administrador o técnico con permisos sensibles | autenticación, creación de procesos, cuentas/grupos privilegiados, conexiones, USB, centralización |
| `server` | Equipo que presta servicios o almacena datos | auditoría de identidad, cambios privilegiados, servicios, archivos críticos, red, retención fuera del host |
| `high-value` | Finanzas, RR. HH., información personal, comercial o propiedad intelectual | controles anteriores según necesidad, DLP/EDR, carpetas críticas y acceso restringido a registros |

El perfil no debe inferirse definitivamente a partir del hostname o de un proceso. Un responsable de la organización debe confirmar propósito, datos y controles requeridos.


## Perfil empresarial reutilizable

El comando acepta un perfil de empresa versionado para reutilizar la misma declaración en equipos que cumplen un mismo rol:

```text
soptraz security-posture-report --organization-profile examples/contracts/organization-security-profile.example.json --json
```

El contrato está definido en `internal/contracts/schemas/organization-security-profile.schema.json` y se valida con el mecanismo embebido de SOPTRAZ. El archivo de ejemplo cubre una estación de trabajo que maneja datos confidenciales, tiene medios extraíbles restringidos, actúa como cliente de recursos compartidos y declara una estrategia centralizada con un objetivo de retención de 90 días.

El perfil contiene:

- Un identificador estable, nombre y versión SemVer; puede compartirse entre equipos sin copiar datos de usuarios.
- Un perfil base de rol existente (`workstation-standard`, `workstation-shared`, `workstation-privileged`, `server` o `high-value`).
- Contexto declarado: sensibilidad de datos, política de medios extraíbles, función de recursos compartidos, estrategia de centralización y retención central objetivo (0 significa que no se declaró un objetivo).
- Intenciones por control: `required`, `preferred`, `optional`, `not_required` o `review`, junto con motivo empresarial.

Los controles sensibles a alcance (`file-system`, `removable-storage`, `wfp-connection` y `detailed-file-share`) requieren una `scope_reference` lógica cuando se declaran `required` o `preferred`. Es un identificador como `critical-business-folders`, no una ruta, carpeta, unidad ni selector de archivos. El perfil no incluye rutas reales, nombres de empleados, SID, credenciales ni contenido de documentos.

SOPTRAZ compara la intención declarada con la regla genérica del rol. Si hay conflicto, lo muestra y agrega una advertencia para revisión del responsable; si el control depende de un alcance, continúa como revisión requerida. La declaración no cambia el estado observado, no convierte `unknown` en `configured`, no reemplaza la política de GPO/MDM y no habilita auditoría. Cuando existe una intención empresarial, la vista Desktop muestra la decisión declarada, su justificación, el alias de alcance y la alineación calculada frente al perfil base (`aligned`, `conflict` o `review_required`). Las banderas sugeridas para archivos, USB, WFP y recursos compartidos permanecen vacías hasta que exista evaluación de alcance, volumen, privacidad y retención.

El informe muestra `declared_not_verified`: SOPTRAZ aún no comprueba que el comportamiento de USB, las carpetas, los recursos compartidos o la centralización declarados estén realmente configurados. Los 90 días del ejemplo son un objetivo de negocio, no evidencia de que un SIEM, colector o canal central conserve ese período.

La versión 1.2.0 del informe agrega `organization_context_considerations`: recomendaciones contextuales para datos confidenciales/regulados, medios extraíbles restringidos/bloqueados, equipos que hospedan recursos compartidos y retención central. Cada sugerencia indica el motivo y qué debe validar el responsable. Su prioridad es de revisión; no altera las banderas de auditoría ni afirma que una política esté aplicada. Para datos regulados no se inventa un período legal de retención: se pide validarlo con el área responsable. Desktop permite guardar perfiles empresariales versionados y declarar el contexto para una consulta; también permite registrar por control la intención empresarial y su justificación. Estas declaraciones siguen marcadas como `declared_not_verified` y no aplican políticas.

Estas recomendaciones mantienen separadas tres preguntas: **qué declaró la empresa**, **qué pudo observar SOPTRAZ** y **qué debe decidir/verificar el responsable**. Una restricción USB declarada no prueba que el bloqueo funcione; un evento PnP no prueba copia de archivos; la auditoría de archivos requiere alcance y SACL; y una retención objetivo no prueba que el colector conserve los eventos.

El contrato rechaza propiedades desconocidas, claves duplicadas, UTF-8 inválido, JSON adicional después del documento, controles duplicados y perfiles mayores a 32 KiB. `--profile` y `--organization-profile` son alternativas excluyentes. La importación no guarda automáticamente el archivo en un repositorio central y no modifica el equipo. El archivo también puede comprobarse sin consultar el equipo con `soptraz validate organization-security-profile ruta/al/perfil.json`.

## Estados que debe mostrar

- `configured`: la API confirmó que el control está configurado.
- `not_configured`: la fuente consultada confirmó que no está configurado.
- `partial`: solo se pudo verificar una parte del control.
- `unknown`: no existe evidencia suficiente para afirmar su estado.
- `unsupported`: el SO o la edición no expone una fuente compatible.
- `permission_denied`: la consulta fue rechazada por permisos.
- `not_applicable`: el control no corresponde al perfil aprobado.

**No usar** un booleano único `enabled` que confunda desconocido, no consultable y deshabilitado.

## Matriz inicial de controles

### Windows

| Control | Fuente/elementos a inspeccionar | Recomendación inicial | Cuidado |
|---|---|---|---|
| Inicios de sesión | política efectiva de Logon/Logoff; Security 4624/4625/4634/4647 | Éxito y fallo suelen ser útiles en equipos corporativos | 4624 incluye sesiones de red, servicios, desbloqueos y RDP; no todo es una persona ante el teclado |
| Cuentas y grupos | cuentas locales, miembros de Administrators y eventos 4720/4722/4725/4726/4732/4740 | revisar cambios y privilegios; comparar con lista autorizada de la empresa | una cuenta integrada/de servicio no es automáticamente sospechosa |
| Cambios de política | Audit Policy Change; eventos 4719 y 1102 | alertar ante cambio de política o limpieza del log | la ausencia de esos eventos puede indicar falta de auditoría |
| Creación de procesos | Audit Process Creation; evento 4688 | valorar en equipos privilegiados/servidores y puestos de mayor riesgo | la línea de comandos es un control separado; puede guardar secretos en texto plano |
| USB | PnP 6416; Audit Removable Storage; 4656/4658/4663 | valorar cuando el uso de medios extraíbles esté permitido o sea un riesgo | conectar un USB no prueba copia; los eventos solo existen desde que la auditoría estaba activa |
| Archivos críticos | Audit File System y SACL en directorios elegidos | aplicar de forma dirigida a datos críticos | habilitar globalmente produce ruido y sobrecarga el log |
| Red por proceso | WFP 5156/5157, Sysmon ya instalado o EDR existente | valorar en puestos privilegiados y servidores | WFP permitido puede generar alto volumen; Sysmon es opcional y su cobertura depende de la configuración |
| Retención y hora | configuración del canal Security, tamaño/retención y estado de sincronización horaria | mantener ventana útil y remitir eventos críticos fuera del equipo | un log local puede borrarse o alterarse por un administrador con control del host |

Inspecciones manuales de referencia (solo lectura):

```powershell
# Política de auditoría efectiva
auditpol /get /category:*

# Sesiones y fallos que existan en el log
Get-WinEvent -FilterHashtable @{
    LogName = 'Security'
    Id = 4624,4625,4634,4647,4648,4672
    StartTime = (Get-Date).AddDays(-7)
} -MaxEvents 500

# Cuentas locales y administradores locales
Get-LocalUser
Get-LocalGroupMember -Group 'Administrators'

# Conexiones TCP actuales: no es historial
Get-NetTCPConnection -State Established
```

El producto debe consultar las APIs nativas y no depender de ejecutar estos comandos como shell. Se muestran aquí para facilitar al técnico la comparación manual.

### macOS

| Control | Fuente/elementos | Recomendación inicial | Cuidado |
|---|---|---|---|
| Sesiones | `last`, `who`, logs accesibles | utilizar como contexto temporal cuando existan registros | no reconstruyen cada acción del usuario |
| Identidades locales | OpenDirectory/Directory Services y grupos locales | detectar cuentas y membresías para revisión | no marcar cuentas del sistema como maliciosas por defecto |
| Unified Logging | OSLogStore con filtros específicos | conservar eventos de seguridad que la API y permisos permitan consultar | retención y privacidad limitan la cobertura; la proyección actual de SOPTRAZ solo lee error/fault |
| BSM/audit | trails históricos existentes | leer solo como compatibilidad legacy | obsoleto desde macOS 11 y deshabilitado por defecto desde macOS 14 |
| Endpoint Security | cliente instalado y autorizado | opción futura para endpoints administrados | requiere entitlement de Apple, aprobación TCC/Full Disk Access y privilegios; no es portátil ni retroactivo |
| USB/archivos/red | logs existentes, inventario USB actual, sockets actuales | combinar solo con agente/política de auditoría ya desplegada | dispositivo conectado y socket activo no prueban copia ni exfiltración |

No recomendar activar BSM como estrategia nueva. Cualquier integración futura con Endpoint Security debe ser una distribución Desktop instalada, autorizada, actualizable y administrada.

### Linux

| Control | Fuente/elementos | Recomendación inicial | Cuidado |
|---|---|---|---|
| Sesiones/autenticación | wtmp/btmp, PAM, SSH, journal | revisar inicios y fallos si los registros existen | nombres de servicios/archivos varían por distro y pueden rotar |
| Identidades y grupos | NSS `getent`, grupos `sudo`/`wheel`, UID/GID | comparar administradores con la lista organizacional | NSS puede incluir LDAP/AD/SSSD; no limitarse a /etc/passwd |
| Audit daemon | estado, reglas cargadas, backlog y log | habilitar reglas diseñadas para el rol, no todas las syscalls | puede no estar instalado; reglas inexistentes no producen historia |
| Sesión original | campos `auid` y `ses` cuando auditd los registra | correlacionar acciones elevadas con usuario de login | servicios y procesos sin sesión pueden tener auid unset |
| Archivos de sistema | reglas específicas para /etc/passwd, /etc/shadow, /etc/group, sudoers y datos críticos | monitorizar cambios de identidad y archivos seleccionados | revisar el impacto y la carga de las reglas |
| Journal | persistencia, permisos y rotación | conservar una ventana de investigación suficiente | journal solo en /run puede perderse al reiniciar |

Comandos manuales read-only de referencia:

```bash
last -F
lastb -F
journalctl --list-boots
journalctl -u ssh.service --since "7 days ago"
sudo auditctl -s
sudo auditctl -l
sudo ausearch -m USER_LOGIN,USER_AUTH --start recent
sudo aureport --auth --summary
getent passwd
getent group sudo
getent group wheel
```

No todos los comandos/servicios existen en todas las distribuciones. El informe debe reconocer distribución, init system, disponibilidad de auditd, permisos y persistencia del journal antes de emitir una recomendación.

## Recomendación empresarial de referencia

### Base general

Para una estación de trabajo corporativa común, comenzar por autenticación exitosa/fallida, cambios de cuentas y grupos, cambios de política/limpieza de logs, retención razonable y hora confiable. Mantener privilegios mínimos y documentar quiénes son los administradores autorizados.

### Controles selectivos

Agregar creación de procesos, USB, auditoría de archivos y red solo cuando el rol y el riesgo lo justifiquen. La captura de comandos o el seguimiento de archivos personales requiere evaluación expresa de privacidad, acceso y retención. Los equipos de administración, servidores y puestos compartidos suelen necesitar una cobertura mayor que una computadora de uso individual, pero el perfil debe confirmarlo.

### Centralización

Para una empresa que necesita conservar evidencia aunque el equipo sea manipulado, recomendar un destino central bajo otro dominio de acceso/fallo: Windows Event Forwarding/SIEM, MDM/EDR, servidor de logs o una futura integración con SOPTRAZ Hub. Mantener la hora sincronizada y controlar permisos/retención del repositorio. La copia local por sí sola no protege frente a un administrador local malicioso.

### Qué no recomendar como base universal

- registrar todos los accesos a todos los archivos;
- guardar líneas de comandos en texto plano sin análisis de secretos y acceso;
- permitir WFP de alto volumen sin dimensionar retención;
- tratar cada cuenta desconocida como intrusión;
- deshabilitar servicios de seguridad para ahorrar recursos;
- instalar un agente de Endpoint Security en macOS sin distribución administrada y autorización;
- concluir que un equipo está limpio porque no aparecen eventos;
- activar hoy una política y prometer reconstruir hechos anteriores.

## Casos que no se pueden resolver solo desde el equipo

| Pregunta del técnico | Evidencia necesaria | Lo que no alcanza |
|---|---|---|
| ¿Qué archivos fueron copiados a un pendrive? | registros previos de acceso al origen y escritura al medio, identidad/sesión y correlación de proceso; idealmente EDR/DLP | evento de conexión USB 6416 o lista de archivos recientes |
| ¿Qué información se envió por correo o WhatsApp Web? | auditoría del proveedor/tenant, DLP/EDR, proxy o telemetría de navegador/endpoint habilitada previamente | historial de navegación o un socket TCP establecido |
| ¿Qué hizo una cuenta desconocida? | SID/UID, membresías, sesiones, eventos de procesos y archivos que ya se hubieran auditado | nombre mostrado por `netplwiz` |
| ¿Un proceso está enviando datos a un atacante? | firma/hash/ruta, identidad, padre, sockets, DNS y telemetría histórica/correlada | puerto inusual, nombre parecido a `winlogon.exe` o estado Established |

SOPTRAZ no debe capturar contenido de correo, mensajes privados o archivos personales para completar una correlación. Cuando la fuente adecuada no existe, el informe declara el límite y recomienda una arquitectura de registro previa.

## Privacidad y autorización

Antes de proponer controles de mayor detalle, el informe debe enumerar las categorías que quedarán registradas, quién tendrá acceso, la retención esperada, el volumen aproximado y el mecanismo de centralización. La empresa debe aprobar el propósito, informar a los usuarios cuando corresponda y revisar sus obligaciones legales y laborales.

## Fuentes

- [Microsoft Learn — Basic Audit Logon Events](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/basic-audit-logon-events).
- [Microsoft Learn — Advanced Audit Policy Configuration](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/security-best-practices/advanced-audit-policy-configuration).
- [Microsoft Learn — Audit Removable Storage](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/audit-removable-storage).
- [Microsoft Learn — Audit File System](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/audit-file-system).
- [Microsoft Learn — Event 4688: Process Creation](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4688).
- [Microsoft Learn — Win32_WinSAT](https://learn.microsoft.com/en-us/windows/win32/winsat/win32-winsat).
- [Apple Developer — Endpoint Security](https://developer.apple.com/documentation/endpointsecurity).
- [Apple Developer — OSLogStore](https://developer.apple.com/documentation/oslog/oslogstore).
- [macOS 26.7 Manual — auditd](https://man.freebsd.org/cgi/man.cgi?manpath=macOS+26.7&query=auditd&sektion=8).
- [Ubuntu Server — Audit system events with auditd](https://ubuntu.com/server/docs/how-to/security/auditd/).
- [systemd — Journal Fields](https://www.freedesktop.org/software/systemd/man/254/systemd.journal-fields.html).

## Límites

Este documento define el comportamiento esperado, no afirma que cualquiera de estos controles esté activo. La primera implementación debe ser read-only, demostrar la cobertura real en equipos de prueba y superar revisión de seguridad y privacidad antes de plantear cambios automáticos.

## Informe histórico de eventos (capacidad separada)

El comando `security-evidence-report` consulta eventos que Windows ya conservó en el canal `Security`; no activa políticas ni cambia retención. Está en desarrollo en el PR #142. Para alcance, IDs de evento y límites de privacidad, ver [informe de evidencia histórica](field-security-evidence-report.md) y ADR-0027.


## Biblioteca local de perfiles empresariales en Desktop

Desktop permite guardar, importar, exportar, seleccionar y eliminar versiones de perfiles empresariales. El almacén es local al usuario y dispositivo; no se sincroniza ni crea una copia central. Cada versión `id + SemVer` es inmutable: el mismo contenido puede guardarse otra vez sin duplicar, pero una modificación necesita una versión nueva. La importación valida el contrato JSON estricto antes de escribir. Se limita a 250 versiones y conserva el límite individual de 32 KiB.

La biblioteca es un mecanismo de reutilización y control de versiones, no un registro de aprobación. `updated_at` representa la fecha del archivo, no cuándo un responsable aprobó el contenido. La evaluación continúa siendo de solo lectura y las declaraciones permanecen `declared_not_verified`.

El editor permite declarar para cada una de las 13 subcategorías si es `required`, `preferred`, `optional`, `not_required` o `review`. Cada decisión necesita una justificación de al menos 10 caracteres. Los controles sensibles a alcance exigen una referencia lógica cuando se marcan como obligatorios o preferidos; el editor rechaza rutas reales y valida el formato del alias. Los controles sin declaración conservan la regla del perfil base. La decisión documenta lo que pide la empresa: no equivale a aprobación formal, no cambia la configuración y no convierte una observación desconocida en evidencia confirmada.
