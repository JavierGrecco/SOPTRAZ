# Prevalidación del rescate de discos

**Estado:** primera capa de validación documental integrada en `main` por PR #133. No es un motor de rescate ni habilita ejecución.

## Comando

```sh
soptraz recovery-plan --input plan-rescate.json
soptraz recovery-plan --input plan-rescate.json --json
```

El comando revisa un documento JSON local, limita su tamaño, rechaza enlaces simbólicos en el propio archivo de entrada y valida los campos de la sesión. Su salida puede ser:

- `blocked`: se detectó una condición que impide continuar con el plan.
- `review_required`: no se detectaron contradicciones en los datos declarados, pero sigue siendo obligatorio revisar la identidad y el destino con adaptadores nativos.

**`review_required` no significa “listo para ejecutar”.** En esta etapa los identificadores estables, la capacidad y el espacio libre son declarados por el técnico. SOPTRAZ no consulta el disco, no mide el espacio, no abre dispositivos y no verifica que esas declaraciones describan el hardware real.

## Contrato de entrada

Ejemplo ilustrativo; sustituir los valores por los del caso. La carpeta de destino y la carpeta del caso deben existir. El identificador debe representar el dispositivo físico o volumen identificado por el técnico, no solo un nombre de ruta que pueda cambiar al reconectar.

```json
{
  "schema_version": "1.0.0",
  "mode": "new",
  "source": {
    "stable_id": "wwn:IDENTIFICADOR-ORIGEN",
    "device_path": "/dev/disk/by-id/IDENTIFICADOR-ORIGEN",
    "capacity_bytes": 1000204886016
  },
  "destination": {
    "stable_id": "filesystem:IDENTIFICADOR-DESTINO",
    "root_path": "/mnt/rescates",
    "available_bytes": 2000000000000
  },
  "image_path": "/mnt/rescates/caso-001/origen.img",
  "mapfile_path": "/mnt/rescates/caso-001/origen.map"
}
```

En sistemas donde la API no usa rutas POSIX, `device_path` debe expresarse con la convención nativa del host. Este documento no implica que todas las plataformas ya dispongan de un proveedor que pueda validar esa ruta.

### Modo nuevo

- La imagen, el mapfile y `mapfile.bak` no deben existir: el planificador evita recomendar una sobrescritura.
- La imagen y el mapfile deben estar dentro de la carpeta raíz del destino.
- Se exige espacio declarado equivalente al tamaño completo del origen más una reserva de planificación igual al mayor valor entre 1 GiB y el 1 % de la capacidad declarada.
- El destino debe declarar una identidad distinta de la del origen.
- La carpeta raíz y la carpeta de salida deben existir como directorios reales y no ser enlaces simbólicos.

### Modo reanudación

Además de los campos anteriores, usar `"mode": "resume"` e incluir `expected_source_stable_id` y `expected_destination_stable_id`, copiados del registro previo de la misma sesión. Los valores actuales deben coincidir con ambos identificadores esperados. La imagen y el mapfile deben existir como archivos regulares y el mapfile no puede estar vacío.

El planificador no analiza todavía la gramática ni la coherencia interna del mapfile, no calcula su hash, no confirma que pertenezca a esa imagen y no garantiza que sea seguro reutilizarlo. La salida solo identifica un candidato que necesita revisión.

La reserva de 1 GiB / 1 % es un margen de planificación, no una garantía matemática de espacio suficiente. El crecimiento del mapfile, los metadatos del sistema de archivos y los requisitos de preasignación pueden superar ese margen. Un futuro runner deberá medir espacio real antes de iniciar y vigilarlo durante la captura, con parada segura antes de agotar el volumen.

## Qué valida y qué no

| Control | Estado en esta capa |
|---|---|
| Colisión declarada de identidad origen/destino | Bloquea |
| Imagen y mapfile fuera del destino | Bloquea |
| Colisión entre imagen, mapfile y copia `.bak` | Bloquea |
| Archivos existentes en modo nuevo | Bloquea |
| Archivos ausentes o mapfile vacío al reanudar | Bloquea |
| Espacio libre declarado insuficiente | Bloquea |
| Identidad física consultada por API nativa | Pendiente |
| Espacio libre medido en el volumen real | Pendiente |
| Apertura del origen con acceso exclusivamente de lectura | Pendiente |
| Recorrido sin enlaces/reparse points y revalidación por handle | Pendiente |
| Validación del mapfile con `ddrescuelog` y vinculación a la imagen | Pendiente |
| Ejecución confinada, cancelación, límites y auditoría | Deshabilitada |

La salida JSON declara explícitamente `native_identity_verified=false`, `free_space_verified=false`, `execution_enabled=false`, `tool_invoked=false` y `mutations_applied=false`. No incluye los identificadores aportados en la respuesta, para no volver a exponer valores que podrían contener seriales.

## Restricción de GNU ddrescue

La primera integración operativa, cuando supere los gates, tendrá como único destino una **imagen en archivo regular** dentro de otro medio físico. No se habilitará el clonado directo a un segundo disco ni se generará la opción `--force`.

