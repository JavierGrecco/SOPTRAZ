# Inspección NTFS offline — SOPTRAZ Field Rescue

**Estado:** primera implementación read-only en la rama de Field Rescue; experimental, no integrada en `main`, no habilitada para intervención sobre discos de clientes. La versión fijada es `github.com/aoiflux/libntfs v0.3.6` (MIT), con checksum de Go Module registrado en los módulos raíz y Desktop. El informe NTFS evoluciona al contrato `1.2.0` para exponer cobertura MFT sin confundir slots libres con archivos. El total lógico se toma de `$MFT::$DATA.RealSize`; la capacidad direccionable derivada de los data runs queda en una métrica independiente.

## Qué aporta

El paquete `internal/modules/ntfsread` abre un rango de partición delimitado a través de `libntfs.OpenReadOnly`. La API que recibe el origen expone solo `io.ReaderAt`; el parser no recibe `io.WriterAt`. El lector usa `io.NewSectionReader` para impedir que lecturas NTFS salgan del rango indicado.

Los comandos disponibles en esta rama son:

- `ntfs-scan`: análisis de una imagen o rango de bytes que el operador selecciona explícitamente. Es útil para laboratorio y para imágenes de preservación.
- `ntfs-scan-partition`: proveedor físico Windows/WinPE. Selecciona mediante huella SHA-256 del disco + esquema/número de partición + firma SHA-256 + LBA inicial/final. Reenumera y vuelve a consultar identidad, geometría y tabla sobre el mismo handle después del recorrido. No acepta `PhysicalDriveN` como identidad y no asume letras de volumen.
- `ntfs-copy`: copia un stream desde una imagen o rango de bytes explícito, por bloques y con SHA-256.
- `ntfs-copy-partition`: exporta un stream desde una partición física Windows/WinPE revalidada. Usa huella del disco + esquema/número + firma/rango LBA; requiere la identidad MFT número+secuencia, un límite de bytes y un destino nuevo. No sobrescribe el destino y elimina el parcial si la copia o revalidación falla.

El comando inicial es:

```text
soptraz ntfs-scan --source <imagen-o-dispositivo> --size BYTES [--offset BYTES] [--max-entries N] [--include-deleted] [--no-streams] [--ndjson]
soptraz ntfs-copy --source <imagen-o-dispositivo> --size BYTES --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--offset BYTES] [--stream NOMBRE]
soptraz ntfs-usn-scan --source <imagen-o-dispositivo> --size BYTES [--offset BYTES] [--since RFC3339] [--max-bytes N] [--max-records N] [--ndjson]
soptraz ntfs-log-scan --source <imagen-o-dispositivo> --size BYTES [--offset BYTES] [--max-bytes N] [--max-records N] [--ndjson]
soptraz ntfs-scan-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> [--max-entries N] [--include-deleted] [--no-streams] [--include-linux-metadata] [--strict] [--include-indexes [--active-indexes-only]] [--max-index-entries N] [--max-residual-index-bytes BYTES] [--ndjson]
soptraz ntfs-copy-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--stream NOMBRE]
```

- `ntfs-scan` enumera el volumen y produce el resumen de cobertura.
- `ntfs-log-scan` valida RSTR, geometría de páginas y cliente NTFS antes de leer `$LogFile` con presupuesto por tamaño y registros; agrupa transacciones, resuelve la tabla de atributos cuando está disponible y correlaciona identidad MFT número+secuencia. Omite los payloads redo/undo y no reproduce operaciones. Los LSN no son timestamps; el log es circular y puede haber sobrescrito registros antiguos.
- `ntfs-usn-scan` lee `$UsnJrnl:$J` en bloques, con límites por bytes/registros y cancelación. Por defecto lee como máximo 16 MiB y emite hasta 25.000 eventos; los topes absolutos son 128 MiB y 250.000 eventos. `--since` acepta RFC3339 y filtra registros V2/V3 con timestamp. Los registros V4 no contienen timestamp ni nombre y se conservan marcados como tiempo no disponible.
- `ntfs-copy` y `ntfs-copy-partition` exportan un stream MFT por número de registro y secuencia, sin cargarlo entero en RAM. La opción `--stream` elige un ADS; si se omite, copia el stream predeterminado `$DATA`. Requieren límite de bytes y crean un destino nuevo sin sobrescribir archivos existentes. Si falla o se cancela, eliminan el archivo parcial. En la ruta física, identidad, geometría y tabla se vuelven a comprobar sobre el mismo handle después de la lectura. **El operador debe elegir un destino en un dispositivo físico independiente**; el comando no puede demostrar esa independencia.

