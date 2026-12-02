# Catálogo integral de herramientas para el técnico de campo

**Relevamiento:** 2026-12-01  
**Estado:** investigación y priorización; no declara herramientas externas empaquetadas ni ejecutables.  
**Producto:** SOPTRAZ Field — Windows, macOS, Linux, desktops, notebooks y tablets.  
**Orden operativo:** diagnosticar el dispositivo local → preservar datos → comprobar hardware → reparar el sistema → verificar → recién después diagnosticar la red.

## 1. Objetivo y criterio de selección

El técnico necesita resolver problemas aunque no disponga de Internet, sin depender de una única marca ni sistema operativo. El catálogo debe cubrir diagnóstico con el sistema iniciado y recuperación desde USB/entorno externo, y servir para x86-64 y ARM64 cuando el upstream realmente lo soporte.

SOPTRAZ no debe transformarse en una colección indiscriminada de ejecutables. Cada integración debe cumplir estos criterios:

1. **Problema concreto:** qué síntoma o componente diagnostica y qué resultado verificable produce.
2. **Cobertura real:** sistema operativo, arquitectura, controladores, hardware/firmware y límites conocidos. «No soportado» y «no se pudo leer» nunca equivalen a «sano».
3. **Operación sin conexión:** binarios, bibliotecas, bases de datos, perfiles, documentación y dependencias están incluidos en el paquete correcto; no se descarga nada al abrir un caso.
4. **Procedencia y licencia:** versión fijada, origen oficial, hash, firma cuando exista, licencia, avisos, fuentes correspondientes y SBOM.
5. **Seguridad por capacidad:** lectura, prueba intensiva, reparación reversible, reparación con riesgo y operación destructiva son clases diferentes.
6. **Evidencia:** salida original acotada, resultado normalizado, equipo/identificadores mínimos, límites y warnings; redactar datos personales antes de exportar.
7. **Mantenimiento:** upstream activo, releases verificables, vulnerabilidades, compatibilidad y reemplazo sin acoplar SOPTRAZ a APIs inestables.

Una referencia, README, fixture, lock o descarga de estación de build no cuenta como integración ejecutable. El estándar de integración completa continúa siendo el de [paquetes offline](../architecture/offline-tool-bundles.md).

## 2. Flujo de trabajo de un caso técnico

| Etapa | Pregunta | Acción permitida por defecto | Condición para avanzar |
|---|---|---|---|
| 0. Identificación y seguridad | ¿Qué dispositivo es, qué datos contiene y hay riesgo de pérdida? | Identificar modelo/OS/arquitectura, estado de cifrado, batería/AC, síntomas y autorización | Registrar alcance, consentimiento y prioridad de datos |
| 1. Diagnóstico local | ¿La PC está saturada, llena, fallando o incompleta? | Capturar sistema, RAM, almacenamiento, procesos, servicios, eventos y batería | Hallazgos con fuente y confianza; sin inferir salud desde datos ausentes |
| 2. Preservación | ¿Hay indicios de un disco inestable o datos irremplazables? | Reducir escrituras; imagen/clone de origen a destino separado | Verificar capacidad, destino, cifrado y copia antes de reparar |
| 3. Hardware | ¿RAM, disco, batería, CPU, GPU, temperatura, pantalla o periférico fallan? | Pruebas de lectura y tests preboot específicos | Control de temperatura, alimentación y duración; registrar códigos |
| 4. Sistema operativo | ¿El OS, bootloader, drivers o filesystem están dañados? | Escaneo primero; reparación solo desde un plan explícito | Fuente de reparación disponible, backup y rollback cuando sea viable |
| 5. Verificación | ¿El síntoma realmente desapareció? | Repetir la prueba inicial y comparar baseline | Evidencia antes/después; no afirmar mejora sin medición |
| 6. Red | ¿La máquina está estable pero no se conecta? | DNS, interfaces, gateway, rutas, TCP, Wi-Fi y rendimiento | Solo después de cerrar o aislar los problemas locales |

**Regla crítica de almacenamiento:** si un disco hace ruidos anormales, desaparece, se desconecta, devuelve errores de lectura o SMART informa fallas graves, no empezar con CHKDSK, fsck, benchmarks, desfragmentación, pruebas largas ni reparaciones del filesystem. Primero decidir si corresponde preservar mediante imagen con una herramienta de recuperación. Las escrituras pueden reducir la posibilidad de rescate.

## 3. Catálogo de herramientas y proyectos

Los elementos se clasifican como **P0** (base necesaria), **P1** (siguiente paquete), **P2** (especialista/avanzado) o **OEM** (herramienta del fabricante). Las versiones observadas son referencias de investigación a la fecha indicada, no versiones ya fijadas por SOPTRAZ.

### 3.1 Inventario, contexto y eventos — P0

| Herramienta | Uso técnico | Plataformas / límites | Decisión SOPTRAZ |
|---|---|---|---|
| **osquery** | Consultas estructuradas de hardware, software, procesos, servicios, extensiones, dispositivos y eventos | Windows, macOS y Linux; cobertura por tabla/OS y permisos | **Primera integración upstream.** Ya está fijado en el lock Field v0.1, pero aún no se empaquetó como ejecutable. Crear query packs versionados y revisados; mantener consultas read-only |
| APIs nativas + core Field | Inventario del host, memoria, volúmenes, procesos y servicios | Adaptadores y campos distintos por OS | Reutilizar los módulos actuales; no duplicar lógica en cada herramienta |
| Microsoft Event Log | Errores de arranque, driver, disco, BugCheck, WHEA, servicios y actualizaciones | Windows; acceso y retención dependen de configuración | Adaptador read-only con filtros por proveedor/ID y límites de tiempo/registros |
| Unified Logging / Diagnostic Reports | Panic, fallos de procesos, energía y subsistemas de macOS | macOS; los logs pueden contener datos sensibles | Consultas acotadas; redacción antes de persistir/exportar |
| journald, kernel ring buffer y logs tradicionales | Errores de kernel, I/O, OOM, filesystem, drivers y arranque | Linux; depende de systemd, permisos y retención | Adaptador local sin ejecutar comandos de shell arbitrarios |

