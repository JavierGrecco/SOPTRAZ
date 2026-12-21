# Inspección de archivos de arranque EFI — etapa de parser FAT

**Estado:** parser read-only y lector físico Windows integrados en la rama del PR #142. Toolbox incluye una acción de Field que solo se habilita para una referencia UEFI `matched_unique`. La implementación todavía no está integrada en `main`.

## Alcance implementado

El paquete `internal/modules/efifs` expone `InspectEFIPaths(ctx, reader, partitionBytes, paths)`. Consume un `io.ReaderAt` que el llamador debe delimitar exactamente al comienzo y al tamaño de una partición/volumen EFI ya identificado. `diskinventory.InspectPhysicalPartitionEFIPaths` proporciona la selección nativa Windows: vuelve a enumerar, abre el `PhysicalDrive` en `GENERIC_READ`, revalida huella/capacidad/bus/tabla y delimita el rango exacto de la partición antes de invocar el parser.

- Valida el BPB y la geometría del volumen.
- Reconoce FAT16 y FAT32; FAT12, exFAT, NTFS y otros formatos quedan explícitamente como no compatibles.
- Recorre directorios y cadenas FAT con límites de tamaño, número de entradas, clusters y rutas.
- Resuelve nombres largos VFAT verificando secuencias, checksum, UTF-16 y caracteres de control.
- Comprueba presencia, tamaño declarado, atributos y cobertura de la cadena de clusters de cada archivo EFI solicitado.
- Si la ruta es Windows Boot Manager, añade la comprobación de su archivo compañero `BCD` en el mismo directorio. En la rama activa, cuando se solicita ese cargador, Field además lee el BCD con un límite de 64 MiB desde el mismo lector de partición delimitado y valida la estructura REGF de una captura en memoria.
- Distingue presente, ausente tras recorrido completo, ambiguo, no resoluble, observado en recorrido incompleto, corrupto y no compatible.

Las comprobaciones sintéticas cubren FAT16, FAT32, directorios VFAT, Boot Manager y BCD, archivos ausentes, nombres duplicados, rutas inseguras, BPB inválido, FAT12, cadenas de clusters truncadas, cancelación y errores de lectura. La correlación BCD/GPT incluye referencias en discos distintos, GUID clonados, pares cruzados, enumeración parcial, tablas incompletas y límites de salida. La acción de Field valida además el contrato estricto del informe; los resultados se muestran junto a la referencia firmware/disco que los originó.

## Límites y garantías

El módulo FAT consulta metadatos, asignación y, mediante una API de lectura acotada separada, puede devolver bytes de un único archivo solicitado. La inspección Windows usa esa API solo para el BCD fijo. El validador REGF verifica bloque base, secuencias/checksum, bins, celdas y celda raíz. **La inspección semántica BCD es parcial y allowlist (contrato interno 1.2.0):** identifica el objeto Windows Boot Manager, el elemento DisplayOrder (`0x24000001`), DefaultObject (`0x23000003`) y, para las entradas listadas, el tipo de objeto, Description (`0x12000004`) y ApplicationPath (`0x12000002`). Solo lee valores REG_SZ/REG_MULTI_SZ y DWORD esperados, normaliza GUID y comprueba si cada referencia de DisplayOrder existe en Objects. Decodifica `Device` (`0x11000001`) y `OSDevice` (`0x21000001`) solo cuando el valor binario coincide con el formato `QualifiedPartition` GPT: expone por separado el GUID del disco y el GUID de partición de cada referencia. El informe expone `raw_partition_style_code`, el valor del campo `tabletype` dentro del blob BCD: los lectores de formato crudo conocidos identifican `0 = GPT` y `1 = MBR`; SOPTRAZ solo interpreta `0` como GPT y conserva `1` como no compatible. No debe confundirse con la propiedad WMI `BcdDeviceQualifiedPartitionData.PartitionStyle`, cuya abstracción documentada usa los valores GPT = 1 y MBR = 0. No asume que ambas referencias sean iguales. Los formatos MBR, archivo, ramdisk, VHD/VMBus y cualquier estructura distinta quedan `unsupported` o `partial`, sin mostrar bytes crudos ni inferir identidad. La correlación con el inventario físico se entrega mediante el informe independiente `bcd-boot-partition-map`; el informe semántico conserva las referencias sin mezclarlas. No resuelve BitLocker ni herencia y tampoco prueba que `winload.efi` exista, sea auténtico o pueda ejecutarse. Una hive REGF clean sin objetos BCD interpretables queda en estado semántico `partial`, nunca `available`. Si un elemento ApplicationPath está ausente o usa un tipo distinto de REG_SZ, el objeto se conserva con estado `partial`; no se muestra como una entrada completa. Para `bootmgfw.efi` comprueba que exista una entrada `BCD` en el mismo directorio y que su cadena FAT cubra el tamaño declarado; no interpreta objetos, dispositivos ni referencias del almacén BCD. En Linux, GRUB/shim y systemd-boot solo se comprueban rutas que el firmware haya declarado y que el proveedor pueda resolver. Que el archivo exista y su cadena FAT cubra el tamaño declarado no demuestra que el archivo sea auténtico, compatible o ejecutable.