- `--source`: imagen de disco, archivo de partición o dispositivo que el operador elige explícitamente.
- `--size`: tamaño exacto de la partición NTFS; obligatorio.
- `--offset`: desplazamiento dentro de la imagen/dispositivo; por defecto cero.
- `--max-entries`: límite configurable del recorrido MFT; por defecto 2.000.000 y máximo absoluto 20.000.000.
- `--include-deleted`: incluye registros borrados como evidencia de metadatos.
- `--no-streams`: evita enumerar streams de datos.
- `--ndjson`: emite una entrada JSON por línea y un resumen final, sin acumular toda la salida en memoria.

La interfaz de módulo examina índices MFT en orden, con cancelación y un máximo aplicado a los índices lógicos crudos antes de intentar interpretar cada entrada. El tamaño lógico se obtiene del `$DATA.RealSize` del registro 0 y se divide por el tamaño asignado de cada registro MFT. Se limita adicionalmente a la capacidad que los data runs permiten direccionar: el informe distingue registros lógicos anunciados, capacidad direccionable, registros visitados, interpretados, no interpretables y registros que quedaron sin revisar. Emite los registros válidos a un callback y no genera un gran slice con todos los archivos; también informa si los data runs de `$MFT` pasaron la validación del parser. El inventario incluye rutas reconstruidas a partir de referencias parentales, identidad MFT (número + secuencia), enlaces/nombres, directorios, archivos, tamaños, marcas de tiempo, atributos y streams `$DATA` alternativos (ADS). La copia de un stream usa bloques de 1 MiB y calcula SHA-256 mientras se transmite; antes de copiar revalida el número de secuencia MFT para evitar leer un registro que haya sido reutilizado.

## `$LogFile` — diario transaccional NTFS

`ntfs-log-scan` inspecciona la ventana circular de `$LogFile` usando `libntfs v0.3.6`: valida el área RSTR y el cliente `NTFS`, requiere tamaño de página de 4–64 KiB y limita el stream a 64 MiB por defecto (128 MiB máximo), con 25.000 registros por defecto (100.000 máximo). Agrupa transacciones por LSN, expone operaciones redo/undo como nombres, longitudes de payload y referencias de atributo; cuando el volcado de la tabla está retenido, identifica el registro MFT y su secuencia, contrastándolos con el estado actual. No expone bytes redo/undo, no reconstruye el contenido previo/posterior, no ejecuta replay y no convierte LSN en una fecha de calendario. Los reportes incompletos por cancelación, sparse o límite quedan marcados como parciales.

## Comparación con herramientas forenses maduras

The Sleuth Kit combina el recorrido de índices de directorio con el barrido MFT de registros inactivos. SOPTRAZ ya usa `WalkIndex` para árboles activos y `ReadDir` para evidencia residual, tanto en imágenes/rangos como en la selección física Windows/WinPE. En la ruta física el análisis se activa con `--include-indexes`, y aplica un presupuesto por directorio antes de solicitar nombres residuales. La implementación no equivale a toda la recuperación de TSK: no recupera por sí sola el contenido sobreescrito ni reconstruye todos los estados de transacciones.  La comparación completa y las diferencias de diseño están en `docs/research/ntfs-recovery-patterns.md`.

## Qué significa «todos los archivos»

NTFS mantiene metadatos en la MFT y no todo lo que existe en ella aparece necesariamente en un índice de directorio sano. Por eso SOPTRAZ recorre la MFT y no limita el inventario a una exploración superficial desde `C:\\`.

El resultado debe leerse con estos matices:

1. Se informan los registros lógicos definidos por `$MFT::$DATA.RealSize`, la capacidad direccionable de sus data runs y los registros que el parser consiguió interpretar. Los registros no interpretables se cuentan aparte; no se presentan como archivos. Si se alcanza el límite, el resultado enumera cuántos índices lógicos quedan sin revisar. Si la lista de clusters de `$MFT` no es válida o el tamaño lógico excede los runs direccionables, el estado se degrada a parcial.
2. Las rutas son reconstrucciones de los atributos `$FILE_NAME`. Un registro huérfano se conserva bajo una ruta técnica `/$ORPHAN/<record>`; no se inventa un padre.
3. Los hard links pueden producir varias referencias a un mismo registro. Se conservan los nombres/relaciones observados y la identidad MFT, en lugar de deduplicar por ruta solamente.
4. Los ADS aparecen como streams separados, incluido `Zone.Identifier`. Copiar el stream predeterminado no copia automáticamente los alternativos.
5. Los slots MFT inactivos no se cuentan todos como archivos borrados. Solo los que conservan atributos de nombre o `$DATA` se muestran como candidatos con metadatos; esta primera integración no garantiza extraer su contenido: el registro puede haber sido reutilizado, sus clusters sobrescritos o sus referencias incompletas.
6. Archivos grandes se leen por rangos; no se usan funciones que carguen el archivo completo en RAM.

## Limitaciones que deben mostrarse, nunca ocultarse

| Caso | Comportamiento de esta etapa |
|---|---|
| NTFS normal, resident/non-resident | Lectura desde MFT/data runs en modo solo lectura |
| Archivos comprimidos NTFS LZNT1 | La biblioteca soporta la lectura/descompresión cuando la unidad de compresión es válida |
| Sparse files | Se reconocen los huecos dispersos; no tratarlos como bytes físicos presentes. El reporte de streams incluye huecos y segmentos asignados | 
| Fragmentación de streams | Se informa si el stream está fragmentado y se cuentan segmentos asignados, sparse y residentes, sin revelar offsets físicos. En streams comprimidos los segmentos describen unidades físicas, no posiciones del contenido descomprimido |
| Alternate Data Streams | Enumeración y lectura por nombre de stream |
| EFS | Se detecta como cifrado y se bloquea la lectura sin claves/certificados autorizados; no se intenta descifrar ni se solicita persistir claves |
| WOF / CompactOS | Se marca el stream principal como no legible porque puede contener un stub; la reconstrucción de `WofCompressedData` queda para una etapa aparte |
| Reparse points, junctions, symlinks, WSL | Se informa tag, propietario Microsoft/tercero, indicador relativo y si el tag contiene un destino interpretable. No se exponen rutas de destino ni se siguen enlaces. |
| Hard links | Se conserva identidad de registro y relaciones de nombre; no se cuentan como contenido independiente |
| Metadatos borrados | Puede haber nombre, tamaño y referencias residuales; eso no implica datos recuperables |
| `$UsnJrnl:$J` | `ntfs-usn-scan` usa el parser USN V2/V3/V4 de `libntfs`; informa motivos, timestamps disponibles, MFT número+secuencia y estado MFT actual. Presupuesto 16 MiB/25.000 por defecto, topes 128 MiB/250.000; rangos sparse quedan como huecos y degradan el estado. No acredita actividad anterior a la retención, ni reconstruye rutas históricas. |
| `$LogFile` | Próxima lectura diagnóstica de restart area y operaciones. No se aplicará/reproducirá ninguna transacción |
| Volumen BitLocker bloqueado | NTFS no puede leer la estructura subyacente hasta que el volumen haya sido desbloqueado por el operador autorizado en un entorno compatible |
| Registros MFT dañados/ilegibles | Se cuentan como no interpretables; slots inactivos sin metadatos se separan de candidatos borrados; si `$MFT` data runs están dañados, el informe queda parcial |

La biblioteca upstream v0.3.6 es una implementación Go de lectura NTFS con licencia MIT y sin dependencias externas, pero su adopción pública es baja y la integración de SOPTRAZ sigue siendo experimental. Se fijó una versión concreta para poder auditar y reproducir la adquisición; no se acepta automáticamente una actualización nueva.

## Garantías y límites de seguridad

