# Field Rescue — flujo de arranque, diagnóstico y recuperación

**Estado (2026-12-30):** la rama reúne inventario/selección física, descubrimiento Windows offline, lectura allowlisted de Registro, expediente UEFI/EFI/BCD/NTFS y análisis normalizado de System/Application EVTX. EVTX usa staging privado verificado y conserva como máximo una muestra de 128 eventos recientes / 8 MiB; no exporta XML ni mensajes. El plan de migración vuelve a verificar manifiesto, árbol y SHA-256 de todos los artefactos y muestra bloqueos por categoría, sin ejecutar ni restaurar automáticamente. La captura de migración puede preservar archivos regulares seleccionados individualmente, no perfiles completos. Se añadió una consola de texto de WinPE que orquesta las mismas órdenes existentes, un `Startnet.cmd` y un script local basado en Windows ADK para generar una ISO; no se redistribuyen componentes Microsoft. En el menú de WinPE están disponibles inventario, análisis offline, expediente de diagnóstico, plan de migración y restauración de un INF exacto con aprobación tipada. **La ISO aún no fue generada en un equipo con ADK ni probada en VM o hardware real; no hay todavía un USB SOPTRAZ de campo certificado, escritor USB, reparación BCD/EFI/particiones ni restauración de esos archivos, perfiles o aplicaciones al sistema nuevo.** La integración sigue en la rama de PR #142 y no en `main`. Los proyectos/ISOs externos continúan detrás de la puerta de confianza M1.4/Issue #5; no se descargan, ejecutan ni escriben en el USB desde este flujo.

