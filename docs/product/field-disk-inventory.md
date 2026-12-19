# Inventario físico de almacenamiento

**Estado (2026-12-05):** Linux y Windows están integrados en `main`; macOS sigue `partial/blocked`. Windows enumera volúmenes/extents e identidad por IOCTL, pero no demuestra el uso del origen ni los permisos/creación del archivo de imagen. PR #142 (Draft) incorpora Identify Controller y un probe Identify Namespace read-only experimental dentro de Physical Stores APFS del destino, con NSID observado bajo `IOEmbeddedNVMeBlockDevice`, una IOMedia completa única y NN del mismo provider. En APFS/AppleRAID/AppleLVM, la ascendencia IOKit es solo estructura/candidatos: no separa miembros de spares ni mapea extents LVM por volumen. Runtime informa `darwin_appleraid_member_roles_unresolved` y `darwin_applelvm_extent_mapping_unavailable`. CI #1408 aprobó 7/7 y Desktop #79 4/4 sobre la cabeza de código `20a284b`; falta laboratorio NVMe/RAID/LVM real. No se habilita recuperación.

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
| macOS | Provider parcial read-only: `getfsstat`, APFS Physical Stores, capas AppleRAID/AppleLVM y probes ATA/NVMe acotados. El grafo estructural no distingue miembros/spares AppleRAID ni asigna extents LVM a cada volumen lógico; runtime emite bloqueos específicos y no certifica backing exacto. NVMe solo consulta NSID observado dentro de la cota NN del mismo provider. CI #1408 7/7 y Desktop #79 4/4; faltan laboratorio físico y backing estable. Sigue `partial/blocked` |
| Windows | Provider nativo integrado en `main` (PR #138); CI post-merge #1349 7/7 y Desktop #20 4/4; smoke de volumen/extents/IOCTL en runner. Siempre `partial/blocked`; cancelación best-effort, ACL/creación de archivo no comprobada. USB/RAID/SAN/virtuales bloqueados. Falta laboratorio físico |
| GNU ddrescue | No incorporado al Tool Pack y no invocado |

La base de inventario Linux/macOS está integrada en `main` mediante PR #133; el provider Windows se integró mediante PR #138. CI post-merge #1349 7/7 y Desktop #20 4/4 aprobaron el SHA de `main`. La extensión NVMe macOS de PR #142 (Identify Controller y probe experimental de Identify Namespace) sigue en la rama de trabajo y aún no forma parte de `main`.


## Ámbitos de identidad ATA/NVMe

Los parsers puros están en `internal/modules/diskinventory/identify.go` y aceptan únicamente buffers completos: ATA IDENTIFY DEVICE de 512 bytes y estructuras Identify NVMe de 4 KiB.

- Un WWN ATA validado por word 87 puede ser candidato de identidad del dispositivo.
- NGUID/EUI-64 son identificadores de namespace NVMe. Dos namespaces distintos podrían pertenecer al mismo controlador/SSD; por eso sus hashes no se comparan como prueba de independencia física.
- El serial/modelo de Identify Controller genera un fingerprint de correlación de controlador en un dominio separado, no un stable ID físico.
- Los parsers offline no habilitan `PhysicalLeaf`. La rama macOS llama `GetIdentifyData` con `NSID=0` para Identify Controller y tiene una ruta experimental separada con el NSID observado para Identify Namespace, ambas ligadas al `RegistryEntryID` exacto. La respuesta se valida por geometría/LBA antes de extraer NGUID/EUI; no se asigna a un BSD disk ni se promueve a identidad física.
- Los parsers ATA, NVMe Namespace y NVMe Controller disponen de fuzz targets independientes que comprueban tamaños, entradas arbitrarias, separación de ámbitos y redacción.

## macOS: enumeración de Physical Stores implementada; backing físico pendiente

La especificación técnica está en [diseño de inventario macOS](../research/macos-disk-inventory-design.md). El provider recorre los Physical Stores APFS y proyecta los grafos IOKit en modo read-only. PR #142 agrega Identify Controller (`NSID=0`) y un probe experimental Identify Namespace solo para un NSID observado bajo `IOEmbeddedNVMeBlockDevice`, asociado a una IOMedia completa única y limitado por NN del mismo provider. NN es cota numérica (puede valer `0xFFFFFFFE`); los NSID `0xFFFFFFFE` y `0xFFFFFFFF` se rechazan como identificadores individuales. El buffer se valida por geometría/LBA; no se enumeran todos los namespaces ni se identifica hardware físico.

La proyección IOKit conserva también las capas AppleRAIDMember, AppleRAIDConcatSet, AppleRAIDMirrorSet, AppleRAIDStripeSet y AppleLVMGroup; cada miembro se mantiene como nodo intermedio hacia su IOMedia proveedor y las ramas múltiples/apiladas no se colapsan. La base de este modelo está documentada en [investigación AppleRAID](../research/macos-appleraid-topology.md). Tests sintéticos cubren miembros intermedios, dos miembros y sets apilados; no sustituyen smoke sobre un Mac con RAID real. No se invoca el AppleRAID UserClient, porque su camino de apertura obtiene acceso exclusivo al controlador y puede reintentar durante hasta 60 segundos.

macOS sigue partial/blocked: no se llena PhysicalMedia ni se marca PhysicalLeaf sin identidad estable validada, relación completa de backing y pruebas físicas. Faltan ensayos con NVMe/SATA reales, APFS multi-store sobre RAID, RAID degradado/stacked, bridges y reconexión. No se acredita exclusividad ni ausencia de escritores y no se autoriza apertura de discos ni GNU ddrescue.


## Próximo adaptador: Windows

El provider Windows está integrado en `main`, con diseño y límites en [diseño de inventario Windows](../research/windows-disk-inventory-design.md). Usa Volume GUID paths, `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS`, `IOCTL_DISK_GET_LENGTH_INFO` y `IOCTL_STORAGE_QUERY_PROPERTY`; bloquea USB, Storage Spaces, VHD/VHDX, RAID/LUN y topología parcial. Los identificadores aceptados se pseudonimizan: EUI-64 binario o SCSI Name String T10 válido (`naa.`/`eui.` más extensión lógica); NAA 3 se rechaza por ser localmente asignado. No acepta IQN, strings arbitrarios ni `FCPHName` directo. La captura siempre queda `partial/blocked`: no se demuestra ausencia de handles/escritores del origen. `ReadOnlyKnown` refleja el flag de volumen que informa Windows; no verifica ACL del usuario ni que pueda crearse un archivo de imagen. No se usa PowerShell, WSL ni herramientas externas.


## Windows: enumeración física de discos para selección del técnico (PR #142)

La rama Draft agrega `soptraz disk-list [--json]`. Enumera interfaces habilitadas `GUID_DEVINTERFACE_DISK` mediante Configuration Manager y obtiene el número temporal de disco con `IOCTL_STORAGE_GET_DEVICE_NUMBER`. Este camino no depende de la clase de instalación del controlador, por lo que contempla las interfaces de disco presentadas por controladores tradicionales y Native NVMe.

La salida ordena los discos por el número observado y muestra fabricante/modelo, bus, capacidad e identidad pseudonimizada. El serial en claro no se exporta. Las rutas de interfaz se deduplican; las interfaces de particiones no se confunden con un disco completo; un mismo número asociado a identidades o metadatos contradictorios deja el informe `partial` con un bloqueo.

El número `PhysicalDriveN` es efímero: puede cambiar al desconectar/reconectar el dispositivo o reiniciar. No es identidad persistente ni autorización para actuar. La futura selección de un destino debe volver a abrirlo y revalidar su identidad estable, geometría y tabla inmediatamente antes de cada operación.

El comando usa handles compartidos de consulta para metadatos. No monta volúmenes, no lee sectores, no modifica discos, no demuestra exclusividad ni ausencia de escritores. La enumeración actual está implementada solo para Windows; en Linux/macOS devuelve `unsupported` en lugar de simular números Windows. Esta etapa no habilita crear, borrar, formatear o redimensionar particiones ni reparar BCD/GRUB.


### Selección del disco y revalidación

El flujo Windows enlaza `disk-list` con `disk-partitions --select sha256:<huella>`. La huella es un selector pseudonimizado: debe existir exactamente una coincidencia, con identidad y bus admitidos, en una enumeración completa. Una captura parcial, una identidad repetida entre números temporales o una selección ambigua bloquea la apertura.

Después de resolver el número temporal, el inspector vuelve a abrir el dispositivo y consulta su identidad, origen de identidad, capacidad y bus junto con la tabla MBR/GPT. La CLI compara esos datos, además del nombre y la referencia temporal del dispositivo, con la selección original. Cualquier diferencia conserva el informe como `partial` y termina con error. Así se detecta una sustitución o cambio entre enumeración y lectura, aunque no se demuestra exclusividad ni se bloquean cambios concurrentes del hardware.

El comando mantiene `--number N` como selector explícito para laboratorio, pero el flujo recomendado para el técnico es la huella. No guardar ni reutilizar la huella como autorización: sigue siendo metadato sensible y correlacionable.


## Vista gráfica de discos y particiones en Field

La Toolbox Desktop incorpora en esta rama un panel Windows/WinPE para enumerar discos físicos y consultar su tabla GPT/MBR:

- presenta el número de dispositivo temporal, modelo, bus, capacidad y huella pseudónima; nunca publica el serial en claro;
- antes de abrir la tabla, vuelve a enumerar el almacenamiento, exige una huella única con identidad y transporte verificados y vuelve a comparar identidad, capacidad, bus e instancia después de la lectura;
- muestra particiones, rangos LBA, tipo y pistas de rol EFI cuando el parser puede justificarlas;
- conserva los resultados parciales y los bloqueos; no interpreta una captura incompleta como un mapa fiable.

El panel no crea, borra, formatea ni redimensiona particiones; tampoco modifica BCD, GRUB, EFI, NVRAM ni el orden de arranque. Los handles se mantienen compartidos y de solo lectura: **no se demuestra exclusividad ni ausencia de escritores**. La selección por huella identifica el objeto para esta inspección, no autoriza una intervención.

La vista requiere un provider Windows. En macOS/Linux el inventario físico de plataforma correspondiente sigue separado; no se muestra un estado vacío como si significara ausencia de discos.
