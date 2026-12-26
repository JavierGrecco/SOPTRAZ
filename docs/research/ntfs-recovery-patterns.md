# Investigación: patrones maduros para inventario y recuperación NTFS

**Fecha de revisión:** 2026-12-19  
**Estado:** investigación aplicada al módulo `internal/modules/ntfsread`; no habilita recuperación automática de archivos ni escrituras.

## Conclusión ejecutiva

SOPTRAZ no debe tratar una única pasada de la MFT como inventario forense completo ni como recuperación de borrados. El patrón de referencia de The Sleuth Kit (TSK) combina dos fuentes que conservan evidencias diferentes:

1. El índice de directorio NTFS `$I30` (`$INDEX_ROOT`, `$INDEX_ALLOCATION` y `$BITMAP`) para obtener nombres activos y entradas residuales todavía legibles.
2. Un barrido de registros MFT para localizar registros inactivos que aún conservan `$FILE_NAME` y una referencia al directorio padre.

Después contrasta nombre y metadato, y suprime duplicados equivalentes. Esto es necesario porque el árbol B de directorio se reorganiza al borrar/mover elementos: un nombre residual no demuestra por sí solo que el archivo se haya borrado, y un archivo borrado puede desaparecer del árbol aunque la MFT conserve metadatos. TSK describe explícitamente ambos caminos y las ambigüedades de la reorganización del árbol.

La entrega actual de SOPTRAZ implementa el barrido MFT y la copia acotada de streams identificados por registro+secuencia. Aún **no** ejecuta una pasada de todos los índices `$I30`; por tanto, su informe de eliminados es de metadatos MFT residuales, no una recuperación completa de nombres borrados.

## Proyectos contrastados

### The Sleuth Kit (TSK) / Autopsy

TSK es la referencia principal para el comportamiento forense que queremos reproducir. Su herramienta `fls` enumera nombres del árbol del directorio y también entradas borradas. Para NTFS, TSK combina el recorrido del árbol con el barrido de MFT de entradas no asignadas que apuntan al directorio. Además, diferencia el tipo guardado en el nombre del tipo que presenta el metadato y suprime una copia de nombre no asignada cuando existe una entrada asignada equivalente.

Lo que debemos adoptar:
- Separar la evidencia del nombre (`$FILE_NAME` en el índice) de la evidencia del registro MFT al que apunta.
- Identificar cada referencia con número **y secuencia** MFT. El número solo puede reutilizarse.
- Deduplicar por referencia y nombre normalizado, sin ocultar conflictos o registros reutilizados.
- Conservar el origen de la evidencia: índice activo, índice residual/no asignado, MFT asignada, MFT inactiva o referencia reusada.
- No prometer contenido recuperable por el mero hecho de encontrar el nombre. Los data runs pueden haberse reutilizado o sobrescrito.