**Entregable propio:** un visor de incidentes unificado que agrupe evento, hora local observada, fuente, severidad original, componente, correlación con el síntoma y enlace al informe especializado. No traducir severidad de un proveedor a «fallo crítico» sin regla documentada.

### 3.2 Almacenamiento, SMART y NVMe — P0

| Herramienta | Uso | Límites / precauciones | Decisión |
|---|---|---|---|
| **smartmontools / smartctl** | SMART ATA/SATA, SAS y parte de los dispositivos NVMe; atributos, errores, self-test log y salud reportada | Puentes USB, RAID, controladores y firmware pueden ocultar campos o requerir passthrough; un resultado parcial no equivale a fallo | **Prioridad máxima.** Ya está fijado smartmontools 7.5 en el lock y el normalizador de capturas JSON ATA/NVMe está en PR #133. Ese PR incorpora un verificador OpenPGP aislado, con pruebas de firma real sobre fixture generado por GnuPG; todavía falta ejecutar la verificación con los bytes oficiales adquiridos. Siguen pendientes fuente correspondiente, SBOM/dependencias auditadas, builds por plataforma, Tool Pack y runner. Comenzar con consultas de solo lectura usando JSON |
| **nvme-cli** | Identificación NVMe, SMART/health log, error log, firmware slots y operaciones NVMe | Principalmente Linux; algunas acciones escriben o cambian firmware; controladores pueden no exponer el dispositivo | P1, como complemento opcional para Linux y entornos Live; no duplicar smartctl si ambos leen lo mismo |
| **CrystalDiskInfo** | Vista gráfica SMART en Windows | Proyecto Windows; revisar licencia, redistribución, portable, firma y automatización antes de empaquetar | Alternativa visual, no motor primario; smartctl conserva el parser común |
| APIs nativas de volúmenes | Espacio libre, montaje, filesystem y errores de volumen | No prueban la salud física del medio | Mantener en Field Core |

**No hacer:** no interpretar un único «SMART PASSED» como garantía de que el disco está bien. Informar atributos críticos, errores, vida útil/endurance, temperatura cuando exista, horas/ciclos y campos ausentes. Separar salud informada por dispositivo, errores observados, prueba de superficie y capacidad real de lectura.

Los self-tests SMART cortos/largos son pruebas activas del dispositivo: no se lanzan por defecto, deben tener tiempo previsto, alimentación estable y consentimiento. No iniciar tests de escritura o benchmarks sobre discos posiblemente dañados.

### 3.3 Rescate de datos, imagen y particiones — P0 / P1

| Herramienta | Función | Riesgo | Decisión |
|---|---|---|---|
| **Restic** | Backup de archivos y carpetas en snapshots deduplicados/encriptados; repositorio local en disco USB | No es imagen del disco ni rescata sectores ilegibles; requiere custodiar passphrase/keys y probar restore | **P0 para preservación lógica.** Candidato multiplataforma; usar repositorio local, profile por caso y prueba de restauración |
| **Kopia** | Backup/restore por snapshots cifrados con CLI y GUI, incluido almacenamiento local | Tampoco sustituye imagen forense ni rescate físico; claves y permisos del repositorio deben quedar bajo control | Alternativa GUI para usuario/técnico; comparar tamaño, licencia, requisitos offline y facilidad de restauración antes de elegir un único motor |
| **GNU ddrescue** | Recupera sectores legibles de un disco problemático a una imagen/destino y reanuda usando mapfile | Puede leer intensivamente el origen; destino equivocado destruye datos | **P0 para técnico avanzado.** Integrar como procedimiento guiado de rescate, con origen protegido, destino separado, mapfile persistente y confirmación de dispositivos |
| **Rescuezilla** | Interfaz gráfica de Live USB para imagen, backup y clonación de discos | La restauración/clonación escribe sobre el destino; selección invertida es catastrófica | **P0 como ISO de rescate** separada. Referencia de release observada: 2.6.2 (2026-05-16); verificar release y firma/hash antes de publicar |
| **Clonezilla Live** | Imagen y clonación avanzada de discos/particiones, restauración por lotes | Interfaz técnica; restauración sobre destino, parámetros y geometría requieren cuidado | P1, medio avanzado alternativo; stable observado 3.3.5-3 (2026-11-26) |
| **TestDisk** | Recuperación de particiones y estructuras de arranque/filesystem | Es capaz de modificar estructuras al escribir cambios | P1, primero modo análisis; ninguna escritura sin imagen previa y plan revisado |
| **PhotoRec** | Recuperación por carving de archivos desde medios/imagenes | Los nombres, carpetas y metadatos originales pueden perderse; destino debe ser otro medio | P1, solo restaurar a otro dispositivo |
| **GParted Live** | Particionar, mover, redimensionar, copiar y revisar filesystems | Operaciones de escritura; errores/alimentación interrumpida pueden dejar el equipo sin arranque | P2, separado del flujo de diagnóstico; requerir imagen y confirmación por operación |
| **SystemRescue** | Entorno Live con herramientas de almacenamiento, particiones y rescate | Es una distribución completa; los programas incluidos tienen licencias/versiones propias | **P0 como medio de rescate general**, mantener el inventario de paquetes y sus avisos |
| **Ventoy** | USB multiboot para iniciar varias ISO/WIM/IMG/VHD(x)/EFI | La instalación inicial modifica el USB elegido; Secure Boot, firmware y algunos ISOs requieren configuración | **P0 como preparador de USB**, con selección inequívoca y advertencia de borrado/formateo del USB |