**Issue de seguimiento:** [#148 — Field Rescue](https://github.com/JavierGrecco/SOPTRAZ/issues/148).

**Expediente unificado:** [Field Rescue — expediente de diagnóstico JSON](field-rescue-case-report.md). Reúne las capturas actuales con vínculos por huella/rango exactos y conserva separadas las fuentes que aún no exponen identidad física verificable.

**Investigación ampliada:** [Capacidades offline, mantenimiento y reparación de Windows](../research/field-rescue-offline-capabilities.md).

**Relación volumen→partición física (R4a-1 ampliada):** Windows/WinPE reutiliza el resolvedor nativo de `diskinventory` para consultar Volume GUID extents y correlacionarlos con particiones completas GPT/MBR. Un volumen puede declarar extents en más de un disco; todos deben validarse por identidad SHA-256, tabla física revalidada y límites exactos byte/LBA. Las asociaciones parciales, virtuales o no verificables permanecen sin correlación. El inventario no monta ni escribe los volúmenes. Es un diseño técnico; no declara WinPE, lectura EVTX offline ni reparaciones como implementadas.

## 1. Propósito

Field Rescue debe ayudar al técnico a recuperar equipos cuyo sistema operativo no está disponible, y conectar ese trabajo con los diagnósticos, la preservación y el expediente de SOPTRAZ.

La meta no es copiar Hiren's ni incluir cientos de programas. SOPTRAZ debe seleccionar una herramienta madura para cada escenario, comprobar que el medio corresponde al equipo y guiar al técnico con una secuencia segura, explicaciones, evidencia y verificación final.

El flujo empieza antes de que el equipo averiado pueda ejecutar SOPTRAZ: el técnico prepara el medio desde otra computadora que sí funciona. Después arranca el equipo afectado con un entorno de rescate externo. Son dos entornos distintos y la interfaz debe dejarlo claro.

## 2. Clasificar el síntoma antes de elegir una ISO

| Escenario | Qué puede significar | Ruta inicial |
|---|---|---|
| No enciende, sin luces ni respuesta | Alimentación, cargador/fuente, batería, conector, placa o circuito de protección | Checklist físico y diagnóstico eléctrico. Un USB no resuelve falta de alimentación. |
| Enciende, pero no completa POST | RAM, firmware, CPU, placa, periféricos o alimentación inestable | Aislar periféricos; registrar códigos/beeps; pruebas OEM y de hardware compatibles. |
| Parece arrancar pero no hay imagen | Pantalla, backlight, cable, salida gráfica, GPU o un POST que sí continúa | Verificar brillo, pantalla externa y códigos del fabricante. No etiquetar automáticamente como “no POST”. |
| Entra a UEFI/BIOS, pero no encuentra sistema | Unidad no detectada, orden de arranque, modo UEFI/Legacy, controlador, partición EFI o bootloader | Diagnóstico de almacenamiento y arranque sin escribir primero. |
| El sistema comienza a cargar, pero reinicia o vuelve repetidamente a recuperación | Actualización, driver, servicio, kernel, filesystem o hardware; el síntoma no identifica por sí solo la causa | Ruta específica `boot-loop`: WinRE/Modo seguro, kernel anterior o Modo seguro de macOS; registrar etapa y último cambio, preservar datos antes de revertir. |
| Windows entra en reparación automática o bucle de inicio | BCD/EFI, actualizaciones, driver, filesystem, servicio o hardware | WinRE/WinPE; inventario y logs offline; preservar datos antes de reparar. |
| Linux falla al iniciar | GRUB/systemd-boot, initramfs, kernel, filesystem, cifrado o driver | Live Linux/Rescue Media y análisis de bootloader, journal y filesystem en modo conservador. |
| Mac no inicia | Recovery, volumen APFS, firmware, alimentación, seguridad de arranque o hardware | macOS Recovery y diagnóstico Apple específico de Intel, T2 o Apple silicon. |
| Hay señales de daño físico en un disco | Errores de lectura, desconexiones, ruidos mecánicos, desapariciones o condición crítica | Detener pruebas repetitivas; preservar o derivar a recuperación especializada. No ejecutar reparaciones de filesystem. |

**Regla:** “no enciende”, “no hace POST”, “no muestra imagen” y “no inicia el sistema operativo” son estados diferentes. SOPTRAZ no debe llevar al técnico a una ISO como respuesta universal.

Cuando Windows consigue iniciar en modo normal o seguro, `pc-check` puede aprovechar el informe local de eventos para ordenar marcadores de inicio, apagados, reinicios inesperados y BugCheck, además de mostrar señales cercanas de servicios, PnP, almacenamiento y actualizaciones. Esta captura pertenece al Windows que está ejecutando SOPTRAZ: todavía no equivale a leer un archivo EVTX offline de otro volumen. Si la instalación no puede iniciar, Field Rescue continúa por WinRE/WinPE y la evidencia disponible allí; no se debe atribuir al equipo averiado la captura obtenida desde la PC del técnico.

### Casos eléctricos

La guía puede indicar comprobaciones externas seguras: tomacorriente conocido, cable, cargador compatible, indicadores, periféricos, batería extraíble solo cuando el fabricante lo permite y prueba con fuente/cargador correcto. Un medidor USB-C PD, multímetro o fuente de laboratorio pueden ser necesarios; SOPTRAZ no debe inferir voltajes ni sugerir puentes eléctricos genéricos.

Ante batería hinchada, olor, humo, líquido, calentamiento anormal, chispa o ruido eléctrico, el procedimiento debe detenerse y derivar a un entorno de reparación adecuado. No recomendar abrir equipos sellados o manipular baterías peligrosas como paso genérico.

## 3. Arquitectura del kit

Field Rescue tendrá seis capas:

1. **Asistente de clasificación:** síntoma, marca/modelo, arquitectura, señales de hardware, último cambio, cifrado y prioridad de los datos.
2. **Preparador de medios en la PC del técnico:** catálogo de imágenes oficiales, compatibilidad, versiones, licencias, hashes y firmas; selección inequívoca del USB.
3. **Entornos arrancables externos:** WinRE/WinPE, Hiren's PE, SystemRescue, Rescuezilla/Clonezilla, herramientas de memoria y recuperación OEM, según el equipo.
4. **Diagnóstico offline:** lectura de instalación, volúmenes, logs, registro, controladores y puntos de arranque. Sin alterar el origen por defecto.
5. **Plan de preservación y reparación:** orden de operaciones, riesgo, precondiciones, backup, aprobación y rollback.
6. **Verificación y expediente:** repetir la prueba que falló, registrar resultado, exportar evidencia redactada y continuar con Field Diagnostics.

### Suite de rescate objetivo

Además del diagnóstico offline ya descrito, SOPTRAZ debe ofrecer estos flujos como una suite coherente. Su inclusión define el objetivo de producto; no afirma que ya estén implementados:

- **Explorador y rescate de archivos:** navegar volúmenes accesibles, seleccionar documentos/fotos/videos y copiarlos a un disco externo; validar cada archivo con hash y read-back; permitir cancelar, reintentar y ver resultados parciales. Más adelante, restaurar al Windows reinstalado con vista previa y resolución explícita de conflictos.
- **Inicio y sistema Windows:** inspeccionar y reparar EFI/BCD/MBR, servicing y archivos protegidos; guiar WinRE/System Restore; leer y editar Registro offline mediante cambios acotados, snapshot y rollback.
- **Datos y particiones perdidas:** preservar primero con imagen cuando el disco presenta errores; ejecutar TestDisk/PhotoRec sobre la imagen y guardar recuperados en otro dispositivo. Recuva queda como candidato opcional para medios estables.
- **Hardware:** SMART/temperatura con smartmontools, pruebas RAM arrancables con Memtest86+ y diagnósticos OEM por modelo. Pruebas de superficie/escritura no se ejecutan por defecto.
- **Discos:** clonar/crear/restaurar imágenes con Clonezilla/Rescuezilla; gestionar particiones con GParted o herramientas nativas de Windows según el filesystem y el medio.
- **Recuperación de cuentas:** guiar primero mecanismos oficiales y autorizados para cuentas locales; no prometer acceso a cuentas Microsoft/Entra, dominio, BitLocker, EFS ni credenciales protegidas. Restablecer una contraseña no descifra datos ni garantiza conservar secretos DPAPI.
- **Modo técnico guiado:** flujo paso a paso para técnicos junior, con vista avanzada de dispositivo/partición/comandos tipados/resultados. La UI Wails Desktop no se da por compatible con WinPE: el shell arrancable requiere su propia prueba y posiblemente una UI Win32 ligera.

La matriz de motores, licencias, orden de integración y criterios de aceptación está en [Field Rescue Suite — toolchain y flujos](../research/field-rescue-suite-toolchain.md).

### 3.1. Componentes del USB

El medio preparado debería contener o referenciar: La capacidad y distribución de particiones del perfil USB de 128–512 GB están documentadas en [Field Rescue — particiones, sistemas operativos y arranque multi-OS](../research/field-rescue-disk-partition-and-multiboot.md#11-arquitectura-del-medio-usb-de-128512-gb).

- un menú de arranque o instrucciones claras para elegir el entorno correcto;
- imágenes oficiales separadas por plataforma/arquitectura;
- un manifiesto de medios con proyecto, versión, fecha, origen oficial, arquitectura, firmware requerido, Secure Boot, RAM mínima, hash, firma disponible, licencia y limitaciones;
- una zona de trabajo para logs/reportes, separada de las imágenes de arranque;
- documentación offline en español: selección de medio, cifrado, riesgos, pasos y criterios para detenerse.

El manifiesto debe distinguir tres estados: archivo íntegro (hash), procedencia autenticada (firma/cadena verificada) y licencia aprobada para el uso/distribución previsto. Ninguno implica automáticamente los otros.

### 3.2. Recuperación conectada desde el mismo equipo

Cuando el Windows instalado no inicia y no hay una segunda PC disponible, el técnico debe poder iniciar un entorno externo en esa misma computadora, conectarse cuando el hardware y el entorno lo permitan y descargar recursos sin escribir en el disco averiado. La ruta prioritaria es Windows-first:

1. **WinRE:** primera opción para recuperación nativa, reparación de inicio, opciones avanzadas y Modo seguro. Puede usar Ethernet y, en flujos de recuperación compatibles, perfiles Wi-Fi configurados para WinRE, perfiles elegibles guardados por Windows o selección manual de red. No debe tratarse como una conexión general siempre activa ni suponerse que incluye un navegador web de propósito general.
2. **Hiren's BootCD PE x64:** medio externo opcional cuando hace falta un escritorio de rescate con navegador y conectividad general desde el equipo averiado. Incluye Network Manager y controladores para muchos adaptadores, pero Wi-Fi/Ethernet dependen del hardware y los drivers incluidos. Se descarga y prepara desde el sitio oficial; SOPTRAZ no incorpora, reempaqueta ni redistribuye su ISO.
3. **WinPE propio de SOPTRAZ:** futuro entorno para diagnóstico offline de Windows, lectura de logs/Registro/SetupAPI, inspección de drivers y tareas de servicing aprobadas. Ethernet será la ruta de red de referencia: Microsoft no soporta funcionalidad inalámbrica general en WinPE. El paquete `WinPE-WiFi-Package` corresponde a la recuperación WinRE; se incluye en `winre.wim` y no se entrega como componente autónomo del complemento ADK para WinPE.
4. **Zona de trabajo compartida:** área separada para informes, drivers OEM, paquetes de reparación y archivos que deban pasar entre entornos. Debe estar en el USB o en un destino externo independiente del disco averiado. Se evaluará NTFS/exFAT con pruebas reales; no se fija aún el formato ni se particiona automáticamente.

Secuencia objetivo: iniciar WinRE cuando sea posible y comprobar conectividad de recuperación por Ethernet o Wi-Fi compatible. Si hace falta navegación web general y descarga, iniciar Hiren's PE x64 desde su medio oficial (o usar otro entorno de red previamente probado) → comprobar adaptador → probar DNS/HTTPS en navegador → consultar el fabricante → descargar el paquete exacto → guardarlo en staging del USB → verificar origen, firma cuando exista, arquitectura, hardware ID y versión → pasarlo al futuro WinPE propio para inspección/servicing offline bajo política aprobada. Ninguna descarga se ejecuta automáticamente.

**Alternativas de conectividad:** en WinPE priorizar Ethernet integrado o USB-Ethernet con driver compatible. El componente opcional `WinPE-RNDIS` puede habilitar determinados dispositivos USB que exponen una interfaz RNDIS (por ejemplo, algunos modos de tethering de teléfonos), siempre que el paquete esté incluido y el equipo real haya sido probado; no es universal. `WinPE-Dot3Svc` corresponde a autenticación 802.1X cableada, no a Wi-Fi. WinRE tiene conectividad Wi-Fi limitada a escenarios de recuperación y perfiles/métodos compatibles. Hiren's PE también depende de sus drivers y del adaptador concreto. Si la interfaz no aparece o el radio está deshabilitado por firmware, SOPTRAZ debe declarar la limitación y ofrecer una alternativa compatible.

**Privacidad y seguridad:** las credenciales Wi-Fi se usan solo para la sesión y no se incluyen en informes ni se persisten por defecto. No guardar claves BitLocker. Los drivers se obtienen desde fabricantes/catálogos oficiales y se validan para el hardware exacto. Los archivos descargados quedan en staging, sin ejecución ni instalación automática. El soporte remoto, si se añade en otra etapa, debe ser opt-in, visible, temporal y con consentimiento local.

**Estado real:** `rescue-readiness` ya ofrece orientación para Hiren's PE en Windows x64, pero no crea el USB, no incorpora Hiren's, no configura redes, no descarga drivers ni implementa WinPE propio. La zona de staging y el flujo de validación todavía deben implementarse. Linux Rescue queda pospuesto hasta consolidar y probar la ruta Windows.

### 3.2.1. Preservación previa de paquetes de controladores

La primera etapa del respaldo de drivers trabaja sobre una instalación Windows offline ya descubierta y seleccionada por Field Rescue:

`soptraz windows-offline-discovery` → seleccionar el ID vigente → `soptraz windows-driver-backup --select <ID> --destination <carpeta-absoluta>`.

- La instalación debe seguir siendo probable y accesible, el volumen debe ser NTFS y sus extents deben coincidir exactamente con una partición completa de un único disco físico.
- Por defecto se usa `--destination-scope other-disk`: DISM exporta con `/Image:<volumen> /Export-Driver /Destination:<carpeta-nueva>` a otro disco físico local. SOPTRAZ vuelve a comprobar el destino y la topología del origen antes y después.
- Existe `--destination-scope other-partition` para un directorio ya existente en otra partición del **mismo disco físico**. SOPTRAZ resuelve el Volume GUID de ese directorio y exige que sus extents coincidan exactamente con particiones distintas de las del volumen Windows. El manifiesto marca `destination_shares_source_physical_disk=true` y `source_disk_writes_enabled=true`: es staging de menor garantía, no un respaldo independiente. Un fallo del disco, una inicialización/borrado completo o una reinstalación que elimine esa partición puede destruir Windows y el respaldo a la vez. No usar ante indicios de daño físico ni como única copia.
- El modo `other-partition` **no crea ni reduce particiones**: requiere que la partición de staging exista y esté formateada. Hoy el planificador solo propone nuevas particiones dentro de huecos GPT libres existentes; la reducción segura de NTFS y el ejecutor de crear/formatear todavía están pendientes.
- El manifiesto registra cada archivo con tamaño y SHA-256, y analiza de forma conservadora los campos disponibles en los INF. La firma Authenticode/CAT se marca **no verificada** y la compatibilidad con el hardware de destino **no evaluada**.
- El alcance es paquetes de terceros de tipo INF. No incluye instaladores OEM EXE/MSI, aplicaciones, perfiles, datos personales ni utilidades propietarias que no estén dentro del almacén de controladores INF.
- No se instala, inyecta ni restaura ningún paquete. La siguiente etapa debe validar cadena de confianza, firma del catálogo, IDs de hardware, arquitectura, versión y dependencias antes de proponer una restauración aprobada.
- El informe no afirma exclusividad ni protección física de solo lectura frente a otros escritores. Las escrituras se limitan al destino; el origen y su estado se revalidan, pero la lectura compartida no constituye una instantánea atómica.
- En Windows ya instalado, la rama incorpora `windows-driver-restore` para verificar un bundle y solicitar a PnPUtil la restauración de un único INF explícitamente aprobado. No instala EXE/MSI, no fuerza drivers de menor ranking, no reinicia automáticamente y no declara que el dispositivo quedó operativo. La inyección DISM sobre una instalación offline y la validación en WinPE siguen pendientes.

**Estado de entrega:** primera implementación en la rama de desarrollo; todavía requiere CI completa y prueba real en WinPE con controladores de almacenamiento y red de varios fabricantes antes de declararse lista para uso de laboratorio.


### 3.2.2. Restauración después de reinstalar Windows: alcance real y diseño

El respaldo INF actual es una primera capa de una migración, no una solución completa de reinstalación. La matriz de drivers, instaladores OEM, aplicaciones, datos y restauración se especifica en [Field Reinstall & Migration](field-reinstall-migration.md). La distinción es obligatoria: un paquete INF se puede volver a incorporar al Driver Store; un EXE/MSI es un instalador de fabricante y requiere su propia procedencia, firma, compatibilidad, licencia y flujo de ejecución.

### 3.2.3. Qué puede hacer un técnico hoy y qué sigue pendiente

| Entorno / tarea | Disponible en la rama | Límite operativo |
|---|---|---|
| Windows inicia normalmente | `pc-check`, informes de sistema/procesos/servicios/PnP/eventos, inicio y optimización; diagnóstico local | Son observaciones y recomendaciones. `service-report` no inicia ni detiene servicios; los informes no equivalen a un benchmark. |
| Windows no inicia, desde WinRE/WinPE compatible | Descubrir y seleccionar Windows offline; leer nueve metadatos allowlisted de SOFTWARE/SYSTEM; preparar/probar staging de EVTX; informes UEFI/BCD; inspección NTFS física (MFT, índices y journals); preservar GPT/MBR; exportar paquetes INF de terceros | Los adaptadores y comandos están en la rama, pero no se ha publicado ni validado un USB SOPTRAZ propio. El corpus de laboratorio WinPE x64/ARM64 y equipos reales sigue pendiente. EVTX ya devuelve resúmenes normalizados en CLI, pero requiere fixtures reales y validación WinPE x64/ARM64. |
| Respaldo antes de reinstalar | Exportación DISM de drivers INF a otro disco o, con menor garantía, a otra partición del mismo disco | No respalda aplicaciones EXE/MSI, perfiles ni datos personales; no restaura ni instala los drivers. |
| Particiones | Inventario, correlación de extents, respaldo/comparación GPT/MBR y vista previa de creación en huecos GPT interiores ya libres | No reduce NTFS, no crea, elimina ni formatea particiones reales; tampoco tiene ejecutor ni reparación multi-OS. |
| Reparación del sistema | Diagnóstico y preservación de evidencia offline | No hay todavía reparación automática de BCD/EFI, Registro, servicios, componentes Windows, rollback de drivers ni reparación de filesystem. |
| Reinstalación / migración | Preservación inicial de drivers INF y metadatos de particionado | No hay instalador integrado, preparador USB SOPTRAZ, asistente completo de reinstalación, backup/restauración de aplicaciones ni migrador de perfiles. |
| Rendimiento desde el medio de arranque | Inventario e inspecciones de solo lectura de las fuentes que exponga WinPE | No existe una suite de benchmarks o pruebas de estrés validada en WinPE. `pc-check` es un diagnóstico puntual, no mide rendimiento sostenido. No se deben probar repetidamente discos con señales de fallo. |

**Sobre “levantar un servicio”:** si Windows no inició, no se puede arrancar un servicio de esa instalación como si el Service Control Manager estuviera funcionando. El SCM y el sistema que aloja el servicio no están activos en WinPE. En el entorno de rescate sí podemos inspeccionar y, en una etapa posterior, corregir de forma offline la configuración de arranque del servicio (por ejemplo, sus valores de inicio y dependencias en la hive SYSTEM) para que se inicie en el siguiente arranque. Esa modificación requiere copia verificada del hive, plan de reversión y aprobación; SOPTRAZ aún no la ejecuta. Si Windows sí inicia y solo falla un servicio, hoy podemos informar su estado, pero todavía no iniciarlo/detenerlo desde SOPTRAZ.

**Pruebas de rendimiento previstas para el entorno arrancable:** primero identificación de CPU, memoria, GPU, almacenamiento, temperatura/SMART cuando el hardware y WinPE ofrezcan una fuente fiable; después pruebas breves y no destructivas. Un benchmark de escritura debe usar un archivo de prueba acotado en un destino sano y elegido expresamente, nunca el disco sospechoso ni el volumen Windows que se intenta preservar. La suite, sus umbrales y la captura comparable entre WinPE y Windows instalado aún no están implementados.





**Preparación previa del medio:** el USB arrancable debe estar preparado antes de llegar al equipo averiado. Si no existe un medio arrancable y la única computadora disponible es la que no inicia, esta etapa no puede fabricar mágicamente el USB desde ese Windows. Se investigará una contingencia mediante teléfono y USB-OTG por modelo y firmware, pero no se declarará universal ni se prometerá hasta probarla.
 

### 3.3. Administración de particiones, sistemas operativos y arranque multi-OS

El Centro de Recuperación también debe administrar el ciclo de vida del disco y de los sistemas instalados. No alcanza con inspeccionar o reparar logs. El técnico debe poder, por planes tipados y aprobados:

- crear y eliminar particiones;
- formatear una partición seleccionada;
- reducir/ampliar tamaños cuando el filesystem y la plataforma estén validados;
- preparar discos vacíos/nuevos y espacio no asignado;
- retirar Windows o Linux conservando el sistema restante y su cargador;
- preparar un segundo SO y dejar un menú visible para seleccionar al usuario al encender.

Esto requiere cuatro capacidades separadas: Disk Inventory (solo lectura), Partition Planner (diff antes/después), Partition Executor (acciones allowlisted) y Boot Manager Repair (BCD/EFI/GRUB/systemd-boot/UEFI). El inventario debe representar disco físico → partición → volumen → filesystem/cifrado → ESP → archivos EFI → entradas firmware → instalación. No seleccionar un destino por Disk 0, /dev/sda o letra de unidad sin identidad estable.

**Reglas obligatorias:** no formatear ni borrar la ESP compartida; preservar MSR, WinRE y particiones OEM desconocidas; no quitar carpetas EFI/Microsoft o EFI/ubuntu por inferencia; comprobar BitLocker/LUKS y disponibilidad de recovery key del propietario sin almacenar secretos; guardar tabla GPT/MBR y configuración de arranque fuera del disco objetivo; exigir backup de datos independiente; revalidar identidad antes de cada paso y probar ambos sistemas después del cambio. Un backup de la tabla no es backup de archivos, y el borrado/formateo no tiene rollback de datos.

Para Windows la base será WinPE + ADK, DiskPart/Storage nativo y BCDBoot con comandos fijos. Para Linux se evaluará GParted/libparted y herramientas filesystem, con GParted Live/SystemRescue como modo separado sujeto a licencias y supply chain. No se desarrollará un bootloader propio: se preservarán cargadores firmados y el usuario elegirá GRUB2/systemd-boot/Windows Boot Manager/firmware según la combinación validada. Secure Boot no se desactiva automáticamente. Cambios de BootOrder/BCD pueden disparar BitLocker Recovery.

**Estado:** requerimiento y arquitectura aceptados en [ADR-0032](../decisions/ADR-0032-disk-partitions-and-multiboot.md) y [investigación de particiones/multiboot](../research/field-rescue-disk-partition-and-multiboot.md). No hay aún enumeración física completa, planificador, ejecutor, borrado/formateo ni reparador multi-OS implementados. Las primeras entregas son inventario/grafo de arranque read-only y planificador sin escritura.

### 3.4. Lectura de filesystems desde el entorno de rescate

El técnico no debe depender solo del explorador del Windows instalado. Field Rescue debe tener adaptadores nativos y contratos comunes por filesystem, todos empezando en modo read-only y delimitados al rango exacto de la partición:

- **NTFS:** la primera etapa experimental recorre la MFT, reconstruye rutas, conserva huérfanos y metadatos borrados, enumera hard links y alternate data streams, y copia streams por bloques con hash. El comando actual es `ntfs-scan`; exige `--source` y `--size` explícitos. Todavía no se integra con el selector físico Windows ni está validado en WinPE real. Véase [Inspección NTFS offline](field-ntfs-read-only-inspection.md).
- **FAT16/FAT32:** el lector EFI valida BPB, geometría, FAT, directorios VFAT y cadenas de clusters. Para el BCD Windows puede leer contenido acotado y comprobar estructura REGF; no interpreta aún objetos/dispositivos BCD.
- **exFAT:** se debe incorporar para discos externos y medios de usuario, con validación de allocation bitmap, upcase table, FAT y checksums; no se debe tratar como FAT32.
- **ext4, XFS y Btrfs:** se evaluarán lectores offline read-only para Rescue Linux; preservar journal, subvolúmenes, snapshots y features no soportadas. No ejecutar fsck automáticamente.
- **APFS:** conservar contenedores, volúmenes, snapshots y cifrado; no declararlo legible si FileVault/crypto state no permite acceso con credenciales autorizadas.

La experiencia debe ofrecer un árbol de directorios y una vista de detalle, pero el backend debe conservar la procedencia: disco físico/huella, partición, filesystem, rango, handle de lectura, cobertura, errores y hash de cada objeto copiado. No deducir “no existe” cuando una carpeta, MFT, índice o lectura quedó parcial. Las rutas huérfanas y las entradas borradas se muestran en vistas separadas para no confundirlas con archivos activos.

**Regla de recuperación:** el destino de una copia debe ser otro dispositivo o ubicación validada, nunca la misma partición origen. En discos con errores físicos, desconexiones o SMART crítico se detiene el recorrido intensivo y se prioriza una imagen de preservación con una herramienta especializada probada.

## 4. Herramientas maduras candidatas

Los datos de versiones son una fotografía de la investigación del 2026-12-16, no pins permanentes. La adquisición real debe refrescar releases, hashes, firmas, licencias y avisos antes de cada publicación.

| Proyecto | Papel en Field Rescue | Cobertura y límites relevantes | Decisión |
|---|---|---|---|
| Microsoft WinRE | Recuperación integrada de Windows instalado | Entorno de recuperación del propio Windows; depende de que la partición/imagen de recuperación esté disponible y funcione | Guiar su uso primero cuando aparece; no sustituirlo por una ISO externa en todos los casos |
| Microsoft WinPE + ADK | Entorno mínimo Windows independiente para reparar/serviciar una instalación offline | Se crea con ADK + WinPE add-on; Microsoft documenta USB/ISO/VHD, DISM, drivers, red y modificación de Windows offline. La matriz de arquitectura/versión debe seguir el ADK vigente | Base de un medio oficial propio, sujeto a revisión de licencia y distribución |
| Hiren's BootCD PE | Entorno externo Windows x64 con navegador y conectividad | v2.0.0 (Windows 11 PE x64, 2026-12-10); Network Manager, navegadores y drivers de red para muchos adaptadores; 4 GB RAM mínimo y USB de 8 GB o más. Wi-Fi no es universal y depende del hardware/driver | Medio opcional descargado/preparado por el técnico desde el sitio oficial; no copiar, reempaquetar ni redistribuir. Revisar licencia por componente |
| Microsoft Sysinternals | Investigación avanzada de Windows | Autoruns puede analizar una instalación offline con la opción -z; Process Explorer/Monitor y otras utilidades se usan para análisis del sistema | No redistribuir binarios dentro de SOPTRAZ: Microsoft niega licencias de distribución de Sysinternals. Usar descarga oficial separada o capacidades nativas propias |
| SystemRescue | Live Linux para particiones, sistemas de archivos y rescate de datos | La versión oficial 13.03 amd64 (2026-11-07) publica SHA-256, SHA-512 y firma GPG. No asumir que es ARM64 ni que puede arrancar en cualquier Mac | Medio x86-64 opcional, validado y separado |
| Rescuezilla | Imagen y restauración con interfaz gráfica | v2.6.2 (2026-05-16) ofrece GUI y compatibilidad de imágenes con Clonezilla; requiere USB arrancable. El proyecto documenta limitaciones y pruebas principalmente x86-64 | Candidato preferido para un técnico junior cuando el origen está estable y hay destino adecuado |
| Clonezilla Live | Imagen y clonación especializada | Proyecto GPLv2; no ofrece imaging online ni backup incremental/diferencial; sus imágenes no están diseñadas para explorarse como una carpeta normal | Alternativa avanzada, no primera pantalla para un técnico sin experiencia |
| Ventoy | Arranque de varios ISO/WIM desde un USB | v1.1.19 (2026-12-04). Su opción Secure Boot requiere enrolamiento/aceptación por equipo; la documentación advierte que el modo predeterminado permite arrancar ejecutables EFI sin validarlos | No habilitar como ruta predeterminada hasta definir y probar una política Secure Boot estricta |
| Memtest86+ | Prueba de memoria fuera del OS | v9.10 (2026-12-03) declara x86, x86-64, AArch64 y LoongArch64; AArch64 requiere UEFI/ACPI compatible y no prueba soporte universal para Mac Apple silicon | Herramienta independiente para diagnóstico de RAM, con matriz de hardware validada |
| Diagnósticos OEM | Pruebas del fabricante | Dell, Lenovo, HP, ASUS, Acer y otros publican rutas que dependen del modelo; algunos diagnósticos están en firmware o requieren su propio USB | Catálogo por modelo, con enlaces de origen y condiciones exactas; nunca flashear BIOS automáticamente |

### 4.1. Licencias y distribución

- **Sysinternals:** Microsoft afirma que las utilidades pueden usarse sin límite en los equipos propios o soportados, pero no permite redistribuirlas en software de terceros, sitios o revistas. SOPTRAZ debe enlazar al Centro de Descargas oficial; no empaquetarlas.
- **Hiren's:** su FAQ explica que los componentes tienen licencias individuales; algunas son solo personales/no comerciales o tienen otras condiciones. El FAQ y la página de descarga no reemplazan la revisión de cada licencia para un uso profesional/comercial. SOPTRAZ no debe reempaquetar la ISO ni asumir que todos los programas son válidos en todos los trabajos.
- **WinPE/ADK:** se construye con herramientas y componentes Microsoft. Antes de distribuir una imagen propia hay que revisar los términos vigentes de ADK/WinPE y no incluir componentes de Windows fuera de los usos autorizados.
- **SystemRescue, Ventoy, Clonezilla y Memtest86+:** conservar licencia, avisos, fuentes y obligaciones de cada proyecto y de sus dependencias. Una ISO o herramienta puede contener múltiples componentes con licencias distintas.
- **Rescuezilla:** auditar la licencia del proyecto y el inventario de paquetes incluido en cada imagen; la compatibilidad con Clonezilla no convierte sus dependencias en una única licencia.

SOPTRAZ debe preferir medios descargados directamente desde el upstream, no espejos no verificados. Los hashes evitan usar archivos alterados respecto del hash esperado; solo una firma verificada contra una clave de confianza establecida demuestra procedencia criptográfica. No usar el checksum anunciado por la misma descarga como única prueba de autenticidad.

## 5. Compatibilidad y selección del medio

El asistente debe consultar el modelo y la arquitectura del equipo antes de recomendar un entorno.

| Objetivo | Medio prioritario | Precauciones |
|---|---|---|
| Windows x64 moderno | WinRE primero para recuperación (Ethernet y Wi-Fi limitado según compatibilidad); WinPE propio/ADK para diagnóstico offline con Ethernet como base; Hiren's PE como medio externo opcional para navegador y descargas | WinRE no garantiza conectividad general ni navegador; WinPE no ofrece Wi-Fi general. Hiren's PE es x64 y depende de sus drivers/adaptador. Storage/VMD/RAID/NVMe puede requerir driver OEM; no cambiar AHCI/RAID/VMD en firmware a ciegas |
| Windows x64 con fallo de arranque | WinRE/WinPE; Hiren's para diagnóstico adicional | Desbloquear BitLocker únicamente con clave legítima del propietario/organización; nunca registrar la clave |
| Linux x86-64 | Rescue USB con SystemRescue | Desactivar automontaje/escritura; reconocer LVM, RAID, LUKS y sistemas multi-disco; bloquear cuando el backing sea ambiguo |
| Imagen de un equipo estable | Rescuezilla o Clonezilla | Confirmar origen, destino y capacidad; el destino se sobrescribe; desconectar medios no implicados |
| RAM sospechosa | Memtest86+ o diagnóstico OEM | Prueba prolongada y de carga; si hay indicios de falla de energía/temperatura, no ejecutar sin evaluar riesgo |
| Mac Intel | macOS Recovery; Apple Diagnostics; DFU si el caso y modelo lo requieren | No usar Hiren's como medio de recuperación de macOS |
| Mac con T2 / Apple silicon | macOS Recovery y diagnósticos de Apple; DFU con otra Mac compatible cuando corresponda | Revive primero; Restore borra. Requiere cable/host y modelo exactos; SOPTRAZ no ejecuta DFU |
| Equipo ARM64 Windows | WinPE/ADK ARM64 solo cuando la versión y driver sean compatibles; herramientas ARM64 validadas | Hiren's PE actual es x64; no asumir compatibilidad ARM64. Verificar cada ISO/herramienta |

### Secure Boot

No indicar al técnico que desactive Secure Boot como solución genérica. La selección del medio debe expresar si el bootloader está firmado, si la cadena es aceptada por el firmware, qué autoridad se necesita y si el procedimiento solicita enrolar claves.

Ventoy requiere un tratamiento especialmente conservador: la documentación oficial describe una política predeterminada que puede permitir ejecutar EFI sin las comprobaciones Secure Boot normales. Solo podrá aparecer como opción administrada si SOPTRAZ puede comprobar la configuración segura que se eligió y explicar el impacto. En caso contrario, preferir medios individuales creados con el método oficial de cada proyecto.

### Controladores de almacenamiento y red

WinPE necesita drivers para algunos controladores NVMe, VMD, RAID y Ethernet. Microsoft no soporta funcionalidad inalámbrica general en WinPE: agregar un driver WLAN no convierte por sí solo el entorno en una plataforma Wi-Fi soportada. WinRE es diferente y puede usar Wi-Fi durante flujos de recuperación con perfiles, hardware y métodos de autenticación compatibles; no ofrece conectividad general siempre activa. El asistente debe identificar la controladora si está disponible y solicitar el driver OEM firmado y compatible, no elegir un driver genérico por nombre parecido. Un disco no visible no significa automáticamente que esté roto: puede faltar el driver o el soporte del controlador. Para navegador y descarga general desde el mismo Windows x64, Hiren's PE es una alternativa externa opcional, sujeta a compatibilidad y licencia por componente.

No modificar el modo de almacenamiento SATA/AHCI/RAID/VMD del firmware como prueba rápida. El cambio puede impedir el arranque del Windows original o disparar BitLocker Recovery.

## 6. Procedimiento de rescate

### Paso 1 — Recepción y consentimiento

Registrar:
- síntoma exacto observado y momento de inicio;
- marca, modelo y arquitectura cuando estén disponibles;
- luces, pitidos, códigos, pantalla/LED y mensaje exacto;
- último cambio (actualización, driver, caída, golpe, líquido, corte eléctrico);
- si el objetivo principal es recuperar archivos, restaurar el sistema o ambos;
- autorización para acceder a datos y medios, responsable y restricciones empresariales.

No registrar contraseñas, recovery keys, tokens, secretos ni contenido privado innecesario.

### Paso 2 — Comprobar energía y POST

Seguir la ruta física antes de usar software. Aislar periféricos no esenciales, verificar fuente/cargador correcto y consultar los códigos del fabricante. No abrir ni energizar de forma repetida un dispositivo con signos de batería dañada, líquido, olor, calentamiento o ruido eléctrico.

### Paso 3 — Priorizar la preservación

Preguntar si existe backup y cuándo se verificó. Si hay ruidos mecánicos, desconexiones, errores de lectura, desapariciones o condición crítica, dejar de probar reparaciones. No ejecutar benchmark, desfragmentación, self-test largo, CHKDSK, fsck correctivo ni restaurar sobre el origen.

Para daños físicos o lectura inestable, derivar a laboratorio o al flujo futuro de imagen con GNU ddrescue únicamente cuando se cierren #136 y las puertas de ejecución. Rescuezilla/Clonezilla son herramientas de imagen general, no sustitutos automáticos de una recuperación de disco defectuoso.

### Paso 4 — Preparar el USB desde otra PC

El preparador de SOPTRAZ (futuro) debe:
1. mostrar el modelo/plataforma/arquitectura objetivo y los medios compatibles;
2. descargar solo desde URLs oficiales aprobadas o importar el archivo desde medio local;
3. validar versión, tamaño, hash, firma cuando exista, clave de firma, licencias y avisos;
4. mostrar qué verificación se completó y qué no se pudo comprobar;
5. seleccionar el USB por modelo/capacidad/interfaz y mostrar su contenido que será destruido;
6. exigir una confirmación independiente y explícita del borrado del USB;
7. bloquear discos internos, ambiguos, no removibles o con identidad insuficiente;
8. verificar el medio escrito y conservar el manifiesto de lo instalado.

Nada de esto existe todavía en SOPTRAZ. Hasta implementar y validar el preparador, el técnico debe seguir las instrucciones oficiales de cada proyecto y comprobar el origen y el dispositivo USB con cuidado.

### Paso 5 — Iniciar el entorno correcto

Para Windows, comenzar por WinRE; utilizar WinPE para diagnóstico offline y Hiren's PE x64 solo como entorno externo opcional cuando se necesite navegador/conectividad. Linux Rescue (SystemRescue) queda para una fase posterior. Elegir Rescuezilla/Clonezilla, Memtest86+ o Recovery de Apple solo según el escenario y la matriz. Mantener el modo de firmware original, Secure Boot y el modo de almacenamiento, salvo que una guía OEM exacta demuestre otra cosa y el técnico apruebe el cambio.

### Paso 6 — Identificar y desbloquear con autorización

Confirmar el disco, su capacidad, interfaz, particiones, cifrado y estado. Una unidad BitLocker/FileVault bloqueada debe permanecer bloqueada hasta que el propietario/administrador aporte la credencial o recovery key legítima. SOPTRAZ no debe romper, evadir ni guardar esas claves.

La identidad del medio físico debe provenir de los adaptadores y gates de inventario aceptados; no asumir que una letra, nombre BSD o /dev/sdX es identidad estable.

### Paso 7 — Diagnóstico offline, lectura primero

La primera implementación debe recoger únicamente:
- particiones, filesystem, espacio y flags disponibles;
- estado de volúmenes y cifrado sin recoger secretos;
- logs de instalación/arranque y eventos que puedan leerse de forma offline;
- controladores instalados y problemas evidentes en el almacén del sistema;
- configuración de boot (EFI/BCD o bootloader) en modo consulta;
- entradas de inicio, servicios y tareas mediante parsers offline y, si corresponde, herramienta externa verificada.

La lectura de un archivo de log no demuestra por sí sola causa raíz; cada hallazgo debe mostrar fuente, rango temporal, cobertura y límites. No montar en escritura y no intentar reparar solo porque un parser encuentra una inconsistencia.

### Paso 8 — Construir el plan

Cada acción candidata debe mostrar:
- qué problema intenta corregir y qué evidencia la justifica;
- medio/volumen/instalación exacta que afectará;
- riesgo de pérdida de datos y si la acción escribe en el origen;
- requisitos de cifrado, permisos, energía, drivers y conectividad;
- backup requerido y posibilidad real de rollback;
- comando/herramienta/version/hash y resultado esperado;
- cómo verificar si funcionó y cómo detenerse si no.

Separar reparación reversible, reparación con riesgo y operación destructiva. El técnico debe aprobar una por una, no aprobar un paquete genérico de órdenes.

### Paso 9 — Reparar y verificar

La primera etapa no ejecuta reparaciones. Las fases futuras evaluarán por separado:
- Windows: Startup Repair, DISM offline, restauración de BCD/EFI y desinstalación de actualizaciones; solo con manual y precondiciones por caso;
- Linux: reparación de initramfs/bootloader/filesystem; nunca con escritura automática sobre origen inestable;
- macOS: Recovery/First Aid y reinstalación oficial; borrar/Restore solo con autorización informada;
- recuperación de datos: trabajo sobre copia o imagen, no sobre la única fuente original.

Después de cada acción, repetir la prueba inicial y registrar arranque, eventos, dispositivos, almacenamiento y síntomas. No marcar “reparado” si el único resultado es que el equipo mostró un escritorio.

### Paso 10 — Continuar con SOPTRAZ Field

Cuando el equipo vuelva a iniciar, ejecutar los diagnósticos normales: pc-check, almacenamiento, eventos, dispositivo/driver, servicios, actividad y rendimiento. Adjuntar capturas y el historial del rescate al expediente local #147, con revisión de privacidad antes de exportar.

## 7. macOS: ruta nativa separada

macOS Recovery es la ruta principal, no un ISO Windows/Linux:
- Apple silicon: iniciar opciones de arranque manteniendo el botón de encendido y elegir Recovery/Options según las instrucciones del modelo.
- Intel: combinación de teclas de Recovery específica de Apple y firmware.
- Utilidad de Discos/First Aid solo después de valorar el riesgo sobre el medio y la prioridad de datos.
- DFU: en modelos soportados, otro Mac y cable de datos. Apple indica intentar Revive antes de Restore; Revive no borra, Restore borra y reinstala firmware/sistema.
- Apple Diagnostics y procedimiento de servicio dependen del modelo/año.

SOPTRAZ solo documentará y guiará estas rutas inicialmente. No ejecutará borrado, reinstalación, DFU, cambios de firmware ni desbloqueo de Activation Lock.

## 8. Límites y puertas de seguridad

| Puerta | Dependencia | Qué bloquea hoy |
|---|---|---|
| Artefactos autenticados | M1.4 / Issue #5 | Descarga/importación de imágenes y ejecutables con procedencia confiable |
| Supervisor externo | M1.5 / Issue #4 | Lanzamiento controlado de Autoruns, parsers externos y herramientas de diagnóstico |
| Uso offline persistente | Issue #121 | Revalidación segura de tool packs tras cerrar/reiniciar y modo last-known-good |
| Identidad física y preservación | Issue #136 | Afirmar qué disco físico es origen/destino y habilitar GNU ddrescue o cualquier escritor/particionador |
| Expediente verificable | Issue #147 | Paquete local portable de evidencia y acciones |
| Pruebas de laboratorio | Issue #148 | Declarar compatibilidad de USB, UEFI/BIOS, Secure Boot, NVMe/VMD/RAID, cifrado y hardware real |

No ejecutar ni recomendar como automatización:
- formateo, borrado, particionado, clean, restauración o sobrescritura **sin un plan, preflight, backup, aprobación humana y gate de ejecución específico**;
- CHKDSK /f, fsck con reparación, TestDisk write u otras escrituras sobre origen;
- bootrec/BCD, cambios de registro offline, restauraciones del sistema o rollback de drivers sin plan y aprobación;
- firmware/BIOS flash, cambios de Secure Boot, TPM o modo SATA/RAID;
- operaciones de credenciales, desbloqueo de cuentas, extracción de secretos o bypass de cifrado.

Un hash no sustituye firma; una firma no sustituye licencia; una CI verde no sustituye pruebas con hardware real; la IA no autoriza una acción. Los resultados y planes deben ser locales/offline por defecto.

## 9. Entregas

| Hito | Resultado | Dependencias / aceptación |
|---|---|---|
| R0 — Diseño funcional | Esta matriz de escenarios, medios, licencias, compatibilidad y riesgos | Documentación revisada y enlazada desde README/roadmap |
| R1 — Rescue Readiness | CLI + Toolbox Desktop con motor Go compartido, binding Wails y formulario React para no-power, POST, no-display, no-boot, boot-loop y storage-failure | CI general 7/7 y Desktop 4/4 en `32dc8f7`; sin hardware de campo, ejecución externa ni escritura de medios |
| R2a — Contrato de medios | Esquema estricto para medios arrancables, compatibilidad, upstream, procedencia y licencia | Implementada; CI general 7/7 y Desktop 4/4 sobre `c3e6afd`; no acredita bytes, firma upstream ni licencia aprobada |
| R2b — Catálogo TUF de medios | Contrato tipado para vincular targets de manifiesto e imagen; futuro replay con evidencia no ejecutable | ADR-0029 + validador del sobre implementados; M1.4 (#5) sigue abierto y bloquea resolución/verificación TUF operativa; sin descargas ni escritura USB |
| R4a-1 — Descubrimiento/selección Windows offline | CLI + Toolbox Desktop; enumera Volume GUID, crea IDs deterministas y revalida el destino con nuevo escaneo | Implementada en la rama; requiere ensayos WinPE/hardware real; no desbloquea cifrado ni declara identidad física |
| R2c — Verificación upstream | Validadores para checksum/firma según el método real de cada proyecto y clave de confianza | Revisión de fuentes, claves y pruebas adversariales por medio; licencia separada |
| R3 — Preparador USB | Selección inequívoca, confirmación destructiva, escritura y verificación del pendrive | Threat model, tests de discos removibles/no removibles, no ambigüedad, hardware real |
| R4a-2 — Validación REGF y snapshot | Comprueba checksum, secuencias, bins/celdas y root NK; captura en memoria de 4 KiB–256 MiB con SHA-256 y cancelación | Implementada; dirty/corrupt/unsupported se separan y la captura se limita a recursos. No equivale a validación de producción |
| R4a-3 — Metadatos del Registro offline | Adquisición nativa no-follow + parser estricto allowlisted en SOFTWARE/SYSTEM; CLI y Toolbox Desktop | Implementación experimental en rama; nueve campos, hashes y cierre de snapshot. Requiere corpus Windows real, comparación Offreg, revisión independiente y WinPE x64/ARM64 |
| R4b — Windows Offline Evidence | Staging privado y resúmenes EVTX System/Application; después SrtTrail/CBS/SetupAPI/BCD | Consulta nativa + allowlist inicial conectadas al CLI en rama; smoke previo de staging/query en Windows convencional. Falta corpus System/Application, fuzzing, validación WinPE x64/ARM64, integración UI Desktop y revisión independiente |
| R4c — Inventario y planificador de particiones/arranque | Layout GPT/MBR, roles, ESP, OS, cifrado y grafo UEFI/BCD/GRUB; diff antes/después sin escribir | ADR-0032; prioridad inmediata tras identidad física #136 y gates M1.4/M1.5; sin executor |\n| R4d — Ejecutor de particiones y boot repair | Crear/eliminar/formatear/resize y reparar boot por operación aprobada | Solo después de R4c, backup verificado, wrappers nativos, simulación y laboratorio; no habilitado |\n| R4e — Flujos multi-OS | Quitar/agregar Windows/Linux, ESP compartida y menú de selección al arrancar | Instaladores oficiales, cargadores firmados, BitLocker/Secure Boot, matrices de hardware y regresión de ambos SO |\n| R5 — Linux Rescue | SystemRescue, logs, particiones y preservación; integración de imágenes general | Pruebas UEFI/BIOS, LVM/RAID/LUKS y sistema multi-disco |
| R6 — macOS Rescue Guide | Recovery, Diagnostics y DFU Revive/Restore por modelo | Cobertura exacta Apple silicon/Intel/T2; guía no destructiva |
| R7 — Imágenes y recuperación de medios | Rescuezilla/Clonezilla para medios estables; ddrescue para rescate especializado | #136, Tool Packs, supervisor, revisión independiente y laboratorio |
| R8 — Reparaciones guiadas | Planes específicos, aprobación, ejecución controlada y rollback | Separar cada operación por riesgo; no liberar reparación genérica |
| R9 — Expediente y continuidad | Integrar evidencias/acciones en caso local Field | Reutilizar Issue #147, no crear un segundo ledger |

## 10. Criterios para declarar que Field Rescue es útil

- Un técnico junior distingue con precisión falta de alimentación, fallo de POST, ausencia de imagen y fallo de arranque.
- El sistema selecciona medios por OS, arquitectura, firmware, Secure Boot, drivers y cifrado; no hay promesa “un USB sirve para todo”.
- Los medios se identifican por origen/version/hash/firma/licencia; los no verificados quedan bloqueados o explícitamente externos.
- El técnico recibe una ruta sin escritura por defecto y entiende qué dato falta antes de continuar.
- Origen y destino no se seleccionan por nombres volátiles; la ruta de recuperación bloquea ambigüedad.
- La copia/imagen se valida y se mantiene separada; las reparaciones se hacen sobre copia cuando el disco es inestable.
- Cada cambio queda auditado y tiene prueba de resultado.
- Se valida con PCs de laboratorio UEFI/BIOS, Secure Boot, NVMe/SATA/USB, VMD/RAID, BitLocker y distintos fabricantes, además de casos Linux y Macs Intel/T2/Apple silicon.
- Las afirmaciones de soporte se basan en hardware real y no solo en builds automatizados.

## 11. Fuentes oficiales consultadas

- Microsoft DISM Driver Servicing (exportación INF desde imágenes online/offline): https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14
- Microsoft WinPE overview: https://learn.microsoft.com/windows-hardware/manufacture/desktop/winpe-intro
- Crear USB WinPE: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-create-usb-bootable-drive
- ADK: https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install
- Hiren's BootCD PE downloads and release list: https://www.hirensbootcd.org/download/
- Hiren's FAQ/licensing: https://www.hirensbootcd.org/faq/
- Sysinternals licensing FAQ: https://learn.microsoft.com/en-us/sysinternals/license-faq
- Sysinternals Autoruns: https://learn.microsoft.com/sysinternals/downloads/autoruns
- SystemRescue download/signature: https://www.system-rescue.org/Download/
- Rescuezilla download: https://rescuezilla.com/download.html
- Clonezilla limitations and license: https://clonezilla.org/
- Ventoy release and Secure Boot: https://www.ventoy.net/en/download.html · https://www.ventoy.net/en/doc_secure.html
- Memtest86+ release/readme: https://www.memtest.org/ · https://www.memtest.org/readme
- Apple macOS Recovery: https://support.apple.com/en-us/102518
- Apple Revive/Restore: https://support.apple.com/en-us/108900

## 12. Relación con otros módulos

- Issue #145 — identidades/directorios: futuro asistente de Active Directory y equivalentes; no es recuperación preboot.
- Issue #146 — baseline de rendimiento: diagnóstico de sistema ya arrancado.
- Issue #147 — expediente técnico local: debe registrar evidencia y resultados del rescate.
- Issue #148 — esta vertical: prepara la recuperación antes de Field Diagnostics.
- Issues #4, #5, #121 y #136 — gates obligatorios para ejecución externa, medios y rescate físico.
