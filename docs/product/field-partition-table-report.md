# Informe de tabla de particiones (base de solo lectura)

**Estado:** parser GPT/MBR, clasificación de tipos, adaptador nativo Windows y comando CLI `disk-partitions` agregados en la rama de trabajo. `InspectWindowsPhysicalDiskPartitions` consulta un dispositivo `PhysicalDriveN` real; la GUI Desktop para inventario y el executor de particiones siguen pendientes. La vista previa GPT read-only está documentada en [planificador de particiones](field-partition-plan.md).

## Parser y clasificación

`ParsePartitionTable` interpreta una imagen o fuente `io.ReaderAt` suministrada por el llamador. No descubre dispositivos, monta volúmenes, ejecuta programas ni escribe sobre el medio.

- Acepta sectores lógicos de 512 y 4096 bytes.
- Reconoce MBR primario y GPT con MBR protector.
- GPT: comprueba firma, revisión, tamaño, campos reservados y CRC del encabezado y del array.
- Verifica las copias primaria y de respaldo GPT; si una falla o discrepan, el resultado queda `partial`.
- Detecta rangos inválidos, solapamientos, GUID únicos duplicados/nulos y desbordamientos.
- Decodifica nombres UTF-16 y limita las tablas GPT a 4096 entradas y 16 MiB por array.
- Clasifica GUID conocidos de ESP, MSR, Microsoft Basic Data, Windows Recovery, Linux filesystem/swap/LVM y Apple APFS/HFS+/Boot, además de códigos MBR comunes.
- Cada entrada puede incluir `type_label`, `role_hint` y `role_evidence`. Los roles terminan en `_candidate`: el identificador no demuestra que haya un SO instalado ni que una partición sea prescindible.
- Conserva como desconocidos los tipos no reconocidos y mantiene la ambigüedad de códigos MBR como 0x07 (HPFS/NTFS/exFAT) y 0x82 (Linux swap/Solaris).

## Adaptador nativo Windows

`InspectWindowsPhysicalDiskPartitions(ctx, diskNumber)` consulta un dispositivo físico Windows mediante APIs nativas:

- Abre el disco con `GENERIC_READ` y `FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE`; no solicita acceso de escritura.
- Obtiene capacidad con `IOCTL_DISK_GET_LENGTH_INFO` e identidad mediante `IOCTL_STORAGE_QUERY_PROPERTY`.
- Obtiene los sectores lógico y físico de `STORAGE_ACCESS_ALIGNMENT_DESCRIPTOR`; rechaza geometría truncada o inconsistente en vez de inferir el tamaño.
- Lee únicamente MBR, encabezados GPT y arrays de particiones acotados, mediante `ReadFile` overlapped.
- Devuelve identificadores de disco pseudonimizados; no publica serial, WWN ni identificadores VPD crudos.
- Si identidad, bus o integridad no están dentro de los criterios aceptados, conserva el mapa diagnóstico pero marca la captura `partial` y agrega un hallazgo bloqueante.

El handle es compartido, no exclusivo. El acceso de solo lectura impide que SOPTRAZ escriba mediante ese handle, pero no impide escrituras concurrentes de otros procesos. La cancelación de una lectura pendiente espera su finalización terminal antes de liberar el buffer que podría seguir usando el kernel.

El adaptador no monta volúmenes, no detecta instalaciones de SO, no lee BCD/GRUB ni UEFI NVRAM y no determina dependencias de arranque. Todavía no está conectado a CLI/Desktop ni al planificador. No se probó contra discos físicos de laboratorio.

## Estados y límites

| Situación | Resultado |
|---|---|
| Ambas copias GPT válidas y consistentes | `valid` |
| Solo una copia GPT verificable o copias distintas | `partial` |
| Ambas copias GPT inválidas | Error; no se emite un mapa utilizable |
| MBR con partición extendida | `partial`; EBR aún no se enumera |
| MBR híbrido GPT/legacy | Rechazado |
| Sector lógico distinto de 512/4096 | Rechazado |
| Identidad física o bus Windows no aceptado | Tabla diagnóstica conservada con `partial` |

`valid` solo significa que la estructura superó las comprobaciones implementadas. No confirma salud del disco, filesystem, cifrado, exclusividad, instalación de un SO ni cadena de arranque.

## Integración CLI Windows

El comando `soptraz disk-partitions --number N [--json]` invoca el adaptador Windows nativo para un `PhysicalDriveN` seleccionado por el técnico. La salida de texto muestra capacidad, geometría, esquema MBR/GPT, integridad y roles candidatos; la opción JSON valida el resultado contra el contrato embebido `disk-partitions-inventory`.

En plataformas distintas de Windows, este comando devuelve `unsupported`; no sustituye el inventario Linux/macOS existente ni simula una compatibilidad no implementada. El número de disco es solo selector efímero. La consulta no demuestra exclusividad ni identifica por sí sola una instalación de SO o una dependencia EFI.

## Próxima etapa

1. Integrar la captura en una pantalla Desktop estrictamente de lectura.
2. Asociar particiones con volúmenes GUID y filesystem sin montar ni alterar el sistema.
3. Detectar instalaciones Windows fuera de línea, distinguiendo evidencia confirmada de heurísticas.
4. Construir el grafo partición → volumen → disco y SO → ESP → archivos EFI → entrada NVRAM.
5. Probar en laboratorio GPT dañada, MBR extendido, 4Kn, USB, RAID, Storage Spaces y VHD.

No habilita crear, borrar, formatear, mover, reducir ni ampliar particiones; tampoco modifica BCD, GRUB, systemd-boot, BootOrder ni Secure Boot. La tabla de particiones no es una copia de los archivos del usuario.
