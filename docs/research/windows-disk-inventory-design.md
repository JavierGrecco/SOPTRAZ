# Diseño del adaptador nativo de almacenamiento para Windows

**Estado:** provider nativo integrado en `main` por PR #138 (squash `ef22379dc5ffc92e83a63894d5617d1f51652933`). CI pre-merge #1347 aprobó 7/7 y Desktop #18 4/4 sobre `05515a9042e6b6f64b4e319b26fc85b5b1b14295`; CI post-merge #1349 aprobó 7/7 y Desktop #20 4/4 sobre el SHA de `main`. Incluye smoke tests del volumen temporal de Windows y consultas `DeviceIoControl` overlapped. `CancelIoEx` solo solicita cancelación; Microsoft advierte que depende del driver. SOPTRAZ espera a la finalización antes de liberar `OVERLAPPED` y buffers, así que un driver no cooperativo puede demorar el retorno más allá del deadline. El provider mantiene `partial/blocked`; no se autoriza `review_required` ni ejecución de rescate. Faltan discos físicos reales y revisión independiente.

## Decisión

El proveedor usará APIs Win32/Storage IOCTL en el propio proceso. El contrato compartido `PhysicalDevice` usa `device_instance_id` para el identificador local de la captura; el campo Linux `major_minor` queda vacío en Windows. La huella `stable_id` usa el mismo helper SHA-256 del núcleo. No ejecutará PowerShell, diskpart, wmic, mountvol, WSL, Cygwin ni comandos externos.

Primer conjunto de APIs:

- FindFirstVolumeW / FindNextVolumeW / FindVolumeClose: enumerar todos los volúmenes por Volume GUID path, sin depender del orden ni de letras de unidad.
- GetVolumePathNameW y GetVolumePathNamesForVolumeNameW: vincular la carpeta de destino al volumen efectivo y obtener sus puntos de montaje.
- CreateFileW con acceso de consulta, compartición explícita y sin escritura, más DeviceIoControl.
- IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS: enumerar todas las extensiones físicas que respaldan un volumen.
- IOCTL_DISK_GET_LENGTH_INFO: obtener el tamaño real del dispositivo/volumen consultado.
- IOCTL_STORAGE_QUERY_PROPERTY con StorageDeviceProperty y StorageDeviceIdProperty: leer STORAGE_DEVICE_DESCRIPTOR, bus type, serial de dispositivo y VPD page 0x83 (STORAGE_DEVICE_ID_DESCRIPTOR / STORAGE_IDENTIFIER).
- IOCTL_DISK_GET_DRIVE_LAYOUT_EX: contrastar la topología de particiones observada frente a las extensiones de volúmenes.

