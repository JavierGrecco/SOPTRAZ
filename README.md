<div align="center">
  <img src="assets/brand/logo-horizontal.svg" width="720" alt="SOPTRAZ — Diagnóstico, soporte y recuperación">
  <p><strong>Diagnóstico, soporte y recuperación para técnicos informáticos.</strong></p>
  <p>Un kit de trabajo local y portable para entender qué sucede en un equipo, reunir evidencias y preparar intervenciones seguras.</p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.4">
    <img src="https://img.shields.io/badge/Platforms-Windows%20%7C%20macOS%20%7C%20Linux-334155?style=for-the-badge" alt="Windows, macOS y Linux">
    <img src="https://img.shields.io/badge/Field-Offline--first-2563EB?style=for-the-badge" alt="Field offline first">
    <img src="https://img.shields.io/badge/CLI-Disponible-15803D?style=for-the-badge" alt="CLI disponible">
    <img src="https://img.shields.io/badge/Desktop-Prototipo%20en%20PR-64748B?style=for-the-badge" alt="Prototipo Desktop en pull request">
  </p>
</div>

---

## 🧭 Contenido

- [Qué es SOPTRAZ](#-qué-es-soptraz)
- [Identidad visual](#-identidad-visual)
- [Empezar a utilizarlo](#-empezar-a-utilizarlo)
- [Herramientas del técnico](#-herramientas-del-técnico)
- [Estado real de las capacidades](#-estado-real-de-las-capacidades)
- [Cómo trabaja y qué protege](#-cómo-trabaja-y-qué-protege)
- [Field, Desktop y Hub](#-field-desktop-y-hub)
- [Arquitectura](#-arquitectura)
- [Desarrollo y pruebas](#-desarrollo-y-pruebas)
- [Documentación](#-documentación)

---

## 🧰 Qué es SOPTRAZ

SOPTRAZ es una plataforma modular que busca reunir en un único entorno las utilidades que un técnico necesita durante el diagnóstico y mantenimiento de computadoras, notebooks y otros equipos compatibles.

No pretende ser un conjunto de scripts sueltos ni un instalador de programas de terceros. El núcleo coordina módulos especializados, captura datos mediante las APIs nativas de cada sistema y normaliza los resultados para que puedan revisarse, compararse y documentarse.

### El objetivo de Field

- Diagnosticar primero el equipo local, incluso cuando no tiene conexión a Internet.
- Reunir información útil de sistema, recursos, almacenamiento, procesos, servicios, dispositivos y registros.
- Identificar qué fuentes respondieron, cuáles fueron parciales y cuáles no están soportadas.
- Conservar evidencias e informes técnicos sin modificar el equipo durante el diagnóstico.
- Preparar procedimientos y reparaciones verificables, siempre bajo control del técnico.

SOPTRAZ está en desarrollo activo. La CLI integrada en `main` reúne diagnósticos locales de sistema, procesos, servicios, dispositivos, eventos, almacenamiento y conectividad. El PR #142 (Draft, todavía no integrado en `main`) contiene el prototipo Wails de Desktop con Resumen, Diagnóstico, Procesos, Actividad, Orientación, Seguridad, Mantenimiento Windows y Toolbox. En esa rama, `windows-offline-discovery` enumera volúmenes e instalaciones candidatas; cada candidato tiene un ID SHA-256 determinista por Volume GUID y carpeta Windows, y la selección vuelve a comprobar que siga presente. La cabeza `77e2420` aprobó CI general 7/7 y Desktop 4/4. La etapa REGF añade validación estructural y una copia inmutable acotada en memoria con SHA-256; los límites de inspección que se alcanzan se clasifican como `unsupported`, no como corrupción demostrada. No abre hives desde Windows ni lee claves/valores, no procesa LOG1/LOG2 y no habilita EVTX offline. Ninguna CI sustituye pruebas WinPE/hardware reales.

## 🎨 Identidad visual

La marca de SOPTRAZ utiliza una **S geométrica construida como pista de circuito**, dentro de un marco técnico. Representa sistema, señal, diagnóstico y conexión. La identidad grafito, azul y cian es propia de una herramienta profesional de soporte: no reutiliza la paleta ni los recursos comerciales de otros proyectos.

- [Guía de marca y paleta](assets/brand/BRAND.md)
- [Logotipo horizontal SVG](assets/brand/logo-horizontal.svg)
- [Símbolo para aplicación y pendrive](assets/brand/mark.svg)
- [Versión clara para fondos oscuros](assets/brand/logo-mono-light.svg)

---

## 🚀 Empezar a utilizarlo

### Requisitos

- Go **1.27.4**, fijado en `go.mod`.
- Windows, macOS o Linux para las capacidades compatibles con cada plataforma.
- No requiere Hub ni una cuenta cloud para ejecutar los diagnósticos locales disponibles.

### Obtener el código

```bash
git clone https://github.com/JavierGrecco/SOPTRAZ.git
cd SOPTRAZ
```

### Primeros comandos disponibles en `main`

```bash
# Ver comandos, versión y plataforma
go run ./cmd/soptraz help
go run ./cmd/soptraz version
go run ./cmd/soptraz host-info

# Diagnóstico local inicial (no requiere Internet)
go run ./cmd/soptraz pc-check
go run ./cmd/soptraz pc-check --json

# En desarrollo: telemetría ligera de solo lectura
go run ./cmd/soptraz telemetry snapshot --json
go run ./cmd/soptraz telemetry watch --interval 10s --format ndjson

# Informes especializados
go run ./cmd/soptraz system-report
go run ./cmd/soptraz process-report
go run ./cmd/soptraz service-report
go run ./cmd/soptraz battery-report
go run ./cmd/soptraz thermal-report
go run ./cmd/soptraz graphics-report
go run ./cmd/soptraz device-errors-report
go run ./cmd/soptraz event-log-report

# Almacenamiento y preservación (solo análisis/prevalidación)
go run ./cmd/soptraz storage-report --input captura-smartctl.json
go run ./cmd/soptraz recovery-plan --input plan-rescate.json


# Orientación inicial de rescate pre-arranque (solo lectura)
go run ./cmd/soptraz rescue-readiness --scenario no-boot --os windows --arch x64 --data preserve --encryption bitlocker

# Descubrimiento y selección revalidada de Windows offline (rama PR #142)
go run ./cmd/soptraz windows-offline-discovery --json
go run ./cmd/soptraz windows-offline-discovery --select win-<sha256> --json

# Perfil y diagnóstico horario
go run ./cmd/soptraz device-profile
go run ./cmd/soptraz time-status

# Pruebas de red explícitas
go run ./cmd/soptraz dns-test --name example.com
go run ./cmd/soptraz network-test --target 192.168.1.1:443
```

El inventario físico requiere seleccionar explícitamente el origen y una carpeta de destino. Este ejemplo corresponde al adaptador Linux:
```bash
go run ./cmd/soptraz disk-inventory --source /dev/sda --destination /mnt/rescates/caso-001
```

La prueba de red es explícita y acotada: consulta un destino indicado por el técnico y realiza un intento TCP; no es un escáner de puertos ni modifica la configuración de red.

Para validar un documento contra los contratos disponibles:

```bash
go run ./cmd/soptraz validate <tipo-de-contrato> <archivo.json>
```

### Herramienta en desarrollo dentro del PR #142

Este comando está disponible en la rama de trabajo, pero todavía no en `main`. Solo funciona en Windows/WinPE y realiza descubrimiento de metadatos, sin leer contenido de archivos ni modificar volúmenes. El `--select ID` vuelve a enumerar los volúmenes y confirma que el mismo candidato sigue presente; todavía no lee versión, edición ni Registro offline.

```bash
go run ./cmd/soptraz windows-offline-discovery --json
go run ./cmd/soptraz windows-offline-discovery --select win-<sha256> --json
```

El informe unificado de evidencia NTFS también está disponible en esta rama. Lee un rango explícito de imagen/dispositivo en modo solo lectura y reúne MFT, $I30, USN y $LogFile:

```bash
go run ./cmd/soptraz ntfs-evidence-report --source <imagen-o-dispositivo> --size BYTES --json > evidencia-ntfs.json
```

> **Importante:** los comandos anteriores forman parte de `main`. La salida y cobertura dependen del sistema operativo, permisos, versión y hardware. Un resultado `partial`, `unsupported`, `unknown` o `blocked` se conserva como tal: nunca significa que el componente esté sano o que una intervención esté autorizada.

---

## 🧑‍🔧 Herramientas del técnico
### Inventario de particiones Windows (solo lectura)

En Windows, `soptraz disk-list` enumera los discos detectados y muestra su fabricante, modelo, capacidad, bus y huella pseudonimizada. Para consultar la tabla MBR/GPT, el técnico puede seleccionar por esa huella sin escribir un índice temporal:

```bash
soptraz disk-list
soptraz disk-partitions --select sha256:<huella>
soptraz disk-partitions --select sha256:<huella> --json
```

También se conserva `--number N` para diagnóstico explícito y casos de laboratorio. Con `--select`, SOPTRAZ exige una enumeración completa, identidad y bus admitidos, una única coincidencia, y vuelve a consultar identidad, capacidad, bus y referencia del dispositivo al abrirlo. Si algo cambió, conserva el informe como parcial y devuelve error.

Esta primera integración de enumeración/particiones está disponible en Windows dentro del PR #142, todavía no integrada en `main`. En Linux/macOS responde como no soportada, en vez de fingir cobertura equivalente. Los handles son compartidos y de solo lectura: no demuestran exclusividad ni identifican por sí solos sistemas operativos o dependencias de arranque.

El nuevo `soptraz partition-plan` y el panel de Field Toolbox vuelven a leer el disco por huella estable y calculan una vista previa compartida de creación de una partición de datos GPT (Windows o Linux) dentro de un hueco interior acotado por dos particiones existentes, con alineación de 1 MiB y diff antes/después. En Desktop se muestran el hueco verificado, la partición hipotética y el layout propuesto. Ninguna de las dos superficies crea la partición ni el filesystem: no asignan slot/GUID único, no escriben y mantienen bloqueados MBR, borrado, formato y redimensionado. [Alcance del planificador GPT](docs/product/field-partition-plan.md).

En Windows/WinPE, Field Toolbox puede exportar un respaldo ZIP de los cinco bloques GPT originales a otro disco físico. Además, esta rama del PR #142 incorpora análisis MBR/EBR, un archivo de preservación de LBA 0 + cadena EBR y un verificador de restore/rollback limitado a archivos de imagen raw temporales desechables. La Toolbox de Desktop permite exportar el ZIP MBR/EBR a otro disco físico y verificarlo por read-back/hash. El comando CLI `soptraz partition-backup --scheme mbr|gpt` también está disponible en esta rama; el esquema es explícito y ambos formatos comparten el mismo verificador de destino y el escritor read-back/hash. Ninguna de estas funciones restaura discos físicos. El núcleo también puede comparar dos capturas MBR/EBR y GPT del mismo disco (con CLI; informe de rescate/UI aún pendiente), identificando rangos LBA coincidentes y exclusivos. [Alcance y garantías de particiones y metadatos](docs/product/field-partition-plan.md).

El PR #142 agrega inspección read-only FAT16/FAT32 y un lector Windows que abre la partición EFI seleccionada por huella física y firma/rango exacto de UEFI, revalida el disco antes y después de leerla y no monta ni escribe el volumen. La lectura puede ser incompleta si hay errores de E/S o cambios externos; no demuestra exclusividad ni la capacidad real de iniciar. [Alcance de la inspección EFI/FAT](docs/product/field-efi-filesystem-inspection.md).


### Continuidad de equipo antes de reinstalar

El paquete completo aún no se genera. Esta rama ya incorpora el resolvedor nativo del volumen que contiene el Windows en ejecución y su correlación con una huella física estable; si no puede probar un único disco fuente, bloquea el uso como origen del preflight. Todavía no ejecuta PnPUtil/DISM ni exporta drivers, aplicaciones o datos. Un respaldo en otra partición del mismo disco solo protege frente a un formateo limitado de la partición del sistema; para reparticionar o recuperar un disco completo se exige otro dispositivo físico. [Diseño de continuidad de equipo](docs/product/field-continuity-pack.md).

SOPTRAZ está priorizando un flujo práctico: primero entender el estado del equipo; luego investigar el componente o subsistema que presenta señales; finalmente preparar una intervención con evidencias y controles.

| Área de trabajo | Qué aporta |
|---|---|
| **Sistema y hardware** | Plataforma, arquitectura, CPU y características generales del equipo |
| **Rendimiento local** | RAM, memoria virtual, volúmenes, procesos y servicios |
| **Almacenamiento** | Inventario de dispositivos, identificación y análisis de datos SMART cuando la fuente está disponible |
| **Dispositivos** | Detección de códigos de problema PnP y contexto para investigar controladores |
| **Eventos y registros** | Fallos de aplicaciones, errores del sistema, apagados inesperados y eventos relevantes |
| **Batería y térmica** | Estado de alimentación, carga informada y señales térmicas expuestas por el sistema |
| **Gráficos / GPU** | Inventario integrado en `pc-check`; DRM/sysfs, Metal y SetupAPI; códigos PnP de Windows cuando están disponibles. Aceleración activa y métricas globales siguen desconocidas |
| **Red** | Pruebas dirigidas de DNS/TCP cuando el diagnóstico local ya permite avanzar |
| **Intervenciones** | Evidencias, aprobaciones, auditoría y verificación de resultados como base del flujo de reparación |

La disponibilidad exacta depende del sistema operativo, su versión, la arquitectura, los permisos y el hardware. Un dato ausente no se transforma en cero ni se interpreta como prueba de buen estado.

## 📦 Estado real de las capacidades

Las siguientes utilidades ya están integradas en `main`. La disponibilidad de cada fuente sigue dependiendo del sistema operativo y del hardware.

### Disponible en `main`

| Herramienta | Uso del técnico | Alcance y límites |
|---|---|---|
| `pc-check` | Primera evaluación local del equipo | Combina sistema/recursos, procesos, servicios, batería, térmica, errores PnP y eventos. Con RAM elevada relaciona la memoria del sistema con los procesos de mayor RSS como contexto, sin atribuir causa. No requiere Internet ni realiza cambios; las fuentes no soportadas quedan visibles. |
| `system-report` / `device-profile` | Conocer el equipo y sus datos disponibles | Sistema, arquitectura, CPU, RAM, volúmenes y datos permitidos por cada adaptador. Omite identificadores sensibles por defecto. |
| `process-report` | Revisar procesos y consumo de recursos | Inventario acotado y de solo lectura. No lee argumentos, entorno, rutas ejecutables ni permite terminar procesos. |
| `service-report` | Revisar servicios del sistema | Windows SCM y Linux systemd/D-Bus; macOS declara la fuente como no soportada. No inicia, detiene ni reconfigura servicios. |
| `battery-report` / `thermal-report` | Revisar alimentación y señales térmicas | Usa APIs nativas disponibles. No inventa salud/ciclos/autonomía de batería ni temperaturas que el sistema no exponga. |
| `graphics-report` | Inventario inicial de adaptadores y controladores gráficos | Linux DRM/sysfs, macOS Metal y Windows SetupAPI. Aceleración activa, uso GPU, VRAM global, temperatura y frecuencia quedan desconocidos/no consultados en esta fase. |
| `device-errors-report` | Investigar errores de dispositivos | Códigos PnP de Windows. Un código orienta la investigación; no demuestra causa raíz ni instala controladores. |
| `event-log-report` | Revisar fallos y eventos del sistema | Windows Event Log, macOS Unified Logging/Diagnostic Reports e informes Linux systemd journal. Cobertura parcial; no interpreta todos los formatos históricos. |
| `storage-report` / `scsi-vpd-report` | Analizar capturas SMART, NVMe y VPD | Parser de capturas locales y lecturas macOS ATA/NVMe acotadas. No ejecuta smartmontools ni self-tests; las lecturas no certifican la salud del disco. |
| `disk-inventory` | Comprobar topología de origen y destino | Linux/Windows: inventario read-only con gates conservadores. macOS: parcial/bloqueado; PR #142 incorpora Identify Controller y un probe experimental en Physical Stores APFS. El colector lee el roster v2 AppleRAID publicado en IOKit y contrasta UUID de miembros con contadores redactados; los padres adicionales no se presumen spares y los sets legacy/incompletos siguen bloqueados. AppleLVMGroup continúa sin mapa de extents por volumen por evitar el UserClient exclusivo. No completa identidad física ni habilita rescate. NVMe consulta solo el NSID observado y la cota NN del mismo provider; no enumera namespaces ni certifica SSD. |
| `recovery-plan` | Revisar un plan de preservación/rescate | Comprueba datos declarados, rutas, colisiones y precondiciones. No consulta discos, mide espacio real, abre dispositivos ni ejecuta GNU ddrescue. |
| `partition-plan` | Vista previa de creación de partición de datos GPT | Relee el disco por huella y calcula un hueco interior con geometría/alineación exactas. Dry-run; no crea, borra, formatea ni escribe. MBR y operaciones destructivas quedan bloqueados. |
| `dns-test` / `network-test` | Diagnóstico de red explícito | Consulta DNS para un nombre indicado y realiza un intento TCP a un único destino indicado. No escanea ni cambia la configuración. |
| `time-status` / `validate` | Diagnóstico horario y contratos | Muestra señales del servicio horario y valida documentos frente a esquemas. No convierte la hora local en tiempo criptográficamente confiable. |

### En desarrollo: optimización Windows e inventario de inicio (PR #142)

El PR incorpora prototipos read-only de `windows-optimization-report` y `windows-startup-report`: el primero identifica build/edición e inspecciona servicios conocidos; el segundo revisa Run/RunOnce, las carpetas Startup personal/común y tareas programadas con triggers BOOT/LOGON mediante Task Scheduler COM local. Separa `Enabled` de la tarea del estado de cada trigger y contabiliza lo que no puede clasificar. No lee comandos, acciones, XML ni usuario configurado, y no aplica ajustes ni ejecuta tareas. **Todavía no forman parte de `main`**; ver [optimización Windows](docs/product/field-windows-optimization.md) e [inventario de inicio](docs/product/field-windows-startup-report.md).

La primera entrega no promete FPS ni ahorro porcentual por apagar servicios. El inventario de inicio tampoco lee comandos, acciones ni XML, ni determina si una entrada se ejecutó: Run/RunOnce solo indican configuración declarada y RunOnce es transitoria. También inspecciona el primer nivel de las carpetas Startup personal y común mediante Known Folder API; bloquea rutas remotas y no resuelve accesos directos ni lee archivos. Para Run y StartupFolder agrega una correlación read-only con `StartupApproved`: solo acepta `REG_BINARY` de 12 bytes y marcadores observados (`0x02`/`0x06` habilitado; `0x03`/`0x07` deshabilitado); cualquier patrón dudoso queda `unknown` y `not_recorded` nunca se interpreta como habilitado. No expone las marcas temporales ni prueba que la entrada haya llegado a ejecutarse. Como preparación de UWP/StartupTask, PR #142 añade un parser portable y acotado de declaraciones del manifiesto AppxManifest, con una campaña de fuzzing propia para entradas XML arbitrarias (CI #1471: 7/7); no enumera paquetes ni se conecta todavía al CLI, y nunca toma `Enabled` del manifiesto como estado efectivo. Siguen pendientes el adaptador de producción para descubrimiento seguro, lectura validada de manifiestos y consulta documentada del estado efectivo; también procesos residentes, medición por intervalos y comparaciones antes/después. El adaptador COM aún requiere pruebas adicionales en VM Windows para permisos, tareas ocultas y estados del servicio.

**Validación UWP/MSIX en CI (CI #1469, Desktop #140):** los probes C# y Go se compararon en Windows Server 2025 x64 bajo el token elevado del runner y bajo una cuenta local temporal del grupo `Users`. La cuenta estándar quedó confirmada por C# como `not_elevated`; ambos probes coincidieron: **36** paquetes de todos los tipos, **33** `Main` y **1** por familia. En el contexto elevado de la misma imagen, los conteos fueron 46/40/1. Las seis consultas terminaron `ok`, sin truncamiento ni mutaciones. Son resultados dependientes de esa imagen CI, no valores esperados para equipos técnicos. El probe continúa aislado de Field: no se añade .NET/WinRT al producto, no publica inventario de inicio ni estado efectivo, y la proyección Go `v0.6.1` de PackageManager sigue limitada a AMD64. La matriz Windows 10/11 cliente, ARM64 y estado runtime sigue pendiente. [CI #1469](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/48466757236) · [Desktop #140](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/48466757240).

La Toolbox propia de SOPTRAZ se diseñará como un catálogo agrupado por tareas, con navegación nativa y accesos a diagnósticos. La integración en Explorer será opcional y posterior: el menú solo abrirá Field y enviará IDs de acciones registradas; no contendrá scripts ni lógica mutante. La GUI completa y el menú contextual todavía no están implementados.

**Informe de actividad de procesos (PR #142):** `soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json]` compara dos capturas read-only e informa CPU normalizada, RAM actual/variación y tasas de lectura/escritura por proceso. Conserva separadas las transferencias generales (Windows), E/S general y de disco (Linux) y E/S de disco (macOS); no confunde bytes lógicos con actividad física. PID + tiempo de inicio identifican la misma instancia. La lectura y la escritura se validan de forma independiente. CI #1483 aprobó 7/7 y Desktop #156 aprobó 4/4 sobre la cabeza `8aadc7c`, incluidos los smoke tests nativos en Windows, Linux y macOS Intel; las cargas físicas y la prueba x86_64 bajo Rosetta siguen pendientes. Todavía no forma parte de `main`. Ver [informe de actividad de procesos](docs/product/field-process-activity-report.md).

**Informe de actividad del equipo (PR #142):** `soptraz system-activity-report [--interval 1s..30s] [--json]` mide CPU agregada, variación de RAM/memoria virtual y tasas por dispositivo/interfaz entre dos capturas. Añade tiempo medio acumulado por operación de disco cuando la fuente permite calcularlo; no lo confunde con latencia de aplicación ni tiempo de cola. No suma capas de disco ni interfaces virtuales. Sigue en PR #142 y no forma parte de `main`. Ver [informe de actividad del equipo](docs/product/field-system-activity-report.md).

**Seguridad y auditoría (PR #142):** `security-posture-report` revisa 13 subcategorías de política en Windows y separa configuración actual, objetivo sugerido, cobertura por perfil y prioridad cualitativa de atención (base, por rol, definir alcance, opcional o no aplicable; sin puntaje de riesgo). `security-evidence-report` consulta eventos históricos conservados en el canal `Security` mediante una lista cerrada, ventana y límite configurables; 4688 es opcional y nunca captura argumentos de línea de comandos. Ambos son read-only, no elevan permisos y no forman parte de `main`. macOS/Linux aún declaran `unsupported` para estas dos capacidades hasta tener adaptadores nativos. Ver [postura](docs/product/field-security-posture-report.md), [evidencia histórica](docs/product/field-security-evidence-report.md), [ADR-0026](docs/decisions/ADR-0026-enterprise-audit-posture.md) y [ADR-0027](docs/decisions/ADR-0027-windows-security-evidence-report.md).

### Cobertura de almacenamiento por plataforma

| Plataforma | Inventario físico | Estado |
|---|---|---|
| Linux | Topología sysfs, particiones, capas device-mapper/LVM/RAID, montajes y medios respaldantes | Disponible en modo read-only; no prueba exclusividad ni ausencia de escritores |
| macOS | Montajes, APFS Physical Stores, capas AppleRAID/AppleLVM y probes ATA/NVMe acotados | `partial/blocked`: contrasta roster v2 AppleRAID y UUID de miembros con contadores, sin inferir spares desde padres adicionales. Sets legacy/incompletos y extents LVM siguen bloqueados; el UserClient exclusivo no se invoca. Falta laboratorio físico, reconexión y mapa estable; no habilita recuperación |
| Windows | Provider nativo integrado en `main` (PR #138); CI post-merge 7/7 + Desktop 4/4; smoke de volumen/extents/IOCTL en runner | `partial/blocked`; identidad VPD estricta, cancelación best-effort, uso del origen y ACL/creación no comprobados; USB/RAID/SAN/virtuales bloqueados. Falta laboratorio físico |

La huella SHA-256 de identidad es pseudónima y correlacionable, no anónima. Debe tratarse como metadato sensible. Ningún resultado de inventario autoriza por sí mismo un rescate.

### Field Desktop

**Prototipo Desktop en PR #142 (Draft, no integrado en `main`):** host Wails v3, frontend React/TypeScript y navegación en español. Incluye Resumen, Diagnóstico integral, Procesos, Actividad del equipo, Orientación técnica, Centro de seguridad, Mantenimiento Windows y Toolbox. La vista de Orientación relaciona CPU/RAM/swap con procesos y ahora puede resumir tendencias de disco y red de capturas completas compatibles. La Toolbox permite consultar el catálogo y ejecutar el analizador de temporales en modo read-only; Mantenimiento Windows inspecciona servicios e inicio sin cambiarlos. El Centro de seguridad consulta postura y evidencia histórica en Windows; macOS/Linux conservan `unsupported` cuando no hay proveedor nativo. La cabeza `e920ef3451095eee10bc8ad0fd3db30c25c84e73` aprobó CI general y Desktop en las cuatro matrices (Windows, Linux, macOS ARM e Intel), Race Detector y fuzzing. Esto valida compilación y pruebas automatizadas, no instaladores firmados ni ensayos de campo.

El prototipo ya tiene pantallas de Mantenimiento Windows, Actividad, Orientación y Toolbox, pero sus capacidades siguen acotadas: no aplica ajustes, no ejecuta limpieza, no instala drivers, no administra colas de impresión, no ejecuta `smartctl` ni incorpora Tool Packs externos. No existe todavía una pantalla de administración de discos ni una suite de pruebas de red avanzada. La CLI portable sigue funcionando independientemente de Wails. El estado de cada área se declara en la Toolbox y en [el estudio competitivo y de posicionamiento](docs/research/competitive-landscape-technician-toolkit-2026.md).

### Todavía no habilitado

- Reparación automática, shell libre o ejecución de comandos arbitrarios.
- Lanzamiento de binarios de terceros mediante un runner de SOPTRAZ.
- Tool Packs ejecutables de osquery, smartmontools u otras herramientas externas. Los locks de origen/versiones no significan que esos binarios estén materializados o autorizados para ejecutarse.
- Rescate con GNU ddrescue, escritura sobre discos o modificación del origen.
- Preparación del USB SOPTRAZ Rescue, arranque de imágenes integradas y análisis offline guiado. La arquitectura está especificada, pero todavía no hay escritor de USB ni medios de rescate incluidos: [Field Rescue](docs/product/field-rescue-workflow.md) / [Issue #148](https://github.com/JavierGrecco/SOPTRAZ/issues/148).
- Instalación automática de controladores o uso de actualizadores genéricos.
- Empaquetado y firma de instaladores; vistas completas de mantenimiento, discos, red y Toolbox; sincronización operativa Field → Hub.

La materialización privada de artefactos y el supervisor conservan gates separados. Integrar sus fundamentos no elimina la necesidad de revisión de seguridad independiente, pruebas físicas y una autorización de ejecución futura.
---

## 🔐 Cómo trabaja y qué protege

| Principio | Comportamiento |
|---|---|
| **Local primero** | Los diagnósticos básicos no dependen de Internet ni de una API de IA |
| **Solo lectura por defecto** | La recolección no cambia servicios, procesos, discos ni configuración |
| **Sin shell libre** | La interfaz y los módulos no aceptan scripts arbitrarios como acciones |
| **Evidencia antes que conclusiones** | Cada resultado conserva fuente, cobertura, límites y advertencias |
| **Desconocido no es saludable** | Los datos no disponibles o no soportados permanecen explícitos |
| **Integrar con criterio** | Se revisan licencia, procedencia, compatibilidad y mantenimiento de herramientas externas |
| **Control del técnico** | Las futuras reparaciones requieren precondiciones, aprobación, auditoría y verificación |
| **Privacidad** | Se evita recopilar identificadores, rutas, secretos y datos personales que no sean necesarios |

**Estado de ejecución:** SOPTRAZ todavía no dispone de un runner habilitado para ejecutar comandos o binarios de terceros ni realizar reparaciones automáticas. La materialización de artefactos verificados y la autorización de ejecución son etapas distintas y deben superar sus respectivas revisiones.

## 🖥️ Field, Desktop y Hub

### SOPTRAZ Field

La edición de trabajo del técnico: local, portable y offline-first. La CLI Go es el punto de entrada disponible hoy y debe seguir funcionando desde un pendrive o una carpeta local.

### SOPTRAZ Field Desktop

La futura interfaz de escritorio no reemplazará el núcleo ni duplicará la lógica de diagnóstico. Se está diseñando con **Go + Wails v3 + React/TypeScript** para ofrecer navegación, estados claros, informes y ejecución de tareas sin bloquear la ventana.

La identidad visual será propia de una estación técnica: superficies claras, navegación azul grafito, acciones azules y estados de severidad explícitos. La referencia de experiencia aporta claridad y orden, no su paleta ni su identidad comercial.

[Consultar el diseño de experiencia de escritorio](docs/product/field-desktop-ux.md).

### SOPTRAZ Hub

La edición organizacional prevista para usuarios, equipos, activos, políticas, tareas, aprobaciones y auditoría centralizada. Field debe funcionar sin Hub; la sincronización será explícita y controlada.

---

## 🏗️ Arquitectura

SOPTRAZ separa el motor de diagnóstico de las interfaces y de los adaptadores específicos del sistema operativo.

```mermaid
flowchart TD
    TEC["Técnico"] --> CLI["CLI portable · disponible"]
    TEC --> GUI["Field Desktop · en diseño"]
    CLI --> CORE["Núcleo Go y contratos"]
    GUI --> CORE
    CORE --> MOD["Módulos de diagnóstico"]
    CORE --> AUD["Auditoría y confianza TUF"]
    MOD --> WIN["Adaptadores Windows"]
    MOD --> MAC["Adaptadores macOS"]
    MOD --> LIN["Adaptadores Linux"]
    CORE -. "sincronización futura y explícita" .-> HUB["Hub organizacional"]
```

| Componente | Responsabilidad |
|---|---|
| **Go** | CLI, núcleo, orquestación, servicios locales, contratos y auditoría |
| **Adaptadores nativos** | Consultar las APIs reales de Windows, macOS y Linux |
| **React + TypeScript** | Interfaz futura; presenta resultados y solicita acciones tipadas |
| **Wails v3** | Host nativo de la futura aplicación de escritorio |
| **SQLite** | Persistencia local y portable |
| **PostgreSQL** | Persistencia multiusuario prevista para Hub |
| **TUF** | Autenticidad y actualización de metadata y artefactos |
| **Python** | Reservado para capacidades analíticas que realmente necesiten su ecosistema científico |

Cada plataforma captura sus propios datos. El análisis portable consume contratos comunes sin simular que Windows, macOS y Linux exponen las mismas señales.

---

## 🧪 Desarrollo y pruebas

### Comprobar el proyecto

```bash
go test ./...
go test -race ./...
go vet ./...
```

La CI del repositorio valida el núcleo en Windows, Ubuntu y macOS (Intel y Apple Silicon), además del detector de carreras, los controles de higiene y tareas de fuzzing seleccionadas. La cobertura de una capacidad debe leerse por sistema operativo y arquitectura; una CI verde no sustituye pruebas con hardware físico.

### Estado de integración

- Rama principal: `main`; no se modificó durante este trabajo.
- Única rama activa: `feat/macos-nvme-controller-identify`.
- PR en revisión: [#142](https://github.com/JavierGrecco/SOPTRAZ/pull/142), todavía Draft por los ensayos de hardware y la revisión independiente pendientes.
- CI #48363304017: **7/7 aprobados** · Desktop #48363304102: **4/4 aprobados** sobre `fdd1289d6a06bed98f132388be9cc53c85a121bc`, incluidos Apple Silicon, Windows, Ubuntu e Intel. La matriz valida la primera entrega Run/RunOnce; la ampliación posterior a las carpetas Startup todavía necesita su propia ejecución. Los sets legacy/incompletos y los extents LVM por volumen siguen bloqueados; macOS continúa `partial/blocked`.
- Los cambios del PR #142 no están disponibles en `main` hasta que se revisen e integren.

No se declara una herramienta estable solo porque compile. Debe contar con pruebas, documentación de cobertura y evidencia compatible con el tipo de hardware al que se aplica.

---

## 📚 Documentación

### Producto y uso

- [Visión y alcance](docs/product/vision.md)
- [Diagnóstico inicial del PC](docs/product/field-pc-check.md)
- [Exportación de telemetría Field](docs/product/field-telemetry-export.md) (en desarrollo)
- [Informe de sistema](docs/product/field-system-report.md)
- [Procesos y servicios](docs/product/field-process-report.md)
- [Almacenamiento](docs/product/field-storage-report.md)
- [Errores de dispositivos](docs/product/field-device-errors.md)
- [Eventos y registros del sistema](docs/product/field-event-log-report.md)
- [Plan de recuperación](docs/product/field-recovery-plan.md)
- [Rescue Readiness — clasificación inicial de averías](docs/product/field-rescue-readiness.md)
- [Descubrimiento de instalaciones Windows offline](docs/product/windows-offline-discovery.md)
- [Evaluación de parsers de Registro offline Windows](docs/research/windows-offline-registry-parsers.md)
- [Rescate y recuperación pre-arranque (Field Rescue)](docs/product/field-rescue-workflow.md)
- [Autorización de riesgos y modo Técnico](docs/product/technician-risk-authorization.md)
- [Inspección NTFS read-only, exportación y cronología física](docs/product/field-ntfs-read-only-inspection.md)
- [Planificador GPT de particiones (dry-run)](docs/product/field-partition-plan.md)
- [Informe correlacionado de evidencia NTFS para CLI y Desktop](docs/product/field-ntfs-correlated-evidence-report.md)
- [Catálogo y contrato de medios de rescate](docs/product/rescue-media-catalog.md)
- [Recomendaciones de optimización Windows](docs/product/field-windows-optimization.md)
- [Inventario de inicio de Windows](docs/product/field-windows-startup-report.md)
- [Diseño de escritorio Field](docs/product/field-desktop-ux.md)
- [Expediente técnico y evidencias locales](https://github.com/JavierGrecco/SOPTRAZ/issues/147)

### Arquitectura y seguridad

- [Arquitectura general](docs/architecture/overview.md)
- [Estrategia tecnológica](docs/architecture/technology-strategy.md)
- [Ediciones Field y Hub](docs/architecture/editions.md)
- [Política de IA](docs/architecture/ai-policy.md)
- [Modelo de integración de herramientas](docs/architecture/field-tool-integration-model.md)
- [Paquetes de herramientas offline](docs/architecture/offline-tool-bundles.md)
- [Contratos de módulos](docs/architecture/module-contracts.md)
- [Modelo de auditoría](docs/architecture/audit-model.md)
- [Registro de decisiones técnicas](docs/decisions/README.md)
- [Avisos y licencias de terceros](THIRD_PARTY_NOTICES.md)
- [Política de seguridad](SECURITY.md)

### Calidad y continuidad

- [Estrategia de pruebas](docs/quality/testing-strategy.md)
- [Revisión de fallos de CI](docs/quality/ci-failure-review.md)
- [Comparativa competitiva y posicionamiento de SOPTRAZ](docs/research/competitive-landscape-technician-toolkit-2026.md)
- [Field Rescue Suite — motores maduros y flujos técnicos](docs/research/field-rescue-suite-toolchain.md)
- [Roadmap](docs/roadmap/README.md)
- [Trabajo activo y continuidad](docs/roadmap/active-work.md)
- [Contribuir al proyecto](CONTRIBUTING.md)

---

<div align="center">
  <strong>SOPTRAZ · Evidencia clara. Diagnóstico local. Intervenciones bajo control.</strong>
  <p><sub>Proyecto en desarrollo activo. Las capacidades y su cobertura se declaran sin ocultar límites.</sub></p>
</div>
