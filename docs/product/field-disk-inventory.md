# Inventario físico de almacenamiento

**Estado (2026-12-05):** Linux y Windows están integrados en `main`; macOS sigue `partial/blocked`. Windows enumera volúmenes/extents e identidad por IOCTL, pero no demuestra el uso del origen ni los permisos/creación del archivo de imagen. PR #142 (Draft), en la única rama `feat/macos-nvme-controller-identify`, añade captura read-only de **Identify Controller NVMe** fijada al provider IOKit exacto con `NSID=0`, fingerprint controller-scoped y límite superior del rango de NSID válidos (`NN`), no un recuento de namespaces activos. CI #1364–#1367 aprobaron 7/7 y Desktop #35–#38 aprobaron 4/4; el probe de SDK pasó en arm64/x86_64, sin acceso a hardware real. No identifica namespaces ni SSD físicos, no completa medios físicos ni habilita recuperación. La relación NVMe namespace↔IOMedia sigue sin una fuente pública demostrada; ver [investigación](../research/macos-nvme-namespace-mapping.md).

## Uso

Indicar de forma explícita el dispositivo físico que se quiere preservar y una carpeta existente en la que se guardaría la imagen:

```sh
soptraz disk-inventory --source /dev/disk/by-id/wwn-IDENTIFICADOR --destination /mnt/rescates/caso-001
soptraz disk-inventory --source /dev/sda --destination /mnt/rescates/caso-001 --json
```

El comando devuelve `blocked` o `review_required`. Un resultado `review_required` solo significa que el adaptador pudo demostrar que los identificadores de los medios observados no coinciden y que no encontró las condiciones de bloqueo implementadas. **No significa que el rescate esté autorizado ni que el origen esté libre de escritores.**

## Qué inspecciona Linux

La implementación utiliza llamadas de sistema y archivos de información del kernel, sin `lsblk`, `udevadm`, `findmnt`, `mount`, shell ni procesos externos:

- `stat(2)` sobre el origen para comprobar que sea un dispositivo de bloques y extraer su `major:minor`.
- `/sys/dev/block/<major>:<minor>` para resolver el dispositivo dentro de `/sys/devices`.
- atributos de identidad de hardware `wwid`, `nguid`, `eui` o `serial` en el nodo real o sus ancestros. El serial solo se acepta con contexto de fabricante/modelo.
- `size` de sysfs para capacidad del dispositivo, expresada en sectores de 512 bytes.
- relaciones `slaves` para recorrer capas de device-mapper, LVM o RAID desde el volumen del destino hasta sus discos subyacentes. Las referencias duplicadas se normalizan y los ciclos/profundidades excesivas bloquean.
- `/proc/self/mountinfo` para asociar la carpeta de destino con el montaje efectivo, detectar su formato y conocer si está montado en solo lectura.
- `holders`, particiones y `/proc/swaps` para detectar usos observables del origen.

El reporte se valida con `soptraz validate disk-inventory-report archivo.json`; el JSON Schema embebido se encuentra en `internal/contracts/schemas/disk-inventory-report.schema.json` y el ejemplo en `examples/contracts/disk-inventory-report.example.json`. El campo `read_only_known` distingue una lectura real del modo de montaje de un `false` por defecto. `review_required` exige `read_only_known=true` y `read_only=false`; un provider sin soporte produce arrays vacíos y `read_only_known=false`, siempre bloqueado. Cada medio de un reporte `review_required` debe incluir un `device_instance_id`; si el snapshot Linux legado trae solo `major_minor`, la capa de dominio lo normaliza a `linux:<major:minor>` antes de serializar.

El reporte usa `schema_version=1.1.0`: `device_instance_id` identifica la instancia local de dispositivo, `stable_id` es la huella persistente pseudónima y `major_minor` se conserva como campo Linux/compatibilidad, pero es opcional en macOS/Windows. La huella se valida como SHA-256 completo y se rechazan placeholders y asociaciones inconsistentes entre instancia, huella y capacidad.

Los identificadores serial/WWN/EUI/NGUID no se imprimen en claro: se transforman mediante SHA-256 determinista con dominio SOPTRAZ. Esto es pseudonimización, no cifrado ni anonimización; la misma unidad produce una huella correlacionable entre informes y debe tratarse como metadato sensible. El helper común `internal/modules/diskinventory/identity.go` acepta únicamente `wwid`, `wwn`, `nguid`, `eui`, `serial` y `vpd83`; exige vendor/model para serial y rechaza valores vacíos, placeholders y entradas inválidas. No usa UUID de volumen como identidad física.

El JSON de salida se valida con `soptraz validate disk-inventory-report archivo.json`. El contrato embebido está en `internal/contracts/schemas/disk-inventory-report.schema.json` y su ejemplo en `examples/contracts/disk-inventory-report.example.json`. Los flags de ejecución son constantes `false`. `read_only_known` distingue una observación real del modo de montaje de un `false` por defecto: solo `read_only_known=true` y `read_only=false` permiten considerar un destino escribible. Un adaptador no disponible informa `read_only_known=false`, arrays físicos vacíos (`[]`) y evaluación `blocked`.