El mapfile es imprescindible para reanudar una recuperación interrumpida; GNU ddrescue también puede crear una copia `.bak` del mapfile al actualizarlo. No debe reutilizarse un mapfile de otro caso y, después de reconectar dispositivos o reiniciar, hay que volver a identificar el origen y el destino. Véase el [manual oficial de GNU ddrescue](https://www.gnu.org/software/ddrescue/manual/ddrescue_manual.html).

En la siguiente etapa se evaluará la adquisición nativa de identidad y capacidad por plataforma, y el uso de `ddrescuelog` para validar el estado del mapfile. La herramienta deberá llegar desde un paquete verificado con versión y hash fijados; no se buscará por `PATH` ni se descargará en el equipo del cliente.

## Investigación del inventario nativo por plataforma

La identificación no puede basarse en nombres efímeros como `/dev/sdX`, `/dev/diskN` o `\\.\PhysicalDriveN`. Se necesita una cadena entre la ruta usada para leer y la identidad del medio físico, y otra cadena desde la carpeta destino hasta todos sus discos físicos subyacentes. Si el sistema no puede resolver esa topología sin ambigüedad, SOPTRAZ debe bloquear el rescate.

| Plataforma | Fuentes nativas a integrar | Condición de bloqueo |
|---|---|---|
| Linux | `stat(2)` para major/minor; `/sys/dev/block/<major>:<minor>` y árbol `/sys/devices`; atributos WWID/serial cuando existan; topología de particiones, `slaves` para device-mapper/MD; `/proc/self/mountinfo` para resolver el volumen de destino. | Identificador estable ausente, destino en loop/overlay/red, topología LVM/RAID/multipath no resuelta, o backing device compartido con el origen. |
| macOS | Disk Arbitration: `DADiskCopyDescription`, `DADiskCopyWholeDisk`, `DADiskCopyIOMedia`; propiedades de medio como UUID, tamaño, Whole y BSD name; IOKit para seguir el vínculo al medio físico. | UUID o relación física no disponible/ambigua, medio removido/cambiado, o fuente todavía montada/activa. No confiar solo en el nombre `diskN`. |
| Windows | `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS` para todos los discos físicos que respaldan un volumen; `IOCTL_DISK_GET_LENGTH_INFO` para capacidad; `IOCTL_STORAGE_QUERY_PROPERTY` y descriptores/IDs de dispositivo para identificar el medio. | Volumen respaldado por discos que no pueden enumerarse todos, ID estable ausente, o extents que se superponen con el disco origen. |

**Linux.** El kernel expone en sysfs un árbol de dispositivos; `/sys/dev/block` permite resolver un major/minor a su objeto en `/sys/devices`. La futura implementación recorrerá la relación padre/partición y los dispositivos esclavos de capas de almacenamiento, no asumirá que el filesystem destino corresponde a un único `/dev` simple. Si no puede identificar todos los medios físicos (por ejemplo, algunos volúmenes multi-dispositivo o capas virtuales), marcará destino no compatible en lugar de adivinar.

**macOS.** Disk Arbitration expone descripciones de disco y permite obtener el medio IOKit y el disco completo asociado. Las claves de descripción varían según el hardware, por lo que la ausencia de UUID u otra identidad fuerte debe quedar como desconocida, no sustituirse automáticamente por un BSD name. La implementación debe probarse en Apple Silicon e Intel con USB, SATA/NVMe externo, APFS y discos con varias particiones.

**Windows.** Un volumen puede abarcar más de un disco; no alcanza con resolver una letra de unidad. `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS` devuelve sus extents y el proveedor debe manejar también respuestas de buffer incompleto. Los identificadores únicos DUID pueden combinar identificadores VPD y número de serie, pero no todos los controladores USB/RAID exponen VPD page 0x83; si el driver no ofrece una identidad suficiente, la operación debe quedar no soportada.

**Origen sin montar.** La guía oficial de ddrescue advierte que no se debe recuperar desde una partición montada en lectura/escritura y recomienda que el medio origen no esté montado ni siquiera en solo lectura. SOPTRAZ no desmontará volúmenes automáticamente: si el disco origen tiene algún volumen montado o en uso, se bloquea y se orienta al técnico a iniciar un entorno de recuperación apropiado.

## Candidato upstream de GNU ddrescue

La versión a evaluar es **GNU ddrescue 1.30**, anunciada por el mantenedor el 4 de enero de 2026. La distribución oficial publica `ddrescue-1.30.tar.lz` y su firma detached `.sig`; el anuncio publica el SHA-256 `2264622d309d6c87a1cfc19148292b8859a688e9bc02d4702f5cd4f288745542` y la huella de la clave del mantenedor `1D41C14B272A2219A739FA4F8FE99503132D7742`. El código está bajo GPL-2.0-or-later e incluye `ddrescuelog`, que puede leer/analizar mapfiles.

**Estado de SOPTRAZ:** es una selección técnica upstream, todavía no incorporada al `upstream-lock.json` ni distribuida como Tool Pack. El entorno usado para esta revisión no pudo descargar el archivo binario del mirror; por eso no afirmo haber calculado el hash de los bytes ni verificado criptográficamente la firma en esta ejecución. Antes de añadir el asset al lock hay que descargarlo desde el origen oficial, volver a comprobar SHA-256 y validar la firma GPG en un keyring temporal contra la huella completa. El flujo de adquisición actual admite GitHub y SourceForge, por lo que habrá que ampliar y probar explícitamente el allowlist HTTPS para GNU FTP y su política de redirecciones; no se agregará un host comodín.

La primera integración empaquetará únicamente `ddrescue` y `ddrescuelog`, sin servicios residentes ni acceso a red. Se compilará desde fuente con toolchains fijadas, `SOURCE_DATE_EPOCH`, receta y SBOM. El manual oficial recomienda usar un mapfile, documenta que el destino puede ser un archivo o dispositivo y advierte sobre el uso de Cygwin en Windows por errores de permisos engañosos. Por eso la decisión inicial es: Linux/macOS mediante builds nativos verificados; Windows se evaluará primero mediante un medio de rescate POSIX/WinPE aprobado, no con un `ddrescue.exe` no oficial ni suponiendo que Cygwin ofrece acceso físico fiable.

## Camino para habilitar ejecución

1. Adaptador Linux: identidad persistente de disco, tamaño real, relación entre volumen destino y dispositivo físico, y acceso de lectura por descriptor. No usar solo `/dev/sdX`.
2. Adaptador macOS: identidad mediante APIs públicas de almacenamiento, vínculo entre `/dev/diskN` y el medio físico, manejo de `/dev/rdiskN`, permisos y validación nativa en Apple Silicon e Intel.
3. Windows: decidir entre un entorno de rescate Linux/WinPE soportado o una integración nativa auditada. No usar WSL como sustituto automático del acceso físico al disco.
4. Revalidación inmediatamente antes de cada inicio/reanudación: identidad, capacidad, conectividad, destino, espacio, imagen y mapfile.
5. Ejecución mínima: origen abierto en solo lectura, destino como archivo regular, mapfile en el mismo medio de destino, una pasada inicial sin reintentos ilimitados, límites y cancelación controlada.
6. Pruebas de laboratorio con discos de ensayo, desconexión durante la lectura, falta de espacio, pérdida de energía, reanudación, cambio de orden de dispositivos y colisiones intencionales de origen/destino.
7. Revisión independiente y CI nativa por sistema/arquitectura. No activar rescates automáticos ni reparar el origen.



## Inventario físico nativo

La capa de inventario integrada en `main` por PR #133 agrega un comando separado para inspeccionar origen y destino antes de preparar la imagen:

```sh
soptraz disk-inventory --source /dev/sda --destination /mnt/rescates/caso-001
soptraz disk-inventory --source /dev/disk/by-id/wwn-IDENTIFICADOR --destination /mnt/rescates/caso-001 --json
```

En Linux, el adaptador lee sysfs y mountinfo para resolver el disco físico completo de origen, el filesystem que aloja la carpeta de destino y los medios físicos bajo capas de `slaves` (por ejemplo, device-mapper/LVM/RAID). Compara huellas estables pseudonimizadas y bloquea si el origen o una partición está montada, tiene holders/swap, si origen y destino comparten algún medio, si la identidad falta o si la topología queda incompleta. Las huellas SHA-256 son deterministas y permiten correlación entre informes; no son cifrado ni anonimización.

La primera lista de filesystem de destino es deliberadamente estrecha (`ext2`, `vfat`, `exfat`, `ntfs3`). ext3/ext4, XFS, F2FS y Btrfs quedan fuera hasta resolver sus configuraciones con journal/log/realtime externos o varios dispositivos. La explicación y fuentes oficiales están en [inventario físico de almacenamiento](field-disk-inventory.md).

Este paso es solo inventario: no abre el origen, no demuestra que no existan escritores o montajes en otros namespaces, no reserva ni mide el espacio, no vuelve a validar identidad en el instante de abrir el disco y no ejecuta ddrescue. macOS y Windows siguen como `unsupported` hasta incorporar sus proveedores nativos y pruebas por hardware. Incluso cuando dos conjuntos de IDs son distintos, la salida permanece en `review_required`; la ejecución seguirá deshabilitada hasta completar apertura exclusiva de solo lectura, revalidación de handles, auditoría y pruebas de laboratorio.


**Estado de CI del inventario:** la corrida #1097 aprobó 7/7 grupos sobre el SHA exacto `461685b5f19ddeca7f5448a893d8438f1ea5bb4e`. Esto cubre compilación, `go vet`, tests automatizados, Race Detector, fuzzing/auditoría e higiene en Windows, Ubuntu, macOS ARM64 e Intel. No reemplaza las pruebas con dispositivos físicos reales ni cambia los gates de ejecución que siguen cerrados.
