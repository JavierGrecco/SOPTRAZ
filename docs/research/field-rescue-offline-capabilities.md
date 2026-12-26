# Field Rescue — capacidades offline, mantenimiento y reparación de Windows

**Investigación:** 2026-12-18  
**Estado:** diseño técnico ampliado; el prototipo CLI de staging/query EVTX privado pasó en CI #1744 el smoke nativo Windows convencional con fixture controlado, bloqueo de escritura y limpieza. Esto no valida WinPE x64/ARM64 ni agrega parser; no hay medio WinPE propio ni ejecución de reparaciones desde USB. El alcance de particiones y multi-OS está documentado en ADR-0032. El nuevo binding/vista de Toolbox está preparado para la siguiente matriz.  
**Seguimiento:** [Issue #148 — Field Rescue](https://github.com/JavierGrecco/SOPTRAZ/issues/148).

## 1. Decisión de producto

Sí: arrancar desde un medio externo permite trabajar sobre una instalación Windows que no está ejecutándose. WinPE está diseñado para implementación y recuperación, y Microsoft documenta expresamente que puede modificar Windows mientras está apagado, recuperar datos y ejecutar un shell o GUI de recuperación propio.

La propuesta es que el USB SOPTRAZ sea un **taller de rescate offline**, no un Windows alternativo de uso diario ni un conjunto indiscriminado de utilidades:

1. Arranca un entorno mínimo compatible con el hardware.
2. Identifica explícitamente el equipo, los volúmenes, la instalación Windows, la partición de arranque, la arquitectura y el cifrado.
3. Ejecuta primero diagnósticos de solo lectura sobre esa instalación.
4. Explica los hallazgos y presenta un plan por pasos con riesgo, precondiciones y rollback.
5. Solo después de aprobación independiente realiza una operación específica, registra lo que cambió y comprueba el resultado.
6. Cuando Windows vuelve a iniciar, SOPTRAZ continúa con Field normal: pc-check, drivers, servicios, almacenamiento, rendimiento y seguimiento.

Esto habilita tareas que el Windows instalado no podría completar cuando está bloqueado, en bucle de arranque o impide acceder a sus propios archivos. No significa que WinPE sustituya un diagnóstico de hardware UEFI/OEM ni que todas las averías tengan evidencia suficiente.

## 2. Medios: cada entorno tiene una función

| Medio | Función principal | Decisión SOPTRAZ |
|---|---|---|
| Windows RE (WinRE) | Reparación de inicio, desinstalar actualizaciones, Restaurar sistema y opciones avanzadas del Windows instalado | Primera opción cuando está disponible y su imagen de recuperación funciona. SOPTRAZ debe guiar las opciones oficiales antes de aplicar reparaciones propias. |
| Windows PE (WinPE) + ADK | Entorno Windows mínimo, propio, arrancable por USB, capaz de servir e inspeccionar una instalación Windows offline | Base recomendada del modo Windows Offline, sujeta a pruebas de compatibilidad, distribución y licencias. |
| SystemRescue | Live Linux para inventario, almacenamiento, sistemas de archivos y preservación | Medio especializado aparte; no es sustituto de DISM/SFC/WinRE ni una garantía de reparación de NTFS. |
| Rescuezilla / Clonezilla | Imagen y clonación de discos estables | Herramientas separadas. Nunca seleccionar origen/destino automáticamente ni usarlas como recuperación genérica de un disco físicamente defectuoso. |
| Memtest86+ y diagnósticos OEM/UEFI | Pruebas preboot independientes del sistema instalado | Medios/acciones separados. WinPE no debe utilizarse como plataforma de validación de hardware. |
| macOS Recovery / Apple Diagnostics | Recuperación y diagnóstico nativos de Mac | Ruta Apple separada. No se debe iniciar un Mac con un PE o ISO Linux como solución universal. |

No conviene imponer Ventoy como cargador predeterminado: la política Secure Boot y el comportamiento de cada firmware requieren una decisión explícita. Para la primera ruta Windows, usar la generación oficial del medio WinPE y validar el arranque UEFI/Secure Boot por modelo.

## 3. Qué puede hacer SOPTRAZ desde WinPE

### 3.1 Diagnóstico offline profundo

| Capacidad | Fuentes o artefactos | Valor para el técnico |
|---|---|---|
| Cronología de arranque y reinicios | EVTX de System, Application, Setup, WindowsUpdateClient, Kernel-Boot, Kernel-PnP, WHEA, Disk/StorPort/Ntfs, CodeIntegrity y otros canales allowlisted | Reconstruir qué ocurrió antes del fallo, cuándo ocurrió y qué eventos cercanos deben investigarse. |
| Diagnóstico de inicio automático | Hives SYSTEM/SOFTWARE, claves Run/RunOnce, servicios, controladores, tareas programadas y carpetas Startup | Encontrar servicios/drivers de terceros, entradas de inicio o tareas recién añadidas. No equivale a demostrar que se ejecutaron. |
| Diagnóstico de drivers | Windows/INF/setupapi.dev.log, DriverStore, INF, IDs de hardware, versión/firma y registros PnP | Distinguir un driver ausente/incompatible de un disco que no se ve por falta de driver de almacenamiento en el entorno PE. |
| Estado de Windows Update y servicing | Windows/Logs/CBS/CBS.log, Windows/Logs/DISM/dism.log, Windows/servicing/sessions, estado de paquetes y acciones pendientes | Detectar instalaciones pendientes, fallos de mantenimiento o una actualización que coincide con el comienzo del problema. |
| Reparación de inicio previa | Windows/System32/LogFiles/Srt/SrtTrail.txt, logs Panther/Setup y registros de arranque | Recuperar evidencia de Startup Repair, Setup y fases de inicio sin iniciar el Windows afectado. |
| Integridad del sistema | Hives, metadatos de paquete, archivos protegidos y resultados de DISM/SFC en modo verificación | Separar daños de archivos, component store, paquetes y configuración de inicio. |
| Pantallas azules | Minidumps y MEMORY.DMP | Inventariar dump, tamaño, fecha y BugCheck; análisis de stacks/símbolos mediante WinDbg sería un Tool Pack aparte, no una capacidad asumida de WinPE. |
| Seguridad e incidentes | Security.evtx, CodeIntegrity, Defender y logs de seguridad disponibles | Correlacionar eventos retenidos y fallos de integridad. Solo existe evidencia histórica si la auditoría estaba habilitada y los registros no se sobrescribieron. |
| Persistencia/malware | Hives de inicio, tareas, servicios, drivers, archivos sospechosos y escáner offline validado | Revisar persistencia fuera del Windows infectado. Un análisis sin detecciones no demuestra que el sistema esté limpio. |
| Recuperación de datos | Perfiles de usuario y archivos seleccionados, siempre que el volumen esté accesible y autorizado | Copiar a un destino distinto, registrar errores, verificar hashes y conservar el origen. En discos inestables, priorizar imagen especializada antes de recorrer archivos. |

El informe debe mostrar cobertura por archivo/canal, permisos, cantidad inspeccionada, truncamiento, límites de parser, timestamps y advertencias. Nunca presentar “no se encontraron eventos” como “no hubo fallos”.

### 3.2 Lectura offline de EVTX y EvtQueryFilePath

La API nativa correcta es **EvtQuery** con la bandera **EvtQueryFilePath = 0x2**. Microsoft documenta que esta modalidad consulta un archivo de log mediante una ruta absoluta y admite .evt, .evtx y .etl. Es distinta de **EvtQueryChannelPath = 0x1**, que consulta un canal del sistema anfitrión y es la modalidad del adaptador activo de SOPTRAZ. No se debe reutilizar la ruta del canal System para fingir que se está leyendo el Windows instalado en otro volumen.

La ruta objetivo típica es `<volumen>\\Windows\\System32\\winevt\\Logs\\System.evtx`, no el canal System del entorno PE. Los logs .evt y .etl tienen una restricción de dirección documentada: se consultan hacia adelante. No asumir que todos los archivos aceptan consulta inversa.

**Afinidad de hilo:** Microsoft especifica que el handle devuelto por EvtQuery solo puede utilizarse desde el mismo hilo del sistema operativo que lo creó. El adaptador de canales activos debe fijar la goroutine Go a ese hilo desde antes de crear el handle y mantenerla fijada durante EvtNext, EvtRender y EvtClose. La liberación del handle debe ejecutarse antes de desbloquear el hilo.

**Disponibilidad en WinPE:** la API está documentada para Windows, pero no hemos verificado que Wevtapi.dll y los servicios/dependencias requeridos estén disponibles y funcionen en cada imagen WinPE. La presencia del archivo DLL, por sí sola, no demuestra que la consulta sea operativa. Se necesita un probe de capacidad en WinPE x64 y ARM64; cuando no esté disponible, SOPTRAZ debe declarar `unsupported` o usar un parser portable validado, no devolver una lista vacía.

**Adquisición y procedencia del archivo objetivo:** EvtQueryFilePath recibe una ruta, no un handle ya abierto. Por tanto, no se pasará directamente una ruta del volumen original al API. El diseño requiere: instalación Windows elegida explícitamente; revalidación de volumen y carpeta Windows; apertura de cada archivo sin seguir reparse points; copia de solo lectura a un directorio privado de staging; comparación de identidad/tamaño/tiempos y hash antes/después; y consulta únicamente de esa copia estable. Si no puede obtenerse una captura estable o proteger el staging contra sustitución, el archivo queda no disponible/parcial. No usar comodines o rutas elegidas libremente por el usuario como fuente automática.

Candidatos de parser portable para fallback o comparación:

- [Omer Ben-Amram EVTX (Rust)](https://github.com/omerbenamram/EVTX): el Cargo.toml consultado declara la versión **0.17.0** (se corrige la referencia anterior a 0.18.0), con licencia dual MIT/Apache-2.0. Es candidato a evaluación, no una dependencia aprobada. Hay que revisar configuración de features, comportamiento parcial ante corrupción, recuperación/carving opcional, tamaño de dependencias y límites de memoria/CPU.
- [Velocidex/evtx (Go)](https://github.com/Velocidex/evtx): parser Go Apache-2.0; el commit revisado `d29c6e8` añade formato JSONL, pero el core requiere una auditoría adicional. En la revisión de código, `Chunk.Parse` devuelve registros parciales con `nil` ante ciertos errores de encabezado de registro, el número de registros proviene del header y el recorrido de chunks necesita límites externos. No incorporarlo tal cual; habría que corregir errores parciales y probar fuzzing/límites con un corpus representativo.
- [0xrawsec/golang-evtx](https://github.com/0xrawsec/golang-evtx): licencia GPL-3.0; no incorporarlo sin decidir antes las obligaciones de distribución de esa licencia.

No se selecciona todavía un parser ni se agrega dependencia. También se revisó `winevtx`, un wrapper Python/Rust sobre un parser EVTX upstream: su runtime Python/PyO3 añade una cadena de suministro que no encaja con el núcleo Go portable de Field Rescue, por lo que queda como referencia comparativa y no como integración elegida. La primera prueba debe comparar Windows Event Viewer/Windows APIs y el parser portable sobre un corpus autorizado de EVTX reales redactados y fixtures adversariales: chunks dañados, registros truncados, archivos grandes, BinXML inesperado, timestamps ausentes, plantillas desconocidas y campos sensibles. La comparación debe detectar omisiones y no solo coincidencias de eventos que sí se pudieron parsear.

El contrato offline será independiente del informe de canales activos: cada evento llevará procedencia explícita de instalación/archivo, canal, hash de la copia, estado de captura y cobertura. No se etiquetará un evento de un archivo offline como si proviniera del Windows que ejecuta SOPTRAZ. No guardar ni exportar XML crudo, EventData o UserData por defecto; solo campos normalizados allowlisted. No hacer replay/recovery/carving de registros por defecto ni modificar los originales.

### 3.3 Inventario offline de instalación y Registro

SOPTRAZ necesita detectar instalaciones Windows sin presuponer que la letra sea C:. Debe enumerar volúmenes, localizar posibles directorios Windows, validar hives y extraer build/edición/arquitectura. Si encuentra dos instalaciones, debe presentarlas separadas y pedir selección explícita. La partición EFI/BCD también debe identificarse como un volumen distinto cuando corresponda.

Hives prioritarios para lectura:

- SYSTEM: ControlSet activo, servicios, drivers y parámetros de arranque.
- SOFTWARE: build, edición, paquetes/componentes y software instalado.
- DEFAULT: solo cuando una función concreta lo requiera.

No leer SAM/SECURITY como atajo para operar cuentas ni extraer credenciales/secretos. No modificar claves de seguridad o credenciales. Microsoft documenta APIs de Registro offline, pero advierte que la Offline Registry Library no debe usarse para eludir controles de seguridad.

Toda modificación de una hive debe tener snapshot íntegro previo, hash, diff de valores concretos, backup restaurable, validación de formato y recuperación si el equipo pierde alimentación. Para la primera versión, mantener la inspección read-only.

### 3.4 Estrategia de lectura segura de metadatos REGF

La primera lectura debe quedarse en un contrato pequeño y explícito: SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion (ProductName, EditionID, DisplayVersion, CurrentBuild, UBR e InstallationType) y SYSTEM\\Select (Current, Default, LastKnownGood). No leer ProductId, SAM, SECURITY, credenciales, perfiles, servicios ni claves arbitrarias. Validar el tipo de registro y el tamaño por valor; ausencia o tipo incorrecto no se convierten en cero o en un valor predeterminado.

Se evaluaron dos rutas nativas documentadas:

- **RegLoadAppKey:** no se adopta para la primera etapa. Carga una application hive y entrega un handle al que se accede por rutas relativas; Microsoft indica que la aplicación que la carga puede modificar la hive. No es la garantía de lectura estricta que queremos para el origen del rescate.
- **Windows Offline Registry Library / Offreg.dll:** candidata de laboratorio. OROpenHive carga y valida la hive en memoria desde un archivo para el que el proceso debe tener FILE_READ_DATA; su documentación indica que si la validación falla no intenta repararla. ORGetValue obtiene valores y ORCloseHive libera memoria. La biblioteca expone también APIs mutadoras (ORCreateKey, ORSetValue, ORDeleteKey, ORSaveHive, entre otras); el futuro adaptador solo podría importar la superficie mínima de lectura/cierre y no debe incluir llamadas de escritura.

Offreg tampoco es una solución aceptada automáticamente: Microsoft advierte que las comprobaciones de acceso por objeto no se aplican durante su uso, por lo que no se puede usar para eludir permisos; su página de portal indica que la DLL se proporciona en el WDK y requiere enlace dinámico. No se ha demostrado que esté presente o sea compatible en las imágenes WinPE actuales x64 y ARM64 ni que exista una ruta de distribución aprobada. No copiarla al repo, ni cargarla desde una ruta de búsqueda del sistema, ni materializarla antes de cerrar TUF/M1.4.

La ruta de producto permanece abierta: parser Go con presupuestos de CPU/memoria y fuzzing, comparado en laboratorio contra Offreg/Windows; o adaptador nativo condicionado a procedencia, arquitectura, licencia, aislamiento de carga y pruebas. No usar RegLoadAppKey como fallback silencioso.

Condiciones comunes:
- revalidar selección y abrir solo SYSTEM/SOFTWARE de esa instalación;
- validar rutas contra symlinks, junctions y reparse points; fijar lectura de archivo y comprobar tamaño/identidad antes y después de la captura;
- usar captura inmutable acotada, SHA-256 y validación REGF previa;
- si la hive está dirty, corrupta, incompleta o no soportada, no leer valores ni reproducir LOG/LOG1/LOG2;
- devolver solo campos normalizados allowlisted, sus estados y cobertura; nunca bytes crudos ni secretos;
- no montar, desbloquear, escribir, reparar ni cambiar permisos.

Especificación: [Windows Offline Registry Report](../product/windows-offline-registry-report.md). Decisión: [ADR-0030](../decisions/ADR-0030-offline-registry-inspection.md).

## 4. Reparación y mantenimiento offline que sí son posibles

Estas son operaciones reales y útiles, no simples sugerencias teóricas. Están documentadas por Microsoft, pero **no están implementadas ni habilitadas en SOPTRAZ**.

| Operación | Qué puede resolver | Criterios SOPTRAZ |
|---|---|---|
| DISM: analizar salud del component store | Detectar corrupción del almacén de componentes | Ejecutar primero análisis/consulta. Capturar logs y versión de DISM. |
| DISM: restaurar component store | Reparar corrupción si se dispone de una fuente compatible | Exigir medio/source de la edición, idioma, arquitectura y build adecuados; mostrar tamaño/espacio y resultado. No prometer éxito con una ISO cualquiera. |
| SFC offline | Verificar y reparar archivos protegidos de Windows | Primero verificación/diagnóstico; la reparación escribe. Resolver exactamente offbootdir y offwindir para la instalación seleccionada. |
| Revertir acciones pendientes | Recuperar un Windows que no arranca por una operación de servicing pendiente | DISM /Image:<WindowsOffline> /Cleanup-Image /RevertPendingActions solo para el escenario de recuperación de una imagen Windows que no arrancó. Microsoft dice que no se debe aplicar al propio Windows PE/RE ni a un Windows en ejecución. Exigir evidencia de servicing pendiente y consentimiento. |
| Quitar una actualización concreta | Revertir una actualización sospechosa relacionada temporalmente con el fallo | Primero usar el flujo WinRE “Desinstalar actualizaciones” cuando esté disponible. DISM puede quitar paquetes CAB específicos, pero no todos los MSU se pueden quitar directamente. Identificar el package exacto; nunca desinstalar por fecha o nombre ambiguo. |
| Agregar driver firmado | Recuperar visibilidad del controlador NVMe/VMD/RAID/red o corregir un driver probado como faltante | Distinguir Drvload (solo carga temporalmente un driver en el PE actual) de DISM /Add-Driver (lo agrega al DriverStore del Windows offline). Solo paquete OEM firmado, IDs compatibles y versión exacta. |
| Quitar driver de terceros | Retirar un paquete claramente identificado como culpable | Exigir referencia INF publicada, backup, dependencias, versión y plan alternativo. Nunca vaciar DriverStore ni borrar archivos a mano. |
| Reparar BCD/EFI | Restaurar archivos de arranque o entradas de Windows Boot Manager dañadas | Primero leer BCD y particiones. Backup binario del BCD y selección explícita de ESP. BCDBoot/BOOTREC escriben y pueden cambiar el menú de arranque o firmware; no formatear ni aplicar comandos genéricos. |
| Restaurar punto del sistema | Volver a un estado anterior de configuración | Guiar WinRE/System Restore cuando exista un punto compatible. Explicar qué revierte y qué no; no prometer que recupera datos personales. |
| Limpiar temporales/caché específicos | Liberar espacio o quitar una cola de impresión atascada | Solo rutas allowlisted, cálculo previo de bytes, servicio realmente detenido por estar offline, respaldo cuando corresponda y verificación. No borrar WinSxS, Installer ni DriverStore manualmente. |
| Ajustar servicios/inicio | Corregir un servicio o entrada que impide el arranque o genera carga innecesaria | Primero lectura y causa concreta. Cambiar una sola configuración por vez, snapshot exacto, rollback, compatibilidad por build/edición y validación post-arranque. No aplicar perfiles de deshabilitación masiva. |

### 4.1 La optimización offline: qué conviene y qué no

**Sí tiene sentido:**

- Encontrar entradas de inicio y tareas programadas que no correspondan al uso del equipo, y explicar su impacto potencial.
- Identificar drivers duplicados, fallidos, incompatibles o agregados justo antes del problema.
- Reducir componentes sustituidos del component store con DISM en un Windows estable, después de evaluar espacio y reversibilidad.
- Resolver una instalación de Windows Update atascada o revertir una acción pendiente cuando el fallo de arranque lo justifique.
- Inyectar únicamente el driver OEM faltante que impide detectar el volumen de arranque.
- Corregir un servicio concreto solo cuando exista evidencia de que su inicio está relacionado con el fallo.

**No conviene ofrecer como “optimización”:**

- Deshabilitar en bloque servicios de Windows, Defender, Firewall, Windows Update, CryptSvc, EventLog, RPC, Plug and Play o administración de energía.
- Aplicar un “debloat” universal desde el Registro offline.
- Borrar manualmente WinSxS, DriverStore, Installer, Prefetch o carpetas internas del sistema.
- Ejecutar DISM /ResetBase como rutina: elimina la posibilidad de desinstalar los paquetes de actualización existentes antes de la operación.
- Cambiar AHCI/RAID/VMD, Secure Boot, TPM o BIOS a ciegas.
- Modificar políticas empresariales, cuentas, contraseñas o credenciales sin el responsable y el flujo de administración correspondiente.

La optimización de CPU, RAM, GPU, latencia, temperatura, servicios por usuario y experiencia real debe completarse cuando Windows pueda arrancar. El modo offline puede preparar/corregir la instalación, pero no medir correctamente el rendimiento final de un Windows que no está ejecutándose.

## 5. Seguridad, cifrado y preservación

- **BitLocker:** añadir WinPE-SecureStartup con sus dependencias cuando el medio lo requiera. El técnico solo desbloquea con clave legítima aportada por el propietario/administrador. SOPTRAZ no recibe, almacena ni envía la clave. Si no hay clave, el volumen permanece bloqueado.
- **Origen inestable:** si hay errores de I/O, desconexiones, ruidos o SMART crítico, no iniciar SFC, CHKDSK correctivo, DISM sobre ese disco, benchmarks, antivirus intensivo ni reparaciones. Priorizar preservación/imagen especializada y los gates de #136.
- **Montaje:** no suponer que “arrancar desde USB” equivale a abrir automáticamente todos los volúmenes en solo lectura. SOPTRAZ debe controlar su propia apertura de archivos, evitar escrituras explícitas y comprobar el estado del volumen. Si no puede asegurar el alcance, declarar partial/blocked.
- **Cifrado y credenciales:** no evadir BitLocker, EFS, cuentas locales, dominio, FileVault, Secure Boot ni Activation Lock.
- **Datos personales:** no exportar mensajes EVTX completos, nombres de usuario, rutas, SID, claves, dumps ni archivos privados a IA. El informe normalizado debe ser local, redactado y con vista previa.
- **Destino:** copia/exportación siempre a un volumen diferente del origen. La identidad y topología deben superar los controles de #136 antes de cualquier imaging operativo.
- **Auditoría:** conservar instalación objetivo, hashes de respaldo, artefacto/herramienta/version, acción aprobada, hora observada, resultado y verificación posterior. No afirmar que se reparó sin repetir la prueba que fallaba.

## 6. Malware: aprovechar lo maduro sin inventar integración

Microsoft Defender Offline es una ruta oficial para examinar malware fuera del Windows habitual. En Windows 10/11 está integrado con Windows RE, requiere que WinRE esté habilitado y usa plataforma/motor/inteligencia de seguridad compatibles. No se debe afirmar que basta con incluir un WinPE propio: un WinPE custom no se convierte automáticamente en Microsoft Defender Offline.

Propuesta:
1. Guía SOPTRAZ para comprobar estado de WinRE/Defender y lanzar la ruta oficial si el Windows instalado conserva esa capacidad.
2. Medio oficial Microsoft Defender Offline para los escenarios en que corresponda, manteniendo sus reglas de distribución/formateo.
3. Un escáner externo independiente solo después de elegir versión, licencia, firmas, bases de malware autenticadas, arquitectura, actualizaciones offline y pruebas de falsos positivos.
4. Resultado expresado como detecciones, archivos revisados, límites y fecha de firmas. Nunca “equipo limpio” por una sola pasada.

## 7. Límites de WinPE y construcción del USB

- WinPE no es un Windows de uso general; Microsoft lo limita a implementación/recuperación y dice expresamente que no debe usarse como plataforma de validación de hardware.
- Soporta aplicaciones legacy. El Desktop Wails/React actual no debe suponerse compatible: el shell de rescate necesita una prueba independiente y, en primera instancia, una app Win32 mínima/Go sin depender de WebView2 ni de un runtime no validado.
- El PE se ejecuta en RAM (X:) y sus cambios de registro/drivers/letras se pierden al reiniciar. El espacio scratch predeterminado es limitado; los informes/capturas del caso deben guardarse en el volumen de trabajo persistente, no en X:.
- Puede reiniciarse automáticamente tras 240 horas de uso continuo. No es un entorno para dejar como SO permanente.
- La configuración FAT32 estándar limita los archivos individuales a 4 GB y el volumen a 32 GB; diseñar el particionado y el almacenamiento de paquetes sin asumir un único FAT32 grande.
- Hay que agregar solo los componentes opcionales necesarios. Para BitLocker/TPM, Microsoft documenta WinPE-SecureStartup y la dependencia WinPE-WMI. Para PowerShell hay paquetes extra, pero SOPTRAZ no debe depender de PowerShell: el núcleo sigue siendo Go.
- Los drivers de almacenamiento y Ethernet pueden ser necesarios para VMD, RAID, NVMe y adaptadores cableados. Mantener un catálogo de drivers OEM firmados y específicos. Drvload afecta el PE actual; DISM sobre el Windows offline es otra operación con impacto persistente.
- **Conectividad WinPE:** Microsoft no soporta funcionalidad inalámbrica general en WinPE. Ethernet es la referencia; `WinPE-RNDIS` puede soportar ciertos dispositivos de red USB si el teléfono/adaptador realmente expone RNDIS y el paquete se agregó a la imagen. `WinPE-Dot3Svc` cubre autenticación 802.1X cableada, no Wi-Fi.
- **Conectividad WinRE:** es distinta de WinPE. Los flujos de recuperación pueden usar Ethernet, perfiles Wi-Fi configurados para WinRE, perfiles elegibles guardados por Windows o selección manual. La compatibilidad depende del build, driver, radio/firmware y método de autenticación; determinados perfiles WPA-Personal y WPA-Enterprise basado en certificados pueden funcionar, mientras que claves privadas respaldadas por TPM no están soportadas en el flujo documentado. No equivale a una conexión general siempre activa.
- **Paquete Wi-Fi:** `WinPE-WiFi-Package` corresponde al flujo WinRE, viene dentro de `winre.wim` y no está disponible como paquete independiente del complemento ADK para WinPE. No diseñar el WinPE propio suponiendo que puede adquirir Wi-Fi general agregando ese paquete.
- **Decisión SOPTRAZ:** WinRE primero para recuperación nativa y su conectividad acotada; Hiren's PE u otro medio probado para navegador/descargas generales; WinPE propio para inspección offline con Ethernet como base. Verificar adaptador, dirección IP, DNS y HTTPS antes de permitir una descarga.
- El USB debe tener manifiesto de ADK/WinPE, arquitectura, optional components, drivers, build, hashes, firma/procedencia, licencias, Secure Boot, compatibilidad y fecha. No presentar una imagen vieja como medio universal.
- Documentación Microsoft al 2026-12-16: ADK 10.1.26100.9457 (septiembre de 2026) + su WinPE Add-on admite Windows 11 26H2/25H2/24H2 y versiones anteriores compatibles de Windows 10/11; ADK 10.1.28000.3481 (octubre de 2026) + WinPE Add-on apunta a Windows 11 26H1 x64/Arm64. Deben fijarse y probarse por matriz, no usar latest.
- Microsoft documenta WinPE como licenciado a OEMs para crear utilidades de implementación/recuperación personalizadas. Antes de distribuir una imagen WinPE ya construida dentro de SOPTRAZ hay que revisar expresamente los términos aplicables. No asumir que un WIM creado por nosotros puede redistribuirse sin restricciones; una opción conservadora es construirlo desde el ADK legalmente instalado por el técnico/organización.

## 8. Matriz de entrega propuesta

| Etapa | Alcance | Criterio para avanzar |
|---|---|---|
| R3 — Preparador de medios | Catálogo oficial, selección de arquitectura/firmware, verificación y USB writer seguro | M1.4/TUF, licencia, threat model, selección de disco inequívoca, pruebas destructivas en USB de laboratorio |
| R4a — Descubrimiento offline | Identificar instalación Windows/EFI/BitLocker, múltiples instalaciones y drivers visibles | Solo lectura; no asumir C:, no confundir PE con Windows instalado |
| R4b — Evidencia offline | EVTX, SrtTrail, CBS, DISM, SetupAPI, Panther, Registro y BCD | Parser comparado con fuentes Windows, límites/fuzzing y redacción; partial en caso de cobertura incompleta |
| R4c — Plan de mantenimiento | Estado de paquetes, servicing pending, drivers, startup, servicios y espacio | Recomendaciones con evidencia, build exacto, efecto y riesgos; todavía sin escrituras |
| R4d — Reparaciones puntuales | DISM/SFC, paquete concreto, driver OEM, BCD/EFI y rollback | #4/#5/#121 cerrados, acciones tipadas, backups verificados, consentimiento por paso, fallos inyectados y laboratorio |
| R5 — Linux Rescue | SystemRescue, logs, LUKS/LVM/RAID y filesystem | Pruebas x86-64/ARM64 cuando upstream lo soporte; no automatizar escritura sobre origen inestable |
| R6 — macOS Rescue | Recovery, Diagnostics y guías DFU por modelo | Cobertura exacta Intel/T2/Apple silicon; no sustituir por WinPE |
| R7 — Imaging y medios | Rescuezilla/Clonezilla para origen estable; ddrescue avanzado | #136, supervisor, revisión independiente y laboratorio físico |
| R8 — Expediente | Integrar evidencia y pasos en el caso local | Reutilizar #147; exportación redactada, hashes y verificación final |

**Prioridad recomendada:** R4a/R4b deben preceder a cualquier reparación automatizada. Un buen informe offline hará que SOPTRAZ sea útil desde el primer arranque, aunque el técnico decida no cambiar nada. R4c convierte datos en decisiones; R4d habilita intervención solo cuando seguridad y pruebas lo permitan.

## 9. Fuentes técnicas consultadas

### Microsoft
- [WinPE overview](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro?view=windows-11)
- [WinPE: Create Apps](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-create-apps?view=windows-10)
- [WinPE: Mount and Customize](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-mount-and-customize?view=windows-11)
- [ADK downloads and compatibility](https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install)
- [WinPE optional components — BitLocker/Secure Startup](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-add-packages--optional-components-reference?view=windows-11)
- [EvtQuery](https://learn.microsoft.com/en-us/windows/win32/api/winevt/nf-winevt-evtquery)
- [EVT_QUERY_FLAGS / EvtQueryFilePath](https://learn.microsoft.com/en-us/windows/win32/api/winevt/ne-winevt-evt_query_flags)
- [DISM package servicing](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-operating-system-package-servicing-command-line-options?view=windows-11)
- [Offline driver servicing](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/add-and-remove-drivers-to-an-offline-windows-image?view=windows-11)
- [Offline package removal](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/add-or-remove-packages-offline-using-dism?view=windows-11)
- [SFC](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/sfc)
- [BCDBoot](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/bcdboot-command-line-options-techref-di?view=windows-11)
- [Offline servicing logs](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/deployment-troubleshooting-and-log-files?view=windows-11)
- [Windows startup troubleshooting](https://learn.microsoft.com/en-us/windows/client-management/advanced-troubleshooting-boot-problems)
- [Microsoft Defender Offline](https://learn.microsoft.com/en-us/defender-endpoint/microsoft-defender-offline)
- [Offline Registry Library](https://learn.microsoft.com/en-us/windows/win32/devnotes/about-the-offline-registry-library)

### Parsers EVTX para evaluación
- [omerbenamram/EVTX (Rust; MIT/Apache-2.0)](https://github.com/omerbenamram/EVTX)
- [Velocidex/evtx (Go; Apache-2.0)](https://github.com/Velocidex/evtx)
- [0xrawsec/golang-evtx (GPL-3.0)](https://github.com/0xrawsec/golang-evtx)

## 10.1 Alcance añadido: particiones y arranque multi-OS

La recuperación Windows también requiere administrar la estructura del disco: crear/eliminar/formatear particiones, redimensionar combinaciones aprobadas, retirar un SO conservando el otro y preparar instalaciones dual-boot con un menú real. Este trabajo tiene su propia arquitectura y no se debe mezclar con la lectura EVTX: [ADR-0032](../decisions/ADR-0032-disk-partitions-and-multiboot.md) y [investigación detallada](field-rescue-disk-partition-and-multiboot.md).

Primero se necesita inventario físico estable y grafo de dependencias (disco, particiones, ESP, boot files, NVRAM, BCD/GRUB y SO); después backup y planificador sin escritura; solo luego se habilitan create/delete/format/resize y boot repair mediante aprobaciones separadas. El USB de rescate, la ESP compartida y el disco de datos jamás deben confundirse.

## 10. Conclusión operativa

La utilidad no se debe vender como “un pendrive que arregla cualquier PC”. Debe convertirse en una **estación de diagnóstico y recuperación offline**, capaz de identificar lo que realmente se puede leer, separar la evidencia de las hipótesis y preparar reparaciones específicas.

El primer gran salto de valor será: arrancar, detectar el Windows instalado, leer sus EVTX y logs de servicing/arranque, revisar drivers/servicios/inicio y entregar un diagnóstico español claro. Después, habilitar DISM/SFC, drivers OEM y reparación EFI/BCD de forma puntual. La optimización masiva y los cambios genéricos deben quedar fuera: el objetivo es recuperar un equipo estable sin empeorarlo.
