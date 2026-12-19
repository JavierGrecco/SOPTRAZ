# Inspección de archivos de arranque EFI — etapa de parser FAT

**Estado:** parser read-only interno, en desarrollo dentro del PR #142. Todavía no está conectado al lector nativo de particiones físicas ni a una acción de Field.

## Alcance implementado

El paquete `internal/modules/efifs` expone `InspectEFIPaths(ctx, reader, partitionBytes, paths)`. Consume un `io.ReaderAt` que el llamador debe delimitar exactamente al comienzo y al tamaño de una partición/volumen EFI ya identificado.

- Valida el BPB y la geometría del volumen.
- Reconoce FAT16 y FAT32; FAT12, exFAT, NTFS y otros formatos quedan explícitamente como no compatibles.
- Recorre directorios y cadenas FAT con límites de tamaño, número de entradas, clusters y rutas.
- Resuelve nombres largos VFAT verificando secuencias, checksum, UTF-16 y caracteres de control.
- Comprueba presencia, tamaño declarado, atributos y cobertura de la cadena de clusters de cada archivo EFI solicitado.
- Si la ruta es Windows Boot Manager, añade la comprobación de su archivo compañero `BCD` en el mismo directorio.
- Distingue presente, ausente tras recorrido completo, ambiguo, no resoluble, observado en recorrido incompleto, corrupto y no compatible.

Las comprobaciones sintéticas cubren FAT16, FAT32, directorios VFAT, Boot Manager y BCD, archivos ausentes, nombres duplicados, rutas inseguras, BPB inválido, FAT12, cadenas de clusters truncadas, cancelación y errores de lectura.

## Límites y garantías

El módulo consulta metadatos FAT y cadenas de asignación; **no lee ni valida el contenido interno del ejecutable EFI ni interpreta todavía la semántica de BCD**. Que el archivo exista y su cadena FAT cubra el tamaño declarado no demuestra que el archivo sea auténtico, compatible o ejecutable.

No compara todavía las copias espejo FAT, no comprueba el sector de arranque de respaldo FAT32, no aplica recuperación FSInfo, no soporta directorios por encima del límite de lectura, y no examina automáticamente cargadores no referenciados por las rutas UEFI recibidas. La inspección de BCD es por ahora detección de presencia y asignación FAT, no validación del almacén REGF.

`InspectEFIPaths` no monta volúmenes, no ejecuta archivos, no cambia permisos, no altera FAT ni escribe discos. El paquete no abre dispositivos físicos: no debe llamarse con una ruta o handle arbitrario. El siguiente paso es crear en `diskinventory` una API de callback que abra el disco por huella estable, revalide identidad y tabla GPT/MBR, delimite exactamente el rango de la partición correlacionada y solo entonces invoque este parser sobre el rango de lectura. Esa integración deberá conservar el estado parcial si no puede demostrar la identidad del volumen.

## Estados que no deben confundirse

- `present`: se localizó la entrada y la cadena FAT cubre el tamaño declarado.
- `not_found`: el directorio se recorrió completamente y no contiene el componente solicitado.
- `not_found_incomplete` / `present_observed_incomplete`: se interrumpió o limitó el recorrido; no se declara ausencia ni unicidad.
- `ambiguous`: el mismo nombre aparece más de una vez; no se escoge una entrada automáticamente.
- `corrupt`: una estructura o cadena FAT contiene rangos, clusters o referencias inválidas.
- `unsupported`: el formato o tamaño queda fuera de los límites expresamente admitidos.

Una falla de lectura física queda como captura incompleta/no disponible y nunca se convierte automáticamente en una afirmación de corrupción del sistema de archivos.