Las rutas de dispositivo cambian al reconectar discos; por eso `/dev/sdX`, `/dev/nvmeXnY` y `diskN` no se consideran identidades persistentes. La ruta indicada solo selecciona el dispositivo de esta captura. El informe no conserva ni presenta el path completo del dispositivo fuente.

## Bloqueos deliberados

El adaptador no afirma independencia física cuando observa o no puede excluir:

- origen que no sea un disco físico completo (partición, loop, volumen lógico o dispositivo virtual);
- virtualización conocida por señales del kernel/firmware o almacenamiento con drivers virtuales reconocidos;
- identidad física ausente, repetida o contradictoria;
- árbol de dispositivos incompleto, ciclo, exceso de profundidad o directorios sysfs necesarios ausentes;
- destino sin montaje local de bloque identificable, montado en solo lectura o con filesystem no aprobado;
- origen o partición montados en el namespace actual;
- dependencias activas observadas mediante `holders` o uso como swap;
- origen y destino que compartan al menos un disco físico.

La detección de virtualización es conservadora, pero no constituye una prueba universal de que el host sea físico. En particular, una VM puede ocultar el hipervisor o presentar discos virtuales con identificadores que parecen persistentes. La capacidad de resolver una topología dentro del invitado no demuestra qué discos físicos hay debajo del hipervisor.

## Sistemas de archivos del destino

La primera allowlist del adaptador es intencionalmente estrecha: `ext2`, `vfat`, `exfat` y `ntfs3`. La lista no se interpreta como soporte general del filesystem ni como garantía sobre cualquier configuración del host.

Se bloquean, entre otros, ext3/ext4, XFS, F2FS, Btrfs, ZFS, overlay, FUSE y almacenamiento de red. La razón es que algunas de esas configuraciones pueden tener dispositivos auxiliares, múltiples medios físicos o topologías que esta versión no enumera por completo. La documentación del kernel describe journals externos para ext4, secciones/log/realtime externos para XFS y funciones de varios dispositivos para F2FS. Hasta resolver todos esos respaldos, el adaptador no puede demostrar independencia.

