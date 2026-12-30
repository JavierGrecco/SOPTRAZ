# Field Rescue Suite — matriz de herramientas upstream y flujos

**Estado:** decisión de producto y selección inicial de candidatos. Una referencia upstream no significa que el binario esté incluido, autenticado, licenciado para redistribución ni probado en SOPTRAZ.

## Objetivo de producto

Field Rescue debe ser una suite de rescate real, Windows-first, con rutas especializadas para Linux y macOS. El técnico puede arrancar el entorno, identificar el equipo y el medio, explorar/copiar archivos, preservar discos, recuperar datos, reparar inicio/sistema, administrar particiones y probar hardware desde una interfaz guiada. El mismo expediente de SOPTRAZ conserva evidencia, aprobaciones y verificación.

No vamos a construir desde cero un motor de carving, clonado, SMART, test de RAM o particionado si existe una herramienta madura que ya lo hace bien. SOPTRAZ debe ser dueño del flujo, la identidad del objetivo, el preflight, la autorización, la auditoría, los informes y la experiencia; el motor especializado puede seguir siendo upstream y reemplazable.

## Matriz funcional y decisión inicial

| Necesidad | Motor/proyecto candidato | Decisión para SOPTRAZ | Licencia/distribución |
|---|---|---|---|
| Arranque Windows y servicing offline | Microsoft WinRE/WinPE + ADK; BCDBoot, Bootrec, DISM, SFC | **Base Windows propia.** Orquestar APIs/herramientas Microsoft con acciones tipadas y objetivos revalidados; no sustituir la pila oficial | ADK instalado legalmente por el técnico/organización; revisar términos antes de redistribuir WIM/PE ya construido |
| Explorador/copia de archivos | Explorer++ (WinPE/Windows); Double Commander (Linux/Windows/macOS) | Evaluar Explorer++ como explorador WinPE y Double Commander como alternativa multiplataforma. SOPTRAZ mantiene un motor de copia propio con selección, staging, hash, reintentos y reporte; el explorador no sustituye la verificación | Explorer++ GPL-3.0; Double Commander GPL-2.0. Si se redistribuyen, incluir fuentes/licencias/avisos y auditar dependencias |
| Recuperación de particiones y archivos | TestDisk + PhotoRec | **Candidatos principales** para Linux Rescue y recuperación sobre imagen. TestDisk identifica/reconstruye particiones y boot sectors; PhotoRec recupera por firmas sin depender del filesystem | GPL-2.0-or-later según upstream; confirmar release exacta y avisos. No publicar como parte de Field Core antes de Tool Packs |
| Disco con sectores defectuosos | GNU ddrescue | **Motor preferido de adquisición** cuando el medio muestra errores de E/S. Crear primero imagen/mapfile en medio físicamente distinto; trabajar sobre la imagen con TestDisk/PhotoRec | GPL-3.0-or-later; sujeto a #136, #4, #5 y #121, con fuentes, avisos y SBOM |
| Particiones/filesystems | GParted + utilidades del sistema | Usar GParted desde SystemRescue para tareas gráficas avanzadas. WinPE conserva una ruta Windows separada. SOPTRAZ mantiene el planificador común y revalida geometría antes de delegar escritura | GParted GPL-2.0-or-later y dependencias propias; auditar la ISO completa del medio |
| Imagen/clonación | Clonezilla Live; Rescuezilla como GUI | **Rescuezilla como primera experiencia guiada** sobre Clonezilla; mantener Clonezilla Live como compatibilidad/alternativa avanzada. Nunca seleccionar origen/destino automáticamente | Clonezilla GPL-2.0; Rescuezilla GPL-3.0. Medios oficiales importados y verificados, no reempaquetados sin auditoría |
| Salud/temperatura SMART | smartmontools / smartctl | Integrar smartctl como Tool Pack read-only para ATA/SATA, SCSI/SAS y NVMe. No iniciar self-tests, cambios de firmware ni escribir en el disco por defecto | GPL-2.0; al redistribuir se debe incluir fuente correspondiente, avisos y SBOM por target |
| Diagnóstico RAM | Memtest86+ | Medio arrancable opcional en el catálogo de diagnósticos. Registrar arquitectura, versión, duración y el resultado que realmente informe; no inferir que toda la RAM está perfecta por una pasada parcial | GPL-2.0; revisar assets y checksum de cada release |
| Herramientas SMART/superficie adicionales | CrystalDiskInfo, HDDScan, Victoria | CrystalDiskInfo puede ser GUI opcional si se verifican términos/avisos por release. HDDScan y Victoria quedan como candidatos de laboratorio, no se redistribuyen ni ejecutan hasta aclarar licencia, procedencia y comportamiento de pruebas | No asumir que freeware equivale a permiso de redistribución; conservarlos fuera del bundle hasta aprobación |
| Recuperación de archivos borrados | Recuva | Opción externa para medios estables o imágenes; no es el primer paso ante disco físicamente inestable. Preferir PhotoRec sobre imagen en casos de daño de filesystem | No redistribuir sin permiso/licencia aplicable; opción manual/BYOL si corresponde |
| Medios de rescate integrados | Hiren's BootCD PE; Ventoy | Hiren's es referencia y medio externo opcional. Ventoy se evalúa como cargador multiboot, no como motor de reparación ni dependencia obligatoria del núcleo | No reempaquetar Hiren's ni asumir permiso global: su ISO combina herramientas con licencias distintas. Ventoy GPL-3.0+ con componentes de terceros |
| Suite Linux arrancable | SystemRescue | **Medio Linux recomendado** para ddrescue, TestDisk/PhotoRec, GParted y recuperación filesystem. SOPTRAZ añade workflow y expediente; no recrea una distribución Linux | Auditar manifiesto/licencias de la ISO y componentes antes de redistribuir; opción de importar el medio oficial |
| Utilidades comerciales | Macrium Reflect, AOMEI Partition Assistant/Backupper | Permitir integración manual/BYOL cuando el técnico/cliente tiene licencia, sin incluir ni reempaquetar ejecutables comerciales | No redistribuir ni activar licencias en nombre del usuario |