- `OpenReadOnly` impide que el parser exponga operaciones de escritura sobre la fuente.
- El lector limita offsets y tamaños a la partición seleccionada.
- La lectura de archivos usa bloques acotados, contexto/cancelación y hash de salida.
- El límite máximo se aplica a los índices MFT examinados, incluidos los slots que no se pueden interpretar; el resumen revela registros no interpretables y no revisados.
- No se monta el volumen, no se repara NTFS, no se reproduce `$LogFile`, no se cambia BitLocker, no se modifica ACL ni se sigue un reparse point para escribir.
- El módulo no puede probar por sí solo que el handle físico que le entrega un adaptador se haya abierto en `GENERIC_READ`, que sea exclusivo o que el dispositivo no cambie durante la adquisición. La bandera `physical_read_only_proven=false` lo declara expresamente. El proveedor físico Windows abre el disco con `GENERIC_READ` y vuelve a validar identidad/capacidad/bus/geometría/tabla sobre el mismo handle antes y después. La compartición de Windows permite que otros procesos puedan escribir en paralelo: no se afirma exclusividad ni instantánea atómica.
- El comando CLI abre su origen con `os.Open` (solo lectura) y exige un rango explícito; no selecciona automáticamente Disk 0 ni busca una partición por letra.
- Una imagen o copia de preservación sigue siendo la opción recomendada cuando el medio presenta fallos físicos o lecturas inestables. No someter un disco sospechoso a un recorrido MFT completo si eso puede empeorar la condición.

## Validación requerida antes de producción

1. Probar imágenes NTFS reales y autorizadas de Windows 10/11, volúmenes grandes, MFT fragmentada y runlists dañados, ADS, hard links, sparse/compressed, EFS, WOF, reparse points, huérfanos y entradas borradas.
2. Comparar muestras de inventario y streams con herramientas independientes (Windows/NTFS, Sleuth Kit u otra referencia validada), aclarando diferencias de namespaces, deleted index slack y timestamps.
3. Fuzzing y corpus del parser upstream fijado; pruebas SOPTRAZ propias para offsets fuera del rango, cancelación, secuencias MFT cambiantes y límites.
4. WinPE x64/ARM64: abrir una partición seleccionada desde handle de solo lectura, verificar NTFS/BitLocker/Storage Spaces/VMD/RST y cerrar/invalidar correctamente el volumen.
5. Ensayar el selector físico y su revalidación posterior en WinPE x64/ARM64 y en discos/puentes/controladores de laboratorio. No exponer la acción de recuperación de archivos a un destino que esté en el mismo disco origen.
6. Revisar la licencia MIT y el checksum del módulo fijado en el release. No actualizar la biblioteca sin revisar cambios de parser, fuzzers y dependencias.

**No autorizado todavía:** reparación de filesystem, recuperación automatizada de contenido borrado, escritura de particiones, reconstrucción BCD/EFI, descifrado EFS, desbloqueo BitLocker, replay de logs y recuperación física de sectores defectuosos.

## Referencias

