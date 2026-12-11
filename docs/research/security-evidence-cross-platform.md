# Investigación: evidencia de accesos, actividad y posible extracción de datos

**Fecha de corte:** 2026-12-11  
**Estado:** investigación técnica y diseño; primera implementación read-only del lector Security de Windows en PR #142; macOS/Linux aún sin adaptadores.  
**Objetivo:** que SOPTRAZ permita al técnico reconstruir, hasta donde los registros realmente lo permitan, inicios de sesión, cuentas, procesos, dispositivos extraíbles, accesos a archivos y conexiones de red en Windows, macOS y Linux.

## Estado funcional en PR #142

El diseño ya tiene dos capacidades separadas en la rama de trabajo: `security-posture-report` inspecciona la política efectiva del sistema; `security-evidence-report` consulta una lista cerrada de eventos existentes en el canal Security de Windows. Ninguna activa auditoría, cambia retención o se eleva por su cuenta. La lectura histórica tiene ventana/limit, estados de permiso y parser XML de allowlist; 4688 es opt-in y no captura la línea de comandos. El evento 1102 requiere leer el autor desde `UserData/LogFileCleared`, no desde EventData.

El lector histórico todavía no cubre SACL/4663, PnP/6416, WFP, correo o webmail, y no permite demostrar que un archivo se copió o salió del equipo. macOS y Linux siguen `unsupported` para estos informes mientras no existan adaptadores nativos probados. Ver [especificación de evidencia histórica](../product/field-security-evidence-report.md) y [ADR-0027](../decisions/ADR-0027-windows-security-evidence-report.md).

## 1. Conclusiones ejecutivas

Hay una oportunidad funcional clara: SOPTRAZ ya reúne eventos operativos, inventario de procesos, actividad de procesos y actividad del equipo. PR #142 añade un primer lector histórico del canal Security de Windows para autenticación, cuentas, privilegios y cambios de política; todavía no es un informe forense completo y no cubre dispositivos extraíbles, acceso a archivos ni conexiones.

La primera decisión arquitectónica debe ser separar **diagnóstico operativo** de **evidencia de seguridad**. El actual `event-log-report` está diseñado para errores y salud del sistema y evita deliberadamente leer datos de identidad, mensajes y payloads de eventos. No debe convertirse en un colector forense añadiendo campos personales de manera accidental.

La futura capacidad debe distinguir siempre cuatro tipos de información:

1. **Evento auditado:** el sistema registró una acción concreta, con la identidad y campos que la política permitió conservar.
2. **Artefacto histórico:** una base, acceso directo, caché o metadato permite inferir que una aplicación o elemento fue utilizado, pero no prueba necesariamente quién lo abrió ni qué hizo.
3. **Instantánea actual:** una conexión o proceso existe en el momento de la captura; no reconstruye por sí misma una sesión histórica.
4. **Correlación o hipótesis:** varias señales coinciden temporalmente; no equivalen a demostrar causalidad, intrusión o exfiltración.

La ausencia de un registro no es prueba de ausencia de actividad. Las políticas de auditoría pueden estar desactivadas, los registros pueden haberse rotado o limpiado, los permisos pueden limitar la consulta y los datos pueden no haberse generado nunca.

## 2. Auditoría de lo que SOPTRAZ ya hace

En la cabeza revisada de PR #142:

| Capacidad existente | Cobertura real |
|---|---|
| `event-log-report` | Windows: canales `System` y `Application`, errores/advertencias y eventos de inicio/apagado seleccionados. macOS: Unified Logging de nivel error/fault y subconjunto de Diagnostic Reports. Linux: campos estructurados de prioridad/proveedor/transporte del journal local. No consulta sesiones de usuario ni auditoría Security. |
| `process-report` | Inventario acotado de PID, nombre, estado, memoria, hilos y CPU acumulada. No lee rutas, argumentos, usuario, sockets ni archivos abiertos. |
| `process-activity-report` | Tasas de CPU/RAM/E/S por proceso entre dos muestras. No identifica archivos, destinos de red ni el usuario responsable. |
| `system-activity-report` | Métricas agregadas del equipo, discos e interfaces. No recoge IP/MAC, destinos, sockets ni historial de conexiones. |
| `windows-startup-report` | Run/RunOnce, carpetas Startup y tareas con triggers BOOT/LOGON; el alcance actual no lee rutas de ejecutables, argumentos, cuentas de tareas ni prueba ejecución efectiva. |
| `windows-optimization-report` | Inspección read-only de una allowlist de servicios. No modifica el inicio ni detiene servicios. |