**Preservación de archivos y rescate de disco son recorridos diferentes.** El planificador y sus precondiciones están definidos en [Plan de preservación](../product/field-preservation-plan.md); todavía no hay runner ddrescue, comandos autogenerados ni selección automática de dispositivos. Restic/Kopia protegen archivos accesibles antes de intervenir; ddrescue crea una imagen desde un medio con errores de lectura. Un backup lógico correcto no sustituye la imagen cuando el soporte está físicamente inestable, y una imagen no es suficiente si no se probó que los datos necesarios se pueden recuperar.

**Procedimiento obligatorio ante disco sospechoso:**
1. Preguntar si hay datos que preservar y si existe backup reciente.
2. Identificar modelo/serial/capacidad y distinguir origen de destino.
3. Desmontar/no montar en escritura siempre que sea posible; evitar automontaje del sistema Live.
4. Confirmar que el destino tiene capacidad suficiente y está físicamente separado.
5. Ejecutar ddrescue con mapfile persistente en almacenamiento estable separado del origen; comenzar por recuperación de zonas legibles y no forzar ciclos de reintento ilimitados.
6. Verificar imagen, registrar sectores pendientes/irrecuperables, conservar una imagen maestra y recién trabajar sobre una segunda copia.

### 3.4 Memoria, CPU, GPU y estabilidad térmica — P0 / P1

| Herramienta | Uso | Cobertura / límites | Decisión |
|---|---|---|---|
| **Memtest86+** | Prueba independiente de RAM antes de cargar el OS; patrones, errores y datos de memoria | Release observada v9.00 (2026-10-15); el proyecto declara x86, x86-64, AArch64 y LoongArch64. Arranque y soporte real dependen del firmware/UEFI y del equipo | **P0 en Recovery Media.** Probar módulos/bancos y repetir; guardar reporte/código y no confundir un fallo de memoria con sistema operativo dañado |
| Diagnóstico UEFI del fabricante | Pruebas de RAM, SSD/HDD, CPU, batería, placa y periféricos sin depender del OS | Específico del modelo/firmware; resultados y teclas de entrada varían | **P0 como primera prueba física** cuando está disponible |
| **LibreHardwareMonitor** | Sensores de temperatura, ventiladores, voltajes, clocks y carga; lectura de CPU/GPU/discos soportados | Proyecto declara Windows Forms y biblioteca; Avalonia figura en desarrollo. La lectura depende del fabricante/driver. No asumir soporte macOS | P1, principalmente Windows tras revisión de sensores, driver y licencia |
| **lm-sensors** | Sensores térmicos, ventiladores y voltajes en Linux | Drivers del kernel, módulo y placa determinan cobertura; algunos valores no están disponibles o están mal etiquetados | P1 como adaptación de Linux; no usar umbrales universales por fabricante |
| **Apple Diagnostics** | Prueba de hardware Mac, con códigos de referencia; en versiones recientes permite pruebas dirigidas | Preboot, modelo/SoC y versión de macOS condicionan la prueba; Apple indica que algunas sesiones permiten ejecutarse sin conexión | **P0 como procedimiento guiado** en Mac, no reemplazarlo por APIs privadas |
| **stress-ng / Prime95 / OCCT** | Carga controlada de CPU, memoria y/o GPU para reproducir fallos térmicos/estabilidad | Carga intensa, calor, consumo, posible apagado; las licencias y redistribución varían | P2 y opt-in del técnico avanzado; duración, temperatura, AC, ventilación y botón de parada obligatorios |
| **Phoronix Test Suite** | Benchmark reproducible de rendimiento | Perfiles pueden descargar dependencias/datasets y ejecutar cargas largas | P2 para comparación controlada; no instalar/correr en reparación urgente sin preparar dependencias offline |

No existe un límite térmico único válido para todos los procesadores, SoC y diseños de notebook. SOPTRAZ debe usar especificaciones del fabricante/modelo cuando se conozcan, registrar throttling/flags si existen y mostrar «sensor no disponible» donde falte.

### 3.5 Batería, energía, carga y suspensión — P0 / P1

| Sistema | Fuente o herramienta | Qué aporta | Límite |
|---|---|---|---|
| Windows | powercfg batteryreport, sleepstudy, SRUM | Capacidad de diseño vs. plena carga cuando el firmware lo expone; sesiones y problemas de Modern Standby | Genera archivos de informe; no mide con precisión todas las celdas/temperaturas |
| Linux | UPower y sysfs power_supply | Estado de carga, energía/capacidad, ciclos y fuente según driver | Algunos equipos no exponen diseño, ciclos o salud |
| macOS | Estado de batería/condición en Ajustes del Sistema e información de energía; Apple Diagnostics | Salud reportada por el sistema y pruebas del fabricante | No asumir que una utilidad externa puede acceder a los mismos datos en todos los modelos |
| Android tablet | adb shell dumpsys battery y servicios de diagnóstico del fabricante | Estado inmediato de carga, temperatura reportada, voltaje y fuente cuando se expone | No es una estimación universal de salud/capacidad/ciclos; requiere depuración USB autorizada |
| iPad | Diagnóstico y herramientas oficiales Apple cuando están disponibles | Procedimientos de soporte/servicio por modelo | No hay una API genérica de terceros equivalente a leer SMART o sysfs |

**Hardware de banco recomendado:** medidor USB-C Power Delivery compatible con los perfiles a probar, fuente/cargador y cable conocidos, probador de continuidad/cable, y multímetro. La medición debe distinguir negociación PD, voltaje/corriente bajo carga, temperatura del conector y comportamiento de batería; no atribuir toda carga lenta a la batería.

### 3.6 Reparación de Windows — P0