- [libntfs v0.3.6 — código y licencia](https://github.com/aoiflux/libntfs/tree/v0.3.6)
- [libntfs v0.3.6 — release](https://github.com/aoiflux/libntfs/releases/tag/v0.3.6)
- [API documentada del módulo](https://pkg.go.dev/github.com/aoiflux/libntfs@v0.3.6)

## Análisis de índices de directorio y plataformas

La CLI común puede realizar una segunda pasada NTFS opcional sobre una imagen o ruta de dispositivo accesible:

```text
soptraz ntfs-scan --source <imagen-o-dispositivo> --size BYTES [--offset BYTES] --include-indexes [--active-indexes-only] [--max-index-entries N] [--max-residual-index-bytes BYTES]
```

- `--include-indexes` recorre el árbol activo `$I30` con `libntfs.WalkIndex` y, por defecto, solicita a `libntfs.ReadDir` nombres residuales conservados en slack o bloques de índice no enlazados.
- `--active-indexes-only` omite la lectura residual cuando prima la velocidad o se busca solo el estado actual del árbol.
- `--max-index-entries` limita las evidencias activas y residuales combinadas; el valor predeterminado es 250.000 y el máximo absoluto 2.000.000.
- `--max-residual-index-bytes` limita la asignación completa que `ReadDir` puede materializar por directorio. El presupuesto predeterminado es 16 MiB y el máximo absoluto 32 MiB. Los directorios mayores se omiten y el informe queda parcial.
- La salida NDJSON separa `directory_index_evidence` de las entradas MFT y emite un `index_summary` independiente. Un nombre residual es evidencia histórica, no prueba de eliminación ni de contenido recuperable.

El parser NTFS y la CLI basada en `io.ReaderAt` son comunes a Windows, Linux y macOS. Se pueden analizar imágenes y rutas de dispositivos que cada sistema permita abrir en lectura, siempre con offset y tamaño explícitos. La selección física estable, correlación de tabla y revalidación del mismo handle están implementadas inicialmente para Windows/WinPE. Los proveedores físicos Linux/macOS y la integración de esta segunda pasada en Desktop todavía no están terminados; no deben presentarse como capacidades disponibles.

## Aprovechamiento de las capacidades de libntfs

| Capacidad upstream | Uso actual o plan de SOPTRAZ |
|---|---|
| MFT, secuencias, nombres, timestamps, atributos y ADS | Núcleo de inventario y correlación de identidad. |
| `$I30`: `WalkIndex` | Recorrido activo por bloques, manteniendo VCN y profundidad. |
| `$I30`: `ReadDir` | Recuperación residual con presupuesto de memoria por directorio; nunca invocarlo sin preflight del tamaño. |
| Compresión LZNT1, sparse y WOF/CompactOS | Consultar `ReadSupport`; no exportar un stream marcado como no legible ni tratar WOF como bytes de archivo originales. |
| `Fragments` / `IsFragmented` | Informa fragmentación por stream y cuenta segmentos asignados, sparse y residentes sin exponer offsets físicos. |
| `ReparsePoint` | Clasifica el tag, propietario Microsoft/tercero, indicador relativo y si hay un destino interpretable. No exporta rutas ni sigue enlaces. |
| `$UsnJrnl:$J` y parser USN V2/V3/V4 | Integrado en `ntfs-usn-scan`: lectura fragmentada acotada, presupuesto real de bytes y registros, cancelación, ventana V2/V3 y correlación actual por MFT número+secuencia. V4 queda sin timestamp. Los huecos sparse/retención degradan el resultado; no reconstruye actividad previa al diario. |
| `$LogFile` y parser redo/undo | Próxima lectura diagnóstica de restart area y operaciones. No se aplicará/reproducirá ninguna transacción. |
| Security descriptors, ACL/SID y extended attributes | Evaluación posterior para reporte de permisos y atributos WSL/POSIX, filtrando datos sensibles. |
| `Volume.ReportContext` | No usar como salida de producción sin límites: materializa un reporte grande y la cancelación no devuelve un informe parcial. El callback de SOPTRAZ es preferible. |


 
## Comprobación de integridad de la secuencia USN

`ntfs-usn-scan` compara cada USN parseado con el anterior en el orden lógico del stream. Cuenta por separado valores regresivos y duplicados. Si encuentra cualquiera de ellos, el informe pasa a `partial` y agrega el finding `ntfs_usn_sequence_not_monotonic`.

La salida **no se reordena** para ocultar la anomalía: conserva exactamente el orden leído y expone ambos contadores en el resumen. La comprobación se aplica también a registros que luego quedan fuera de `--since`, porque primero se valida la secuencia de los registros parseados y después se filtra la presentación. Una secuencia estrictamente creciente no demuestra que el diario esté completo: la retención, los rangos sparse, la recreación del diario y los registros que NTFS consolida siguen limitando la evidencia.

Microsoft documenta que los nuevos registros se anexan al final del stream y que los USN identifican su desplazamiento; también advierte que NTFS puede eliminar registros antiguos y consolidar varios cambios en una misma marca de motivo. SOPTRAZ usa la monotonía como una comprobación de consistencia del stream, no como prueba de que cada operación del usuario haya quedado registrada.

Referencias: [Change Journal Records](https://learn.microsoft.com/en-us/windows/win32/fileio/change-journal-records) · [Using the Change Journal Identifier](https://learn.microsoft.com/en-us/windows/win32/fileio/using-the-change-journal-identifier) · [Walking a Buffer of Change Journal Records](https://learn.microsoft.com/en-us/windows/desktop/FileIO/walking-a-buffer-of-change-journal-records).


## Cobertura ampliada de libntfs v0.3.6 — 2026-12-21

El contrato NTFS se amplía a `1.2.0`: ahora presenta `Volume.Capabilities()` y `HasChangeJournal()`. La matriz describe lo que NTFS puede almacenar; no prueba que cada capacidad esté habilitada. El estado de `$UsnJrnl` distingue diario presente, ausente, vacío/sparse o no consultable. `$LogFile` se informa por separado como capacidad estructural de NTFS.

Los comandos `ntfs-scan` y `ntfs-scan-partition` admiten `--include-linux-metadata` para exponer metadata POSIX WSL1/WSL2 normalizada (modo, permisos, tipo, UID/GID, device ID y tiempos). Los bytes EA y valores internos `LXXATTR` no se exportan. Ambos comandos aceptan `--strict`, que activa validación estructural estricta upstream conservando `ReadOnly: true`; el modo tolerante sigue siendo el predeterminado para recuperar evidencia parcial en volúmenes dañados.

ACL/SID completos y `$Secure:$SDS` no se enumeran automáticamente: el upstream indexa esa tabla global en memoria y antes de exponer ACL necesitamos un presupuesto de memoria y redacción de SID/ACE. Tampoco se habilitan valores EA arbitrarios, view indexes sin límites, escrituras, replay, fixup o reparación.


## Índices NTFS en la partición física — 2026-12-21

`ntfs-scan-partition --include-indexes` ejecuta una segunda pasada sobre la misma partición revalidada y el mismo handle físico de solo lectura. Recorre el árbol activo `$I30` con `WalkIndex` y, salvo `--active-indexes-only`, solicita a `ReadDir` nombres residuales únicamente cuando la asignación completa del directorio queda dentro del presupuesto. La salida NDJSON separa `directory_index_evidence` de los registros MFT y emite un `index_summary` independiente. El contrato físico transporta el resumen como `index_scan_report`; si esa pasada queda parcial, el estado global no puede declararse `available`.


## Integración de la vista física en Field Desktop — 2026-12-21

La vinculación Desktop reutiliza el proveedor físico NTFS Windows/WinPE de la CLI. No recibe PhysicalDriveN, letras de unidad ni GUID aportados como verdad por el frontend: vuelve a enumerar el disco por huella estable, obtiene una captura de tabla fresca, selecciona una única partición por número y LBA y deriva su firma a partir de esa misma tabla. Luego el proveedor físico NTFS vuelve a revalidar identidad, geometría y tabla en el handle que utiliza para MFT y $I30.

La vista previa Desktop devuelve como máximo 200 entradas MFT y 200 evidencias de índice por respuesta, con indicadores de truncamiento y el resumen completo de cobertura. El recorrido se limita a 50.000 registros MFT y 25.000 evidencias $I30, con presupuesto residual de 16 MiB por directorio. El técnico puede ver rutas, tipo, tamaño, identidad MFT, candidatos eliminados etiquetados como solo metadatos, ADS, journal USN y nombres activos/residuales de índices. La vista no lee ni exporta automáticamente contenidos; para copiar un archivo debe usarse la función separada de exportación física con identidad MFT, límite de bytes, destino nuevo y SHA-256.

La vista funciona en la rama de trabajo, no en main. La fuente física nativa sigue siendo Windows/WinPE; macOS/Linux aún requieren proveedores equivalentes. No es todavía un explorador de archivos completo ni una función de reparación.


## Exportación desde Field Desktop — 2026-12-21

La Toolbox permite exportar el stream predeterminado `$DATA` de una entrada MFT activa. Solo ofrece entradas no eliminadas de tipo archivo, con un límite inicial de 1 GiB. El nombre sugerido no reutiliza el nombre original del volumen; se abre el diálogo nativo Save File de Wails.

Antes de crear el destino, el binding vuelve a resolver la identidad física del origen y reutiliza el proveedor nativo de inventario de topología de Windows: enumera los volúmenes GUID, consulta sus extents físicos y verifica que todos los medios del volumen destino tengan identidad estable distinta de la del origen. Se aceptan volúmenes locales fijos o removibles con NTFS, ReFS, exFAT o FAT/FAT32 y estado escribible conocido. Destinos de red, virtuales, RAID/Spaces no verificados, con extents incompletos o en el mismo disco se rechazan.

El archivo se crea con exclusión (`O_EXCL`) y permisos restrictivos; nunca se sobrescribe. El motor físico vuelve a validar identidad/tabla del origen y el binding vuelve a comprobar el destino después de copiar. Después de sincronizar, se relee el archivo exportado y se compara su tamaño y SHA-256 con el digest calculado durante la copia. Ante cualquier error o estado parcial se elimina el archivo incompleto. El handle de origen es compartido y read-only; no se afirma snapshot atómico ni ausencia de escritores concurrentes.


## Cronología física desde Toolbox — 2026-12-21

Los paneles **Cronología del diario USN** y **Registro transaccional $LogFile** pueden usar directamente la partición NTFS que el técnico seleccionó en el inventario físico Windows/WinPE. Cuando existe una selección física verificada, la interfaz ya no exige que se introduzcan manualmente una ruta de dispositivo, un offset o un tamaño de partición. Los flujos manuales para imágenes o dispositivos accesibles se conservan cuando no hay una selección física.

La cronología separa ahora los tiempos de **$STANDARD_INFORMATION** del registro MFT y los cuatro tiempos de cada atributo **$FILE_NAME** (nombre/enlace y namespace). Conserva los nombres alternativos/hard links y sus referencias parentales sin asignarles artificialmente la ruta primaria del registro. Las fechas se ordenan como observaciones con timestamp, pero se rotulan por origen: los valores de ambas estructuras pueden diferir por el funcionamiento normal de NTFS, actualización parcial, copia, restauración o alteración. Una diferencia no se clasifica automáticamente como timestomping ni como acción de usuario.

Cada consulta física vuelve a enumerar el disco por huella estable, deriva de una tabla fresca la firma de partición y selecciona el rango LBA exacto. El proveedor Windows abre el disco con acceso de lectura, limita el lector al rango de la partición NTFS y revalida sobre el mismo handle la identidad, capacidad, geometría, bus y tabla después de la lectura. La biblioteca NTFS se mantiene en modo read-only; el informe no afirma exclusividad del handle ni protección física frente a escritores externos.

Límites iniciales de Desktop:

- $UsnJrnl:$J: hasta 16 MiB y 1.000 registros por consulta; ventana de fecha opcional.
- $LogFile: hasta 64 MiB y 2.500 registros por consulta; el lector exige un área RSTR válida y no expone payloads redo/undo.
- Timeout de consulta: 90 segundos, con acción de cancelación en ambos paneles.

La interpretación sigue siendo conservadora. Los registros USN V4 pueden carecer de timestamp; CurrentPath es una resolución MFT del estado actual, no la ruta histórica del evento. Los LSN de $LogFile son tokens de orden, no marcas de tiempo. Una transacción agrupada no prueba por sí sola una acción de usuario ni que un archivo se haya copiado fuera del equipo.

**Cobertura:** los nuevos adaptadores de partición física están implementados inicialmente para Windows/WinPE. macOS/Linux reciben estado no compatible en esta ruta hasta contar con lectores físicos nativos equivalentes. Las consultas manuales de imágenes siguen siendo una vía separada y no heredan la revalidación de identidad de un disco físico.


## Exportación NTFS por lotes — 2026-12-21

Field Desktop permite seleccionar archivos activos desde la página actual del explorador físico y exportarlos en una sola carpeta elegida mediante el selector nativo de directorios. Los límites del binding son 50 archivos, 1 GiB por archivo y 5 GiB acumulados por tanda. Solo se exporta el stream predeterminado `$DATA`; los registros borrados, directorios, streams alternativos y tamaños desconocidos quedan excluidos.

Cada identidad MFT se valida contra el origen físico reenumerado y su partición derivada de la tabla actual. Cada destino se crea con `O_EXCL` y permisos restrictivos, por lo que nunca se sobrescribe un archivo previo. Se verifica que la carpeta destino pertenezca a un medio local escribible distinto del origen antes de la tanda y antes/después de cada archivo. Cada archivo finalizado se sincroniza, se relee y se compara su tamaño y SHA-256; un fallo elimina solo el archivo incompleto.

La tanda se detiene en el primer error y devuelve un resultado `partial` con la identidad del archivo fallido, conservando los archivos anteriores que ya pasaron todas las verificaciones. El técnico puede quitar esos archivos de la selección y reintentar los pendientes; un conflicto `O_EXCL` evita duplicar o reemplazar contenido. La cancelación elimina el archivo que todavía no terminó de validarse. La acción se limita a una página cargada, no recorre carpetas recursivamente y no declara una copia atómica del conjunto.

La ruta física sigue disponible inicialmente solo en Windows/WinPE. Antes de producción faltan ensayos con soportes externos, volúmenes multi-extent y discos de laboratorio; el informe mantiene `exclusive_access_proven=false` y `physical_read_only_proven=false`.