**Respuesta concreta:** SOPTRAZ aprovecha ya los registros del sistema para diagnosticar fallos, y dispone de inventarios y tasas de actividad; todavía no aprovecha `Security` para reportar `4624/4625`, no enumera cuentas locales con sus privilegios en un informe de seguridad, no reconstruye accesos a archivos, no correlaciona USB con escrituras de archivos y no atribuye conexiones activas a procesos dentro de un informe de seguridad.

Referencias internas: [informe de eventos](../product/field-event-log-report.md), [informe de procesos](../product/field-process-report.md), [actividad por proceso](../product/field-process-activity-report.md) y [actividad del equipo](../product/field-system-activity-report.md).

## 3. Windows: fuentes y comandos útiles

### 3.1. Inicio, apagado e inicios de sesión

El ejemplo de `6005` es útil para la línea temporal de arranque, pero no identifica a quien accedió: el evento `6005` significa que **se inició el servicio Windows Event Log**. Para una línea temporal de arranque/apagado conviene combinar:

- `Kernel-General` 12/13: inicio y apagado del sistema.
- `EventLog` 6005/6006/6009: servicio de eventos iniciado/detenido e información de versión.
- `Kernel-Power` 41 y `EventLog` 6008: apagado/reinicio inesperado.
- `User32` 1074: proceso/usuario que solicitó apagado o reinicio.

Para sesiones de usuario, la fuente principal es el canal `Security`:

| Evento | Qué registra | Precaución |
|---|---|---|
| 4624 | Inicio de sesión correcto | Interpretar siempre `Logon Type`; no todo inicio implica una persona sentada frente al equipo. |
| 4625 | Intento de inicio fallido | Revisar cuenta, tipo, origen y Status/SubStatus; varios fallos pueden ser errores legítimos de credenciales o servicios. |
| 4634 / 4647 | Sesión finalizada / cierre iniciado por usuario | No todos los escenarios generan ambos eventos. |
| 4648 | Uso de credenciales explícitas | No significa por sí solo robo de credenciales. |
| 4672 | Privilegios especiales asignados a una sesión | Es frecuente en cuentas de sistema/administración; requiere contexto. |

Tipos de inicio de sesión relevantes en 4624/4625: **2** interactivo local, **3** red, **5** servicio, **7** desbloqueo, **10** remoto interactivo/RDP y **11** interactivo con credenciales en caché. El evento puede incluir dirección IP, puerto y equipo de origen, pero Microsoft indica que estos campos dependen del protocolo y del contexto de autenticación; pueden quedar vacíos.

Ejemplos de consulta de solo lectura en PowerShell:

```powershell
# Arranques, apagados y reinicios
Get-WinEvent -FilterHashtable @{
    LogName = 'System'
    Id = 12,13,41,1074,6005,6006,6008,6009
    StartTime = (Get-Date).AddDays(-7)
} -MaxEvents 300

# Sesiones e intentos de autenticación (puede requerir permisos elevados)
Get-WinEvent -FilterHashtable @{
    LogName = 'Security'
    Id = 4624,4625,4634,4647,4648,4672
    StartTime = (Get-Date).AddDays(-7)
} -MaxEvents 500
```

El comando original con `Get-WinEvent` debe usar comillas ASCII normales y separar correctamente las claves: `@{ LogName='System'; Id=6005 }`. La consulta Security puede fallar por permisos. Sobre todo, los eventos no existen retroactivamente si la subcategoría de auditoría correspondiente no estaba generándolos o si el log fue rotado/limpiado.

### 3.2. Cuentas desconocidas, cuentas nuevas y privilegios

`netplwiz` es una interfaz útil, pero no es un inventario forense completo. Puede omitir identidades de servicio, cuentas deshabilitadas o identidades de dominio según el contexto. No conviene marcar automáticamente una cuenta como maliciosa porque el dueño no recuerde su nombre: Windows mantiene cuentas integradas, cuentas de servicio y cuentas administradas.

Comandos read-only para empezar:

```powershell
Get-LocalUser | Select-Object Name,Enabled,LastLogon,SID
Get-LocalGroupMember -Group 'Administrators'
Get-CimInstance Win32_UserProfile |
    Select-Object LocalPath,Loaded,LastUseTime
whoami /all
quser
```

Eventos complementarios de `Security`:

- 4720 / 4722 / 4725 / 4726: cuenta creada, habilitada, deshabilitada o eliminada.
- 4723 / 4724 / 4738: cambio/restablecimiento de contraseña y modificación de cuenta.
- 4728 / 4732: incorporación a grupos de seguridad globales/locales.
- 4740: bloqueo de cuenta.
- 4704 / 4705: asignación/retiro de derechos de usuario.
- 4719: cambio de la directiva de auditoría.
- 1102: se limpió el registro Security.

