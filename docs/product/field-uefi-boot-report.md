# Informe de arranque UEFI — SOPTRAZ Field

## Alcance

El comando soptraz uefi-boot-report [--json] y el adaptador Windows/WinPE consultan en modo lectura el tipo de firmware y las variables BootCurrent, BootNext, BootOrder y Boot####.

El parser interpreta EFI_LOAD_OPTION y nodos de Device Path de partición y archivo EFI. Clasifica rutas conocidas como candidatos Windows Boot Manager, GRUB/shim, systemd-boot o fallback UEFI. Las firmas GUID/MBR se representan con SHA-256; los datos opcionales de las entradas no se exportan.

## Límites

- La etiqueta y la ruta proceden del firmware: no demuestran que el archivo exista ni que el cargador haya arrancado.
- El Device Path declara una referencia de partición. Todavía debe correlacionarse con la tabla GPT/MBR; el número de partición no identifica por sí solo un disco.
- La acción nueva de Field puede comprobar, solo en una partición EFI `matched_unique`, la presencia y cadena FAT del archivo EFI declarado por UEFI. Para `bootmgfw.efi`, la rama activa también lee el BCD compañero con un límite de 64 MiB y valida estructura REGF en memoria. El estado `available` significa REGF estructuralmente limpio, no BCD semánticamente correcto ni Windows arrancable. No interpreta todavía objetos BCD ni referencias a particiones/`winload.efi`, no lee `grub.cfg`/`loader.conf` y no monta volúmenes.
- No cambia BootOrder, BootNext, NVRAM, Secure Boot, claves, permisos ni privilegios. No ejecuta BCDBoot, GRUB ni herramientas externas.
- Windows puede requerir SE_SYSTEM_ENVIRONMENT_NAME. SOPTRAZ no habilita ese privilegio ni eleva el proceso; el acceso denegado queda como captura parcial.
- BIOS heredado se declara no compatible. Linux/macOS permanecen unsupported hasta disponer de adaptadores nativos propios.

## Siguiente integración

La comprobación EFI/BCD está conectada al panel Toolbox: solo aparece para una referencia `matched_unique`, utiliza la huella del disco y la firma/rango de partición y vuelve a validar la tabla después de la lectura. Inicialmente solo el proveedor físico Windows admite la operación; Linux/macOS informan no compatible. El siguiente paso será analizar de forma allowlisted los objetos y referencias BCD, y luego las configuraciones GRUB/systemd-boot, sin confundir estructura con prueba de arranque.


## Correlación UEFI con discos y particiones

La operación **Examinar arranque UEFI** de Field devuelve también un mapa correlacionado de las rutas de firmware con las tablas MBR/GPT que SOPTRAZ puede leer mediante handles de solo lectura.

La correlación no depende solamente del nombre del cargador ni del tipo de partición:

- GPT: SHA-256 de los 16 bytes de Unique Partition GUID en el orden de bytes definido por GPT/EFI, más el número de partición, LBA inicial y tamaño exactos.
- MBR: SHA-256 de la firma de disco de cuatro bytes, más el número de partición primaria y el rango LBA exacto.
- Cada disco se selecciona por huella estable y se vuelve a validar después de inspeccionar la tabla. Se requieren identidad verificada, bus admitido y handle read-only.
- Se inspeccionan como máximo 16 discos en una consulta. Una enumeración, inspección o tabla incompleta impide declarar una coincidencia única o una ausencia concluyente.

Los estados por referencia incluyen `matched_unique`, `matched_observed_incomplete`, `ambiguous`, `not_found`, `metadata_mismatch`, `unresolvable` y `unresolved_incomplete`. Si dos discos contienen la misma identidad de partición, SOPTRAZ conserva ambas coincidencias como ambiguas y no elige ninguna.

Para correlacionar MBR, el parser mantiene solamente el SHA-256 de la firma de disco en memoria. No serializa ni muestra la firma MBR original. Las firmas de identidad vacías (GUID GPT o firma MBR de ceros) se clasifican como no resolubles, nunca como una partición ausente. Tampoco expone seriales, GUID crudos de identificación del disco ni identificadores sensibles.

El mapa confirma correspondencia entre los identificadores y rangos observados. No prueba que el archivo EFI siga presente, que BCD/GRUB sea válido, que Windows/Linux esté instalado o que el equipo pueda iniciar. No escribe NVRAM, no cambia BootOrder/BootNext, no monta volúmenes y no modifica particiones.
