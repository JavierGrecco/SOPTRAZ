# Diseño del adaptador nativo de almacenamiento para macOS

**Estado:** el proveedor runtime Darwin sigue parcial en cuanto a identidad física y aptitud de rescate, pero la **proyección estructural del grafo ya está implementada**. `getfsstat(MNT_NOWAIT)` observa montajes; Disk Arbitration/IOKit comprueba ascendencia; `native_darwin_apfs.go` enumera Physical Stores; `native_darwin_store_graph.go` captura las ramas IOService y propiedades tipadas; `native_darwin_projection.go` las proyecta a `darwinRegistryNode` mediante una whitelist explícita que incluye `IOGUIDPartitionScheme`. La proyección conserva relaciones APFS/RAID/particiones, valida nodos/aristas y falla cerrado ante clases desconocidas, referencias ausentes/duplicadas o ciclos. El smoke Intel CI #1178 proyectó un Store con 3 nodos y 2 aristas (grafo vivo de 15 nodos); el provider AHCI no publicó Vendor Name ni GUID, y el serial aislado no formó una huella. Por eso `resolveDarwinRegistryGraph` sigue bloqueado por falta de identidad hardware verificada. El reporte mantiene `collection_status=partial` y `assessment=blocked`; no completa `PhysicalMedia`, no marca `PhysicalLeaf`, no prueba independencia/exclusividad y no autoriza rescate. El job Apple Silicon de CI #1178 se canceló con `runner_id=0` y cero pasos: la cabeza actual sigue sin validación ARM64.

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

**Lo que todavía no hace esta etapa:** aunque el inventario runtime captura ahora el grafo de cada Physical Store, aún no proyecta sus clases/aristas a `darwinRegistryNode` ni integra el resultado con `resolveDarwinRegistryGraph`. Los Stores siguen marcados como backing no resuelto; no se convierten en `PhysicalMedia` ni en hojas físicas. El runner Intel #1166 mostró ausentes tanto Vendor Name como GUID pese a serial/model/revisión válidos; Apple Silicon #1169 observó un provider VirtIO sin identidad utilizable. No genera huella con el serial ni marca un medio virtual como físico. No lee aún WWN de ATA IDENTIFY, NGUID ni identidades estables de otros transportes. La futura etapa podrá evaluar `DADiskCreateFromVolumePath` para vincular directamente el path seleccionado, pero no se declara implementada.

Los BSD names son selectores de navegación temporales, no identidades persistentes. No se usa `MediaUUID`, `VolumeUUID`, capacidad, modelo ni `Whole=true` como sustituto de identidad física. El header público de Apple confirma además que el campo `IOMedia.Content` es una descripción del contenido del medio, no una señal de hardware.