La correlación debe utilizar SID y Logon ID cuando estén presentes, no solo el nombre visible. Una cuenta puede renombrarse y un nombre puede reutilizarse; los servicios pueden iniciar sesión con identidades que no corresponden a usuarios humanos.

### 3.3. Procesos, conexiones y posible actividad maliciosa

`netstat -ano` muestra una instantánea de sockets TCP/UDP y PID. `ESTABLISHED` solo indica que una conexión TCP está establecida en ese instante. Un puerto no habitual, un nombre de proceso parecido a uno de Windows o una IP pública no demuestran malware.

Alternativa más estructurada:

```powershell
Get-NetTCPConnection -State Established |
    Select-Object LocalAddress,LocalPort,RemoteAddress,RemotePort,State,OwningProcess

# Sustituir 1234 por el PID observado
Get-CimInstance Win32_Process -Filter 'ProcessId = 1234' |
    Select-Object ProcessId,ParentProcessId,Name,ExecutablePath,CreationDate

Get-AuthenticodeSignature -FilePath 'C:\ruta\programa.exe'
Get-FileHash -Algorithm SHA256 -Path 'C:\ruta\programa.exe'
```

La investigación debe contrastar:

- Ruta real y directorio de origen, no solo el nombre del EXE.
- Firma Authenticode, editor, cadena de confianza y resultado de validación.
- SHA-256, reputación/allowlist controlada y versión del archivo.
- PID + hora de creación, proceso padre, usuario/token y sesión.
- Servicios, tareas programadas y puntos de inicio relacionados.
- Conexiones actuales y registros históricos disponibles en firewall, DNS, VPN, proxy o EDR.

Windows Filtering Platform (WFP) aporta un historial más útil que la instantánea, si la subcategoría **Audit Filtering Platform Connection** estaba activa:

- 5156: conexión permitida; el XML puede incluir PID, aplicación, dirección, IP/puertos origen/destino y protocolo.
- 5157: conexión bloqueada.
- 5154/5155 y 5158/5159: escucha o bind de puerto permitido/bloqueado.

La auditoría de conexiones permitidas puede producir un volumen alto de eventos. SOPTRAZ debe leer lo ya registrado y mostrar la ventana disponible; nunca activar esta política como efecto lateral. Consulta de solo lectura:

```powershell
Get-WinEvent -FilterHashtable @{
    LogName = 'Security'
    Id = 5156,5157
    StartTime = (Get-Date).AddDays(-1)
} -MaxEvents 500
```

**Sysmon (opcional, no integrado ni incluido):** si Microsoft Sysinternals Sysmon ya está instalado y tiene una configuración que registra esos eventos, `Microsoft-Windows-Sysmon/Operational` puede aportar 1 (ProcessCreate), 3 (NetworkConnect), 11 (FileCreate) y 22 (DNSQuery), entre otros. El evento 3 está deshabilitado por defecto en Sysmon y depende de la configuración. Se puede consultar sin modificarlo:

```powershell
Get-WinEvent -FilterHashtable @{
    LogName = 'Microsoft-Windows-Sysmon/Operational'
    Id = 1,3,11,22
    StartTime = (Get-Date).AddDays(-1)
} -MaxEvents 500
```

Sysmon es un componente adicional: SOPTRAZ no lo instala, descarga ni redistribuye. Si el canal no existe o no contiene un tipo de evento, eso no prueba que la actividad no ocurrió.

Un ejecutable firmado también puede ser vulnerable o malicioso; uno sin firma no es automáticamente malware. Los PID se reutilizan, por lo que no se deben correlacionar eventos separados solo por PID sin tiempo de creación/instancia.

### 3.4. Procesos iniciados, tareas y servicios añadidos

Eventos que vale la pena consultar, si la política los genera:

- 4688: creación de procesos. La línea de comandos solo aparece si se habilitó explícitamente la opción correspondiente; puede contener contraseñas, tokens o datos privados.
- 4697 y 7045: instalación/registro de servicios.
- 4698 / 4699 / 4700 / 4701 / 4702: creación, eliminación, habilitación, deshabilitación o actualización de tareas programadas.
- 5140 / 5145: acceso a un recurso compartido de red y comprobación detallada de acceso, cuando se audita el uso de recursos compartidos.
- 5156 / 5157: conexión de red permitida/bloqueada por Windows Filtering Platform; la auditoría puede ser de alto volumen.
- 1102 / 4719: borrado del log y cambio de auditoría.

