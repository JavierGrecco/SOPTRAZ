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

### Próxima etapa recomendada

1. Añadir una segunda pasada de índices `$I30` por directorio, con callback/paginación para evitar cargar directorios grandes completos en memoria.
2. Emitir evidencia de índice separada del registro MFT; no fusionar automáticamente ambas fuentes en una única entrada.
3. Reconciliar por número+secuencia del MFT, padre+secuencia, nombre y namespace; conservar duplicados y conflictos como hallazgos.
4. Probar directorios pequeños y grandes, INDX con fixup/bitmap, bloques residuales, índices corruptos parciales, nombres duplicados, hard links, registros reutilizados y entradas dentro de directorios borrados.
5. Crear corpus NTFS de Windows 10/11 y comparar salidas controladas con TSK `fls`/`istat`/`icat`. Usar libfsntfs como segundo parser de laboratorio donde la compilación lo permita.
6. Solo después implementar recuperación de contenido borrado: comprobar la asignación de clusters mediante `$Bitmap`, runlists, compresión/sparse, cifrado EFS y consistencia temporal. Nunca tratar un stream extraído como original íntegro si la evidencia no lo demuestra.

**No habilitado:** escritura/reparación NTFS, recuperación automática de archivos borrados, replay de `$LogFile`, desbloqueo BitLocker/EFS, modificación de particiones o reparación de arranque.
