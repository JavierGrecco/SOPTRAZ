# Informe de arranque UEFI — SOPTRAZ Field

## Alcance

El comando soptraz uefi-boot-report [--json] y el adaptador Windows/WinPE consultan en modo lectura el tipo de firmware y las variables BootCurrent, BootNext, BootOrder y Boot####.

El parser interpreta EFI_LOAD_OPTION y nodos de Device Path de partición y archivo EFI. Clasifica rutas conocidas como candidatos Windows Boot Manager, GRUB/shim, systemd-boot o fallback UEFI. Las firmas GUID/MBR se representan con SHA-256; los datos opcionales de las entradas no se exportan.

## Límites

- La etiqueta y la ruta proceden del firmware: no demuestran que el archivo exista ni que el cargador haya arrancado.
- El Device Path declara una referencia de partición. Todavía debe correlacionarse con la tabla GPT/MBR; el número de partición no identifica por sí solo un disco.
- No lee BCD, configuración GRUB/systemd-boot, archivos de sistema ni contenido de particiones. No monta volúmenes.
- No cambia BootOrder, BootNext, NVRAM, Secure Boot, claves, permisos ni privilegios. No ejecuta BCDBoot, GRUB ni herramientas externas.
- Windows puede requerir SE_SYSTEM_ENVIRONMENT_NAME. SOPTRAZ no habilita ese privilegio ni eleva el proceso; el acceso denegado queda como captura parcial.
- BIOS heredado se declara no compatible. Linux/macOS permanecen unsupported hasta disponer de adaptadores nativos propios.

## Siguiente integración

Correlacionar cada referencia Hard Drive Device Path (firma, inicio LBA, tamaño LBA y número de partición) con una única partición observada en GPT/MBR. Cero o varias coincidencias dejan la relación desconocida. Luego se podrán añadir lecturas offline acotadas de BCD y directorios EFI, sin inferir salud de arranque por el nombre del cargador.