SOPTRAZ no debe habilitar automáticamente command-line auditing: Microsoft advierte que puede registrar argumentos en texto plano y exponer secretos a cualquier lector del registro.

### 3.5. USB, almacenamiento extraíble y archivos copiados

Hay que separar tres preguntas:

1. **¿Se conectó un dispositivo?** Audit PNP Activity puede registrar el evento 6416 cuando está habilitado; contiene identificadores y descripción del dispositivo. También existen rastros de instalación en `%SystemRoot%\inf\setupapi.dev.log`, pero ese archivo describe instalación/configuración de dispositivos y no prueba que se copiaron datos.
2. **¿Se accedió a archivos en el USB?** Audit Removable Storage puede registrar accesos a objetos del medio extraíble (eventos 4656/4663/4658), cuando esa subcategoría estaba habilitada.
3. **¿Qué archivos salieron de la PC?** Para reconstruir una copia con mayor confianza se necesitan registros de lectura en el origen y escritura en el destino, además del usuario/Logon ID, proceso y hora. La política Audit File System usa SACL en los objetos; Audit Removable Storage tiene reglas específicas para medios extraíbles. Si no estaba activada antes, no se puede reconstruir retroactivamente esa actividad.

Comandos de inspección actuales:

```powershell
Get-PnpDevice -PresentOnly
Get-WinEvent -FilterHashtable @{
    LogName = 'Security'
    Id = 6416,4656,4658,4663
    StartTime = (Get-Date).AddDays(-7)
} -MaxEvents 500
```

La presencia de un registro 6416 demuestra reconocimiento de un dispositivo, no copia de archivos. Un registro 4663 puede aportar el objeto, usuario/proceso y acceso auditado, pero su presencia y detalle dependen de la política efectiva y de la configuración de auditoría. Copias a través de ZIP, imágenes crudas, sincronizadores, almacenamiento en red o navegador pueden requerir otras fuentes.

### 3.6. Archivos recientes y Reliability Monitor

Artefactos que pueden ayudar a reconstruir una actividad por perfil:

- `%APPDATA%\Microsoft\Windows\Recent`: accesos directos LNK.
- Jump Lists (`AutomaticDestinations` / `CustomDestinations`): referencias recientes utilizadas por aplicaciones.
- RecentDocs/MRU, Prefetch y Amcache: artefactos de uso de documentos/aplicaciones o ejecución, según versión y configuración.
- NTFS MFT/USN Journal: cambios de metadatos y actividad de filesystem; no equivalen a un registro completo de lecturas/archivos abiertos por usuario.

Estos artefactos pueden sobrevivir a una sesión y ser útiles para triage, pero no prueban por sí solos qué persona leyó un archivo. Los metadatos Last Access pueden estar deshabilitados, demorados o alterados; el reloj del sistema también puede estar mal.

`perfmon /rel` abre Reliability Monitor y muestra el historial de estabilidad. Para inspeccionar la fuente WMI cuando esté disponible:

```powershell
Get-CimInstance -Namespace root/cimv2 -ClassName Win32_ReliabilityRecords |
    Sort-Object TimeGenerated -Descending |
    Select-Object -First 100 TimeGenerated,SourceName,EventIdentifier,ProductName,Message
```

La clase WMI depende del proveedor/política Configure Reliability WMI Providers; no existe en todas las instalaciones (por ejemplo, Server Core no la ofrece). SOPTRAZ ya clasifica varios eventos operativos equivalentes desde Event Log, pero todavía no genera una vista específica tipo Reliability Monitor.

### 3.7. WinSAT / Windows Experience Index

`winsat formal` ejecuta una evaluación de rendimiento; no es un historial de salud ni una prueba de seguridad. `Get-CimInstance Win32_WinSAT` devuelve la evaluación formal más reciente cuando la clase está presente. La documentación de Microsoft advierte que WinSAT/Win32_WinSAT puede alterarse o no estar disponible en versiones posteriores a Windows 8.1; además, D3DScore dejó de medir la evaluación 3D en versiones posteriores a 8.1.

Por eso:

- Puede mostrarse como **resultado histórico heredado** si la clase y la fecha de evaluación existen.
- No debe ser el score principal ni compararse entre generaciones de Windows.
- `winsat formal` no debe ejecutarse en `pc-check` automáticamente: es un benchmark que carga CPU, memoria, gráficos y almacenamiento. Debe ser una prueba solicitada por el técnico, con explicación del impacto.
- SOPTRAZ necesita construir su propia batería reproducible, con estado de energía, temperatura, throttling, versión de controlador, duración y alcance explícitos, y sin porcentajes de mejora inventados.

## 4. macOS: fuentes y comandos útiles

