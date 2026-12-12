# Diseño del adaptador nativo de almacenamiento para macOS

**Estado (2026-12-05):** runtime Darwin sigue `partial/blocked` en identidad física y aptitud de rescate. PR #142 implementa Identify Controller (`NSID=0`) y un probe experimental Identify Namespace limitado al NSID observado en `IOEmbeddedNVMeBlockDevice`, dentro de Physical Stores APFS del destino, con una única `IOMedia` completa y NN del mismo provider. Permite `NN=0xFFFFFFFE` como cota, pero excluye `0xFFFFFFFE`/`0xFFFFFFFF` como NSID individuales. El grafo APFS/AppleRAID/AppleLVM se conserva como estructura, pero no acredita backing exacto: miembros/spares AppleRAID no se distinguen por ascendencia y AppleLVMGroup no expone los extents de cada volumen. Runtime emite los bloqueos `darwin_appleraid_member_roles_unresolved` y `darwin_applelvm_extent_mapping_unavailable`. La cabeza de código `20a284bc58411f0c08258bb0b8c3d1d1ccbc3921` aprobó CI #1408 (7/7) y Desktop #79 (4/4). Ninguna ejecución tuvo SSD NVMe/RAID/LVM físico conectado; faltan laboratorio real, estabilidad tras reconexión y revisión independiente. `IOMedia.UUID` es diagnóstico opcional, no identidad NVMe.

El parser offline analiza el log SMART/Health LID `0x02` de 512 bytes; los colectores nativos ATA/NVMe de `storage-report` son separados del nuevo capturador Identify Controller del inventario. `IOEmbeddedNVMeBlockDevice` y otros providers virtuales quedan fuera de las afirmaciones de identidad física. `resolveDarwinRegistryGraph` sigue bloqueado; no completa `PhysicalMedia`, no marca `PhysicalLeaf`, no prueba exclusividad y no autoriza rescate.

## Comprobación parcial de ascendencia de montajes implementada

El adaptador actual agrega una señal acotada de uso observado, separada del inventario físico completo:

1. Obtiene las entradas montadas mediante `getfsstat(MNT_NOWAIT)` y selecciona fuentes BSD con nombres `diskN`/partición válidos.
2. Crea una sesión Disk Arbitration y resuelve cada nombre con `DADiskCreateFromBSDName`; obtiene el objeto `IOMedia` mediante `DADiskCopyIOMedia`.
3. Usa `IORegistryEntryGetRegistryEntryID` para identificar instancias durante la captura y `IORegistryEntryGetParentIterator` para recorrer antecesores en el plano `IOService`.
4. Compara la instancia del disco origen con los antecesores de cada volumen montado. Una coincidencia positiva marca el origen como montado y conserva el bloqueo.
5. El recorrido tiene límites de 32 niveles, 256 nodos y 1.024 aristas; deduplica RegistryEntryID, respeta cancelación y libera todos los objetos/iteradores retenidos.

CI #1132 aprobó 7/7 sobre la cabeza `525116629b8b37e4bde2bcfb6c98a3873e596fa8`. La prueba de humo nativa exige encontrar una fuente BSD montada, resolver su IOMedia y completar el recorrido de padres en macOS Apple Silicon e Intel.

**No se interpreta una búsqueda negativa como prueba de que el disco esté libre.** La captura solo cubre las fuentes visibles en la tabla de montajes consultada; no examina todos los namespaces, procesos o escritores. El contrato sigue `SourceUseCheckComplete=false`, `collection_status=partial` y `assessment=blocked`.

Esto tampoco resuelve el backing físico completo: falta identificar todos los Physical Stores de APFS, seguir cada Store/RAID hasta medios físicos, obtener identidades hardware estables y probar topologías reales con discos de laboratorio. No habilita apertura de discos, exclusividad, medición de espacio ni GNU ddrescue.

## Enumeración nativa inicial de Physical Stores APFS implementada

La rama `feat/field-process-report` incorpora un enumerador read-only en `internal/modules/diskinventory/native_darwin_apfs.go`. Se ejecuta cuando el montaje seleccionado para el directorio destino declara filesystem APFS:

1. Toma el BSD source del montaje ya observado por `getfsstat(MNT_NOWAIT)`, valida el nombre y obtiene el IOMedia con `DADiskCreateFromBSDName` + `DADiskCopyIOMedia`.
2. Si la entrada es `AppleAPFSSnapshot`, sigue padres acotados hasta localizar el `AppleAPFSVolume`; si no llega a él, bloquea.
3. Exige la cadena de tres padres únicos: volumen → `AppleAPFSContainer` → IOMedia de referencia del contenedor → `AppleAPFSContainerScheme`.
4. Usa `IORegistryEntryGetParentIterator` para enumerar **todos** los padres del scheme. Cada uno debe conformar a `IOMedia`; obtiene `BSD Name` mediante `IORegistryEntryCreateCFProperty`, exige tipo CFString, conversión UTF-8 completa y un nombre BSD válido. Un padre ausente, inesperado, duplicado o ilegible invalida la enumeración entera.
5. Ordena los nombres de forma determinista y libera los objetos IOKit/CF e iteradores retenidos. Hay límites de 32 niveles/elementos, cancelación de contexto y bloqueo ante liberaciones fallidas.

El adaptador solo registra cuántos Physical Stores encontró. Los BSD names son selectores de instancia de esta captura, **no identidades de hardware**. No se leen todavía seriales/WWN/EUI/NGUID ni se sigue cada Store a sus providers físicos; la enumeración no rellena `Source.PhysicalMedia` o `Destination.PhysicalMedia`, ni completa `TopologyComplete`. El reporte permanece `partial/blocked`.

Los tests cubren APFS multi-store, normalización de snapshot, padres ambiguos, clases inesperadas, nombres ausentes/duplicados, cancelación y liberación de referencias. La suite macOS de CI #1141 aprobó 7/7 grupos sobre SHA `7a6b025118eb6d1a58bc925678b2456330f8dbfc`, incluyendo los runners Apple Silicon e Intel. Eso no acredita configuraciones físicas que no existen en runners hospedados: APFS multi-store/Fusion, RAID físico, USB bridges, serial ausente, ni cambios de topología en caliente.

**Proyección estructural implementada (commit `e565199f354818d2515088a6ec2917963e153659`, smoke reforzado en `7d168e4458ed4abc227e8ac943065a7ae9879a5f` y formato final en `20194f8874d54f474f5e220f23493ae8147b998a`):** `native_darwin_projection.go` convierte el grafo runtime en `darwinRegistryNode` usando una whitelist revisada que incluye `IOGUIDPartitionScheme`. Conserva relaciones de esquema/partición, APFS y RAID; mantiene separadas las ramas `IOBlockStorageDriver` y `IOBlockStorageDevice`; deduplica nodos compartidos y rechaza clases desconocidas, referencias ausentes/duplicadas, aristas incompletas y ciclos. El resumen publica `StorageProjectionComplete`, `ProjectedNodeCount` y `ProjectedEdgeCount`. La proyección expresa cobertura estructural; no declara que un provider sea físico ni crea una identidad.

**Smoke Intel CI #1178 (SHA `20194f8874d54f474f5e220f23493ae8147b998a`):** el grafo IOKit de un Physical Store tenía 15 nodos; su proyección APFS quedó en 3 nodos y 2 aristas. Las clases relevantes incluyeron `IOGUIDPartitionScheme`, `IOMedia`, `IOBlockStorageDriver`, `IOAHCIBlockStorageDevice` y la cadena AHCI/ACPI/PCI. El provider publicó Product Name, revisión y serial válidos, pero no Vendor Name ni GUID; no se generó fingerprint desde el serial. El test confirmó que `resolveDarwinRegistryGraph` devuelve `errDarwinTopologyIncomplete` cuando no existe identidad hardware verificada. Los tests unitarios también cubren APFS/RAID, nodos/aristas desconocidos o ausentes, duplicados, ciclos y cancelación.

**Pendiente real:** validar una identidad de transporte estable, única y no ambigua (WWN/EUI/NGUID o serial con contexto válido) en equipos/discos físicos, completar la descomposición de filtros/RAID y probar hotplug/reconexión. No marcar `PhysicalLeaf` ni completar `PhysicalMedia` antes de esas pruebas. `Whole=true`, tamaño, BSD name, UUID de IOMedia y `IOBlockStorageDevice` genérico siguen siendo atributos de navegación, no identidad física. El reporte continúa `partial/blocked`, no prueba exclusividad ni ausencia de escritores y no autoriza apertura de discos ni ddrescue.

## Decisión técnica

El proveedor runtime usa APIs públicas de Darwin desde el proceso macOS, sin simular Linux ni ejecutar `diskutil`, `mount`, `system_profiler`, shell o comandos externos. El contrato común permanece en `internal/modules/diskinventory`; los adaptadores de plataforma se separan por OS. El runtime captura el grafo de cada Store, valida las propiedades tipadas y lo proyecta a `darwinRegistryNode`; `resolveDarwinRegistryGraph` ya consume esa proyección estructural y bloquea cuando falta identidad hardware verificable. `device_instance_id` seguirá procediendo de RegistryEntryID; la huella física solo podrá proceder del helper común tras validar una identidad de transporte estable y única. La proyección no convierte por sí sola un grafo completo en un inventario físico completo.