| Herramienta | Para qué | Política SOPTRAZ |
|---|---|---|
| Windows Recovery Environment (WinRE) | Startup Repair, System Restore, uninstall updates, Startup Settings, Command Prompt y Reset | Documentar primero el estado de BitLocker/recovery key y backup. Reset es operación de alto impacto, nunca recomendación automática |
| DISM | Verificar/reparar component store e imágenes online/offline; puede usar Source y LimitAccess | **Primero ScanHealth/CheckHealth.** RestoreHealth es reparación mutante; para offline debe identificar imagen/fuente correctas. No asumir que dispone de Windows Update si no hay red |
| SFC | Verificar y reparar archivos protegidos del sistema | Operación mutante; correr después de reparar el component store según guía Microsoft y registrar log/resumen |
| CHKDSK | Revisar metadata/estado filesystem; reparar errores según parámetros | Sin parámetros es estado; /scan es online scan NTFS; /f, /r, /spotfix y offline scan pueden corregir/escribir. No ejecutarlo sobre un disco físico inestable antes de preservar datos |
| PnPUtil / DISM Driver Servicing | Enumerar/exportar controladores, instalar o quitar paquetes INF | Enumerar/exportar puede ser preparación; add/delete/disable/restart mutan dispositivos y requieren rollback/plan y paquete correcto |
| Windows Memory Diagnostic | Prueba básica de memoria desde entorno de arranque | Complementaria; Memtest86+ es opción más profunda e independiente |
| Logs/Event Viewer + Reliability Monitor | Eventos de hardware, fallas de app, drivers, update y BugCheck | Adaptador de lectura y correlación; no sustituir el origen del evento por diagnóstico inferido |

Windows puede repararse sin Internet cuando se dispone de un medio/imagen de origen de la versión, edición, idioma y arquitectura adecuados. Microsoft documenta DISM con Source y LimitAccess; el flujo debe preparar esa fuente en el USB de mantenimiento y verificar compatibilidad antes de reparar.

**Excluir de perfiles automáticos:** borrar WinSxS, limpiar registro, deshabilitar Defender/Firewall/UAC/Windows Update, eliminar servicios en masa, forzar drivers, desactivar mitigaciones, cambiar BCD/arranque o aplicar scripts de «tweaks» sin contrato verificable. Las decisiones de optimización siguen ADR-0016.

### 3.6.1 Seguridad, malware y análisis de fallas — P1 / P2

| Herramienta | Uso | Límites / decisión |
|---|---|---|
| **Microsoft Defender Offline** | Análisis de malware desde un entorno previo al arranque de Windows | Muy útil cuando se sospecha malware persistente; requiere reiniciar y cerrar el trabajo. Microsoft documenta que soporta Windows x64/x86, pero **no Windows 10/11 ARM**. Si BitLocker está activo, confirmar la recovery key antes de iniciar porque el reinicio puede solicitarla. SOPTRAZ no debe invocarlo silenciosamente |
| **ClamAV** | Escaneo manual de archivos/directorios y copias montadas; admite bases CVD firmadas y firmas YARA | P2 como escáner secundario de artefactos/imagen, no como sustituto del antivirus residente ni garantía de limpieza. El pack offline debe traer base de firmas autenticada con fecha de actualización y mostrar su antigüedad; una base vieja reduce cobertura |
| **WinDbg** | Análisis de minidumps/kernel dumps y BSOD; extensión !analyze, bugcheck, módulos y stacks | P1 para soporte Windows avanzado. Los símbolos pueden necesitar caché/paquetes preparados; dumps pueden contener datos sensibles, por lo que requieren consentimiento y retención acotada |
| **Windows ADK + WinPE Add-on** | Crear un medio técnico Windows PE x64/ARM64 con almacenamiento, red, DISM, herramientas de captura y diagnóstico | P1 como medio específico separado. La versión de ADK y WinPE se elige por arquitectura/versión; Microsoft distribuye WinPE como complemento separado y publica servicing updates. Construir y probar imagen offline propia, no descargar componentes en el equipo del cliente |
| **Windows Startup Repair / BOOTREC / BCDBOOT** | Diagnóstico de arranque y reparación de BCD/códigos de arranque desde WinRE/WinPE | Operaciones mutantes de alto riesgo: primero identificar UEFI/Legacy, GPT/MBR, partición EFI y OS instalado; respaldar BCD y evitar comandos genéricos que puedan empeorar multi-boot |
| **ESET SysRescue Live** | Antiguo antivirus Live de rescate | **Excluir.** Llegó a fin de vida el 2023-09-29, no recibe actualizaciones ni soporte y sus bases quedan obsoletas |

**Política antimalware:** no declarar «limpio» porque un escáner no detecte amenazas. Registrar motor, versión, fecha/versión de firmas, alcance real de archivos inspeccionados, exclusiones, errores y dispositivos desmontados/no accesibles. No deshabilitar ni excluir SOPTRAZ del antivirus; no poner en cuarentena o borrar automáticamente artefactos antes de preservar evidencia y consentimiento.

### 3.7 macOS — P0

| Herramienta / procedimiento | Uso | Política |
|---|---|---|
| Apple Diagnostics | Prueba de componentes con reference codes; instrucciones distintas Apple Silicon/Intel | Guiar al técnico al modo correcto; registrar código y modelo |
| Disk Utility First Aid | Validación/reparación de estructuras de almacenamiento | Primero backup/imagen; la reparación puede escribir. Preferir Recovery si el volumen de arranque no puede repararse en uso |
| Recovery / reinstall macOS | Startup security, Disk Utility, reinstalación y recuperación | Reinstalar no debe iniciarse sin validar backup, FileVault y compatibilidad; erase/restore es destructivo |
| Unified Logs / Diagnostic Reports | Panic, fallas de aplicaciones/servicios, energía y errores | Lectura filtrada; no exportar logs completos sin consentimiento y redacción |
| Apple Configurator | Revive/restore de iPhone/iPad/Apple TV compatibles desde un Mac | Probar Revive antes de Restore cuando el flujo oficial lo permita; restore puede borrar datos y se reserva para autorización explícita |
| Apple Service Utility | Configuración posterior a reparaciones específicas (por ejemplo Studio Display y ciertos iPhone/TrueDepth) | Herramienta auxiliar de servicio, no diagnóstico universal ni distribución libre dentro del pack |