macOS no tiene un equivalente directo al canal Security de Windows. Las fuentes tienen distintos alcances:

### 4.1. Sesiones e identidades

```bash
last
who
dscl . -list /Users
dscl . -read /Groups/admin GroupMembership
id nombre_de_usuario
```

`last` y `who` presentan información de sesiones disponible en los registros del sistema; no reconstruyen cada acción de una persona. `dscl` lista identidades del directorio local, incluyendo muchas cuentas de sistema. No toda cuenta listada es una cuenta interactiva. Deben interpretarse UniqueID, shell, home, grupos y propósito.

Unified Logging permite inspeccionar eventos recientes:

```bash
log show --last 7d --style compact \
  --predicate 'process == "loginwindow" OR process == "authd" OR process == "sshd"'
```

Los mensajes y su retención varían por versión, subsistema, privacidad y permisos. Una entrada no debe interpretarse como login humano sin revisar el evento específico.

### 4.2. BSM/OpenBSM heredado y Endpoint Security moderno

**Corrección importante para macOS actual:** el manual de macOS 26.7 indica que el subsistema `audit(4)`/BSM quedó obsoleto desde macOS 11, deshabilitado por defecto desde macOS 14 y será retirado en una versión futura. Por eso `praudit`/`auditreduce` no son una base fiable para una función nueva portable ni deben describirse como auditoría activa por defecto.

Si la máquina conserva trails BSM históricos, el técnico puede comprobar si existen y leerlos en modo estrictamente read-only:

```bash
ls -lah /var/audit
praudit -l /var/audit/current
```

La consulta solo se intenta si el archivo existe, la utilidad está presente y el usuario tiene permiso de auditoría. Si no hay trail, el servicio está deshabilitado o la herramienta no está disponible, la cobertura es `not_configured`/`unavailable`, no "sin actividad". **SOPTRAZ no debe** copiar `audit_control.example`, ejecutar `audit -i`, habilitar `com.apple.auditd`, cambiar clases ni reiniciar el servicio durante la inspección: eso modifica el equipo y no recupera eventos pasados. Las clases de lectura/escritura solo habrían generado registros si estaban configuradas antes del incidente.

Para obtener un flujo de eventos de seguridad en macOS moderno, Apple señala **Endpoint Security** como la vía actual. No es una simple API que cualquier CLI pueda abrir: requiere solicitar a Apple el entitlement `com.apple.developer.endpoint-security.client`; `es_new_client` falla si falta. También exige aprobación del usuario mediante TCC/Full Disk Access y ejecución con los privilegios adecuados. Es una posible integración para una edición Field Desktop instalada/administrada, con consentimiento y empaquetado de extensión; no es una función portable que debamos prometer desde un pendrive. El stream empieza cuando el cliente autorizado está activo y no reconstruye eventos anteriores a su instalación.

La API OSLogStore está documentada por Apple, pero la implementación actual de SOPTRAZ conserva únicamente entradas error/fault y omite mensajes, argumentos, sender, proceso y PID por privacidad. No debe reutilizarse esa proyección restringida como si fuera auditoría completa de accesos.

### 4.3. Archivos, USB y conexiones

```bash
# Dispositivos USB presentes y dispositivos/volúmenes detectados actualmente
system_profiler SPUSBDataType
diskutil list

# Conexiones TCP actualmente establecidas y proceso propietario
lsof -nP -iTCP -sTCP:ESTABLISHED
nettop -P -L 1

# Identidad del proceso y revisión local del binario (si se conoce su ruta)
ps -p 1234 -o pid,ppid,user,comm
codesign --verify --deep --strict --verbose=2 /ruta/al/binario
spctl --assess --type execute --verbose=4 /ruta/al/binario
shasum -a 256 /ruta/al/binario

# Metadato de último uso de Spotlight, si existe para el elemento
mdls -name kMDItemLastUsedDate /ruta/al/archivo
```

`system_profiler` y `diskutil` describen el estado actual, no un historial infalible de conexiones USB. Unified Logging puede conservar rastros de conexión según versión, retención y subsistema, pero no prueba que se copiaron archivos. Spotlight/Finder recent metadata es un artefacto auxiliar, no una auditoría de lectura. FSEvents sirve para cambios del filesystem y no registra cada lectura de archivo. Para atribuir opens/reads a usuario/proceso se necesita una fuente de auditoría apropiada. En macOS moderno, la captura nueva requeriría un cliente Endpoint Security aprobado; un trail BSM solo se usa como histórico legacy si existe.

`lsof` y `nettop` son instantáneas de sockets y procesos; no demuestran transferencia de datos ni permiten identificar el contenido TLS. La firma de código y notarización ayudan a evaluar procedencia, pero no son garantías de inocuidad.

