# Informe de tabla de particiones (base de solo lectura)

**Estado:** parser puro GPT/MBR agregado en la rama de trabajo. Todavía no existe un adaptador que abra discos físicos, un comando CLI ni una pantalla Desktop para esta capacidad.

## Alcance implementado

`ParsePartitionTable` interpreta una imagen o fuente `io.ReaderAt` suministrada por el llamador. No descubre dispositivos, monta volúmenes, ejecuta programas ni escribe sobre el medio. Un futuro adaptador deberá abrir el dispositivo mediante una API nativa con permisos y flags de solo lectura y volver a validar su identidad.

- Acepta sectores lógicos de 512 y 4096 bytes.
- Reconoce MBR primario y GPT con MBR protector.
- GPT: comprueba firma, revisión mayor, tamaño, campos reservados, CRC del encabezado y CRC del array de entradas.
- Verifica copias primaria y respaldo GPT; si una falla o discrepan, el informe queda `partial`.
- Detecta rangos inválidos, solapamientos, GUID únicos duplicados/nulos y desbordamientos.
- Decodifica nombres UTF-16; si una etiqueta está dañada la omite y emite una advertencia.
- Limita GPT a 4096 entradas, 4096 bytes por entrada y 16 MiB por array/copia.

## Estados y límites

| Situación | Resultado |
|---|---|
| Ambas copias GPT válidas, consistentes y con CRC correcto | `valid` |
| Solo una copia GPT verificable | `partial` |
| Copias GPT verificables pero diferentes | `partial` |
| Ambas copias GPT inválidas | Error; no se emite un mapa utilizable |
| MBR primario sin particiones extendidas | `valid`, integridad estructural sin CRC |
| MBR con partición extendida | `partial`; EBR aún no se enumera |
| MBR híbrido GPT/legacy | Rechazado como no soportado |
| Sector lógico distinto de 512/4096 | Rechazado como no soportado |

`valid` significa solo que la estructura superó las comprobaciones implementadas. No confirma salud del disco, integridad del filesystem, identidad física, cifrado, instalación de un SO ni cadena de arranque.

El parser clasifica identificadores GPT conocidos (ESP, MSR, Microsoft Basic Data, Windows Recovery, Linux filesystem/swap/LVM y Apple APFS/HFS+/Boot) y códigos MBR comunes. Cada entrada puede incluir `type_label`, `role_hint` y `role_evidence`. Los roles terminan en `_candidate` deliberadamente: el GUID/código describe el tipo declarado de la partición, no demuestra que allí exista un sistema operativo, que esa ESP esté activa o que una partición sea prescindible. En MBR, por ejemplo, el código 0x07 puede corresponder a NTFS, exFAT o HPFS y 0x82 puede corresponder a Linux swap o Solaris. Los identificadores desconocidos se conservan como desconocidos y no se adivinan.

El parser todavía no lee BCD/GRUB/systemd-boot, no consulta UEFI NVRAM y no determina dependencias entre sistemas. Los GUID y nombres son metadatos correlacionables y deben tratarse como sensibles en reportes.

## Próxima etapa

1. Adaptadores nativos de lectura por sistema, con identidad y geometría consultadas por API y apertura sin escritura.
2. Fixtures anonimizados y pruebas de laboratorio para copias GPT dañadas, MBR extendido, 4Kn y layouts OEM/Recovery.
3. Grafo volumen → partición → disco y grafo SO → ESP → archivos EFI → entrada NVRAM.
4. Conectar el inventario al planificador sin habilitar operaciones mutantes.

No habilita crear, borrar, formatear, mover, reducir ni ampliar particiones; tampoco modifica BCD, GRUB, systemd-boot, BootOrder ni Secure Boot.