Para Apple Silicon, la ruta primaria será APIs públicas y procedimientos oficiales. No basar la disponibilidad de temperatura/ventiladores o reparación en herramientas que necesiten APIs privadas, ingeniería inversa o desactivar protecciones de seguridad.

### 3.8 Linux — P0 / P1

- **SystemRescue:** medio Live de rescate general con herramientas de almacenamiento y particiones; usarlo como entorno separado, no como dependencia del instalador Field.
- **journalctl / dmesg / logs:** incidentes de kernel, OOM, I/O, filesystem y drivers; preservar timestamp, fuente y contexto.
- **smartctl + nvme-cli:** salud informada y errores de almacenamiento, con las limitaciones de passthrough documentadas.
- **Memtest86+:** prueba preboot independiente.
- **fwupd / LVFS:** inventario y firmware cuando el hardware está soportado; el LVFS documenta despliegue offline mediante CAB, metadata y repositorios espejo/locales. Actualizar firmware es una mutación de alto riesgo: modelo/GUID exacto, fuente autenticada, alimentación estable y consentimiento.
- **fsck / e2fsck / btrfs check / xfs_repair:** utilidades específicas del filesystem; algunas operaciones corrigen estructuras y requieren volumen desmontado. No ejecutar de forma genérica ni sobre la única copia de datos.
- **fio / badblocks:** útiles para diagnóstico avanzado, pero algunos perfiles escriben intensivamente y pueden borrar datos o desgastar SSD; no forman parte de chequeos automáticos.

### 3.9 Android tablets y teléfonos — P0 móvil

| Herramienta | Función | Límites y seguridad |
|---|---|---|
| Android SDK Platform-Tools (adb, fastboot) | Identificación, shell de diagnóstico controlada, logs/bugreport, archivos autorizados y operaciones de bootloader | Requiere autorizar host/depuración; fastboot flashing/unlock/erase es destructivo y queda bloqueado por defecto. Fijar versión y respetar condiciones del SDK |
| **scrcpy** | Reflejar y controlar pantalla Android desde Windows/macOS/Linux, USB o TCP/IP; sin root ni app persistente | Muy útil para revisar pantalla/touch y asistir al usuario, pero control remoto requiere consentimiento; ADB USB debugging. No hacer wireless pairing automáticamente |
| Herramientas OEM (Samsung/otros) | Diagnóstico de sensores, batería, USB, pantalla, firmware y servicio según fabricante | No existe compatibilidad universal; descargadores/flashers de terceros no verificados quedan excluidos |
| dumpsys, logcat, bugreport | Estado de batería, procesos y servicios del framework, errores, crash logs | Restringir comandos a consultas allowlisted; logs pueden contener datos personales/tokens |

**Checklist físico/funcional de tablet:** pantalla y digitizador por zonas; rotación/orientación; proximidad/luz/giroscopio si está presente; cámaras/micrófonos; altavoces; vibración; botones; USB-C/OTG; carga y negociación PD; Wi-Fi/Bluetooth; SIM/eSIM si aplica; batería y temperatura; biometría solo mediante pruebas del fabricante. Un test de pantalla no debe enviar capturas o logs a servicios online.

### 3.10 iPhone y iPad — P1 móvil Apple

- **libimobiledevice:** proyecto open source con utilidades como idevice_id, ideviceinfo, idevicebackup2, idevicecrashreport, idevicediagnostics, ideviceenterrecovery, idevicepair e idevicesyslog. La cobertura depende de iOS, trust/pairing y servicios disponibles.
- **Apple Configurator para Mac:** Revive/Restore de determinados dispositivos compatibles; la documentación de Apple recomienda intentar revivir si el dispositivo quedó parcialmente configurado o atascado en Recovery cuando se busca recuperar datos. No prometer que Revive garantiza conservar datos.
- **Apple Service Utility:** se usa para configurar ciertos dispositivos/componentes después de reparaciones específicas. Requiere Apple Silicon y versiones concretas de macOS; no es un kit universal.
- **Apple Diagnostics / Self Service Repair:** consultar cobertura por modelo y región; los pasos y servicios disponibles cambian por generación.

No ofrecer un botón genérico «reparar iPad». El flujo debe identificar modelo, estado, versión, backup, Activation Lock/Apple Account y procedimiento oficial. Restore, erase, DFU y reflash se bloquean como destructivos hasta mostrar el impacto, verificar respaldo y recoger una aprobación explícita.

### 3.11 Diagnóstico OEM y firmware — P0

Los diagnósticos UEFI/Preboot de cada fabricante son valiosos porque pueden probar hardware sin depender de Windows/Linux. HP documenta pruebas pass/fail de procesador, memoria, almacenamiento, batería y placa base desde HP PC Hardware Diagnostics UEFI. Otros fabricantes ofrecen suites equivalentes por familias/modelos; hay que comprobar cada procedimiento oficial antes de añadirlo al catálogo.

| Fabricante / fuente | Candidato | Qué hacer |
|---|---|---|
| HP | PC Hardware Diagnostics UEFI / USB | Incluir procedimiento y códigos de error; registrar versión |
| Dell | Preboot System Assessment / ePSA / SupportAssist preboot | Validar compatibilidad por modelo y firmware |
| Lenovo | UEFI Diagnostics / Lenovo Diagnostics | Validar paquetes, arranque USB y modelos soportados |
| ASUS | MyASUS / UEFI y diagnósticos por modelo | Separar diagnóstico Windows del preboot |
| Acer | Diagnostics / herramientas oficiales por línea | Confirmar disponibilidad y licencias por modelo |
| Apple | Apple Diagnostics / Configurator / Service Utility | Usar flujos oficiales por producto y generación |

**Firmware:** identificar primero manufacturer, model, system SKU, HWIDs/GUID, BIOS/UEFI actual, estado Secure Boot/BitLocker y alimentación. Nunca actualizar BIOS/EC/SSD/Thunderbolt de forma masiva, por búsqueda de «último driver» ni cuando hay batería baja. Mantener el paquete exacto con procedencia y firma; el rollback puede no existir.