## Flujos técnicos de extremo a extremo

### 1. Rescatar archivos antes de formatear

1. Clasificar si el disco es estable. Si hay ruidos, desconexiones, errores de lectura o señales SMART graves, detener el browsing repetitivo y pasar a adquisición especializada.
2. Identificar instalación, volumen, cifrado y medio físico. Nunca depender de C: o PhysicalDriveN como identidad persistente.
3. Desbloquear BitLocker solo con una clave legítima proporcionada por el propietario/administrador. SOPTRAZ no captura, persiste ni envía esa clave a IA o logs.
4. Presentar un explorador visual para elegir archivos/carpetas, con tamaño estimado y límites, y seleccionar un destino en otro disco físico.
5. Copiar mediante el motor SOPTRAZ: lectura controlada, no seguir reparse points/symlinks no autorizados, no sobrescribir, preservar timestamps/atributos cuando la API lo soporte y declarar qué metadatos no se conservaron.
6. Calcular SHA-256 durante la copia y leer de nuevo el destino; registrar archivos fallidos/parciales, bytes, velocidad, hash y motivo de cada omisión.
7. Al reinstalar, ofrecer restauración separada a una carpeta de staging, con colisiones mostradas y opción por archivo. No mezclar restauración de datos con restauración de drivers/aplicaciones.

**Estado actual:** la captura selectiva implementada en la rama es una primera base; no equivale a explorador completo, copia recursiva sin límites ni restauración de perfiles/datos a la instalación nueva.

### 2. Reparar inicio y sistema

1. Detectar Windows/EFI/BCD/MBR de forma explícita y crear backup binario de BCD/metadata que se vaya a modificar.
2. Separar reparaciones de boot de servicing: BCDBoot/Bootrec actúan sobre la cadena de inicio; DISM/SFC sobre la imagen y sus archivos protegidos; System Restore es un flujo WinRE con alcance propio.
3. Inspeccionar build/edición/arquitectura, particiones, BitLocker, servicing pending, logs CBS/DISM/SetupAPI y drivers antes de proponer cambios.
4. Mostrar comandos/efectos exactos y objetivo físico/volumen/instalación; un cambio por paso, confirmación específica y autorización de riesgo cuando la precondición sea anulable.
5. Ejecutar, capturar salida/logs, reenumerar topología y verificar la condición que motivó la reparación. No declarar Windows reparado hasta que arranque y pase comprobaciones post-boot.