Referencias:
- [TSK — NTFS File Recovery](https://github.com/sleuthkit/sleuthkit/wiki/NTFS_File_Recovery)
- [TSK — fls](https://wiki.sleuthkit.org/fls/)
- [TSK — NTFS structures](https://wiki.sleuthkit.org/NTFS/)
- [TSK — descripción y formatos de entrada/sistemas soportados](https://www.sleuthkit.org/sleuthkit/desc.php)

### libntfs v0.3.6 (Go)

Es la dependencia fijada que usa SOPTRAZ. Proporciona apertura `OpenReadOnly`, recorrido MFT, atributos y ADS, además de APIs de directorio (`ReadDir`, `WalkIndex`). La implementación de `ReadDir` interpreta `$INDEX_ROOT` y `$INDEX_ALLOCATION`, usa `$BITMAP:$I30` y puede devolver nombres recuperados de espacio residual. Cuando parte del índice no se puede leer, devuelve resultados parciales y un error que cuenta lo omitido. Su modo estricto verifica relaciones entre el índice y los registros.

Dos detalles del contrato upstream son especialmente importantes:
- `WalkFiles` hace dos pasadas MFT y entrega la secuencia del padre (`parentSeq)); el consumidor debe compararla con la secuencia actual del registro padre. La ruta reconstruida sin esa comparación puede apuntar a un directorio cuyo registro fue reutilizado.
- `MFTEntryCount()` deriva la capacidad direccionable a partir de los data runs asignados, limitada por el tamaño del volumen. Eso no es necesariamente el tamaño lógico exacto del stream `$MFT::$DATA`. SOPTRAZ ahora obtiene `RealSize` del atributo no residente del registro 0 y lo divide por el tamaño asignado del registro MFT; conserva por separado la capacidad direccionable y nunca lee más allá de ella.

Lo que debemos adoptar:
- Usar `ReadDir`/índices como segunda fuente de evidencia, manteniendo errores parciales por directorio.
- Activar o invocar el fallback MFT de forma consciente; puede suponer otro recorrido de la tabla y afectar el tiempo/memoria.
- Mantener el modo tolerante para recolectar evidencia parcial, pero no convertir una lectura parcial en estado completo.
- Añadir pruebas de `$I30`, bitmap, INDX/FIXUP, hard links, duplicados y secuencias reutilizadas.

Referencias:
- [libntfs v0.3.6](https://github.com/aoiflux/libntfs/tree/v0.3.6)
- [API de libntfs v0.3.6](https://pkg.go.dev/github.com/aoiflux/libntfs@v0.3.6)

### libfsntfs (libyal)

Proyecto alternativo de lectura NTFS y utilidad de comparación. Su documentación upstream lo marca como experimental; declara soporte read-only para NTFS 3.0/3.1, LZNT1 y WOF, y no soporta EFS. Tiene una base C y licencia LGPL-3.0-or-later. No conviene incorporarlo como dependencia de producción de SOPTRAZ sin evaluar coste de compilación/FFI, portabilidad WinPE x64/ARM64, licencia y distribución. Sí puede ser útil como segundo parser de laboratorio para comparar muestras.

Referencia: [libyal/libfsntfs](https://github.com/libyal/libfsntfs).

### Catálogo de capacidades upstream para SOPTRAZ

La integración debe usar el máximo de APIs útiles de la versión fijada sin delegar seguridad ni adquisición del dispositivo al parser.

| API / estructura de libntfs v0.3.6 | Aprovechamiento previsto | Estado |
|---|---|---|
| MFT, `GetMFTEntry`, `EachMFTEntry`, nombres, secuencias y timestamps | Inventario y join estable de registros por número+secuencia. | En uso parcial por el scanner propio. |
| `WalkIndex` y `ReadDir` | Árbol activo `$I30` y nombres residuales de slack/bloques no enlazados. `ReadDir` requiere presupuesto antes de invocarse. | Implementado en rama con límite residual. |
| `Streams`, `OpenStream`, `ReadSupport` | ADS, streams predeterminados, EFS, LZNT1, sparse y WOF. | ADS y soporte de lectura en uso; extracción de casos especiales aún limitada. |
| `Fragments`, `IsFragmented`, `AttributeFragments` | Estimar fragmentación por stream y contar segmentos asignados, sparse y residentes para decidir preservación. SOPTRAZ no expone offsets físicos. | Integrado en el scanner de streams. En streams comprimidos los fragments representan unidades físicas, no posiciones del contenido descomprimido. |
| `ReparsePoint`, `IsReparsePoint` | Clasificar junctions, symlinks, mount points, WOF y tags WSL. No exportar target ni seguir enlaces. | Integrado: tag, valor, ownership Microsoft, relative y disponibilidad de destino; no se exporta la ruta. |
| `$UsnJrnl:$J`, `OpenUSNJournal`, `ParseUSNRecord`, `EachUSNRecordContext` | Cronología de renombres, creaciones, cambios, borrados y secuencias. | Próxima integración con presupuesto de bytes/ventana; no recorrer un journal de gigabytes sin límites. |
| `$LogFile`, `LogRestartArea`, `EachLogRecordContext`, agrupación de transacciones | Contexto diagnóstico de operaciones recientes y salud transaccional. | Próxima integración solo lectura; jamás replay redo/undo. |
| `ParseSecurityDescriptor`, ACL/SID, EA y Linux attributes | Inventario de permisos NTFS y metadatos WSL/POSIX allowlisted. | En evaluación, sujeto a minimización de datos y pruebas. |
| `Volume.ReportContext` | API cómoda de reporte completo, pero produce un slice de archivos y no devuelve reporte parcial si se cancela. | No es el camino productivo para volúmenes grandes; SOPTRAZ conserva callbacks y salida incremental. |

## Matriz de disponibilidad por sistema operativo

| Plataforma | Parser/CLI sobre imagen o rango | Selector físico con identidad y revalidación | Entorno de trabajo |
|---|---|---|---|
| Windows / WinPE | Núcleo Go compartido; imágenes y rangos acotados. | Proveedor físico inicial Windows/WinPE con fingerprint, firma/rango de partición y revalidación del mismo handle. | Objetivo principal de Field Rescue. |
| Linux | Mismo parser Go y CLI común con rutas `/dev/...` accesibles en lectura o imágenes. | Falta proveedor físico estable; siguiente adaptador debe basarse en sysfs, major/minor, geometría y revalidación. | Complemento de diagnóstico/rescate, no prioridad por delante de Windows. |
| macOS | Mismo parser Go y CLI común con `/dev/rdisk...` accesible en lectura o imágenes. | Falta proveedor físico estable; siguiente adaptador debe aprovechar IOKit y validar identidad/partición sobre el mismo handle. | Ruta Apple Recovery/host, respetando diferencias de APFS y hardware Apple. |

La portabilidad del parser no significa que los adaptadores físicos estén completos en los tres sistemas. Hasta que se implementen y prueben los proveedores Linux/macOS, esos sistemas deben usar imágenes/rangos explícitos y el informe debe declarar que la identidad física no fue probada. La misma API de inspección debe llegar a Desktop mediante un binding común, sin duplicar parsers por plataforma.

## Herramientas completas externas: integración con límites

- **The Sleuth Kit (TSK):** referencia independiente para comparar MFT, directorios, timelines y ADS; su matriz multi-OS lo hace útil como oráculo de laboratorio. No incorporar el bundle sin revisar licencias por componente.
- **TestDisk:** candidato a Tool Pack de recuperación guiada de particiones y copia de archivos. El medio origen debe permanecer sin escritura y las acciones deben requerir plan y aprobación explícita.
- **PhotoRec:** candidato de último recurso para carving por firma. No conserva los nombres ni la estructura original de carpetas; sus hallazgos deben etiquetarse como carving, no como restauración estructural.
- **ntfs-3g / ntfsundelete:** oráculo de laboratorio para comparar candidatos MFT y copias; revisar GPL y no exponer utilidades de escritura en el camino normal.
- **libfsntfs:** parser alternativo de laboratorio para contraste, no dependencia de producción mientras sus límites de madurez, licencia, C/FFI y matriz de compilación no estén resueltos.

Para TSK, TestDisk y PhotoRec el empaquetado debe ser específico por SO/arquitectura, con versión fijada, hash, firma cuando exista, aviso de licencia y prueba de ejecución. La llamada pasa por un adaptador allowlisted sobre una imagen/rango delimitado; nunca se delega la elección de disco, permiso de escritura o aprobación del técnico.

## Errores y debilidades detectados en SOPTRAZ

| Hallazgo | Causa | Corrección aplicada / pendiente |
|---|---|---|
| Secuencia del padre mal interpretada | El parser de `libntfs` ya separa `ParentDirectory` y `ParentSeqNum`; SOPTRAZ trataba `ParentDirectory` como referencia empaquetada 48:16 y extraía bits que no correspondían | Corregido: el registro padre se toma de `ParentDirectory` y la secuencia de `ParentSeqNum` |
| Ruta podía seguir un MFT padre reutilizado | Se consultaba el número de registro, pero no se validaba secuencia, estado activo y que sea directorio | Corregido: cualquier discrepancia produce `/$ORPHAN/<record>` y un hallazgo explícito |
| Hallazgo de ruta perdido | El resolver devolvía una advertencia que el constructor de Entry descartaba | Corregido: la advertencia ahora llega a `Entry.Warnings` |
| Límite de análisis no acotaba el trabajo real | El contador avanzaba solo en callback; las entradas no parseables podían quedar fuera del límite | Corregido: límite aplicado a índices MFT examinados, incluidos los que el parser no interpreta |
| Slots libres se confundían con archivos borrados | Todo registro MFT inactivo se contaba como borrado | Corregido: se contabilizan slots inactivos por separado; solo aquellos que conservan `$FILE_NAME` o `$DATA` son candidatos de metadatos borrados |
| Capacidad MFT se confundía con tamaño lógico | `MFTEntryCount()` informa capacidad direccionable desde los runs; puede incluir reserva no perteneciente al tamaño lógico | Corregido: total lógico desde `$MFT::$DATA.RealSize`; capacidad direccionable queda como métrica separada |
| Selección física inválida llegaba al proveedor nativo | El parser de argumentos verificaba la huella, pero no rechazaba de entrada firma/esquema/rango inválidos | Corregido: validación completa antes de abrir el disco; error de argumentos `2` |
| Copia de stream vacío rechazada | El contrato exigía bytes copiados > 0 | Corregido: SHA-256 válido del stream vacío es aceptado |
| Módulo Desktop no reproducible | `desktop/go.mod` requería el módulo raíz y faltaban los checksums correspondientes en `desktop/go.sum` | Corregido: checksum y dependencia indirecta incluidos |
| Formato Go fallaba en macOS | Desalineación en estructuras y líneas vacías adicionales | Corrección aplicada; pendiente confirmar en la ejecución CI posterior a estos últimos commits |

## Estado técnico y siguientes etapas

### Implementado en esta rama

- Lectura NTFS read-only desde un `ReaderAt` acotado a una partición.
- Recorrido MFT cancelable con límite aplicado a índices crudos.
- Contadores separados: tamaño lógico anunciado, capacidad direccionable, índices visitados, interpretados, no interpretables y no revisados.
- Rutas reconstruidas con verificación de secuencia MFT del padre.
- Metadatos de archivos activos, ADS y candidatos de metadatos borrados.
- Exportación por bloques de un stream concreto, identidad MFT número+secuencia, límite de tamaño y SHA-256.
- Proveedor físico inicial Windows/WinPE que revalida identidad y partición; la compartición del handle no demuestra exclusividad.

### Estado actualizado y siguientes etapas

1. **Implementado en esta rama:** recorrido activo de árboles `$I30` mediante `WalkIndex`, bloque por bloque, con evidencia separada de MFT.
2. **Implementado en esta rama:** lectura residual por `ReadDir` de `$INDEX_ROOT` slack y bloques de asignación no enlazados, con presupuesto de 16 MiB por directorio (32 MiB máximo). La lectura grande se omite y deja el reporte parcial.
3. **CLI común en integración:** `ntfs-scan --include-indexes` ejecuta la segunda pasada sobre imagen/rango, con salida NDJSON diferenciada y contadores independientes.
4. **Implementado en rama:** integrar los índices activos/residuales en `ntfs-scan-partition` de Windows/WinPE, reutilizando el mismo handle físico y revalidando identidad/tabla al finalizar. **Pendiente:** exponer el explorador/index scan y copia física desde Desktop; implementar proveedores físicos con identidad/revalidación para Linux (sysfs) y macOS (IOKit).
5. Ampliar corpus de pruebas: INDX fragmentados, bitmap faltante/dañado, directorios mayores al presupuesto, duplicados, hard links, namespaces, secuencias reutilizadas y slack corrupto.
6. Crear oráculos independientes con TSK/TestDisk sobre imágenes de laboratorio autorizadas.
7. Añadir USN Journal (ventana de bytes acotada), fragmentación, reparse points, WOF y ACL/SID. Analizar `$LogFile` sin aplicar operaciones redo/undo.
8. Solo después implementar recuperación de contenido borrado: `$Bitmap`, runlists, compresión/sparse, EFS y consistencia temporal. El hallazgo de un nombre nunca será una promesa de contenido recuperable.

**No habilitado:** escritura/reparación NTFS, recuperación automática de contenido borrado, replay de `$LogFile`, desbloqueo BitLocker/EFS, modificación de particiones o reparación de arranque.


## Revisión de uso real de libntfs — 2026-12-21

- **Conectado al informe (schema 1.2.0):** `Volume.Capabilities()` y `HasChangeJournal()`; se separa capacidad NTFS (`$LogFile`) de estado real del Change Journal (`$UsnJrnl`).
- **Conectado de forma optativa:** `File.LinuxAttributes()`; metadata WSL1/WSL2 normalizada en ambos recorridos NTFS mediante `--include-linux-metadata`.
- **Conectado de forma optativa:** `libntfs.Options.Strict`; `--strict` conserva `ReadOnly: true` incluso cuando el origen implementa `WriterAt`.
- **Aún no habilitado:** ACL/SID globales y `$Secure:$SDS`; falta una consulta con presupuesto de memoria y salida redactada.
- **Aún no habilitado:** `LXXATTR` y EAs arbitrarios; el layout LXXATTR es empírico/no documentado por Microsoft y los valores pueden ser sensibles.
- **Aún no habilitado:** view indexes `$R/$SII/$SDH/$O/$Q`; requieren límites por tiempo/entradas y corpus de validación.
- **Aún no habilitado:** APIs de escritura/replay y recuperación de contenido eliminado; permanecen detrás del supervisor, backup, rollback y revisión de seguridad.


## Avance: índices físicos NTFS (2026-12-21)

`InspectPhysicalPartitionNTFS` admite una segunda salida tipada para evidencia de directorio. Con `IncludeIndexes` recorre `$I30` activo y evidencia residual con `IndexScanOptions`, presupuesto máximo de 32 MiB por directorio y 2.000.000 de evidencias. La salida permanece separada de las entradas MFT y el estado global degrada a `partial` si la segunda pasada no alcanza cobertura completa. El CLI físico expone `--include-indexes`, `--active-indexes-only`, `--max-index-entries` y `--max-residual-index-bytes`.


## Integración Desktop de rescate NTFS (2026-12-21)

- Conectado: la Toolbox invoca la misma inspección física NTFS y $I30 de la CLI a través de un binding dedicado.
- Selección: el backend reenumera la huella estable, revalida tabla, esquema y rango LBA, deriva internamente la firma de partición y después invoca el proveedor que vuelve a verificar el disco sobre el handle usado durante el recorrido.
- Límites: respuesta Desktop limitada a 200 entradas MFT y 200 evidencias $I30; 50.000 registros MFT y 25.000 referencias de índice como presupuesto de trabajo por análisis. Los contadores completos y los estados partial/unsupported permanecen en el informe.
- Pruebas añadidas: el binding verifica que una partición se deriva desde el inventario actual y que una referencia desconocida no llega al proveedor NTFS. La nueva cabeza aún no tiene una ejecución CI confirmada.
- Pendiente: explorar carpetas y seleccionar/exportar archivos desde Desktop; el backend de copia por MFT/stream existe en CLI, pero aún no está enlazado a la UI.


## Exportación verificada NTFS desde Desktop — 2026-12-21

- Toolbox añade exportación del stream predeterminado de archivos activos seleccionados por identidad MFT; entradas eliminadas siguen siendo metadatos y no muestran acción de recuperación.
- La ruta de destino la elige el diálogo nativo de Wails.
- Antes de crear el archivo, Windows compara el origen con los medios físicos reales del volumen destino a partir de volume GUIDs y disk extents. El destino debe ser local, escribible y físicamente distinto; no se acepta una topología incompleta.
- Límite inicial: 1 GiB; archivo creado sin sobrescritura; copia física SHA-256; relectura posterior y comparación de tamaño/digest; borrado de parciales ante error.
- No equivale a un snapshot atómico: el handle compartido del origen no acredita exclusividad ni impide escrituras externas.
