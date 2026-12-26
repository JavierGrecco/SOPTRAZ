# Field Rescue — expediente de diagnóstico JSON

**Estado:** implementación inicial de expediente unificado en CLI y Toolbox Desktop, en la rama `feat/macos-nvme-controller-identify`. Aún no está integrada en `main`.

## CLI (primera entrega)

La CLI incorpora `soptraz field-rescue-case --select sha256:<huella> [--json]` para Windows/WinPE. La selección usa la identidad física pseudonimizada, no `PhysicalDriveN`, y rechaza inventarios incompletos o identidades ambiguas antes de abrir la tabla del disco.

La captura reúne el inventario del objetivo, firmware UEFI, referencias UEFI con coincidencia global única, inspecciones EFI/BCD exactas y descubrimiento Windows offline vinculado solo cuando todos los extents del volumen están resueltos. Para las instalaciones que vuelven a seleccionarse y cuyo volumen completo pertenece a un único extent exacto del disco objetivo, obtiene nueve campos allowlisted de SOFTWARE/SYSTEM. En volúmenes NTFS del mismo tipo, recorre MFT y `$I30` con topes de 300 entradas cada uno, y USN/`$LogFile` con topes de 8 MiB y 1.000 registros por diario. Los volúmenes que abarcan varios extents se conservan como topología, pero no se analizan como particiones NTFS independientes. EVTX queda fuera por defecto porque su staging crea una copia temporal y requiere escrituras explícitas en el entorno de rescate.

A diferencia del constructor Desktop que ensambla una sesión ya recolectada, este comando hace la recolección física durante su ejecución. El expediente lo declara con `case_collection_performed_disk_io=true`, se limita a 64 MiB y no exporta silenciosamente un JSON truncado. No afirma exclusividad ni protección física read-only y no autoriza reparaciones ni cambios de particiones.

## Objetivo

Exportar una única captura de caso para que el técnico pueda revisar y compartir, como JSON versionado, el inventario del disco seleccionado y las evidencias ya reunidas por Field Rescue: mapa de particiones, referencias de arranque UEFI, inspecciones FAT/EFI, correlación BCD, inspección NTFS, MFT/$I30, USN, `$LogFile`, descubrimiento Windows offline, metadatos de Registro allowlisted, prueba EVTX y orientación Rescue Readiness.

El constructor solo ensambla objetos ya recolectados en la sesión. No vuelve a abrir discos, no ejecuta herramientas, no consulta el firmware ni modifica datos durante la exportación.

## Reglas de correlación

Una sección se vincula al disco seleccionado únicamente cuando puede comprobarse todo lo siguiente:

- huella estable en formato SHA-256 pseudónimo y coincidencia exacta con `disk_fingerprint`;
- inventario `ok`, identidad y bus físico verificados, handle de consulta read-only y tabla de particiones válida;
- esquema idéntico, partición única por número y coincidencia exacta de LBA inicial y final;
- contrato de la fuente sin mutaciones, sin afirmación de exclusividad y con sus controles de solo lectura satisfechos.

El mapa UEFI y el mapa BCD conservan solo las referencias cuya coincidencia física corresponde al disco seleccionado. La inspección EFI se incorpora por su identidad exacta de disco y partición. NTFS/USN/`$LogFile` solo se agrupan cuando la selección física actual vuelve a pasar el guard de huella, esquema, número y rango LBA.

No se usa `PhysicalDrive0`, `/dev/sda`, letras, etiquetas, nombres de volumen, rutas ni orden de enumeración como identidad.

## Fuentes que todavía pueden quedar sin correlación

Windows offline ahora consulta `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS` por Volume GUID y revalida las tablas físicas de los discos implicados. Un vínculo solo queda `correlated` cuando todos los extents coinciden exactamente con una partición completa: huella SHA-256 estable, esquema, número y límites LBA, más equivalencia byte/LBA con el sector lógico registrado. Se admiten volúmenes compuestos por varios discos y se conservan todos sus miembros. Si un extent no puede resolverse, hay inventario incompleto, solapamientos, identidad ambigua o la extensión no coincide exactamente con una partición completa, el caso queda `captured_unlinked`/`partial`; nunca se usa una letra o ruta como sustituto. La selección, el Registro y EVTX solo se adjuntan cuando la selección revalidada corresponde a un candidato con relación física verificada.

Las entradas UEFI que no tienen una coincidencia exacta con el disco elegido no se copian como si pertenecieran a él. Los informes EFI/BCD de otro disco, de una partición ambigua o de una muestra obsoleta se excluyen del conjunto correlacionado y quedan contabilizados como no coincidentes. Windows offline exige además equivalencia de bytes y LBA para todos los extents; un volumen distribuido conserva la lista íntegra de discos que lo respaldan.

## Estados y seguridad

- `not_collected` significa que la fuente no se capturó; no significa que el evento, volumen o sistema no exista.
- `not_correlated` indica que hay una captura, pero no satisface la identidad exacta requerida para unirla con el objetivo.
- `captured_unlinked` conserva información útil cuyo vínculo físico no está probado.
- `coverage_status` permanece `partial`: reunir las fuentes disponibles no demuestra que la cobertura sea completa.

El expediente declara expresamente `physical_read_only_proven=false` y `exclusive_access_proven=false`. Un handle abierto con permisos de lectura no demuestra que ningún otro proceso pueda escribir al disco. El archivo no autoriza reparación de arranque, montaje, descifrado, formateo, particionado, borrado, copia automática ni ejecución de cargadores.

La huella pseudónima es correlacionable entre capturas y debe tratarse como dato técnico sensible. El técnico debe guardar el JSON en un destino controlado y separado del disco averiado.

## Validación

La suite `npm test` comprueba que:

1. las evidencias UEFI/EFI/BCD y NTFS se adjuntan solo ante coincidencias exactas;
2. los LBA discordantes, las particiones duplicadas y las identidades de otro disco no se correlacionan;
3. Windows offline solo se vincula al disco objetivo con cobertura completa de extents exactos, incluidos volúmenes multi-disco; los demás quedan separados;
4. las capturas ausentes aparecen como `not_collected`;
5. el expediente nunca afirma protección física read-only ni exclusividad.

La exportación está limitada a 64 MiB para evitar bloquear la interfaz con un JSON excesivo. Las pruebas de contrato no sustituyen ensayos con discos físicos reales ni validación en WinPE.