## 5. Linux: fuentes y comandos útiles

La disponibilidad depende de la distribución, el init system, PAM, SSH y de que los registros sean persistentes.

### 5.1. Sesiones, autenticación y cuentas

```bash
last -F
lastb -F
who
loginctl list-sessions
journalctl --list-boots
journalctl -u ssh.service --since "7 days ago"
journalctl _COMM=sshd --since "7 days ago"

getent passwd
getent group sudo
getent group wheel
id nombre_de_usuario
```

- `last` lee `wtmp`; `lastb` consulta `btmp` (si se mantiene y existe). Estos archivos pueden faltar, rotar o ser modificados.
- El nombre del servicio SSH cambia por distribución (`ssh`/`sshd`). Los registros de autenticación también pueden estar en `/var/log/auth.log`, `/var/log/secure` o el journal.
- `getent` consulta NSS; puede incluir cuentas locales, LDAP/AD y otras fuentes. Los grupos administrativos suelen ser `sudo` o `wheel`, pero no son universales.

### 5.2. Linux Audit (auditd)

Cuando auditd está instalado/activo y existen reglas adecuadas:

```bash
sudo ausearch -m USER_LOGIN,USER_AUTH --start recent
sudo ausearch -f /ruta/al/archivo --start recent
sudo aureport --auth --summary
sudo auditctl -l
```

`auditctl -l` solo inspecciona reglas activas. No debe confundirse con la capacidad de buscar hechos históricos: si una regla de acceso a archivos no existía cuando sucedió el evento, no habrá registro retroactivo. Las reglas de auditoría pueden afectar rendimiento y generar volúmenes grandes; SOPTRAZ no debe instalarlas o modificarlas automáticamente. En algunos sistemas hay una regla predeterminada `never,task` que desactiva el procesamiento de reglas para nuevas tareas. La cobertura debe declararse parcial/no configurada cuando no se pueda demostrar.

### 5.3. Archivos recientes por usuario

Algunos escritorios Linux guardan referencias a documentos recientes del usuario, pero no hay un registro universal compartido por todas las aplicaciones:

- GTK/GNOME y aplicaciones compatibles: `~/.local/share/recently-used.xbel` (o `$XDG_DATA_HOME/recently-used.xbel`).
- KDE: `~/.local/share/RecentDocuments/` y datos auxiliares de actividad de KDE.
- Flatpak puede mantener datos separados por aplicación bajo `~/.var/app/<app-id>/data/`.

Estos artefactos pueden incluir URI/ruta, marcas temporales y la aplicación que registró el documento. Solo describen aplicaciones que escriben esa lista; pueden borrarse, no generarse o no reflejar lecturas reales. No son prueba de que un usuario leyó el contenido ni cubren accesos por terminal, servicios o aplicaciones que no registran recientes.

### 5.4. Dispositivos, conexiones, procesos y estabilidad

```bash
# Dispositivos presentes
lsusb
lsblk -o NAME,TYPE,SIZE,TRAN,MODEL,SERIAL,MOUNTPOINTS

# Mensajes recientes de kernel/dispositivos; retención dependiente del sistema
journalctl -k --since "7 days ago"

# Conexiones TCP activas y proceso/usuario
ss -tpn state established
lsof -nP -iTCP -sTCP:ESTABLISHED

# PID, padre y ejecutable
ps -fp 1234
readlink -f /proc/1234/exe
sha256sum /ruta/al/ejecutable
file /ruta/al/ejecutable

# Eventos de arranque y problemas
journalctl -b -p warning..alert
last reboot
```

`lsusb`/ `lsblk` son inventarios actuales. El journal de kernel puede conservar el evento de conexión, pero no los archivos copiados. Las opciones y permisos de `ss` determinan cuánto se puede atribuir a PID/usuario. Los registros persistentes de systemd pueden no estar habilitados; un journal volátil desaparece al reiniciar. `atime` no es una auditoría fiable: puede estar deshabilitado, ser `relatime` o actualizarse con retraso.

## 6. ¿Puede saberse si se extrajo información por USB, correo o WhatsApp Web?

No existe un comando universal que reconstruya el contenido de una exfiltración. El nivel de evidencia disponible cambia según el camino:

| Vía | Lo que el equipo podría registrar | Lo que normalmente no demuestra por sí solo |
|---|---|---|
| Pendrive/USB | Conexión/reconocimiento, montaje, usuario/proceso y accesos a rutas si la auditoría estaba configurada | Que se copiaron todos los archivos, el volumen exacto transferido o que el contenido llegó intacto al destino |
| Correo | Actividad del cliente, conexiones, historial local; auditoría de servidor/tenant si existe | El contenido del adjunto transferido desde una conexión TLS sin logs del cliente/servidor |
| WhatsApp Web | Navegación al servicio, proceso del navegador, conexiones y artefactos locales limitados | Qué chats/archivos se enviaron o descargaron; el tráfico cifrado no expone el contenido |
| Nube/sincronización | Cliente de sincronización, logs locales, auditoría de proveedor/organización | El contenido transferido si no hay log de aplicación/proveedor |
| Red corporativa | DNS, firewall, proxy, VPN, NetFlow/flows, EDR/DLP y registros del servidor | Identidad/contenido completo si no se instrumentó esa capa |

Para probar mejor una transferencia se necesita una combinación de registros del endpoint, auditoría de archivos, registros de la aplicación o del servicio y telemetría de red. Una conexión TCP a una IP no permite saber qué archivo se envió. El navegador puede establecer conexiones normales a muchos dominios y puertos comunes; el puerto 443 no excluye malware y un puerto atípico no lo demuestra.

## 7. Diseño recomendado para SOPTRAZ

### 7.1. Comando y módulo separados

Propuesta: `security-evidence-report [--hours 1..720] [--limit 1..2000] [--json]`, con módulo `internal/modules/securityevidence` separado de `eventlogreport`.

Secciones del informe:

- **Sesiones e inicios:** inicio correcto/fallido, tipo, cuenta/SID disponible, origen cuando exista, inicio/cierre y calidad de los campos.
- **Cuentas y privilegios:** cuentas locales/del sistema, habilitadas/deshabilitadas, grupos administrativos y cambios auditados.
- **Procesos y persistencia:** proceso/parent/PID + hora de creación, firma/hash/ruta cuando se autorice, servicios y tareas nuevas.
- **Dispositivos extraíbles:** conexión, identidad disponible, montaje, sesiones y actividad auditada sobre medios removibles.
- **Actividad de archivos:** accesos auditados y cambios, solo donde la plataforma realmente los registre; no inferir lecturas desde timestamps.
- **Conexiones:** instantánea TCP/UDP por PID/instancia, usuario, proceso y destino si el SO expone esos campos; declarar expresamente que no es historial.
- **Integridad de auditoría:** políticas activas visibles, logs ausentes/rotados/limpiados, cambios de política, ventana cubierta y fuentes inaccesibles.

### 7.2. Secuencia de implementación

1. **Windows — primera entrega:** consulta read-only del canal Security con Windows Event Log API (sin PowerShell ni shell), allowlist versionada de IDs y parser XML estricto. Comenzar por 4624/4625/4634/4647/4648/4672, 4720/4722/4725/4726/4732/4740 y 1102/4719. Extraer únicamente campos permitidos y mostrar logon type, cuenta y origen cuando estén presentes. Agregar inventario actual de usuarios y grupo Administrators mediante API nativa, diferenciando error de permisos, no soportado y fuente vacía.
2. **Windows — actividad y USB:** 6416, 4656/4658/4663, 4688, 4697/4698 y 5140/5145 si los canales/políticas están disponibles. Registrar qué auditoría estaba activa; nunca habilitarla en el equipo del cliente como efecto colateral.
3. **macOS:** sesiones disponibles (`last`/`who`), usuarios/grupos y Unified Logging con proyección de privacidad explícita. BSM/OpenBSM solo como lector de trails históricos si la máquina los conserva; no activar auditd. Para captura futura, estudiar un cliente Endpoint Security en Field Desktop: requiere entitlement de Apple, aprobación TCC/Full Disk Access y privilegios/extension instalados.
4. **Linux:** wtmp/btmp y journal de autenticación; inspección de auditd/rules activos y lectura de USER_LOGIN/USER_AUTH/EXECVE/FILE cuando existan. No instalar auditd ni agregar reglas al recolectar.
5. **Correlación multiplataforma:** vincular SID/UID, Logon ID/audit session, PID + hora de inicio, identificadores de dispositivo y timestamps UTC; resolver contradicciones sin inventar una secuencia cuando falten eventos.
6. **Informe y exportación:** incluir límites, retención, canales consultados, cobertura, reloj/zona, permisos, truncamiento y huecos. La exportación con rutas, usuarios, IP o hashes requiere una acción explícita del técnico y advertencia de datos personales.

### 7.3. Contrato de seguridad y privacidad