## 4. Kit físico de taller y periféricos de diagnóstico

SOPTRAZ debe admitir registro de herramientas físicas y resultados, aunque no pueda controlarlas por software. Kit de referencia:

- Protección ESD: pulsera, tapete y organización para tornillos; herramientas plásticas de apertura y destornilladores de precisión.
- Medición eléctrica: multímetro de calidad, medidor USB-C PD con negociación/protocolos, cargadores/fuentes conocidos, cables USB-C/USB-A de datos y potencia verificados.
- Almacenamiento: adaptadores SATA–USB y NVMe–USB con soporte documentado de UASP/TRIM/SMART passthrough, dock con alimentación adecuada y SSD destino para imagen.
- Componentes de prueba: módulos RAM compatibles conocidos, adaptadores/display/cables, teclado/mouse, hubs alimentados y almacenamiento externo de rescate.
- Térmica: cámara térmica o termómetro IR como apoyo; sus medidas superficiales no sustituyen los sensores internos.
- Conectividad (etapa posterior): adaptadores Ethernet USB, Wi-Fi de prueba, cable tester y AP/router de referencia.

Cada instrumento debe guardar modelo, número de serie cuando sea necesario, calibración/estado, incertidumbre, fecha, accesorio utilizado y el resultado. No interpretar la medición de un cargador por sí sola como prueba concluyente de batería o placa.

### 3.12 Periféricos, buses y conectividad física — P1

| Herramienta | Uso | Alcance / decisión |
|---|---|---|
| **USB Tree** | Árbol de controladores/hubs USB, velocidad negociada, conexión/desconexión y monitoreo de cambios | Candidato open source para Windows/Linux; validar licencia/builds/arquitectura. No asumir macOS |
| **USB Device Tree Viewer (UsbTreeView)** | Descriptores y topología USB en Windows, incluidos hubs y dispositivos conectados | Freeware con condiciones de distribución específicas: revisar términos y no modificar binarios; candidato externo, no descargar mediante un downloader propio |
| usbutils / lsusb | Identificar dispositivos, IDs y topología USB en Linux | Herramienta nativa de entorno Linux; salida normalizada, sin ejecutar acciones sobre dispositivos |
| system_profiler SPUSBDataType / IORegistry | Enumerar dispositivos USB en macOS | Fuente nativa de lectura; campos según versión/modelo |
| EDID / información de pantalla | Identificar monitor, resoluciones/refresh declarados y conexión | Diagnóstico de cable/dock/monitor; un EDID inválido no demuestra por sí solo que la pantalla esté rota |
| Audio/video/cámara/touch local | Probar micrófono, altavoz, webcam, teclado, mouse y pantalla táctil | Probar localmente sin subir grabaciones; pedir consentimiento y no persistir cámara/micrófono por defecto |

Este bloque debe cubrir docks, hubs, adaptadores USB-C, lectoras SD, cámaras, audio, pantallas externas, teclado/trackpad y stylus. Registrar el puerto físico y el accesorio probado cuando el técnico lo identifique; no inferir que un dispositivo falla si no enumera detrás de un hub/cable no verificado.

### 3.13 Backup y análisis forense — P0 / P2

- **Backup de archivos (P0):** Restic o Kopia para snapshots de directorios a un disco local/USB, con deduplicación/cifrado y restauración selectiva. SOPTRAZ debe pedir destino distinto al origen, medir capacidad, confirmar rutas excluidas, definir dónde vive la clave y ejecutar un restore de muestra. Si se pierde la contraseña/clave, el repositorio puede quedar irrecuperable; no prometer recuperación de clave por SOPTRAZ.
- **Imagen/clonado (P0):** Rescuezilla/Clonezilla para imagen y ddrescue para soportes con errores de lectura. No confundir los tres: backup lógico de archivos, imagen de filesystem/disco y adquisición de sectores dañados resuelven problemas diferentes.
- **Análisis forense (P2, pack separado):** Autopsy + The Sleuth Kit para analizar imágenes, timelines, filesystem, artefactos y medios. Solo usar con autorización para análisis forense; puede revelar historial web, documentos, identificadores, geolocalización y otros datos sensibles. No debe estar en el flujo de soporte cotidiano ni exportar resultados sin política de privacidad/cadena de custodia.

## 5. Matriz de integración y prioridad propuesta

| Prioridad | Integración | Entrega SOPTRAZ | Dependencia / gate |
|---|---|---|---|
| P0.1 | osquery + query packs | Eventos, inventario ampliado y consultas read-only por OS | Ejecutable y dependencias offline, licencias/SBOM, parser y pruebas |
| P0.2 | smartmontools | SMART/NVMe, alertas y evidencia | Ejecutar el verificador OpenPGP sobre el release oficial adquirido; incluir fuente correspondiente, NOTICE/SBOM, builds y passthrough verificado |
| P0.3 | Memtest86+ + OEM UEFI diagnostics | Prueba de RAM y procedimientos preboot | ISO/binario fijado, firma/hash/licencia y pruebas en equipos x86/ARM reales |
| P0.4 | SystemRescue + Ventoy | USB técnico multiboot y recuperación offline | Media separada, licencia de cada paquete, test Secure Boot/UEFI y USB de destino claramente destruible |
| P0.5 | ddrescue + Rescuezilla | Preservación y clonado guiado | Contrato de dispositivos origen/destino, mapfile, prevención de escritura y pruebas de imagen |
| P1.1 | TestDisk/PhotoRec + Clonezilla + GParted | Recuperación lógica y administración de particiones | Solo sobre imagen o copia; aprobación de cada operación mutante |
| P1.2 | Eventos Windows/macOS/Linux y batería | Historial de fallas, energía y comparación | Parsers por proveedor, redacción de datos y fuentes diferenciadas |
| P1.3 | sensores térmicos | Telemetría compatible por plataforma | Adaptador LHM Windows, lm-sensors Linux; ruta pública/Apple para macOS |
| P1.4 | scrcpy + Android Platform-Tools | Servicio técnico Android/tablet | Pin de versión, licencia/condiciones SDK, autorización ADB y acciones peligrosas deshabilitadas |
| P1.5 | libimobiledevice + Apple Configurator/Service Utility | Diagnóstico y recuperación iOS/iPadOS | Matriz por modelo/iOS, pairing, distribución permitida y flujos destructivos separados |
| P2 | stress/benchmark, firmware, borrado seguro | Herramientas avanzadas de banco | Hardware estable, alimentación, consentimiento reforzado, backup y doble confirmación cuando corresponda |
| P3 | Red | DNS, gateway, rutas, throughput, captura | Se aborda después de la salud del PC |

