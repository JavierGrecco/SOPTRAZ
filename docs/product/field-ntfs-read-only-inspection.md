# Inspección NTFS offline — SOPTRAZ Field Rescue

**Estado:** primera implementación read-only en la rama de Field Rescue; experimental, no integrada en `main`, no habilitada para intervención sobre discos de clientes. La versión fijada es `github.com/aoiflux/libntfs v0.3.6` (MIT), con checksum de Go Module registrado en `go.sum`.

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
soptraz ntfs-scan-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> [--max-entries N] [--include-deleted] [--no-streams] [--ndjson]
soptraz ntfs-copy-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--stream NOMBRE]
```

- `ntfs-scan` enumera el volumen y produce el resumen de cobertura.
- `ntfs-copy` y `ntfs-copy-partition` exportan un stream MFT por número de registro y secuencia, sin cargarlo entero en RAM. La opción `--stream` elige un ADS; si se omite, copia el stream predeterminado `$DATA`. Requieren límite de bytes y crean un destino nuevo sin sobrescribir archivos existentes. Si falla o se cancela, eliminan el archivo parcial. En la ruta física, identidad, geometría y tabla se vuelven a comprobar sobre el mismo handle después de la lectura. **El operador debe elegir un destino en un dispositivo físico independiente**; el comando no puede demostrar esa independencia.

- `--source`: imagen de disco, archivo de partición o dispositivo que el operador elige explícitamente.
- `--size`: tamaño exacto de la partición NTFS; obligatorio.
- `--offset`: desplazamiento dentro de la imagen/dispositivo; por defecto cero.
- `--max-entries`: límite configurable del recorrido MFT; por defecto 2.000.000 y máximo absoluto 20.000.000.
- `--include-deleted`: incluye registros borrados como evidencia de metadatos.
- `--no-streams`: evita enumerar streams de datos.
- `--ndjson`: emite una entrada JSON por línea y un resumen final, sin acumular toda la salida en memoria.

La interfaz de módulo permite recorrer MFT entrada por entrada con cancelación y emitir cada registro a un callback. No genera un gran slice con todos los archivos. El inventario incluye rutas reconstruidas a partir de referencias parentales, identidad MFT (número + secuencia), enlaces/nombres, directorios, archivos, tamaños, marcas de tiempo, atributos y streams `$DATA` alternativos (ADS). La copia de un stream usa bloques de 1 MiB y calcula SHA-256 mientras se transmite; antes de copiar revalida el número de secuencia MFT para evitar leer un registro que haya sido reutilizado.

## Qué significa «todos los archivos»

NTFS mantiene metadatos en la MFT y no todo lo que existe en ella aparece necesariamente en un índice de directorio sano. Por eso SOPTRAZ recorre la MFT y no limita el inventario a una exploración superficial desde `C:\\`.

El resultado debe leerse con estos matices:

1. Se informan las entradas que la biblioteca puede interpretar. Sus caminatas omiten los registros de MFT ilegibles o inválidos; el resumen no afirma que esos registros no existan.
2. Las rutas son reconstrucciones de los atributos `$FILE_NAME`. Un registro huérfano se conserva bajo una ruta técnica `/$ORPHAN/<record>`; no se inventa un padre.
3. Los hard links pueden producir varias referencias a un mismo registro. Se conservan los nombres/relaciones observados y la identidad MFT, en lugar de deduplicar por ruta solamente.
4. Los ADS aparecen como streams separados, incluido `Zone.Identifier`. Copiar el stream predeterminado no copia automáticamente los alternativos.
5. Las entradas borradas se muestran como metadatos de recuperación. Esta primera integración no garantiza extraer su contenido: el registro puede haber sido reutilizado, sus clusters sobrescritos o sus referencias incompletas.
6. Archivos grandes se leen por rangos; no se usan funciones que carguen el archivo completo en RAM.

## Limitaciones que deben mostrarse, nunca ocultarse

| Caso | Comportamiento de esta etapa |
|---|---|
| NTFS normal, resident/non-resident | Lectura desde MFT/data runs en modo solo lectura |
| Archivos comprimidos NTFS LZNT1 | La biblioteca soporta la lectura/descompresión cuando la unidad de compresión es válida |
| Sparse files | Se reconocen los huecos dispersos; no tratarlos como bytes físicos presentes |
| Alternate Data Streams | Enumeración y lectura por nombre de stream |
| EFS | Se detecta como cifrado y se bloquea la lectura sin claves/certificados autorizados; no se intenta descifrar ni se solicita persistir claves |
| WOF / CompactOS | Se marca el stream principal como no legible porque puede contener un stub; la reconstrucción de `WofCompressedData` queda para una etapa aparte |
| Reparse points, junctions, symlinks, WSL | Se identifican; no se siguen recursivamente como si fueran directorios ordinarios sin una política específica |
| Hard links | Se conserva identidad de registro y relaciones de nombre; no se cuentan como contenido independiente |
| Metadatos borrados | Puede haber nombre, tamaño y referencias residuales; eso no implica datos recuperables |
| $LogFile / $UsnJrnl | El parser puede inspeccionar estructuras/journal a través de sus APIs, pero esta primera etapa no reconstruye transacciones ni declara una cronología forense completa |
| Volumen BitLocker bloqueado | NTFS no puede leer la estructura subyacente hasta que el volumen haya sido desbloqueado por el operador autorizado en un entorno compatible |
| Registros MFT dañados/ilegibles | Se omiten o producen hallazgos parciales; nunca se presentan como ausencia concluyente de archivos |

La biblioteca upstream v0.3.6 es una implementación Go de lectura NTFS con licencia MIT y sin dependencias externas, pero su adopción pública es baja y la integración de SOPTRAZ sigue siendo experimental. Se fijó una versión concreta para poder auditar y reproducir la adquisición; no se acepta automáticamente una actualización nueva.

## Garantías y límites de seguridad

- `OpenReadOnly` impide que el parser exponga operaciones de escritura sobre la fuente.
- El lector limita offsets y tamaños a la partición seleccionada.
- La lectura de archivos usa bloques acotados, contexto/cancelación y hash de salida.
- No se monta el volumen, no se repara NTFS, no se reproduce `$LogFile`, no se cambia BitLocker, no se modifica ACL ni se sigue un reparse point para escribir.
- El módulo no puede probar por sí solo que el handle físico que le entrega un adaptador se haya abierto en `GENERIC_READ`, que sea exclusivo o que el dispositivo no cambie durante la adquisición. La bandera `physical_read_only_proven=false` lo declara expresamente. El proveedor físico Windows abre el disco con `GENERIC_READ` y vuelve a validar identidad/capacidad/bus/geometría/tabla sobre el mismo handle antes y después. La compartición de Windows permite que otros procesos puedan escribir en paralelo: no se afirma exclusividad ni instantánea atómica.
- El comando CLI abre su origen con `os.Open` (solo lectura) y exige un rango explícito; no selecciona automáticamente Disk 0 ni busca una partición por letra.
- Una imagen o copia de preservación sigue siendo la opción recomendada cuando el medio presenta fallos físicos o lecturas inestables. No someter un disco sospechoso a un recorrido MFT completo si eso puede empeorar la condición.

## Validación requerida antes de producción

1. Probar imágenes NTFS reales y autorizadas de Windows 10/11, volúmenes grandes, MFT fragmentada, ADS, hard links, sparse/compressed, EFS, WOF, reparse points, huérfanos y entradas borradas.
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