- Solo lectura; no ejecutar comandos arbitrarios ni scripts del sistema.
- No cambiar auditpol, directivas locales, SACL, auditd, audit_control, firewall ni registros.
- No leer contenido de documentos, correo, chats o archivos personales.
- No inspeccionar memoria de procesos, capturar paquetes o descifrar TLS.
- No exportar mensajes de logs crudos ni argumentos de proceso por defecto.
- Los datos de identidad, rutas, IP, SID/UID y hash son sensibles; informe local por defecto, redacción configurable y exportación explícita.
- Registrar por fuente: `ok`, `partial`, `permission_denied`, `unsupported`, `unavailable`, `not_configured`, `truncated`.
- Los hallazgos deben describir señales y próximos pasos, no etiquetar automáticamente una cuenta o proceso como atacante.

## 8. Prioridad funcional resultante

Esta investigación se alinea con la prioridad local-first de SOPTRAZ. La siguiente utilidad funcional a implementar debe ser el **informe de evidencia de seguridad**, comenzando en Windows con sesiones/cuentas y continuando con USB/archivos, luego Linux audit/journal. En macOS se usarán sesiones/logs disponibles y BSM solo como histórico legacy; Endpoint Security queda como integración futura instalada y autorizada. No se debe retrasar el diagnóstico operativo existente ni mezclar el alcance del informe de errores.

En paralelo, el benchmark del equipo debe evolucionar desde métricas instantáneas a pruebas controladas y reproducibles. WinSAT puede aparecer como dato histórico opcional, nunca como nota universal ni sustituto de mediciones propias.

## 9. Referencias primarias

### Microsoft
- [Basic Audit Logon Events](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/basic-audit-logon-events)
- [Event 4624 — successful logon](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4624)
- [Event 4625 — failed logon](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4625)
- [Advanced Audit Policy Configuration](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/security-best-practices/advanced-audit-policy-configuration)
- [Audit PNP Activity / Event 6416](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/audit-pnp-activity)
- [Audit Removable Storage](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/audit-removable-storage)
- [Event 4663 — object access](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4663)
- [Event 4688 — process creation](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-4688)
- [Event 1102 — Security log cleared](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-1102)
- [Get-NetTCPConnection](https://learn.microsoft.com/en-us/powershell/module/nettcpip/get-nettcpconnection)
- [Event 5156 — WFP permitted connection](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/event-5156)
- [Audit Filtering Platform Connection](https://learn.microsoft.com/en-us/windows/security/threat-protection/auditing/audit-filtering-platform-connection)
- [Sysmon events](https://learn.microsoft.com/en-us/windows/security/operating-system-security/sysmon/sysmon-events)
- [Sysmon configuration and event filtering](https://learn.microsoft.com/en-us/windows/security/operating-system-security/sysmon/sysmon-configuration-files)
- [perfmon command](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/perfmon)
- [Win32_WinSAT](https://learn.microsoft.com/en-us/windows/win32/winsat/win32-winsat)

### Apple / macOS
- [Apple OSLogStore documentation](https://developer.apple.com/documentation/oslog/oslogstore)
- [macOS `log(1)` manual](https://man.freebsd.org/cgi/man.cgi?manpath=macOS+26.7&query=log&sektion=1)
- [Endpoint Security entitlement](https://developer.apple.com/documentation/BundleResources/Entitlements/com.apple.developer.endpoint-security.client)
- [Endpoint Security `es_new_client`](https://developer.apple.com/documentation/endpointsecurity/es_new_client%28_%3A_%3A%29)
- [macOS 26.7 `auditd(8)` — deprecation/disabled by default since macOS 14](https://man.freebsd.org/cgi/man.cgi?manpath=macOS+26.7&query=auditd&sektion=8)
- [macOS 26.7 `praudit(1)`](https://man.freebsd.org/cgi/man.cgi?manpath=macOS+26.7&query=praudit&sektion=1)
- [OpenBSM project and tools (legacy BSM implementation)](https://github.com/openbsm/openbsm)

### Linux
- [Ubuntu Server — auditd](https://ubuntu.com/server/docs/how-to/security/auditd/)
- [ausearch(8)](https://man7.org/linux/man-pages/man8/ausearch.8.html)
- [auditctl(8)](https://man7.org/linux/man-pages/man8/auditctl.8.html)
- [journalctl(1)](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html)
- [GNOME/GTK recently-used.xbel artifact reference](https://www.linuxforensics.app/en/artifacts/gnome-recently-used)
- [last(1)](https://man7.org/linux/man-pages/man1/last.1.html)

**Nota de revisión:** las referencias se revisaron el 2026-12-11. Las versiones, permisos y políticas del equipo objetivo deben verificarse en tiempo de ejecución; una referencia de documentación no sustituye una prueba nativa por edición/distribución.