La prioridad no es descargar todas las herramientas a la vez. Es cerrar de punta a punta un flujo útil: consultar → interpretar → preservar → reparar con permiso → verificar → emitir informe.

## 6. Clasificación de riesgo y controles de ejecución

| Clase | Ejemplos | Comportamiento |
|---|---|---|
| R0 — lectura | Inventario, logs filtrados, smartctl informativo, battery report | Puede ejecutarse con el mínimo privilegio y límites de volumen/tiempo |
| R1 — prueba activa acotada | SMART short self-test, test USB/touch, benchmark breve | Consentimiento, duración, condición de energía/temperatura y botón detener |
| R2 — lectura intensiva | Imagen ddrescue, SMART long, Memtest, test de memoria | Plan de preservación, advertencia de tiempo, origen/destino identificados y supervisión |
| R3 — reparación reversible | DISM RestoreHealth, SFC, chkdsk/spotfix, filesystem repair | Backup verificado, precondiciones, fuente correcta, plan/rollback y aprobación específica |
| R4 — irreversible/destructiva | Formatear, reparticionar, restore de iPad, fastboot erase/flash, secure wipe | Bloqueado por defecto; identificación repetida del destino, impacto visible, autorización explícita y evidencia de resultado |

La autorización no puede ser un único «Aceptar» para un lote. Debe mostrar para cada acción: dispositivo, origen/destino, archivos/particiones afectados, privilegio, duración prevista, necesidad de reinicio, conectividad requerida, si borra o altera datos, reversibilidad y método de verificación.

## 7. Proyectos que no debemos adoptar como «solución mágica»

- Suites de «driver booster» que instalan drivers en masa sin asociarlos al HWID/modelo ni validar la firma y procedencia.
- Limpiadores de registro, RAM cleaners y scripts de optimización universales. No resuelven causas y pueden empeorar estabilidad, seguridad y diagnósticos.
- Scripts de tweaks tomados de WinUtil/Sophia/Atlas sin traducir cada operación a un contrato SOPTRAZ con estado previo, compatibilidad y rollback.
- Herramientas de flashing/desbloqueo Android de terceros, activadores, bypass de Activation Lock/FRP o software de origen no verificable.
- Firmware encontrado por coincidencia de nombre o número comercial de modelo: la identificación debe ser exacta y provenir del fabricante.
- Suites de stress y benchmarks ejecutadas automáticamente en notebooks calientes o equipos con alimentación inestable.
- Restaurar, formatear o «reparar» un disco físicamente sospechoso antes de preservar los datos.

**Sysinternals:** es un conjunto muy valioso para Windows (Autoruns, Process Explorer, Process Monitor, RAMMap, TCPView, Sigcheck, ProcDump, entre otros), pero mantenerlo en la lista de herramientas compatibles no autoriza a redistribuir sus binarios dentro del paquete Field. Mantenerlo como herramienta externa de procedencia Microsoft o usar únicamente las APIs/capacidades cuya licencia y distribución sean aceptables.

## 8. Arquitectura de distribución recomendada

Mantener separados los cuatro tipos de entrega ya definidos:

1. **Field Core:** SOPTRAZ, adaptadores nativos, perfiles, parsers, base de conocimiento local, auditoría e informes.
2. **Field Diagnostics Pack:** osquery, smartctl y utilidades de consulta por arquitectura; no incluir herramientas de recuperación que escriben medios.
3. **Field Recovery Media:** Ventoy, SystemRescue, Rescuezilla, Clonezilla y Memtest86+ como imágenes independientes, cada una con su propia versión, firma/hash, licencias y documentación. Ventoy se instala en una unidad USB dedicada; actualizar ISOs no debe volver a formatear innecesariamente el dispositivo.
4. **Field Mobile Pack:** adb/fastboot, scrcpy y herramientas de diagnóstico iOS compatibles, con separación de licencias, permisos, pairing y acciones destructivas.

Los paquetes deben poder prepararse en una máquina con Internet, verificarse y transportarse por USB; el equipo del cliente no debe descargar componentes. Importar un pack no debe habilitarlo automáticamente: primero verificar firma/hash, versión, plataforma, dependencias, licencias y policy.

## 9. Siguientes tareas accionables

1. Cerrar el paquete osquery: obtener los assets reales, fijar query packs read-only, parsers para eventos y tablas por plataforma, licencias/NOTICE/SBOM y test offline tras reinicio.
2. Ejecutar el verificador OpenPGP ya implementado en PR #133 sobre la fuente/firma/clave oficiales adquiridas; luego completar fuentes/licencias/SBOM, builds por plataforma y el adaptador JSON de smartctl con estados desconocidos y compatibilidad de bridges/RAID/NVMe.
3. Crear un manifiesto Recovery Media con Ventoy, SystemRescue, Rescuezilla, Clonezilla y Memtest86+; no mezclar ISOs con Field Core ni publicar nightly/test builds como estables.
4. Añadir el flujo ddrescue/imagen: bloquear destino igual al origen, exigir destino separado y mapfile, registrar capacidad y verificar el resultado antes de cualquier reparación.
5. Añadir query pack Windows (WinRE/DISM/SFC/CHKDSK/driver-store), macOS (Apple Diagnostics/Unified Logs) y Linux (journald/kernel/fsck/fwupd), diferenciando lectura y escritura.
6. Añadir el paquete Mobile; empezar por inventario/bugreport ADB y scrcpy, luego estudiar los flujos iOS oficiales por modelo.
7. Implementar UI de caso técnico y checklist de banco; cada resultado debe asociarse a evidencia, dispositivo, permiso, fecha y verificación.
8. Después de robustecer diagnóstico y recuperación local, avanzar a la vertical de red.