Compara byte a byte las dos copias FAT cuando el BPB indica que el espejado está habilitado, con un presupuesto máximo de 32 MiB. Una diferencia, lectura incompleta o límite de presupuesto degrada el informe a `partial` y detiene la inspección antes de recorrer directorios/cadenas FAT: no se privilegia la primera copia por omisión. El informe no selecciona una copia, no reconstruye cadenas y no repara el volumen. Cuando FAT32 declara el espejado deshabilitado, se respeta el índice activo y no se contrasta la copia inactiva. Todavía no comprueba el sector de arranque de respaldo FAT32 ni valida FSInfo, no soporta directorios por encima del límite de lectura, y no examina automáticamente cargadores no referenciados por las rutas UEFI recibidas. La inspección BCD distingue archivo ausente/incompleto de hive REGF limpia, sucia sin replay, corrupta o no compatible. `available` exige estructura REGF limpia y los elementos allowlist interpretables; no demuestra que el BCD tenga una configuración arrancable. No se procesan LOG/LOG1/LOG2.

`InspectEFIPaths` no monta volúmenes, no ejecuta archivos, no cambia permisos, no altera FAT ni escribe discos. La API física inicial solo está implementada en Windows. No monta volúmenes y no demuestra exclusividad: el handle comparte lectura/escritura con el sistema y otros procesos pueden modificar el medio. Revalida la misma tabla después del análisis y degrada las conclusiones si detecta cambios; aun así, no ofrece una instantánea atómica ni impide escrituras externas.

## Estados que no deben confundirse

- `present`: se localizó la entrada y la cadena FAT cubre el tamaño declarado.
- `not_found`: el directorio se recorrió completamente y no contiene el componente solicitado.
- `not_found_incomplete` / `present_observed_incomplete`: se interrumpió o limitó el recorrido; no se declara ausencia ni unicidad.
- `ambiguous`: el mismo nombre aparece más de una vez; no se escoge una entrada automáticamente.
- `corrupt`: una estructura o cadena FAT contiene rangos, clusters o referencias inválidas.
- `unsupported`: el formato o tamaño queda fuera de los límites expresamente admitidos.

Una falla de lectura física queda como captura incompleta/no disponible y nunca se convierte automáticamente en una afirmación de corrupción del sistema de archivos.


El binding Desktop comprueba un conjunto de invariantes tipados (estados admitidos, límites de salida y ausencia de montaje, ejecución, escritura y exclusividad). El JSON Schema sigue siendo el contrato estricto para los informes serializados y se valida en las pruebas de contratos del repositorio.


## Referencias de formato BCD

- Microsoft documenta los identificadores de elementos de Windows Boot Manager: [BcdBootMgrElementTypes](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/bcd/bcdbootmgrelementtypes).
- Microsoft documenta el formato general de los elementos BCD y sus formatos de datos: [BcdElementType](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/bcd/bcdelementtype).
- Microsoft documenta elementos de la biblioteca y del cargador Windows: [BcdLibraryElementTypes](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/bcd/bcdlibraryelementtypes) y [BcdOSLoaderElementTypes](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/bcd/bcdosloaderelementtypes).
- Microsoft describe la identidad y los tipos de objetos BCD: [BcdObject](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/bcd/bcdobject).
- Microsoft documenta las entradas del gestor y del cargador en sistemas UEFI: [BCD System Store Settings for UEFI](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/bcd-system-store-settings-for-uefi?view=windows-11).

La implementación es una lectura allowlist independiente de Windows; no invoca BCDEdit ni WMI y no escribe el almacén. Para contrastar el blob serializado se consultaron dos lectores independientes del formato: [pybcd (bcddevice.py)](https://github.com/kupiakos/pybcd/blob/master/bcddevice.py) y [ys-registry-parser (bcd.rs)](https://github.com/Yamato-Security/ys-registry-parser/blob/main/src/bcd.rs). No se copia código ni se añade ninguna dependencia externa. El decodificador Device/OSDevice se limita al formato QualifiedPartition GPT observado en muestras de referencia. Un correlador independiente compara ambos GUID contra tablas GPT obtenidas mediante una nueva enumeración física read-only; exige el par disco+partición en una misma tabla y nunca equipara una coincidencia con un arranque saludable.

## Correlación de referencias BCD con discos físicos

Cuando Field termina una inspección de la partición EFI y obtiene una configuración BCD semánticamente válida, puede solicitar una correlación adicional de `Device` y `OSDevice` contra el inventario físico actual. El correlador vuelve a enumerar e inspeccionar los discos en solo lectura; no reutiliza el número de disco de la inspección EFI como identidad.

El resultado se serializa con el contrato JSON Schema `bcd-boot-partition-map` y se valida desde la CLI con `soptraz validate bcd-boot-partition-map examples/contracts/bcd-boot-partition-map.example.json`. Para una coincidencia única deben coincidir el GUID del disco GPT y el GUID de la partición en la misma tabla GPT. La enumeración debe estar completa y cada disco debe conservar identidad física verificada, transporte admitido y handle de solo lectura revalidado. Los GUID observados por separado, discos clonados, tablas parciales o proveedores incompletos no se convierten en una elección automática: se informan como ambiguos, discrepantes u observados sin cobertura concluyente.

`Device` (partición desde la que se ejecuta el cargador) y `OSDevice` (partición raíz de Windows) se conservan como referencias diferentes, porque pueden señalar particiones distintas. La ausencia de coincidencia solo se afirma después de una cobertura completa. La correlación describe referencias BCD frente al inventario presente; no demuestra que Windows pueda iniciar, no valida el ejecutable, no desbloquea BitLocker, no monta volúmenes y no modifica discos.