APIs usadas por la primera etapa implementada:

- Disk Arbitration: `DASessionCreate`, `DADiskCreateFromBSDName` y `DADiskCopyIOMedia`.
- IOKit: `IORegistryEntryGetRegistryEntryID`, `IORegistryEntryGetParentIterator`, `IOIteratorNext`, `IOObjectConformsTo`, `IORegistryEntryCreateCFProperty` y `IOObjectRelease`.
- Core Foundation: `CFStringCreateWithCString`, `CFStringGetCString`, `CFGetTypeID`, `CFStringGetTypeID` y `CFRelease`; `BSD Name` y `Content` se exigen como CFString y se convierten sin truncamiento.
- BSD: `stat(2)` para confirmar el origen de bloques y `getfsstat(MNT_NOWAIT)` para resolver el directorio destino al montaje más específico y obtener su fuente BSD.

APIs previstas para etapas posteriores, todavía no usadas por este slice: `DADiskCreateFromVolumePath`, `DADiskCopyDescription`, `DADiskCopyWholeDisk`, `IOServiceGetMatchingService(s)`, `IOBSDNameMatching`, `IORegistryEntryCreateCFProperties`, `IORegistryEntryGetParentEntry` y lectura tipada de CFBoolean/CFNumber para `Whole`/`Size`. El `GUID` EUI-64 sí se lee ya mediante `IORegistryEntrySearchCFProperty` y CFNumber.