El Registro offline debe tener un visor read-only de inmediato. La edición debe llegar después: hive duplicada, hash, diff de claves allowlisted, backup restaurable, verificación y rollback. No habilitar editor arbitrario de SAM/SECURITY ni extracción de secretos.

### 3. Recuperar particiones o archivos borrados

1. Si el hardware/medio está fallando, adquirir imagen con ddrescue y mapfile validado a otro disco; la lectura directa repetida puede empeorar la oportunidad de rescate.
2. Analizar la imagen con TestDisk para particiones/boot sectors y PhotoRec para carving. Mantener separados encontrado, recuperado y verificado.
3. Guardar resultados en otro soporte, nunca en el origen. Para archivos borrados en volumen estable, evaluar Recuva desde su fuente oficial; no usarlo primero en disco con fallos físicos.
4. Antes de reparar la tabla original, mostrar layout actual/propuesto, dependencias de arranque y backup de sectores; pedir autorización independiente.

### 4. Diagnóstico hardware

- smartctl produce informe SMART/health; no reemplaza diagnóstico físico ni garantiza que un disco vaya a fallar o no.
- Memtest86+ se arranca fuera del SO y detecta errores de RAM; un resultado sin errores solo cubre la prueba/configuración ejecutada.
- CrystalDiskInfo es alternativa visual para Windows; HDDScan/Victoria requieren estudio particular de licencias y pruebas. Por defecto se prohíben surface write tests, erase, remap y self-tests prolongados sin acción específica y aprobación.
- Añadir catálogo OEM por fabricante/modelo con origen oficial, hash/firma y compatibilidad; no automatizar BIOS/firmware.

### 5. Clonar e intervenir particiones

- Rescuezilla/Clonezilla para imagen y clonación; fuente/destino deben seleccionarse por huella verificada y capacidad. No asumir que todos los layouts son transferibles.
- GParted/SystemRescue para particionado Linux y Windows PE con herramientas oficiales para tareas propias de Windows.
- Preflight: backup, geometría, sector lógico/físico, GPT/MBR, ESP, BitLocker, filesystem, espacio, dependencia multi-OS, energía/UPS y medio destino independiente.
- Crear/borrar/formatear/redimensionar requiere preview, confirmación destructiva que repite disco y partición, autorización técnica y verificación después. No ejecutar sobre volúmenes montados/activos sin flujo offline probado.

### 6. Recuperación de acceso a cuentas locales

- Guiar primero los mecanismos oficiales y autorizados para cuentas locales: preguntas de seguridad, disco de restablecimiento o intervención de otra cuenta administradora autorizada.
- No implementar un bypass genérico de autenticación ni modificar hives sensibles para eludir controles. Si el propietario no puede acreditar autorización o no hay un método soportado, orientar a recuperación oficial o reinstalación preservando los datos accesibles.
- Un restablecimiento de contraseña no descifra BitLocker/FileVault ni garantiza acceso a EFS o secretos protegidos por DPAPI. SOPTRAZ debe mostrar esta advertencia antes de cualquier cambio de credenciales.

## UX de técnico: dos niveles, el mismo motor

**Modo guiado:** síntoma → equipo → objetivo/partición → protección/cifrado → preservar datos → diagnóstico → opciones → impacto/riesgo → aprobación → ejecución → verificación. Cada pantalla explica qué detectó, qué hará y qué no puede garantizar.

**Modo técnico avanzado:** mantiene visibles IDs de disco/partición, extents, GUID, firmas, sector/LBA, logs, herramientas upstream/versiones, argumentos tipados, stdout/stderr saneados, límites y exportación de evidencias. El técnico puede aceptar riesgos anulables con motivo y confirmación específica; no puede transformar una identidad ambigua o un hash incorrecto en garantía.