## 10. Fuentes upstream y documentación consultada

Consulta realizada el 2026-12-01. Antes de fijar cada versión en un lock, volver a verificar release, checksum, firma, licencia y distribución desde la fuente oficial.

### Microsoft / Windows
- [SFC: reparar archivos de sistema faltantes o dañados](https://support.microsoft.com/en-us/windows/experience/backup-recovery/use-the-system-file-checker-tool-to-repair-missing-or-corrupted-system-files)
- [DISM: reparar una imagen Windows, online/offline y usar Source / LimitAccess](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/repair-a-windows-image?view=windows-11)
- [CHKDSK: parámetros de comprobación y reparación](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/chkdsk)
- [Windows Recovery Environment](https://support.microsoft.com/en-us/windows/experience/backup-recovery/windows-recovery-environment)
- [PnPUtil: inventariar, exportar, instalar y quitar drivers](https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-command-syntax)
- [DISM Driver Servicing](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14?view=windows-11)
- [Powercfg: batteryreport y sleepstudy](https://learn.microsoft.com/en-us/windows-hardware/design/device-experiences/powercfg-command-line-options?view=windows-11)\n- [Microsoft Defender Offline Scan](https://learn.microsoft.com/en-us/windows/security/threat-protection/microsoft-defender-antivirus/microsoft-defender-offline)\n- [Windows ADK y WinPE Add-on](https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install/)\n- [WinDbg: analizar kernel dump](https://learn.microsoft.com/en-us/windows-hardware/drivers/debugger/analyzing-a-kernel-mode-dump-file-with-windbg)\n- [ClamAV: escaneo manual](https://docs.clamav.net/manual/Usage/Scanning.html) y [firmas CVD](https://docs.clamav.net/manual/Signatures.html)\n- [ESET SysRescue Live — fin de vida](https://support-eol.eset.com/es/sysrescue_live_eol.html)
- [Sysinternals Suite](https://learn.microsoft.com/en-us/sysinternals/downloads/sysinternals-suite)

### Diagnóstico y rescate
- [Memtest86+ README](https://www.memtest.org/readme) — [release v9.00](https://www.memtest.org/)
- [SystemRescue — herramientas incluidas](https://www.system-rescue.org/System-tools/)
- [GNU ddrescue manual](https://www.gnu.org/software/ddrescue/manual/ddrescue_manual.html)\n- [Restic — repositorio y licencia BSD-2-Clause](https://github.com/restic/restic)\n- [Kopia documentation](https://kopia.io/docs/)
- [TestDisk / PhotoRec documentation](https://www.cgsecurity.org/testdisk_doc/)
- [Ventoy](https://www.ventoy.net/)
- [Clonezilla Live downloads](https://www.clonezilla.org/downloads.php)
- [Rescuezilla releases](https://github.com/rescuezilla/rescuezilla/releases)
- [GParted](https://gparted.org/)\n- [USB Tree](https://usb-tree.github.io/)\n- [USB Device Tree Viewer](https://www.uwe-sieber.de/usbtreeview_e.html)\n- [Autopsy / The Sleuth Kit](https://sleuthkit.org/autopsy/features.php)

### Hardware, firmware y sensores
- [osquery documentation](https://osquery.readthedocs.io/en/stable/)
- [smartmontools smartctl JSON option](https://github.com/smartmontools/smartmontools/blob/main/src/smartctl.8.in)
- [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor)
- [LVFS offline firmware deployment](https://lvfs.readthedocs.io/en/latest/offline.html)
- [HP PC Hardware Diagnostics UEFI](https://support.hp.com/pr-es/document/ish_3042063-2941159-16)

### Apple / móvil
- [Apple Diagnostics para Mac](https://support.apple.com/es-la/102550)
- [Revive iPhone/iPad/Apple TV en Apple Configurator](https://support.apple.com/es-us/guide/apple-configurator-mac/cad367dc4593/mac)
- [Apple Service Utility](https://support.apple.com/en-la/104052)
- [Android SDK Platform-Tools release notes](https://developer.android.com/tools/releases/platform-tools)
- [scrcpy — repositorio oficial y licencia](https://github.com/Genymobile/scrcpy)
- [libimobiledevice utilities](https://docs.libimobiledevice.org/libimobiledevice/latest/)

## 11. Estado de verdad

Este relevamiento **no significa** que todos estos binarios estén incorporados. Al corte:
- Core Field ya tiene informe local del sistema y prueba TCP en main.
- La rama consolidada PR #133 añade proceso/servicios/DNS y el nuevo pc-check; la CI #1066 del head c89bf047b2a12238c6444c5238de8b3ff8694f93 pasó 7/7, pero el PR sigue draft y sujeto a gates de seguridad.
- osquery y smartmontools están en el lock como candidatos; no hay aún un Diagnostics Pack o Recovery Media importable/ejecutable.
- Memtest86+, ddrescue, SystemRescue, Rescuezilla, Clonezilla, Ventoy, TestDisk/PhotoRec, scrcpy y herramientas móviles están en investigación; no deben anunciarse como disponibles en SOPTRAZ hasta cerrar su integración verificable.

La meta es que un técnico pueda llevar un kit local, identificar la avería, preservar datos, comprobar hardware, reparar el sistema con control y emitir un informe reproducible. No se persigue instalar el mayor número de programas, sino cubrir los escenarios reales con el menor riesgo posible.