Fuentes oficiales: [IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS](https://learn.microsoft.com/windows-hardware/drivers/ddi/ntddvol/ni-ntddvol-ioctl_volume_get_volume_disk_extents), [VOLUME_DISK_EXTENTS](https://learn.microsoft.com/windows/win32/api/winioctl/ns-winioctl-volume_disk_extents), [IOCTL_DISK_GET_LENGTH_INFO](https://learn.microsoft.com/windows/win32/api/winioctl/ni-winioctl-ioctl_disk_get_length_info), [STORAGE_DEVICE_DESCRIPTOR](https://learn.microsoft.com/windows/win32/api/winioctl/ns-winioctl-storage_device_descriptor), [STORAGE_DEVICE_ID_DESCRIPTOR](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntddstor/ns-ntddstor-_storage_device_id_descriptor), [STORAGE_IDENTIFIER](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntddstor/ns-ntddstor-_storage_identifier), [STORAGE_BUS_TYPE](https://learn.microsoft.com/windows/win32/api/winioctl/ne-winioctl-storage_bus_type).

## Resolver la carpeta destino

1. Resolver la ruta mediante GetVolumePathNameW; rechazar UNC/SMB, rutas de red, junction/reparse point ambiguo y volúmenes no locales.
2. Obtener el Volume GUID path del volumen, no inferirlo por letra (C:, D:) ni por etiqueta.
3. Abrir el volumen para consulta, sin GENERIC_WRITE, y obtener todas las DISK_EXTENT con IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS.
4. Validar NumberOfDiskExtents, offsets, longitudes, bytes devueltos y límites antes de leer el array variable.
5. Reintentar una única ampliación acotada cuando el buffer no alcance (ERROR_MORE_DATA); no aceptar resultados truncados como completos.
6. Consultar cada PhysicalDriveN resultante para tamaño, bus type e identidad estable. Si falta un solo medio físico, bloquear el volumen completo.

Un volumen puede abarcar más de un disco. No se puede utilizar únicamente la primera extensión ni su orden: el driver devuelve un array variable y el orden puede cambiar por remirror/split/recovery. La salida debe conservar el conjunto completo de medios y comparar cada uno con los del origen.

## Resolver el origen y detectar particiones montadas

El origen se seleccionará con una ruta explícita \\.\PhysicalDriveN, usada solo como selector de la captura. El número de PhysicalDrive no es la identidad persistente y puede cambiar al reconectar o reiniciar.

- Confirmar que el path abre un disco completo y leer capacidad mediante IOCTL_DISK_GET_LENGTH_INFO.
- Obtener DRIVE_LAYOUT_INFORMATION_EX y enumerar las particiones reconocidas.
- Enumerar todos los volúmenes con FindFirstVolumeW/FindNextVolumeW; obtener las extensiones de cada uno.
- Si una extensión pertenece al disco origen, comprobar los puntos de montaje por GetVolumePathNamesForVolumeNameW y marcar origen/partición montada. No filtrar por letra: hay volúmenes sin letra, puntos de montaje en carpetas y volúmenes GUID.
- Cualquier volumen del origen con extents incompletos, error de permisos o mapping sin resolver deja la comprobación de uso incompleta y bloquea.

La enumeración de volúmenes debe ser acotada y detectar terminación/error real de FindNextVolumeW; la guía de [FindFirstVolumeW](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-findfirstvolumew) advierte que no existe correlación entre el orden enumerado y las letras de unidad. GetVolumePathNamesForVolumeNameW devuelve letras y carpetas donde está montado un volumen; [SMB no soporta estas funciones de administración de volúmenes](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getvolumepathnamesforvolumenamew).

El informe solo puede declarar montajes observados y extents; no puede demostrar que no existan procesos con handles abiertos o escrituras concurrentes. Esa exclusividad requerirá un mecanismo independiente en una fase futura.

## Identidad física: qué aceptar y qué no

La identidad debe proceder del dispositivo y no de su posición en el bus:

1. El provider Windows acepta, solo con asociación `StorageIdAssocDevice`: EUI-64 binario de 8 bytes; o SCSI Name String de unidad lógica en sintaxis T10 estricta: `naa.` con 16 hex para NAA 2/5 o 32 hex para NAA 6, o `eui.` con 8/12/16 hex, siempre seguido de `,L,0x` y 16 hex de extensión. NAA 3 (localmente asignado) se rechaza deliberadamente: no es una identidad global autoritativa. Puede haber el byte NULL y hasta tres bytes de padding cero del descriptor. Rechaza `iqn.`, longitudes/prefijos inválidos, strings arbitrarios, asociaciones port/target, `StorageIdTypeFCPHName` directo, VendorId y otros designadores; no se deben promocionar automáticamente a identidad física. Referencias: [Microsoft STORAGE_IDENTIFIER_TYPE](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntddstor/ne-ntddstor-storage_identifier_type), [T10 SCSI name strings/NAA/EUI](https://www.t10.org/ftp/t10/document.02/02-419r5.pdf), [smartmontools NAA type handling](https://github.com/mirror/smartmontools/blob/master/scsicmds.cpp).
2. Como alternativa, aceptar serial no vacío del STORAGE_DEVICE_DESCRIPTOR con vendor/product coherentes y validación cruzada de que pertenece a la unidad física consultada.
3. Si el descriptor solo da un identificador de puerto/target, vendor específico sin garantía de unicidad, layout signature, serial placeholder o solo tamaño/modelo, tratar identidad como desconocida y bloquear.

Microsoft explica que VPD page 0x83 suele estar disponible en SCSI/Fibre Channel, pero no normalmente en IDE/USB ni RAID; el serial puede faltar y el DUID puede carecer de suficiente información única. Por eso no se puede suponer que toda unidad USB externa tenga ID global fiable. Ver [Device Unique Identifiers (DUIDs)](https://learn.microsoft.com/en-us/windows-hardware/drivers/storage/device-unique-identifiers--duids--for-storage-devices).

El DUID es un conjunto estructurado con offsets a VPD identifiers, device descriptor y layout signature. Sus consumidores deben respetar tamaño/offsets y la comparación indicada por Microsoft (CompareStorageDuids); no se debe hacer una comparación ciega de bytes ni usar la layout signature como única identidad. SOPTRAZ extraerá únicamente los subidentificadores de hardware aprobados, los normalizará y calculará SHA-256 determinista con dominio. La huella es pseudónimo correlacionable, no anonimización.

## Bloqueo de Storage Spaces, virtualización, RAID y LUN

El campo BusType debe interpretarse junto con topología e identidad:

- BusTypeVirtual, BusTypeFileBackedVirtual y BusTypeSpaces: bloqueados por defecto. Una extensión a un disco virtual no demuestra qué medios físicos respaldan el almacenamiento debajo del hipervisor o del pool.
- BusTypeRAID: bloqueado mientras no exista una relación nativa completa y demostrable entre el LUN lógico expuesto y cada disco físico miembro.
- iSCSI, Fibre Channel/SAN o multipath: bloqueado hasta resolver explícitamente el backing, todas las rutas y el identificador del LUN. No asumir que un WWN de LUN es un disco local.
- VHD/VHDX, disco dinámico, Storage Spaces, CSV/cluster, discos de imagen, red y proveedores de terceros quedan como unknown/unsupported cuando las IOCTLs no exponen miembros subyacentes.
- Un volumen con varias extensiones físicas puede aceptarse solo después de resolver cada PhysicalDrive a una identidad física estable; cualquier miembro desconocido bloquea.

Las categorías de bus documentadas por Microsoft incluyen RAID, Virtual, FileBackedVirtual y Spaces además de USB, SATA, SAS y NVMe: [STORAGE_BUS_TYPE](https://learn.microsoft.com/windows/win32/api/winioctl/ne-winioctl-storage_bus_type).

## Límites de seguridad

La primera versión será read-only:
- abrirá handles con privilegios mínimos de consulta y compartición explícita; no escribirá en discos ni iniciará operaciones de montaje;
- no ejecutará comandos externos ni usará WSL/Cygwin como sustituto de los IOCTLs nativos;
- no desmontará volúmenes, no desactivará pagefile/swap, no medirá espacio para autorizar la recuperación y no invocará GNU ddrescue;
- limitará cantidad de volúmenes, extents, bytes devueltos, iteraciones y tiempo; error/timeout/truncamiento => blocked;
- declarará execution_enabled=false, tool_invoked=false, mutations_applied=false;
- La primera implementación Windows devuelve siempre `partial/blocked`, aunque extents e identidades sean consistentes: `SourceUseCheckComplete=false` y no se verifica la ACL ni la creación del archivo de imagen. No emite `review_required` ni `ready`.

## Pruebas de aceptación necesarias

1. Windows 10/11 x64 y ARM64 donde aplique, además de versiones de servidor soportadas.
2. SATA y NVMe con identidades aceptadas; USB mass-storage y bridges USB–SATA/NVMe deben permanecer bloqueados en esta versión, incluso si el bridge expone serial/VPD. Probar además serial faltante, duplicado, padded o malformado.
3. Volumen básico de una partición, disco con varias particiones, volumen con varias extensiones, volumen dinámico/striped/mirrored.
4. Storage Spaces, VHD/VHDX, Hyper-V, hardware RAID, iSCSI, Fibre Channel, multipath y volúmenes de red: deben bloquear si no hay mapa nativo completo.
5. Volúmenes sin letra, mount folders, EFI/recovery/hidden, RAW/no filesystem, volumen desmontado y errores de acceso.
6. ERROR_MORE_DATA, NumberOfDiskExtents corrupto, overflow en Size, offsets fuera del buffer, loops de enumeración y desconexión durante consultas.
7. Origen/destino en discos físicos diferentes y en particiones diferentes del mismo disco: el segundo caso debe bloquear.
8. Contrastar el árbol con Disk Management/Storage Spaces en el laboratorio. No usar PowerShell ni WMI en runtime.

**Estado actual:** provider nativo integrado en `main` por PR #138. Enumera volúmenes GUID, puntos de montaje y extents; consulta capacidad/descriptores mediante IOCTL en handles compartidos y overlapped. La identidad SCSI Name String se acepta solo con gramática T10 estricta para NAA/EUI y extensión de unidad lógica; strings arbitrarios, IQN y designadores directos FCPHName permanecen desconocidos. CI post-merge #1351 aprobó 7/7 y Desktop #22 4/4 sobre `9a0c9d490e0f37e2cb9a0500a5c7944235ce5e8d`. `CancelIoEx` es best-effort y el código espera la finalización antes de liberar buffers. Los smoke tests corrieron sobre el volumen temporal del runner; faltan unidades físicas reales y revisión independiente. No lee sectores ni escribe; USB/RAID/SAN/virtuales quedan bloqueados, `SourceUseCheckComplete=false`, y `FILE_READ_ONLY_VOLUME` no acredita ACL ni creación del archivo. La captura se mantiene `partial/blocked`.