Apple documenta que Disk Arbitration ofrece la descripción del disco, el BSD name y el IOMedia asociado. `DADiskCopyIOMedia` devuelve una referencia retenida que debe liberarse con `IOObjectRelease`; `DADiskCopyDescription` no garantiza que todas las claves existan para todos los dispositivos. Por eso, la ausencia de un campo no puede rellenarse con inferencias. Ver [DADiskCopyDescription](https://developer.apple.com/documentation/diskarbitration/dadiskcopydescription%28_%3A%29), [DADiskCopyIOMedia](https://developer.apple.com/documentation/diskarbitration/dadiskcopyiomedia%28_%3A%29), [DADiskCopyWholeDisk](https://developer.apple.com/documentation/diskarbitration/dadiskcopywholedisk%28_%3A%29) y [guía de Disk Arbitration](https://developer.apple.com/library/archive/documentation/DriversKernelHardware/Conceptual/DiskArbitrationProgGuide/ManipulatingDisks/ManipulatingDisks.html).

## Secuencia de captura y reglas de las API públicas

La etapa ejecutada hoy parte del directorio destino que indicó el técnico, pero todavía usa el BSD source del montaje para crear el objeto Disk Arbitration:

1. `native_darwin.go` resuelve el directorio al montaje más específico con `getfsstat(MNT_NOWAIT)`, valida que la fuente sea una ruta BSD local y conserva filesystem y modo read-only observados.
2. Si el filesystem es APFS, crea una sesión DASession y usa `DADiskCreateFromBSDName` + `DADiskCopyIOMedia` para obtener el objeto de la fuente BSD. No usa aún `DADiskCreateFromVolumePath`.
3. Si el objeto conforma a `AppleAPFSSnapshot`, sigue sus padres en `IOService` con límite de profundidad hasta hallar `AppleAPFSVolume`; si no lo encuentra, bloquea.
4. Desde el volumen exige la cadena de tres padres únicos: `AppleAPFSVolume` → `AppleAPFSContainer` → IOMedia sintetizado del contenedor → `AppleAPFSContainerScheme`.
5. Desde el scheme enumera **todos** los padres; cada uno debe conformar a IOMedia. Lee `BSD Name` con `IORegistryEntryCreateCFProperty`, exige CFString, conversión UTF-8 completa y nombre válido, rechaza duplicados y ordena la lista.
6. Libera DADiskRef, sesión CF, IOMedia, padres e iteradores en todos los caminos. Los errores de API, clases inesperadas, padres ambiguos, cancelación, límites y fallos de liberación dejan la enumeración incompleta.

Esto reproduce la navegación de `BLAPFSCreatePhysicalStoreBSDsFromVolumeBSD` de Apple `bless`: tres ascensos desde el volumen hasta el ContainerScheme y un iterador sobre todos sus padres IOMedia. La referencia de Apple también normaliza primero `AppleAPFSSnapshot` hacia su volumen. La clase `AppleAPFSVolume` está utilizada por el código Apple de `libfs` al identificar APFS. Ver [Apple bless — BLAPFSUtilities.c](https://github.com/apple-oss-distributions/bless/blob/master/libbless/APFS/BLAPFSUtilities.c) y [Apple libfs — FSFormatName.c](https://github.com/apple-oss-distributions/libfs/blob/main/FSFormatName.c).

**Estado del backing físico:** el grafo de cada Physical Store ya se proyecta a `darwinRegistryNode` mediante la whitelist explícita y `resolveDarwinRegistryGraph` recibe esa proyección. Lo que sigue sin resolverse es la identidad del medio físico y, por tanto, la aptitud de rescate: no se convierten los Stores en `PhysicalMedia` ni en hojas físicas. CI #1179 observó en Intel un provider AHCI sin Vendor Name ni GUID a pesar de Product/Revision/Serial válidos; en Apple Silicon, el provider VirtIO no publicó Vendor/Product/Revision/Serial/GUID/EUI utilizables. En ningún caso se genera huella desde un serial aislado ni se interpreta un provider virtual como disco físico.

Los BSD names son selectores de navegación temporales, no identidades persistentes. No se usa `MediaUUID`, `VolumeUUID`, capacidad, modelo, `Whole=true`, NSID ni la identidad del controlador como sustituto de identidad física. El header público de Apple confirma además que `IOMedia.Content` describe el contenido del medio y no su hardware.

Apple documenta que DADiskCopyDescription puede no incluir las mismas claves en todos los dispositivos, incluso dentro de una misma familia. El adaptador debe tratar cada propiedad como opcional y tipada: no convertir una clave ausente, un tipo Core Foundation inesperado o una cadena vacía en identidad inferida. Ver [guía oficial de Disk Arbitration](https://developer.apple.com/library/archive/documentation/DriversKernelHardware/Conceptual/DiskArbitrationProgGuide/ManipulatingDisks/ManipulatingDisks.html), [DADiskCopyIOMedia](https://developer.apple.com/documentation/diskarbitration/dadiskcopyiomedia%28_%3A%29) y [IORegistryEntryCreateCFProperties](https://developer.apple.com/documentation/iokit/1514310-ioregistryentrycreatecfpropertie).

**Implicación de implementación:** el probe NVMe experimental ya está conectado al recorrido read-only de Physical Stores APFS del destino. La señal `NamespaceID` sigue siendo empírica y específica de `IOEmbeddedNVMeBlockDevice`; solo se conserva para una única IOMedia completa. Identify Namespace se solicita únicamente con el NSID observado y dentro de NN del mismo provider. NN puede valer `0xFFFFFFFE` como cota numérica, aunque ese mismo valor y `0xFFFFFFFF` se rechazan como NSID individuales. La siguiente etapa es validar la respuesta en SSD/controladoras físicos y medir estabilidad tras desconexión/reconexión en Intel y Apple Silicon, con namespaces múltiples/no contiguos, APFS multi-store, RAID y bridges; el inventario sigue bloqueado para identidad física y rescate.
## Por qué no alcanza con `diskN` ni `DADiskCopyWholeDisk`

Los nombres BSD `diskN`/`diskNsM` se asignan dinámicamente; identifican una instancia conectada, no el medio de hardware de forma persistente. `DADiskCopyWholeDisk` permite pasar de una partición a su disco contenedor, pero no demuestra que ese objeto sea un disco físico independiente.

La documentación de Apple define `kIOMediaWholeKey` como un medio entero que puede representar un disco físico **o una réplica virtual**; `Whole=true` describe la geometría/representación, pero no demuestra que el medio sea hardware independiente. Además, `DADiskCopyWholeDisk` recorre padres hasta hallar un IOMedia con `Whole=true`, pero no valida la identidad del transporte. Ver [kIOMediaWholeKey](https://developer.apple.com/documentation/kernel/kiomediawholekey) y [DADisk.c de Apple](https://github.com/apple-oss-distributions/DiskArbitration/blob/master/DiskArbitration/DADisk.c).

La familia IOKit Storage modela medios, particiones, volúmenes RAID y filtros de almacenamiento. El grafo puede tener relaciones uno-a-uno, uno-a-varios, varios-a-uno o varios-a-varios; los objetos sintetizados y los conjuntos RAID deben recorrerse hasta sus dispositivos físicos subyacentes. Ver [IOMedia y Filter Schemes](https://developer.apple.com/library/archive/documentation/DeviceDrivers/Conceptual/IOKitFundamentals/Families_Ref/Families_Ref.html).

**Regla del adaptador:** `Whole=true` y `DADiskCopyWholeDisk` sirven para navegación, nunca como prueba final de medio físico. Debe seguirse el grafo hasta todos los dispositivos físicos de transporte y comprobar identidades de hardware independientes. Si un edge, provider, serial o relación queda sin resolver, el resultado es `blocked`.

## Caso APFS: resolver Physical Stores, no el disco sintetizado

APFS es el caso crítico para macOS. Un contenedor importa uno o más *Physical Stores* y exporta volúmenes. Su *Container Reference disk* es un disco entero sintetizado para identificación y **no tiene almacenamiento propio**; no sirve como identidad física. Un Physical Store tampoco tiene por qué ser una partición convencional: puede ser, por ejemplo, un AppleRAID Set. Ver [manual macOS `diskutil(8)`, sección APFS](https://man.freebsd.org/cgi/man.cgi?apropos=0&manpath=macOS+26.7&query=diskutil&sektion=8).

La representación documentada por el código abierto de Apple `bless` es:

```text
IOMedia (Physical Store 1) ─┐
                            ├─ AppleAPFSContainerScheme
IOMedia (Physical Store 2) ─┘          │
                                      IOMedia (whole disk sintetizado)
                                                │
                                      AppleAPFSContainer
                                                │
                                      IOMedia (volumen APFS)
```

La función de Apple `BLAPFSCreatePhysicalStoreBSDsFromVolumeBSD`:
1. localiza el IOMedia del volumen por su BSD name;
2. verifica que sea un objeto APFS;
3. recorre la jerarquía del volumen hacia `AppleAPFSContainerScheme`;
4. enumera los IOMedia padres de ese scheme y recoge todos los BSD names de Physical Stores.

Fuente de referencia: [Apple Open Source — bless, BLAPFSUtilities.c](https://github.com/apple-oss-distributions/bless/blob/master/libbless/APFS/BLAPFSUtilities.c), función `BLAPFSCreatePhysicalStoreBSDsFromVolumeBSD`. Es una referencia de implementación para estudiar el grafo, no una biblioteca que SOPTRAZ ejecute.

Para un volumen APFS, el proveedor debe:
- identificar el contenido APFS desde las propiedades del IOMedia, no inferirlo por el nombre `diskN`;
- resolver **todos** los Physical Stores del contenedor;
- resolver cada Physical Store hasta sus componentes de hardware; un Store puede ser un AppleRAID Set, por lo que no se puede detener en su BSD name;
- deduplicar por identidad física, no por el identificador sintetizado del contenedor;
- bloquear si el contenedor, un Store o un RAID no puede vincularse completamente a los medios físicos finales.

Chromium también identifica las distintas capas APFS mediante los UUID de `MediaContent` (Physical Store, Container, Volume/Snapshot) y recorre propiedades del árbol IOKit; es una segunda referencia práctica para reconocer tipos de nodo, no una prueba de identidad física. Ver [Chromium, drive_info_mac.cc](https://chromium.googlesource.com/chromium/src/+/HEAD/base/files/drive_info_mac.cc).

## Referencia de implementación para enumerar Physical Stores APFS

El código abierto de Apple `bless` contiene una rutina de referencia, `BLAPFSCreatePhysicalStoreBSDsFromVolumeBSD`, que concreta la navegación desde un volumen APFS hasta todos sus Physical Stores:

1. Resolver el BSD name a un objeto IOMedia y comprobar que el objeto pertenece a la clase de volumen APFS que espera el sistema.
2. Seguir tres relaciones de padre en `kIOServicePlane`: volumen → `AppleAPFSContainer` → IOMedia sintetizado del contenedor → `AppleAPFSContainerScheme`.
3. Ejecutar `IORegistryEntryGetParentIterator` desde `AppleAPFSContainerScheme` y enumerar **todos** los IOMedia padres, no solo el primero.
4. Exigir que cada elemento devuelto sea IOMedia y que su propiedad BSD name exista, sea de tipo CFString, se convierta sin truncamiento y pase la validación de nombre. Cualquier rama o elemento inesperado bloquea.
5. Liberar cada IOMedia de padre, el iterador, el scheme y el volumen en todos los caminos de salida.

Apple `bless` devuelve los BSD names de los Physical Stores, no una identidad de hardware ni permiso de rescate. SOPTRAZ debe tratar ese paso solo como la primera mitad de la resolución: cada Store debe seguirse hasta sus proveedores físicos. Si un Store corresponde a RAID, deben enumerarse todos sus miembros; si no se puede descomponer o falta un miembro, la topología queda incompleta.

### Reconocimiento de capas APFS

Chromium consulta `kIOMediaContentKey` para reconocer los tipos de contenido APFS. La referencia pública documenta estos valores:

| Capa | Valor de `Content` |
|---|---|
| Physical Store | `7C3457EF-0000-11AA-AA11-00306543ECAC` |
| Container | `EF57347C-0000-11AA-AA11-00306543ECAC` |
| Volume o snapshot | `41504653-0000-11AA-AA11-00306543ECAC` |

Son identificadores del **tipo de contenido** del objeto IOMedia. No son seriales, WWN, UUID de hardware ni huellas para comparar dos discos. El valor debe leerse como CFString con comparación case-insensitive y tipo estricto; si falta o tiene otro tipo, no se infiere la capa por el nombre `diskN`.

Un `AppleAPFSSnapshot` debe normalizarse primero a su volumen APFS padre antes de solicitar Physical Stores. La referencia de Apple `BLAPFSSnapshotToVolume` recorre padres hasta hallar el objeto de volumen; si no lo encuentra, devuelve error. SOPTRAZ debe hacer lo mismo con límites, ciclo detectado, cancelación y liberación de cada referencia.

### Resolución del provider: no confundir el bloque genérico con hardware

La siguiente fase debe seguir los providers hasta el transporte real, no detenerse en la primera clase que parece relacionada con almacenamiento:

- Apple describe `IOMedia` como una abstracción de medio de acceso aleatorio que puede representar medios reales o virtuales, particiones y superset como RAID. `Whole=true` puede describir un disco físico **o una réplica virtual**; no es un criterio físico suficiente. Ver [IOMedia.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOMedia.h).
- `IOBlockStorageDevice` implementa un protocolo genérico de bloques independiente de SCSI/ATA/USB y reenvía operaciones a su provider, denominado *Transport Driver*. El driver genérico consulta su provider `IOBlockStorageDevice`; el provider concreto puede ser una subclase específica del transporte. Por eso `IOBlockStorageDevice` es un puente/capa, no el leaf físico. Ver [IOBlockStorageDevice.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOBlockStorageDevice.h) y [IOBlockStorageDriver.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOBlockStorageDriver.h).
- La familia define `Device Characteristics` como diccionario con `Vendor Name`, `Product Name`, `Product Revision Level` y `Serial Number`; el código de `IOBlockStorageDriver` consulta ese diccionario en su provider inmediato. El servicio Disk Arbitration de Apple localiza el primer antecesor que conforma a `IOBlockStorageDevice` mediante un iterador recursivo en `IOService`, y lee allí Device/Protocol Characteristics. SOPTRAZ ahora valida `IOObjectConformsTo`, asocia el provider único más cercano a cada driver y consulta CFDictionary/CFString solo en nodos `IOBlockStorageDevice`. En Intel CI #1166 Vendor Name estuvo ausente aunque modelo, revisión y serial estaban disponibles; el normalizador rechazó la huella serial. Ver [DADisk.c](https://github.com/apple-oss-distributions/DiskArbitration/blob/main/diskarbitrationd/DADisk.c), [IOStorageDeviceCharacteristics.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOStorageDeviceCharacteristics.h) y [IOBlockStorageDriver.cpp](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOBlockStorageDriver.cpp).
- `Protocol Characteristics` expone `Physical Interconnect` y `Physical Interconnect Location`. SOPTRAZ ya captura esos campos como CFString tipados; la cadena `Virtual Interface` identifica almacenamiento presentado como dispositivo, pero no físico en realidad (por ejemplo archivo o RAM). Esa señal debe bloquear; un campo ausente queda como desconocido y no demuestra hardware. Ver [IOStorageProtocolCharacteristics.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOStorageProtocolCharacteristics.h).
- La API pública `IOObjectGetClass(io_object_t, io_name_t)` permite obtener la clase concreta de cada objeto; `IORegistryEntryGetParentIterator` permite seguir todas las ramas en lugar de asumir un único padre. Estas APIs ya se usan en `native_darwin_classgraph.go`; el colector limita 32 niveles, 256 nodos y 1.024 aristas, detecta ciclos y conserva relaciones compartidas. Ver [IOKitLib.h](https://github.com/apple-oss-distributions/IOKitUser/blob/main/IOKitLib.h).
- Disk Arbitration busca además la propiedad `GUID` desde ese objeto usando `IORegistryEntrySearchCFProperty`, `kIORegistryIterateParents | kIORegistryIterateRecursively` y el plano `IOService`; su fuente pública la denomina EUI-64, convierte un CFNumber con `kCFNumberSInt64Type` y publica ocho bytes en orden de red. SOPTRAZ replica la búsqueda tipada (CFNumber + conversión SInt64), pero guarda el valor solo en memoria, lo redacta en `String/GoString` y el CI expone únicamente `device_guid_present`, `device_guid_valid` y `eui_fingerprint_available`. El colector IOMedia captura ahora `UUID` como CFString opcional y el smoke expone únicamente `uuid_present`/`uuid_valid`, nunca el valor. En Intel CI #1166 `GUID` estuvo ausente, por lo que no hubo candidato EUI; tampoco se infiere desde el serial o el modelo. Ver [DADisk.c de Apple](https://github.com/apple-oss-distributions/DiskArbitration/blob/main/diskarbitrationd/DADisk.c) y [IOKitLib.h](https://github.com/apple-oss-distributions/IOKitUser/blob/main/IOKitLib.h).


**Regla de diseño:** cada Store debe expandirse como grafo completo, conservar todas las ramas y clasificar cada nodo por clase y propiedades tipadas. `IOBlockStorageDevice`, `IOBlockStorageDriver`, `IOPartitionScheme`, AppleRAID, filtros y medios virtuales no se marcan como físicos por nombre ni por `Whole=true`. El `GUID` EUI-64 del provider es solo una identidad candidata; `IOMedia.UUID` es una propiedad opcional de la capa media, capturada solo como diagnóstico, y en medios de partición GPT puede ser el GUID de la partición: antes de aceptar un `PhysicalLeaf` debe comprobarse que no identifica una interfaz virtual, un medio sintetizado o múltiples dispositivos, y que permanece estable al reconectar. Solo un endpoint de transporte identificado, con identidad estable no ambigua y capacidad verificada, puede alimentar `PhysicalLeaf`. Si una ruta termina en clase desconocida, provider virtual, identidad ausente o rama no recorrida, la topología completa queda bloqueada.

#### Observaciones verificadas en CI #1152 (no equivalen a hardware de laboratorio)

El paso `Inspect APFS provider class graph (read-only)` ejecutó `TestDarwinNativeAPFSProviderClassGraphSmoke` en los dos runners macOS. En ambos encontró un Store APFS y 15 nodos de IORegistry; los ciclos no se activaron y todas las referencias se liberaron.

- **macOS ARM64:** la rama principal de almacenamiento incluyó `IOBlockStorageDriver → AppleVirtIODiskStorageDevice → AppleVirtIOStorageDevice → AppleVirtIOPCITransport`, además de clases de plataforma ARM/PCI. El prefijo VirtIO deja claro que no se debe presentar esta observación como evidencia de un SSD físico expuesto directamente.
- **macOS Intel:** la cadena observada incluyó `IOBlockStorageDriver → IOAHCIBlockStorageDevice → AppleAHCIDiskDriver → IOAHCIDevice → AppleAHCIPort → AppleAHCI`, además de ACPI/PCI. Esta salida solo identifica las clases/relaciones publicadas por el runner; no certifica por sí sola un disco físico, ni una identidad persistente.
- El smoke registra clases, aristas e indicadores booleanos de presencia/validez, nunca BSD names, seriales, WWN, valores GUID/EUI, NGUID ni RegistryEntryID. No lee ni abre bloques; no escribe ni llama a ddrescue.


**CI #1166 (SHA `4e101a36aaa8eab807d20c1df10d66a671388f8c`):** Intel terminó con `gofmt`, `go vet`, probe ACL, smoke del grafo/provider y suite Go aprobados. El smoke informó `vendor_present=false`, `device_guid_present=false`, `product_valid=true`, `revision_valid=true`, `serial_valid=true`, `protocol_dictionary_valid=true`, `interconnect_valid=true` y `location_valid=true`; no produjo candidato EUI ni huella serial. Windows, Ubuntu, race detector, fuzzing/auditoría e higiene también aprobaron. En el último sondeo Apple Silicon seguía en cola; esta matriz no se cuenta como 7/7.

La matriz CI #1152 terminó **7/7 aprobada** sobre `beea645952548571a49d7506d9099798bb890462`. Esta evidencia valida la ruta de enumeración y el comportamiento del colector en ambos entornos CI. No sustituye una prueba con almacenamiento físico, APFS multi-store, Fusion Drive, AppleRAID, USB bridge, NVMe/SATA real, hotplug ni identidad estable tras reconexión.

#### CI #1178 — proyección estructural en Intel, ARM64 sin runner

En la cabeza `20194f8874d54f474f5e220f23493ae8147b998a`, el smoke Intel ejecutó y aprobó la proyección del Physical Store: `nodes=3`, `edges=2`; el grafo nativo tenía 15 nodos y no presentó ciclos. El provider AHCI no publicó Vendor Name ni GUID; Product Name, revision y serial fueron válidos, pero el serial aislado no creó una huella. Por diseño, la resolución física permaneció bloqueada. El job `macos-latest` concluyó `cancelled`, `runner_id=0`, `runner_name` vacío y `steps=[]`; no hay logs de ejecución ARM64. Esta cancelación no demuestra un fallo de código, pero la matriz no se considera 7/7 ni valida ARM64 en esta cabeza.

#### CI #1179 — proyección Intel + Apple Silicon validada, sin hardware físico

La CI #1179 aprobó **7/7 grupos** sobre el SHA documental `e7906f256b29dc61ca3ed4f0c1a7b32bf6ba2e3a`: Ubuntu, Windows, macOS Intel, macOS Apple Silicon, Race Detector, fuzzing/auditoría e higiene ([run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46957093176)). Ambos runners macOS completaron gofmt, `go vet`, `TestDarwinNativeAPFSProviderClassGraphSmoke` y `go test -count=1 ./...`.

- **Intel:** el grafo nativo tuvo 15 nodos; la proyección APFS, 3 nodos y 2 aristas. Se observó `IOAHCIBlockStorageDevice` sobre la cadena AHCI/ACPI/PCI. Product Name, revision y serial fueron válidos, pero Vendor Name y GUID estuvieron ausentes; no se creó fingerprint a partir del serial aislado.
- **Apple Silicon:** el grafo nativo tuvo 15 nodos; la proyección, 3 nodos y 2 aristas. Se observó `AppleVirtIODiskStorageDevice` / VirtIO. `device_guid_present`, `eui_fingerprint_available`, `vendor_valid`, `product_valid`, `revision_valid` y `serial_valid` fueron false. Es una prueba ARM64 del código sobre almacenamiento virtual de GitHub Actions, no un ensayo de SSD NVMe físico en un Mac.

En ambos casos el resolvedor permaneció bloqueado por falta de identidad física verificada; no se completó `PhysicalMedia`, no se marcó `PhysicalLeaf` ni se autorizó rescate.

#### CI #1180 — matriz completa en Intel + Apple Silicon

CI #1180 terminó **7/7 jobs** sobre el SHA `e9e2c4ac32e145e004c4cee96463b373a1af43b2`: Ubuntu, Windows, macOS Apple Silicon, macOS Intel, Race Detector, fuzzing/auditoría e higiene ([run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46958913795)). Ambos runners macOS completaron el smoke de Physical Store/proyección y la suite Go. Apple Silicon volvió a exponer `AppleVirtIODiskStorageDevice`/VirtIO; es una comprobación ARM64 de software sobre almacenamiento virtual de CI, no un ensayo del SSD interno de un MacBook.

#### CI #1182 — fixture Embedded NVMe validada en ambas arquitecturas

CI #1182 aprobó **7/7 jobs** sobre el SHA `5f171a9425e76ffba0fe6126cfe2738d0d8b1424`: Ubuntu, Windows, macOS Apple Silicon, macOS Intel, Race Detector, fuzzing/auditoría e higiene ([run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46963117169)). Ambos runners macOS completaron smoke APFS/proyección y `go test -count=1 ./...`; las fixtures del provider Embedded NVMe están incluidas en esa suite. Apple Silicon observó VirtIO del runner; no se probó el SSD interno de hardware Apple real.
#### CI #1187 — parser offline NVMe integrado, sin captura nativa

CI #1187 aprobó **7/7 jobs** sobre SHA `d6dbc8ed3555a1b76047ad2f04494ba143b2953f`: Ubuntu, Windows, macOS Apple Silicon, macOS Intel, Race Detector, fuzzing/auditoría e higiene ([run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46967072898)). Los tests del parser y la CLI se ejecutaron en Windows y Apple Silicon además de los demás paquetes Go. El parser cubre LID `0x02` de 512 bytes, endianess, contadores de 128 bits, porcentajes reservados, sensores y salida JSON/texto. No prueba una llamada nativa ni hardware físico.

#### Provider Embedded NVMe: clase de transporte, no identidad

Hay equipos Apple Silicon donde el árbol IORegistry histórico muestra `IOEmbeddedNVMeBlockDevice` en la cadena de almacenamiento. Esa observación justifica una fixture específica, pero no permite asumir que todos los modelos ni todos los macOS publican esa clase. SOPTRAZ detecta la capacidad de bloques con `IOObjectConformsTo(..., "IOBlockStorageDevice")`; la lectura de la propiedad privada `NamespaceID`, en cambio, se restringe a la clase empírica `IOEmbeddedNVMeBlockDevice`.

La fixture añadida al colector verifica que `IOEmbeddedNVMeBlockDevice` se conserva como provider más cercano. La nueva captura conserva `NamespaceID` solo si ese provider tiene un único IOMedia completo en el grafo; cero, tipo incorrecto o múltiples medios eliminan la asociación. Una observación M1 publicada muestra `NamespaceID=1` en esa clase y su ruta a `IOBlockStorageDriver`/`IOMedia`, pero `smartctl` anuncia tres namespaces mientras el volcado muestra un solo provider. No acredita cobertura total ni estabilidad en macOS actual. **No afirma haber probado un Mac físico ni convierte el provider en `PhysicalLeaf`.**

#### Salud SMART e identidad de controlador/namespace son ámbitos independientes

`SMARTReadData` expone telemetría del controlador cuando el provider y su UserClient lo soportan; esto no identifica un namespace. La rama `feat/macos-nvme-controller-identify` usa `GetIdentifyData(NSID=0)` para Identify Controller desde el provider IOKit exacto y tiene una ruta experimental separada que pasa únicamente un NSID observado para Identify Namespace. El buffer de namespace se valida contra geometría/LBA antes de extraer NGUID/EUI; ambas huellas conservan scopes distintos y ninguna se asigna a un BSD disk ni se promueve a identidad física. `NN` es un límite superior, no un recuento de namespaces activos.

El diseño mantiene tres capacidades separadas:

- `StorageHealthCapability`: SMART/log/temperatura/horas/desgaste.
- `ControllerIdentityCapability`: fingerprint de controlador y NN, útiles solo para correlacionar el mismo provider/controlador.
- `NamespaceIdentityCapability`: NGUID/EUI/Namespace UUID en scope namespace, procedentes del probe experimental cuando la respuesta supera el parser; aún no son identidad física ni demuestran cobertura total del controlador.

Una coincidencia controller-scoped entre origen y destino bloquea la independencia, pero no demuestra que sea el mismo SSD ni el mismo namespace. Una no coincidencia tampoco demuestra independencia física. No ejecutar SMART enable/disable, self-tests, comandos de escritura, helper privilegiado ni desmontajes automáticos. Estas señales no desbloquean `PhysicalMedia`, `PhysicalLeaf`, exclusividad ni GNU ddrescue.

#### Interfaces IOKit SMART/NVMe: lo que se puede afirmar y lo que falta

Apple documenta para ATA una interfaz `IOATASMARTInterface` con `SMARTReadData` (estructura SMART de 512 bytes) y `GetATAIdentifyData` (IDENTIFY DEVICE de 512 bytes) como métodos distintos. La misma interfaz expone además operaciones que pueden alterar estado o escribir (SMART enable/disable, offline immediate y SMART write log); SOPTRAZ no debe exponer ni invocar esas operaciones. La implementación futura debe permitir una lista explícita de métodos de lectura y rechazar todo lo demás. Referencia: [Apple Developer — IOATASMARTInterface](https://developer.apple.com/documentation/iokit/ioatasmartinterface).

El adaptador CGo ahora compila contra los tipos del SDK macOS y fija con `_Static_assert` el tamaño de `NVMeIdentifyControllerStruct` (4096 bytes), la firma de `GetIdentifyData` y el offset del callback en la interfaz (48 bytes en el ABI de 64 bits validado junto con `SMARTReadData`). El acceso usa el plugin/UserClient IOKit, nunca offsets de vtable calculados a mano con `purego`. La implementación vuelve a localizar el BSD IOMedia, recorre sus padres y exige que el `RegistryEntryID` coincida exactamente con el provider elegido antes de invocar el método. El header de smartmontools sirve como referencia de estructura, pero no sustituye el SDK de Apple: [smartmontools — IONVMeSMARTInterface](https://www.smartmontools.org/static/doxygen/structIONVMeSMARTInterface.html).

El backend Darwin de smartmontools pasa el NSID de `nvme_pass_through` al tercer argumento de `GetIdentifyData`; el caller genérico construye además `CNS=0` para Identify Namespace, pero ese CNS no se pasa explícitamente a la interfaz Apple. El header de smartmontools describe el buffer como `nvme_id_ctrl per namespace`, por lo que la respuesta requiere validación en tiempo de ejecución y laboratorio físico. SOPTRAZ mantiene separadas las llamadas controller (`NSID=0`) y namespace (solo NSID observado); no invoca `GetLogPage` en esta ruta ni asigna NGUID/EUI al BSD name. Referencias: [smartmontools os_darwin.cpp](https://github.com/mirror/smartmontools/blob/master/os_darwin.cpp), [os_darwin.h](https://github.com/mirror/smartmontools/blob/master/os_darwin.h) y [nvmecmds.cpp](https://github.com/mirror/smartmontools/blob/master/nvmecmds.cpp).

El parser añadido en `internal/modules/smartreport/nvme_health_log.go` acepta exactamente 512 bytes del log LID `0x02`; convierte los contadores de 128 bits a cadenas decimales exactas, conserva temperaturas en Kelvin y los bytes de advertencia sin inferir un veredicto. La CLI `storage-report --format nvme-health-log` analiza un archivo local previamente adquirido. **No invoca `SMARTReadData`, `GetLogPage`, `GetIdentifyData` ni IOKit; no abre un dispositivo ni conoce el provider/NSID de origen.**

**Estado en la rama actual:** Identify Controller (`NSID=0`) y el probe experimental Identify Namespace siguen acotados al provider y NSID observados; no convierten sus datos en identidad física. AppleRAID parent graphs no distinguen miembro de spare, y AppleLVMGroup no publica el mapa de extents por volumen. Los findings `darwin_appleraid_member_roles_unresolved` y `darwin_applelvm_extent_mapping_unavailable` bloquean la afirmación de backing exacto incluso si la proyección estructural es completa. CI #1408 aprobó 7/7 y Desktop #79 4/4; continúa pendiente la validación en hardware real.

**Gates que siguen abiertos:** verificar en hardware real que `GetIdentifyData` devuelve la estructura Identify Namespace esperada para el NSID observado y que NGUID/EUI son estables. Repetir en Mac Intel y Apple Silicon actuales, varios namespaces, APFS multi-store, RAID/bridges y reconexión. Para AppleRAID se necesitan roles verificables de miembro/spare; para AppleLVM, un mapa verificable de extents por volumen. La ascendencia IOKit sola no proporciona ninguno de esos contratos; no se abre el UserClient exclusivo para suplirlos. No integrar self-tests, SMART enable/disable, escrituras, helpers privilegiados ni desmontajes automáticos. `GetIdentifyData` es síncrona y `context.Context` solo se comprueba antes/después.

# Investigación: topología de AppleRAID en el grafo IOKit

**Fecha:** 2026-12-05  
**Estado:** código Apple de referencia inspeccionado; tests de SOPTRAZ sintéticos. No se realizó una prueba con un Mac que tenga un RAID real.

## Cómo publica Apple los miembros y el medio agregado

El código abierto de Apple para AppleRAID permite reconstruir la orientación esperada de los enlaces del plano IOService:

1. AppleRAIDMember::start(provider) exige que el provider sea IOMedia, lo conserva como arTarget y arranca el servicio de miembro sobre ese medio.
2. AppleRAIDSet hereda de AppleRAIDMember. Por tanto, un set inferior puede ser a su vez miembro de otro set.
3. AppleRAIDSet::addMember(member) llama a this->attach(member): el set queda conectado a cada servicio de miembro que lo compone.
4. AppleRAIDSet::publishSet() crea un nuevo IOMedia agregado y llama a arMedia->attach(this) y registerService().
5. En consecuencia, el recorrido de padres desde un IOMedia agregado puede seguir la cadena IOMedia agregado → AppleRAIDSet → AppleRAIDMember → IOMedia proveedor; un set con varios miembros debe conservar todas las ramas de padres. Para RAID apilado, un AppleRAIDSet inferior puede aparecer como miembro del set superior.

Fuentes de Apple:
- [AppleRAID-Info.plist](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAID-Info.plist): el personality AppleRAIDMember consume IOMedia con Content Hints RAID.
- [AppleRAIDMember.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDMember.cpp): start(provider) fija el provider IOMedia.
- [AppleRAIDSet.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDSet.h): AppleRAIDSet hereda de AppleRAIDMember y conserva un array de miembros.
- [AppleRAIDSet.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDSet.cpp): añade los miembros y publica el IOMedia agregado.
- [AppleRAID.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAID.cpp): crea y registra sets Stripe, Mirror, Concat y grupos LVM.

## Clases que debe conservar la proyección

No basta con aceptar solamente el nombre abstracto AppleRAIDSet: los objetos concretos aparecen como:

- AppleRAIDMember
- AppleRAIDConcatSet
- AppleRAIDMirrorSet
- AppleRAIDStripeSet
- AppleLVMGroup

AppleLVMVolume deriva de IOMedia y se acepta por conformidad, incluso si la clase concreta es distinta; `Whole=true` no lo convierte en hardware físico. AppleLVMVolume mantiene sus propios extents y `lvMemberIndex`, mientras que AppleLVMGroup solo representa el grupo de miembros. La ascendencia estructural no identifica qué medios usa cada volumen lógico; runtime bloquea con `darwin_applelvm_extent_mapping_unavailable`. De forma análoga, `AppleRAIDSet::addMember` y `addSpare` conectan ambos tipos de padre y runtime bloquea con `darwin_appleraid_member_roles_unresolved`.

En PR #142 se añadió esta familia de clases al whitelist estructural de macOS. La proyección preserva los enlaces múltiples del set y los eslabones AppleRAIDMember → IOMedia; el resolver solo convierte en PhysicalMedia los medios que superan las puertas existentes de identidad verificada. Los tests cubren miembros intermedios, dos miembros, un set apilado sobre otro y el rechazo de un medio RAID sintético como disco físico único.

**Alcance de esos tests:** las fixtures verifican topología estructural, la aceptación de AppleLVMVolume como IOMedia y el fail-closed ante roles de miembros o mapas de extents desconocidos. No demuestran backing físico exacto ni reemplazan pruebas con RAID/LVM real.

## Por qué no se consulta AppleRAIDUserClient en el diagnóstico rutinario

El código abierto contiene una biblioteca de usuario y declara AppleRAIDGetListOfSets, AppleRAIDGetSetProperties y AppleRAIDGetMemberProperties, además de la propiedad AppleRAID-Members. Sin embargo, la biblioteca abre el servicio AppleRAID con IOServiceOpen y después invoca kAppleRAIDClientOpen. En el kernel, openController() llama a ucController->open(this) y devuelve kIOReturnExclusiveAccess cuando no puede obtener la apertura. El helper de Apple reintenta hasta 60 segundos ante ese estado.

Aunque las operaciones GetListOfSets/GetSetProperties/GetMemberProperties devuelven propiedades, el camino completo adquiere una apertura exclusiva del controlador y puede esperar. Además, que las declaraciones estén en el código fuente de Apple no garantiza que formen una API pública estable del SDK de macOS. SOPTRAZ no invoca actualmente esa biblioteca ni el UserClient.

Fuentes:
- [AppleRAIDUserLib.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.h): claves y declaraciones de consulta.
- [AppleRAIDUserLib.c](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.c): apertura del controlador, reintento y llamadas de lectura.
- [AppleRAIDUserClient.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserClient.cpp): openController() y métodos externos de consulta.
- [AppleRAIDUserClient.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserClient.h): tabla de métodos del UserClient.

## Pruebas requeridas antes de declarar soporte RAID macOS

- Stripe, Mirror y Concat de dos o más discos físicos.
- RAID degradado, miembro ausente, spare y set offline.
- RAID apilado (un set que sea miembro de otro set).
- APFS sobre un set RAID y APFS con varios Physical Stores.
- AppleLVMGroup/AppleLVMVolume: verificar en hardware real la relación entre extents de cada volumen y sus miembros; el grupo por sí solo no basta.
- Hotplug/reconexión, cambio de orden BSD y cambios de RegistryEntryID.
- Identidades duplicadas, ausentes o inestables y ramas IOKit truncadas.

Hasta completar esas pruebas, una rama RAID no resuelta debe mantener TopologyComplete=false, PhysicalMedia sin completar y la evaluación blocked. No se debe abrir el UserClient exclusivo, desmontar, pausar el RAID ni activar recuperación/ddrescue como parte del inventario.

## Límites que siguen después de descubrir los Stores

- `kIOMediaWholeKey=true` no demuestra que el objeto sea hardware: Apple documenta que puede representar un disco físico o una réplica virtual.
- `kIOMediaUUIDKey` es un UUID persistente del medio cuando existe, pero identifica un objeto de media; no sustituye una identidad de transporte validada para comparar hardware físico.
- `kIOMediaLeafKey` describe la posición del media en el árbol y puede verse afectada por filter-scheme drivers; tampoco prueba por sí sola que el nodo sea un disco físico.
- `BSD name`, UUID de volumen/APFS, `MediaUUID`, tamaño o modelo no bastan como identidad estable de hardware.
- Después de capturar cada grafo de Store todavía hay que integrarlo con `resolveDarwinRegistryGraph`, resolver todos los RAID/filtros hasta endpoints de transporte físicos, validar WWN/EUI/NGUID o serial contextualizado y demostrar unicidad/estabilidad; bloquear cuando quede una rama sin resolver o la identidad sea ambigua.

Referencias de implementación: [Apple Open Source — bless, BLAPFSUtilities.c](https://github.com/apple-oss-distributions/bless/blob/master/libbless/APFS/BLAPFSUtilities.c) y [Chromium, drive_info_apple.mm](https://chromium.googlesource.com/chromium/src/+/refs/tags/136.0.7103.46/base/files/drive_info_apple.mm). Referencias de propiedades: [kIOMediaUUIDKey](https://developer.apple.com/documentation/kernel/kiomediauuidkey), [kIOMediaWholeKey](https://developer.apple.com/documentation/kernel/kiomediawholekey) y [IOMedia.h de Apple](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOMedia.h).
### Propiedades ATA específicas: captura IDENTIFY de solo lectura añadida

El wrapper `darwinsmart.ReadATAIdentify(ctx, diskN)` usa `IOATASMARTInterface.GetATAIdentifyData` para solicitar exactamente 512 bytes al disco completo seleccionado. Verifica `outSize == 512`, borra el buffer si el tamaño no coincide y devuelve errores diferenciados para provider ausente, permisos, interfaz no disponible y respuesta malformada. No llama a SMART enable/disable, self-tests, logs de escritura, `SMARTReadData` ni otras operaciones de mantenimiento. La compilación comprueba la firma exacta del método contra `ATASMARTLib.h` del SDK macOS instalado mediante `scripts/dev/check-macos-smart-abi.sh`.

La captura no se integra todavía en `resolveDarwinRegistryGraph` ni produce `PhysicalLeaf`. El proveedor actual recibe un BSD name de disco completo seleccionado; para APFS multi-store aún hay que asociar cada provider con su IOMedia físico sin asumir que un BSD name de partición equivale a disco completo. La prueba de ABI solo valida el contrato de compilación, no que un SSD/bridge real exponga el UserClient ni que la llamada devuelva datos en cada modelo. [Apple — IOATASMARTInterface](https://developer.apple.com/documentation/iokit/ioatasmartinterface) · [Apple — GetATAIdentifyData](https://apple-docs.everest.mt/docs/iokit/ioatasmartinterface/1477777-getataidentifydata/)

### Propiedades ATA específicas: API Identify disponible, aún no integrada

El código abierto de Apple `IOATABlockStorageDevice` muestra que `Vendor Name` se incorpora al diccionario solo cuando `getVendorString()` devuelve una cadena; en `IOATABlockStorageDriver` de esa familia, `getVendorString()` devuelve `NULL`. La familia ATA publica por separado `device model`, `device revision` y `device serial` en `ATADeviceNub`. Esto explica por qué un provider puede omitir vendor; no demuestra que sea la implementación exacta del `IOAHCIBlockStorageDevice` observado en CI. No derivar vendor del modelo ni del controlador. Ver [IOATABlockStorageDevice.cpp](https://github.com/apple-oss-distributions/IOATABlockStorage/blob/main/IOATABlockStorageDevice.cpp), [IOATABlockStorageDriver.cpp](https://github.com/apple-oss-distributions/IOATABlockStorage/blob/main/IOATABlockStorageDriver.cpp) y [ATADeviceNub.cpp](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/ATADeviceNub.cpp).

Apple documenta `IOATASMARTInterface.GetATAIdentifyData` como una llamada que devuelve los 512 bytes de ATA IDENTIFY DEVICE: [IOATASMARTInterface](https://developer.apple.com/documentation/iokit/ioatasmartinterface). El backend Darwin de smartmontools obtiene la interfaz IOKit plug-in/UserClient y utiliza el método para la solicitud `ATA_IDENTIFY_DEVICE`: [backend Darwin](https://www.smartmontools.org/static/doxygen/os__darwin_8cpp_source.html). Esta vía es un **candidato read-only para un probe**, no una integración SOPTRAZ actual ni una garantía de que todos los dispositivos o bridges SATA/USB expongan el UserClient.

ATA IDENTIFY incluye un WWN de 64 bits en las palabras 108–111, pero no aceptar ese campo por mera presencia. Smartmontools comprueba que word 87 sea válido y que soporte WWN esté activo (`(word087 & 0xc100) == 0x4100`) antes de decodificarlo: [ata_get_wwn](https://github.com/smartmontools/smartmontools/blob/main/lib/atacmds.cpp). El código Apple `ATADeviceNub::publishVendorProperties` publica modelo, firmware/revisión y serial, pero no publica allí las palabras WWN. No ejecutar SMART enable/disable, self-tests ni comandos ATA de escritura como parte del probe. Si el método no está disponible o no devuelve un IDENTIFY coherente, la identidad queda ausente; no se cae a serial aislado ni a atributos IOMedia.

Referencias Apple adicionales: [ATADeviceNub.cpp](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/ATADeviceNub.cpp) y [IOATATypes.h](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/IOATATypes.h).

### Identify Controller y probe experimental de namespace en PR #142; identidad física pendiente

Apple publica la firma `IONVMeSMARTInterface.GetIdentifyData(void *interface, void *data, uint32_t inNamespace)`: [GetIdentifyData](https://developer.apple.com/documentation/iokit/ionvmesmartinterface/3521168-getidentifydata). La rama fija `inNamespace=0` para Identify Controller y pasa un `NVMeIdentifyControllerStruct` de 4096 bytes, validado contra el SDK por assertions de tamaño y firma. Su fingerprint tiene dominio separado `soptraz.nvme.controller.v1` y solo sirve para correlacionar controladores; nunca se extrae EUI/NGUID del buffer controller ni se usa como `stable_id` físico.

El probe experimental separado solicita Identify Namespace solo para un NSID observado bajo `IOEmbeddedNVMeBlockDevice`, ligado al mismo `RegistryEntryID` y a una IOMedia completa única del recorrido APFS del destino. Valida el NSID contra NN del mismo controller: `NN=0xFFFFFFFE` se admite como cota, pero `0xFFFFFFFE` y `0xFFFFFFFF` se excluyen como IDs individuales. No barre valores ni deriva NSID de `diskN`; no interpreta NN como conteo de namespaces activos.

La ruta Darwin de smartmontools declara el resultado controller como `struct nvme_id_ctrl *` y lo usa en esa ruta: [os_darwin.h](https://www.smartmontools.org/static/doxygen/os__darwin_8h_source.html) y [os_darwin.cpp](https://www.smartmontools.org/static/doxygen/os__darwin_8cpp_source.html). La interfaz Apple no recibe un argumento CNS separado, por lo que la respuesta namespace sigue siendo experimental y exige confirmación en hardware real.

La ruta Darwin de smartmontools declara el resultado como `struct nvme_id_ctrl *` y lo usa en la ruta de Identify Controller: [os_darwin.h](https://www.smartmontools.org/static/doxygen/os__darwin_8h_source.html) y [os_darwin.cpp](https://www.smartmontools.org/static/doxygen/os__darwin_8cpp_source.html). Eso respalda que el buffer controller no debe reutilizarse como Identify Namespace. Para llegar a un NSID real desde una IOMedia todavía se necesita una relación verificable del provider/transporte; no se asumirá NSID 1 ni se derivará desde `diskN`.

El estándar NVM Express 2.3 distingue identificadores de subsistema/controlador de identificadores globales de namespace, y ubica NGUID/EUI-64 en Identify Namespace; también contempla Namespace UUID en Namespace Identification Descriptor: [NVM Express Base Specification 2.3](https://nvmexpress.org/wp-content/uploads/NVM-Express-Base-Specification-Revision-2.3-2025.08.01-Ratified.pdf). El header consultado referencia un layout antiguo y expone `IEEE_EXTENDED_UID`; no asumir que expone todos los campos modernos (NGUID/Namespace UUID).

**Validación pendiente de namespace:** confirmar en SSD NVMe físicos la semántica de la respuesta no cero de `GetIdentifyData`, comprobar que geometría/NGUID/EUI correspondan al NSID observado y medir cobertura tras reconexión. Repetir en Apple Silicon e Intel, namespaces múltiples, APFS multi-store y bridges. Registrar solo presencia/validez y hashes de scope separado, nunca UID/serial crudos. Si el NSID no puede atribuirse inequívocamente, no sustituirlo por 1, NQN, serial de controlador, BSD name ni tamaño; conservar el bloqueo.

### Parsers offline de identidad por transporte

El paquete `internal/modules/diskinventory/identify.go` agrega parsers puros para respuestas de identificación ya adquiridas; no abre IOKit ni obtiene buffers desde el hardware.

- **ATA IDENTIFY DEVICE (512 bytes):** solo ofrece un candidato `scope=device` y `kind=wwn` cuando el word 87 satisface `(word87 & 0xc100) == 0x4100`. Los words 108–111 se decodifican como NAA/OUI/identificador de 36 bits; NAA reservado, dispositivo no ATA, tamaños incorrectos o soporte no confirmado dejan la identidad ausente. El fingerprint físico se calcula únicamente para este candidato de dispositivo.
- **NVMe Identify Controller (4 KiB):** conserva VID/SSVID/OUI y normaliza serial/modelo en memoria. Su fingerprint usa el dominio `soptraz.nvme.controller.v1` y sirve solo para correlacionar namespaces bajo un controlador; no es un `stable_id` de disco ni prueba transporte físico.
- **NVMe Identify Namespace (4 KiB):** lee NGUID en bytes 104–119 y EUI-64 en bytes 120–127, en orden big-endian. Prefiere NGUID y usa EUI-64 solo cuando NGUID está vacío. El resultado queda `scope=namespace`; su hash tiene un dominio distinto y no puede pasar por `physicalFingerprint()`.
- Los valores crudos se marcan `json:"-"` y `String`/`GoString` los redactan, incluidos `IOMedia.UUID` y buffers Identify. Los parsers no evalúan salud ni marcan `PhysicalLeaf`; el único probe nativo usa NSID observado. Fuzz targets independientes cubren ATA, NVMe Namespace, layout de respuesta namespace, NVMe Controller y VPD SCSI; se prueban tamaños, layouts, scopes y redacción.

La distinción sigue siendo deliberada: el estándar NVMe asigna EUI-64 y NGUID al **namespace**, mientras Identify Controller describe el controlador y el límite superior del rango de NSID válidos `NN`. SOPTRAZ consulta Identify Controller con `NSID=0` y ejecuta por separado un probe experimental Identify Namespace para IDs observados; el parser rechaza respuestas de layout incompatible. La cobertura total, estabilidad de IDs y relación física definitiva siguen pendientes de pruebas de banco.

## Identidad física y privacidad

Orden de preferencia para una identidad de hardware:

1. WWN/EUI/NGUID o Namespace UUID definido por el transporte y expuesto en la identidad del **medio/namespace** correcto. En NVMe, distinguir expresamente Identify Namespace de Identify Controller.
2. Número de serie de hardware expuesto por el árbol del medio, acompañado por vendor/model y contexto de transporte; un serial de controller no identifica cada namespace.
3. GUID de dispositivo solo cuando se haya demostrado con pruebas de modelos/transportes que identifica el medio físico y no una partición, filesystem, volumen APFS o contenedor sintetizado.

No usar `MediaUUID`, `VolumeUUID`, UUID APFS ni BSD name como identidad física. Una identidad ausente, nula, placeholder, duplicada o distinta entre dos lecturas bloquea la evaluación; no caer a nombre de dispositivo, tamaño, bus path o capacidad como sustituto.

`IORegistryEntryGetRegistryEntryID` puede proporcionar el identificador local de instancia: Apple documenta que es global a las tareas, pero válido solo hasta reiniciar la máquina. Se usa únicamente como `device_instance_id`; nunca reemplaza la huella de hardware. [Referencia de Apple](https://developer.apple.com/documentation/iokit/1514719-ioregistryentrygetregistryentryi).

La huella reportada será un SHA-256 determinista con separación de dominio y normalización. Esto es pseudonimización, no anonimización: permite correlacionar informes y se debe tratar como dato sensible. No se publican seriales originales ni rutas completas.

## Destino y montajes

- Para el directorio destino, usar `DADiskCreateFromVolumePath` o `statfs(2)` y validar que el montaje resultante sea local y que su fuente pueda mapearse a medios.
- Para la enumeración global de montajes, usar `getfsstat(2)`/`getmntinfo(3)`; contrastar cada BSD source con su IOMedia y el medio completo.
- Para detectar si el origen o alguna partición está montada, no basta con comparar cadenas `diskN`: mapear cada fuente de montaje al árbol físico y comparar el conjunto de medios.
- APFS con varios Physical Stores solo se acepta cuando se resolvieron todos los stores y componentes. Network, disk images, synthesized media, CoreStorage legado, RAID desconocido o filesystem sin source legible se bloquean.
- El reporte distingue montado en la tabla de montajes consultada, uso/dependencia observada y exclusividad no demostrada. No se promete ausencia de escritores ni se confunde un snapshot con un dispositivo físico.

Apple describe `getfsstat(2)` como la llamada que devuelve los sistemas de archivos montados y sus `statfs`, `f_mntonname`, `f_mntfromname` y `f_fstypename`: [getfsstat(2)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/getfsstat.2.html).

## Límites de seguridad y salida

El primer proveedor será read-only:
- no llama a `DADiskUnmount`, `DADiskMount`, eject ni callbacks de aprobación que cambien el estado;
- no abre `/dev/diskN` para leer/escribir ni solicita exclusividad;
- no usa `diskutil`, shell, AppleScript o procesos auxiliares;
- no repara, no desmonta, no desactiva swap y no reserva espacio;
- libera cada `CFTypeRef` e `io_object_t` exactamente una vez; impone cotas al número de nodos y al tiempo total, y devuelve timeout/partial si una consulta no finaliza;
- vuelve a comprobar la identidad en una futura fase inmediatamente antes de abrir el dispositivo, pero esa fase no está habilitada.

La salida inicial macOS permanecerá en `review_required` incluso si se pudo resolver la topología. La capa actual de SOPTRAZ no tiene apertura exclusiva read-only, comprobación de escritores, medición de espacio ni GNU ddrescue.

## Pruebas de aceptación antes de declarar soporte macOS

1. Apple Silicon y Mac Intel, runners nativos y pruebas de equipo real.
2. Disco SATA/NVMe externo, unidad USB con puente SATA/NVMe, varios fabricantes y serial ausente/duplicado.
3. APFS de un solo Store, APFS con dos Stores/Fusion, volumen cifrado/FileVault y snapshots; comprobar que el contenedor sintetizado no se reporta como medio.
4. AppleRAID/RAID set como Physical Store: resolver todos los componentes o bloquear.
5. HFS+, exFAT y APFS para el destino; filesystem de red, disk image y almacenamiento virtual deben bloquear.
6. Disco origen con particiones montadas, origen sin montar, fuente de swap, desconexión/reconexión, cambio de orden `diskN`, desaparición durante la captura y permisos insuficientes.
7. Comparar el mapa obtenido con `diskutil list -plist` únicamente como herramienta de laboratorio/manual de referencia; SOPTRAZ no invoca `diskutil` en runtime.
8. Confirmar que errores de API, campos ausentes, ciclos, padres múltiples, contenedor/store desconocido y límites excedidos resulten `blocked`, nunca `review_required`.

**Estado de implementación:** el probe de montajes ya existe, pero no equivale a soporte de inventario físico. Mientras no se resuelvan los Physical Stores/RAID y las identidades de hardware en IOKit, `disk-inventory` permanece `partial/blocked` en macOS y nunca puede devolver `review_required`.


### Captura del grafo del dispositivo origen — observación read-only

El provider Darwin ahora captura también el grafo de padres IOKit del BSD media indicado como origen, no solo los Physical Stores APFS del destino. Registra contadores estructurales, valida que la raíz del grafo sea el IOMedia solicitado, observa la propiedad Whole y la capacidad cuando están presentes y proyecta las relaciones de almacenamiento dentro de los límites de nodos y aristas ya definidos.

La detección de candidatos ATA compara el RegistryEntryID de la raíz con cada endpoint elegido. Si el técnico selecciona una partición, el disco completo antecesor puede aparecer como candidato, pero la partición nunca se etiqueta erróneamente como el disco origen. La salida no contiene seriales, WWN, buffers IDENTIFY ni nombres BSD crudos.

**Esto no completa el inventario:** Whole=true sigue siendo una propiedad de IOMedia, no una prueba de hardware físico; el candidato ATA es solo una ruta posible hacia la API, no una lectura. No se invoca ReadATAIdentify, no se genera PhysicalMedia, no se marca SourceWholePhysicalDisk, no se prueba exclusividad o independencia y la evaluación continúa partial/blocked. La siguiente puerta es vincular el RegistryEntryID del endpoint con una lectura nativa revalidada contra el mismo provider para evitar una carrera de sustitución, y solo después evaluar la identidad ATA validada con ensayos físicos.


### Revalidación del provider ATA por RegistryEntryID

El paquete Darwin SMART incorpora `ReadATAIdentifyForProvider(ctx, diskN, expectedRegistryEntryID)`. A diferencia de la API histórica que busca cualquier ancestro SMART-capable, esta variante requiere un RegistryEntryID no nulo, vuelve a resolver el BSD name y solo acepta el objeto IOKit cuyo ID coincide exactamente con el esperado. La misma referencia de servicio queda retenida hasta completar `GetATAIdentifyData`; si el provider desapareció, cambió, no puede identificarse o ya no es SMART-capable, la llamada devuelve `ErrProviderChanged` y no prueba otro provider.

La API es una primitiva de captura read-only y está cubierta por validaciones comunes de ID, nombre de dispositivo y cancelación. **Todavía no está conectada al inventario ni al flujo de rescate**: primero faltan pruebas físicas para confirmar que el provider seleccionado por el grafo de almacenamiento coincide con el objeto SMART-capable en cada familia ATA/SATA. El contrato no convierte RegistryEntryID (válido solo dentro de la sesión de arranque) en identidad de hardware, no crea `stable_id` y no cambia el estado macOS `partial/blocked`.


### Captura ATA IDENTIFY fijada al provider — primer recorrido conectado

El inventario Darwin selecciona candidatos ATA completos a partir de los grafos IOKit y reúne primero los candidatos de todos los APFS Physical Stores del volumen destino. Antes de emitir lecturas, elimina duplicados que representan exactamente el mismo par de objetos IOMedia/provider, validado mediante sus `RegistryEntryID` de instancia y el mismo BSD name/capacidad dentro de una sola operación de inventario. Si dos grafos asignan datos incompatibles al mismo objeto, se omite la captura y se agrega un blocker.

La deduplicación es deliberadamente local a esa operación: los `RegistryEntryID` son handles de navegación de la sesión de arranque, no identidades persistentes ni prueba de que dos objetos IOKit distintos sean hardware diferente. Solo se evita releer el mismo objeto IOKit observado varias veces; aliases o rutas de multipath con objetos distintos no se colapsan por tamaño, nombre o semejanza.

Luego cada candidato único se lee una sola vez con `ReadATAIdentifyForProvider`, fijando el `RegistryEntryID` exacto del provider: si el dispositivo cambió, desapareció o el objeto ya no coincide, la lectura queda fallida y no se busca otro provider. El buffer de 512 bytes se procesa en memoria con el parser ATA existente. Solo se conserva un fingerprint SHA-256 del WWN device-scope cuando word 87 confirma validez y soporte; no hay fallback a serial, modelo, BSD name ni GUID. El buffer crudo se borra tras el parseo y los mensajes muestran únicamente contadores de candidatos, lecturas, respuestas malformadas y WWN válidos. Los fingerprints permanecen como observaciones internas y no se publican en el reporte.

**Límite deliberado:** esta conexión todavía no promueve IOMedia a `PhysicalLeaf`, no rellena `PhysicalMedia` y no permite `review_required`. Falta usar los fingerprints para resolver todas las ramas de APFS/RAID, probar unicidad y estabilidad en hardware real y comprobar origen/destino en la misma captura. La CI prueba compilación, contrato, parser y política; no demuestra que un SSD o bridge real exponga la interfaz ATA SMART.


### Comparación positiva de WWN entre origen y destino

Se agrega una comprobación conservadora sobre fingerprints ATA device-scope capturados por provider fijado. En APFS, compara la raíz del disco completo origen con los medios observados debajo de todos los Physical Stores enumerados. Para destinos locales no-APFS reconocidos como HFS+, exFAT/FAT o NTFS, inspecciona el BSD device del montaje mediante el mismo recorrido IOKit acotado y utiliza sus observaciones de medios completos. Si el WWN pseudonimizado del origen coincide con cualquiera de los medios observados bajo el destino, SOPTRAZ agrega el blocker `darwin_source_destination_ata_wwn_match`. El mensaje no expone el fingerprint ni los identificadores crudos.

La captura no abre los dispositivos ni modifica montajes. Se propaga la cancelación; un nombre BSD inválido, un error de IOKit o la falta del inspector produce un blocker específico. El resultado es una observación parcial del grafo, no una certificación de topología: RAID, filtros, capas sintetizadas y componentes no expuestos pueden quedar fuera.

La ausencia de coincidencia no se interpreta como independencia. Un destino con otra huella, sin WWN, con identidad no soportada o con captura incompleta sigue bloqueado por topología no resuelta. Esta comparación es una detección de solapamiento positivo, no una certificación de medios independientes: quedan pendientes transportes NVMe/SCSI, RAID/filtros, destinos no locales y pruebas físicas de estabilidad/unicidad.

### Parser offline de SCSI VPD page 0x83

El comando `soptraz scsi-vpd-report --input captura-vpd83.bin [--json]` analiza una respuesta binaria completa de Device Identification VPD page 0x83. Valida el código de página, longitud declarada, límites de todos los descriptores, bits reservados, code set y asociación. Conserva por separado el ámbito de cada descriptor: unidad lógica, puerto destino o dispositivo destino; también conserva PIV/Protocol Identifier, tipo de designator y longitud.

Los valores identificadores se descartan durante el parseo y no aparecen en TXT/JSON. No se generan fingerprints ni `stable_id`, no se crea `PhysicalMedia` y la salida mantiene `physical_identity_verified=false`. En particular, un NAA/EUI asociado a una unidad lógica puede identificar un LUN virtual creado por un RAID; no prueba el medio físico subyacente ni su independencia.

La captura es offline: SOPTRAZ no envía INQUIRY, no abre un dispositivo SCSI, no solicita acceso exclusivo ni quiesce drivers. La ruta nativa SCSI/SAS en macOS permanece fuera de alcance hasta demostrar una API segura sin alterar el acceso del sistema y realizar pruebas con hardware directo, bridges y RAID.