Apple documenta que DADiskCopyDescription puede no incluir las mismas claves en todos los dispositivos, incluso dentro de una misma familia. El adaptador debe tratar cada propiedad como opcional y tipada: no convertir una clave ausente, un tipo Core Foundation inesperado o una cadena vacía en una identidad inferida. La guía también diferencia la información usual de Disk Arbitration de las propiedades adicionales que requieren consultar el objeto IOMedia en IOKit. Ver [guía oficial de Disk Arbitration](https://developer.apple.com/library/archive/documentation/DriversKernelHardware/Conceptual/DiskArbitrationProgGuide/ManipulatingDisks/ManipulatingDisks.html), [DADiskCopyIOMedia](https://developer.apple.com/documentation/diskarbitration/dadiskcopyiomedia%28_%3A%29) y [IORegistryEntryCreateCFProperties](https://developer.apple.com/documentation/iokit/1514310-ioregistryentrycreatecfpropertie).

**Implicación de implementación:** el runtime enumera Physical Stores APFS, captura el grafo IOService por Store, lee propiedades IOMedia/Device/Protocol tipadas y verifica el provider más cercano para cada driver. CI #1152 mostró cadenas VirtIO en ARM64 y AHCI en Intel; #1166 mostró que el provider AHCI no publica Vendor Name ni GUID y #1169 confirmó que el provider VirtIO tampoco aportó identidad. La siguiente pieza es una proyección whitelist a `darwinRegistryNode` que preserve las ramas completas y falle cerrado ante relaciones desconocidas/incompletas. Después se conectará el resolvedor, sin declarar hojas físicas hasta validar la identidad del transporte en equipos reales. Aún faltan topologías físicas compuestas y pruebas de banco. La evaluación seguirá bloqueada hasta cerrar identidad física, exclusividad, apertura read-only, revalidación y espacio.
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
- Disk Arbitration busca además la propiedad `GUID` desde ese objeto usando `IORegistryEntrySearchCFProperty`, `kIORegistryIterateParents | kIORegistryIterateRecursively` y el plano `IOService`; su fuente pública la denomina EUI-64, convierte un CFNumber con `kCFNumberSInt64Type` y publica ocho bytes en orden de red. SOPTRAZ replica la búsqueda tipada (CFNumber + conversión SInt64), pero guarda el valor solo en memoria, lo redacta en `String/GoString` y el CI expone únicamente `device_guid_present`, `device_guid_valid` y `eui_fingerprint_available`. En Intel CI #1166 `GUID` estuvo ausente, por lo que no hubo candidato EUI; tampoco se infiere desde el serial o el modelo. Ver [DADisk.c de Apple](https://github.com/apple-oss-distributions/DiskArbitration/blob/main/diskarbitrationd/DADisk.c) y [IOKitLib.h](https://github.com/apple-oss-distributions/IOKitUser/blob/main/IOKitLib.h).


**Regla de diseño:** cada Store debe expandirse como grafo completo, conservar todas las ramas y clasificar cada nodo por clase y propiedades tipadas. `IOBlockStorageDevice`, `IOBlockStorageDriver`, `IOPartitionScheme`, AppleRAID, filtros y medios virtuales no se marcan como físicos por nombre ni por `Whole=true`. El `GUID` EUI-64 es solo una identidad candidata: antes de aceptar un `PhysicalLeaf` debe comprobarse que no identifica una interfaz virtual, un medio sintetizado o múltiples dispositivos, y que permanece estable al reconectar. Solo un endpoint de transporte identificado, con identidad estable no ambigua y capacidad verificada, puede alimentar `PhysicalLeaf`. Si una ruta termina en clase desconocida, provider virtual, identidad ausente o rama no recorrida, la topología completa queda bloqueada.

#### Observaciones verificadas en CI #1152 (no equivalen a hardware de laboratorio)

El paso `Inspect APFS provider class graph (read-only)` ejecutó `TestDarwinNativeAPFSProviderClassGraphSmoke` en los dos runners macOS. En ambos encontró un Store APFS y 15 nodos de IORegistry; los ciclos no se activaron y todas las referencias se liberaron.

- **macOS ARM64:** la rama principal de almacenamiento incluyó `IOBlockStorageDriver → AppleVirtIODiskStorageDevice → AppleVirtIOStorageDevice → AppleVirtIOPCITransport`, además de clases de plataforma ARM/PCI. El prefijo VirtIO deja claro que no se debe presentar esta observación como evidencia de un SSD físico expuesto directamente.
- **macOS Intel:** la cadena observada incluyó `IOBlockStorageDriver → IOAHCIBlockStorageDevice → AppleAHCIDiskDriver → IOAHCIDevice → AppleAHCIPort → AppleAHCI`, además de ACPI/PCI. Esta salida solo identifica las clases/relaciones publicadas por el runner; no certifica por sí sola un disco físico, ni una identidad persistente.
- El smoke registra clases, aristas e indicadores booleanos de presencia/validez, nunca BSD names, seriales, WWN, valores GUID/EUI, NGUID ni RegistryEntryID. No lee ni abre bloques; no escribe ni llama a ddrescue.


**CI #1166 (SHA `4e101a36aaa8eab807d20c1df10d66a671388f8c`):** Intel terminó con `gofmt`, `go vet`, probe ACL, smoke del grafo/provider y suite Go aprobados. El smoke informó `vendor_present=false`, `device_guid_present=false`, `product_valid=true`, `revision_valid=true`, `serial_valid=true`, `protocol_dictionary_valid=true`, `interconnect_valid=true` y `location_valid=true`; no produjo candidato EUI ni huella serial. Windows, Ubuntu, race detector, fuzzing/auditoría e higiene también aprobaron. En el último sondeo Apple Silicon seguía en cola; esta matriz no se cuenta como 7/7.

La matriz CI #1152 terminó **7/7 aprobada** sobre `beea645952548571a49d7506d9099798bb890462`. Esta evidencia valida la ruta de enumeración y el comportamiento del colector en ambos entornos CI. No sustituye una prueba con almacenamiento físico, APFS multi-store, Fusion Drive, AppleRAID, USB bridge, NVMe/SATA real, hotplug ni identidad estable tras reconexión.

#### CI #1178 — proyección estructural en Intel, ARM64 sin runner

En la cabeza `20194f8874d54f474f5e220f23493ae8147b998a`, el smoke Intel ejecutó y aprobó la proyección del Physical Store: `nodes=3`, `edges=2`; el grafo nativo tenía 15 nodos y no presentó ciclos. El provider AHCI no publicó Vendor Name ni GUID; Product Name, revision y serial fueron válidos, pero el serial aislado no creó una huella. Por diseño, la resolución física permaneció bloqueada. El job `macos-latest` concluyó `cancelled`, `runner_id=0`, `runner_name` vacío y `steps=[]`; no hay logs de ejecución ARM64. Esta cancelación no demuestra un fallo de código, pero la matriz no se considera 7/7 ni valida ARM64 en esta cabeza.

## Límites que siguen después de descubrir los Stores

- `kIOMediaWholeKey=true` no demuestra que el objeto sea hardware: Apple documenta que puede representar un disco físico o una réplica virtual.
- `kIOMediaUUIDKey` es un UUID persistente del medio cuando existe, pero identifica un objeto de media; no sustituye una identidad de transporte validada para comparar hardware físico.
- `kIOMediaLeafKey` describe la posición del media en el árbol y puede verse afectada por filter-scheme drivers; tampoco prueba por sí sola que el nodo sea un disco físico.
- `BSD name`, UUID de volumen/APFS, `MediaUUID`, tamaño o modelo no bastan como identidad estable de hardware.
- Después de capturar cada grafo de Store todavía hay que integrarlo con `resolveDarwinRegistryGraph`, resolver todos los RAID/filtros hasta endpoints de transporte físicos, validar WWN/EUI/NGUID o serial contextualizado y demostrar unicidad/estabilidad; bloquear cuando quede una rama sin resolver o la identidad sea ambigua.

Referencias de implementación: [Apple Open Source — bless, BLAPFSUtilities.c](https://github.com/apple-oss-distributions/bless/blob/master/libbless/APFS/BLAPFSUtilities.c) y [Chromium, drive_info_apple.mm](https://chromium.googlesource.com/chromium/src/+/refs/tags/136.0.7103.46/base/files/drive_info_apple.mm). Referencias de propiedades: [kIOMediaUUIDKey](https://developer.apple.com/documentation/kernel/kiomediauuidkey), [kIOMediaWholeKey](https://developer.apple.com/documentation/kernel/kiomediawholekey) y [IOMedia.h de Apple](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOMedia.h).
### Propiedades ATA específicas: aún no integradas

El código abierto de Apple `IOATABlockStorageDevice` muestra además que `Vendor Name` se incorpora al diccionario solo cuando `getVendorString()` devuelve una cadena; en `IOATABlockStorageDriver` de esa familia, `getVendorString()` devuelve `NULL`. La familia ATA publica por separado `device model`, `device revision` y `device serial` en el `ATADeviceNub`. Es un antecedente de por qué puede faltar Vendor Name en una ruta ATA, **no una demostración de que sea el driver moderno IOAHCI del runner Intel**. No se debe derivar vendor del modelo ni sustituir una fuente de vendor válida por el nombre del controlador. Ver [IOATABlockStorageDevice.cpp](https://github.com/apple-oss-distributions/IOATABlockStorage/blob/main/IOATABlockStorageDevice.cpp), [IOATABlockStorageDriver.cpp](https://github.com/apple-oss-distributions/IOATABlockStorage/blob/main/IOATABlockStorageDriver.cpp) y [ATADeviceNub.cpp](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/ATADeviceNub.cpp).

El código abierto de Apple `IOATAFamily` muestra que `ATADeviceNub::publishVendorProperties` lee el bloque ATA IDENTIFY
- `device model` (`kATAVendorPropertyKey`)
- `device revision` (`kATARevisionPropertyKey`)
- `device serial` (`kATASerialNumPropertyKey`)

El serial procede de los bytes 20–39 del bloque IDENTIFY; el modelo, de los bytes 54–93. Son propiedades diferentes del diccionario genérico `Device Characteristics` y SOPTRAZ todavía no las lee. El grupo de propiedades ATA consultado no publica una señal vendor independiente; por eso un serial aislado no debe convertirse en huella. El normalizador común exige vendor y modelo junto al serial. El siguiente adaptador por protocolo deberá validar clase, tipo, longitud y relación de provider antes de considerar esa fuente; si no puede completar el contexto de identidad, debe conservarla como información descriptiva y bloquear la identidad física.


ATA IDENTIFY también define un WWN de 64 bits en las palabras 108–111. Smartmontools no lo acepta por la mera presencia de esas palabras: comprueba primero `cfs_enabled_3 & 0xc100 == 0x4100` (word 87 válido y bit de soporte WWN activo) y luego decodifica los cuatro words. La función Apple `ATADeviceNub::publishVendorProperties` inspeccionada publica capacidad LBA extendida, modelo, firmware/revisión y serial, pero no publica allí las palabras WWN; no hemos demostrado que el provider AHCI moderno las exponga por otra propiedad IOKit. SOPTRAZ no lee el bloque IDENTIFY ni ejecuta comandos ATA. Antes de cualquier implementación se requiere una fuente pública tipada, lectura explícitamente read-only, verificación del bit de soporte y pruebas de transporte/dispositivo. Ver [smartmontools `ata_get_wwn`](https://github.com/smartmontools/smartmontools/blob/main/lib/atacmds.cpp) y [ATADeviceNub.cpp](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/ATADeviceNub.cpp).

Referencias Apple: [ATADeviceNub.cpp](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/ATADeviceNub.cpp) y [IOATATypes.h](https://github.com/apple-oss-distributions/IOATAFamily/blob/main/IOATATypes.h).

## Identidad física y privacidad

Orden de preferencia para una identidad de hardware:

1. WWN/EUI/NGUID u otro identificador de dispositivo definido por el transporte y expuesto por IOKit.
2. Número de serie de hardware expuesto por el árbol de proveedores, acompañado por vendor/model para evitar confusiones entre campos homónimos.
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
