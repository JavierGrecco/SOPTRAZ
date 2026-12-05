# Inventario físico de almacenamiento

**Estado:** PR #133 integró Linux read-only y macOS parcial/bloqueado. El provider Windows inicial está en revisión en PR #138 (aún no en `main`): enumera volúmenes/extents y consulta identidad, informa el flag de volumen read-only cuando la API nativa lo entrega, pero conserva `partial/blocked` porque la ausencia de handles/escritores del origen permanece desconocida y el permiso de escritura del usuario sobre el destino no se prueba. El baseline de identidad aprobó CI #1108 con 7/7; el contrato JSON Schema 1.1.0 y `read_only_known` aprobaron CI #1112 con 7/7; los tests de provider `unsupported` y medios compartidos aprobaron CI #1114 con 7/7 sobre `176305b526b06878073cdcce72ccd7d1d661556a`. Linux tiene inventario físico read-only. macOS cuenta ahora con un provider parcial: `getfsstat(MNT_NOWAIT)` observa montajes y Disk Arbitration/IOKit detecta relaciones positivas de ascendencia entre el disco origen y fuentes BSD montadas. El reporte macOS continúa `collection_status=partial` y `assessment=blocked` hasta resolver todo el backing físico APFS/RAID y las identidades de origen/destino. CI #1132 aprobó 7/7 sobre SHA `525116629b8b37e4bde2bcfb6c98a3873e596fa8`, con prueba nativa en Apple Silicon e Intel. Windows todavía no está disponible en `main`; el provider inicial del PR #138 está en validación y mantiene `partial/blocked`. Las pruebas físicas con discos reales siguen pendientes. No habilita recuperación ni ejecuta herramientas externas.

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
| macOS | Provider parcial read-only: `getfsstat`, ascendencia Disk Arbitration/IOKit y enumeración de todos los BSD names de Physical Stores APFS; backing RAID/medios físicos e identidades aún bloqueados. CI #1141 7/7 |
| Windows | Provider nativo inicial en PR #138, todavía no integrado en `main`; siempre `partial/blocked`, informa `FILE_READ_ONLY_VOLUME` como estado del volumen, no verifica ACL/creación de archivos; buses USB/RAID/SAN/virtuales bloqueados. Falta CI final y hardware real |
| GNU ddrescue | No incorporado al Tool Pack y no invocado |

La implementación Linux/macOS y sus contratos están integrados en `main` mediante PR #133 (squash `12209f30ba1535d9c0ae6a9e81e58749db826f83`). El provider Windows inicial está en PR #138 y su CI exacta está en curso. **La CI no sustituye ensayos con discos físicos reales**, desconexión/reconexión, NVMe/SATA y configuraciones compuestas. Ninguna plataforma lee sectores para recuperación, escribe discos ni habilita ejecución; Windows usa handles compartidos solo para consultas IOCTL.


## Ámbitos de identidad ATA/NVMe

Los parsers puros están en `internal/modules/diskinventory/identify.go` y aceptan únicamente buffers completos: ATA IDENTIFY DEVICE de 512 bytes y estructuras Identify NVMe de 4 KiB.

- Un WWN ATA validado por word 87 puede ser candidato de identidad del dispositivo.
- NGUID/EUI-64 son identificadores de namespace NVMe. Dos namespaces distintos podrían pertenecer al mismo controlador/SSD; por eso sus hashes no se comparan como prueba de independencia física.
- El serial/modelo de Identify Controller genera un fingerprint de correlación de controlador en un dominio separado, no un stable ID físico.
- Ninguno de estos parsers consulta el hardware ni habilita `PhysicalLeaf`. La captura NVMe namespace-specific desde IOKit está bloqueada hasta demostrar qué estructura devuelve `GetIdentifyData` con el SDK y un dispositivo real.
- Los parsers ATA, NVMe Namespace y NVMe Controller disponen de fuzz targets independientes que comprueban tamaños, entradas arbitrarias, separación de ámbitos y redacción.

## macOS: enumeración de Physical Stores implementada; backing físico pendiente

La especificación técnica está en [diseño de inventario macOS](../research/macos-disk-inventory-design.md). Además de `getfsstat` y la comprobación de ascendencia IOKit, el provider runtime recorre el volumen APFS de destino hasta `AppleAPFSContainerScheme`, enumera todos los Physical Stores y, ahora, inspecciona cada Store con un recorrido de grafo read-only. Captura BSD Name/Content como CFString, Whole como CFBoolean y Size como CFNumber en nodos IOMedia; lee Device/Protocol Characteristics y GUID candidato solo en IOBSD providers, y comprueba que cada driver tenga un provider único más cercano. El reporte añade contadores/flags sin valores crudos, pero sigue `partial/blocked`: no integra aún el grafo con `resolveDarwinRegistryGraph`, no completa los medios físicos y no autoriza recuperación. CI #1169 aprobó 7/7 sobre SHA `5601e36f828252e8ba577876da54940ab751f516`, anterior a esta integración runtime; la cabeza actual necesita CI exacta.

Esto **no** termina el inventario físico: los nombres BSD solo sirven para navegar durante la captura; aún falta seguir cada Store/AppleRAID hasta todos los medios de hardware, comprobar identidades WWN/EUI/NGUID o serial contextualizado y probar APFS multi-store, RAID y distintos bridges con discos reales. El reporte permanece `partial/blocked`, no acredita exclusividad ni ausencia de escritores y no autoriza apertura de discos ni GNU ddrescue.


## Próximo adaptador: Windows

El provider Windows inicial está implementado en la rama del PR #138, con diseño y límites en [diseño de inventario Windows](../research/windows-disk-inventory-design.md). Usa Volume GUID paths, `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS`, `IOCTL_DISK_GET_LENGTH_INFO` y `IOCTL_STORAGE_QUERY_PROPERTY`; bloquea USB, Storage Spaces, VHD/VHDX, RAID/LUN y topología parcial. Los identificadores se pseudonimizan. La captura siempre queda `partial/blocked`: no se demuestra ausencia de handles/escritores del origen. `ReadOnlyKnown` refleja el flag de volumen que informa Windows; no verifica ACL del usuario ni que pueda crearse un archivo de imagen. No se usa PowerShell, WSL ni herramientas externas.