El Desktop Wails/React y la interfaz dentro de WinPE son hosts distintos. No se supondrá que WebView2 está disponible en WinPE. El primer shell WinPE puede ser UI Win32/Go ligera con flujo guiado y panel avanzado; Explorer++ es candidato para vista de archivos y SOPTRAZ mantiene el control de copia/verificación.

## Gates que siguen vigentes

- **M1.4 / Issue #5:** metadata/targets TUF autenticados, raíz confiable y no rollback.
- **M1.5 / Issue #4:** ejecución tipada y confinada de binarios externos; sin shell libre.
- **Offline Tool Packs / Issue #121:** importación y uso real después de reiniciar sin Internet, con política anti-rollback.
- **Inventario físico / Issue #136:** identificación origen/destino, topología y pruebas reales antes de ddrescue/imaging.
- **Issue #148:** aceptación funcional y de laboratorio de Field Rescue.
- **Issue #147:** expediente portable para unir captura, aprobación, acción, evidencia y verificación.

El técnico puede seguir con herramienta manual externa bajo su responsabilidad y registrarla como intervención externa. SOPTRAZ no afirmará que ejecutó o verificó esa acción si no lo hizo.

## Orden de entrega y aceptación

| Etapa | Resultado verificable |
|---|---|
| RS0 | Catálogo oficial por proyecto/version/arquitectura/licencia/procedencia y decisión de importación o uso externo |
| RS1 | WinPE x64 arranca en VM y dos equipos representativos; CLI y consola guiada funcionan offline |
| RS2 | Explorador y copia de archivos seleccionados a otro disco, hash/read-back, cancelación y reintento; destino nunca sobre origen |
| RS3 | Diagnóstico offline de instalación, Registro allowlisted, EVTX/logs, EFI/BCD/MBR y drivers |
| RS4 | Reparaciones Windows puntuales con backup, autorización, auditoría y comprobación post-boot |
| RS5 | SystemRescue con ddrescue/TestDisk/PhotoRec/GParted, pruebas en medios de laboratorio sanos y dañados |
| RS6 | Clonezilla/Rescuezilla para imaging y restauración bare-metal, con origen/destino identificados |
| RS7 | SMART/smartctl, Memtest86+ y diagnósticos OEM registrados por equipo |
| RS8 | Recuperación de cuentas por vías oficiales en laboratorio, preservando límites de EFS/DPAPI |
| RS9 | Experiencia guiada/avanzada completa, expediente portable y ensayos con técnicos junior/avanzados |

No se marca una etapa finalizada por tener un botón, manifiesto, fixture o CI sintética. Se necesita operación real en VM/hardware, registro de límites y prueba de verificación.

## Fuentes oficiales y upstream para revisar por release

- Hiren's BootCD PE: https://www.hirensbootcd.org/download/ · https://www.hirensbootcd.org/changelog/
- Microsoft WinPE/ADK: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro · https://learn.microsoft.com/en-us/windows-hardware/get-started/adk-install
- TestDisk/PhotoRec: https://www.cgsecurity.org/wiki/TestDisk · https://www.cgsecurity.org/wiki/PhotoRec
- GNU ddrescue: https://www.gnu.org/software/ddrescue/
- SystemRescue/GParted: https://www.system-rescue.org/ · https://gparted.org/
- Rescuezilla: https://rescuezilla.com/ · https://rescuezilla.com/features
- Clonezilla: https://clonezilla.org/
- smartmontools: https://www.smartmontools.org/
- Memtest86+: https://memtest.org/
- CrystalDiskInfo: https://crystalmark.info/en/software/crystaldiskinfo/
- HDDScan: https://hddscan.com/
- Explorer++: https://explorerplusplus.com/ · https://github.com/derceg/explorerplusplus
- Double Commander: https://doublecmd.sourceforge.io/
- Ventoy: https://www.ventoy.net/
- Macrium/AOMEI: revisar licencia y release oficial de cada proveedor; no redistribuir desde SOPTRAZ sin permiso.