Fuentes de diseño:
- [Reglas oficiales para acceder a sysfs](https://www.kernel.org/doc/html/latest/admin-guide/sysfs-rules.html): sysfs expone detalles internos que pueden variar; recorrer la jerarquía real bajo `/sys/devices`, no depender del enlace histórico `device` ni de posiciones fijas de ancestros.
- [Documentación oficial de sysfs](https://www.kernel.org/doc/html/latest/filesystems/sysfs.html): relación entre `stat(2)`, `/sys/dev/block` y los nodos reales bajo `/sys/devices`.
- [Journal ext4](https://docs.kernel.org/filesystems/ext4/journal.html): un filesystem ext4 puede usar un dispositivo de journal externo.
- [XFS](https://www.kernel.org/doc/html/v6.7/admin-guide/xfs.html): los dispositivos de log y realtime pueden ser externos.
- [F2FS](https://docs.kernel.org/filesystems/f2fs.html): contempla configuraciones con más de un dispositivo.

## Límites de seguridad

Este comando es un inventario y no un controlador de recuperación:

- no lee sectores del origen ni escribe sobre medios. Windows utiliza handles compartidos con acceso de consulta únicamente para IOCTL de metadatos, sin apertura exclusiva ni lectura de sectores;
- no bloquea ni adquiere un handle exclusivo;
- no desmonta, desconecta, desactiva swap ni detiene servicios;
- no consulta espacio libre ni reserva almacenamiento;
- no comprueba que ningún proceso escriba al dispositivo;
- solo ve los montajes del namespace de `/proc/self/mountinfo`, no todos los namespaces del host;
- no vuelve a validar identidad entre la inspección y una futura apertura;
- no ejecuta GNU ddrescue ni modifica archivos.

El reporte deja siempre `execution_enabled=false`, `tool_invoked=false` y `mutations_applied=false`. La ausencia de un montaje o un holder en esta captura no prueba que el disco esté inactivo o exclusivo. Antes de cualquier futura ejecución se necesitarán revalidación inmediata, apertura exclusiva de solo lectura, comprobaciones de destino/espacio, auditoría y pruebas en laboratorio con discos de ensayo.

## Matriz de plataforma

| Plataforma | Estado |
|---|---|
| Linux | Implementación read-only disponible en `main`; siguen pendientes ensayos con discos físicos y desconexión/reconexión |
| macOS | Provider parcial read-only: `getfsstat`, ascendencia Disk Arbitration/IOKit, Physical Stores APFS y captura Identify Controller NVMe (`NSID=0`) por provider exacto en PR #142 Draft. CI #1364/#1365 7/7 y Desktop #35/#36 4/4; ABI validado en arm64/x86_64, sin hardware físico. No atribuye NSID a cada IOMedia ni identifica el SSD. Sigue `partial/blocked`; faltan pruebas con SSD/controladoras reales y resolución namespace↔IOMedia |
| Windows | Provider nativo integrado en `main` (PR #138); CI post-merge #1349 7/7 y Desktop #20 4/4; smoke de volumen/extents/IOCTL en runner. Siempre `partial/blocked`; cancelación best-effort, ACL/creación de archivo no comprobada. USB/RAID/SAN/virtuales bloqueados. Falta laboratorio físico |
| GNU ddrescue | No incorporado al Tool Pack y no invocado |

La implementación Linux/macOS está integrada en `main` mediante PR #133; el provider Windows se integró mediante PR #138. CI post-merge #1349 7/7 y Desktop #20 4/4 aprobaron el SHA de `main`.


## Ámbitos de identidad ATA/NVMe

Los parsers puros están en `internal/modules/diskinventory/identify.go` y aceptan únicamente buffers completos: ATA IDENTIFY DEVICE de 512 bytes y estructuras Identify NVMe de 4 KiB.

- Un WWN ATA validado por word 87 puede ser candidato de identidad del dispositivo.
- NGUID/EUI-64 son identificadores de namespace NVMe. Dos namespaces distintos podrían pertenecer al mismo controlador/SSD; por eso sus hashes no se comparan como prueba de independencia física.
- El serial/modelo de Identify Controller genera un fingerprint de correlación de controlador en un dominio separado, no un stable ID físico.
- Los parsers offline no habilitan `PhysicalLeaf`. En la rama macOS se añade una llamada nativa a `GetIdentifyData` con `NSID=0`, fijada al `RegistryEntryID` del provider. Esa selección obtiene **Identify Controller**, no Identify Namespace; no se invoca con un NSID de namespace ni se asignan NGUID/EUI a un BSD disk.
- Los parsers ATA, NVMe Namespace y NVMe Controller disponen de fuzz targets independientes que comprueban tamaños, entradas arbitrarias, separación de ámbitos y redacción.

## macOS: enumeración de Physical Stores implementada; backing físico pendiente

La especificación técnica está en [diseño de inventario macOS](../research/macos-disk-inventory-design.md). El provider recorre los Physical Stores APFS y proyecta los grafos IOKit en modo read-only. La rama `feat/macos-nvme-controller-identify` agrega: (1) clasificación tipada de `NVMe SMART Capable` como CFBoolean, CFNumber no-cero o CFString con tokens explícitos; (2) lectura de 4096 bytes de Identify Controller a través del UserClient público y del `RegistryEntryID` exacto; (3) agrupación/deduplicación de varios IOMedia por provider, con una lectura por controlador; (4) fingerprint SHA-256 de controlador en dominio separado y `NN` interpretado como límite superior del rango válido de NSID, no como cantidad de namespaces activos. La lectura usa `NSID=0` exclusivamente. No se infiere un NSID por BSD name, no se atribuye NGUID/EUI al namespace, no se llena `PhysicalMedia` ni se marca `PhysicalLeaf`. El resultado macOS continúa `partial/blocked`; las matrices automatizadas de software aprobaron, pero siguen pendientes las pruebas con SSD/controladoras NVMe físicos reales.

Esto **no** termina el inventario físico: los nombres BSD y los `RegistryEntryID` solo sirven para navegar durante la captura. El fingerprint de controlador NVMe correlaciona un provider, pero no demuestra que dos IOMedia sean el mismo namespace ni el mismo SSD. Falta seguir cada Store/AppleRAID hasta todos los medios físicos, resolver identidades de namespace por una API/NSID demostrados, y probar APFS multi-store, RAID, bridges y reconexión con discos reales. El reporte permanece `partial/blocked`, no acredita exclusividad ni ausencia de escritores y no autoriza apertura de discos ni GNU ddrescue.


## Próximo adaptador: Windows

El provider Windows está integrado en `main`, con diseño y límites en [diseño de inventario Windows](../research/windows-disk-inventory-design.md). Usa Volume GUID paths, `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS`, `IOCTL_DISK_GET_LENGTH_INFO` y `IOCTL_STORAGE_QUERY_PROPERTY`; bloquea USB, Storage Spaces, VHD/VHDX, RAID/LUN y topología parcial. Los identificadores aceptados se pseudonimizan: EUI-64 binario o SCSI Name String T10 válido (`naa.`/`eui.` más extensión lógica); NAA 3 se rechaza por ser localmente asignado. No acepta IQN, strings arbitrarios ni `FCPHName` directo. La captura siempre queda `partial/blocked`: no se demuestra ausencia de handles/escritores del origen. `ReadOnlyKnown` refleja el flag de volumen que informa Windows; no verifica ACL del usuario ni que pueda crearse un archivo de imagen. No se usa PowerShell, WSL ni herramientas externas.
