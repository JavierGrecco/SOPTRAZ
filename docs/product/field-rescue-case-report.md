# Field Rescue — expediente de diagnóstico JSON

**Estado:** implementación inicial en Toolbox Desktop, en la rama `feat/macos-nvme-controller-identify`. No está integrada en `main` ni sustituye el expediente/flujo CLI.

## Objetivo

Exportar una única captura de caso para que el técnico pueda revisar y compartir, como JSON versionado, el inventario del disco seleccionado y las evidencias ya reunidas por Field Rescue: mapa de particiones, referencias de arranque UEFI, inspecciones FAT/EFI, correlación BCD, inspección NTFS, MFT/$I30, USN, `$LogFile`, descubrimiento Windows offline, metadatos de Registro allowlisted, prueba EVTX y orientación Rescue Readiness.

El constructor solo ensambla objetos ya recolectados en la sesión. No vuelve a abrir discos, no ejecuta herramientas, no consulta el firmware ni modifica datos durante la exportación.

## Reglas de correlación

Una sección se vincula al disco seleccionado únicamente cuando puede comprobarse todo lo siguiente:

- huella estable en formato SHA-256 pseudónimo y coincidencia exacta con `disk_fingerprint`;
- inventario `ok`, identidad y bus físico verificados, handle de consulta read-only y tabla de particiones válida;
- esquema idéntico, partición única por número y coincidencia exacta de LBA inicial y final;
- contrato de la fuente sin mutaciones, sin afirmación de exclusividad y con sus controles de solo lectura satisfechos.

El mapa UEFI y el mapa BCD conservan solo las referencias cuya coincidencia física corresponde al disco seleccionado. La inspección EFI se incorpora por su identidad exacta de disco y partición. NTFS/USN/`$LogFile` solo se agrupan cuando la selección física actual vuelve a pasar el guard de huella, esquema, número y rango LBA.

No se usa `PhysicalDrive0`, `/dev/sda`, letras, etiquetas, nombres de volumen, rutas ni orden de enumeración como identidad.

## Fuentes que todavía quedan separadas

Windows offline discovery/selection utiliza actualmente `volume_ref` y `selection_id`, pero el contrato que consume esta pantalla no aporta una relación física completa de extents + huella + rango LBA. Por eso el expediente incluye los informes de descubrimiento, selección, Registro y EVTX bajo `windows_offline.relation = not_correlated_to_physical_partition`. No intenta resolverlos por letra de unidad o ruta.

Las entradas UEFI que no tienen una coincidencia exacta con el disco elegido no se copian como si pertenecieran a él. Los informes EFI/BCD de otro disco, de una partición ambigua o de una muestra obsoleta se excluyen del conjunto correlacionado y quedan contabilizados como no coincidentes.

## Estados y seguridad

- `not_collected` significa que la fuente no se capturó; no significa que el evento, volumen o sistema no exista.
- `not_correlated` indica que hay una captura, pero no satisface la identidad exacta requerida para unirla con el objetivo.
- `captured_unlinked` conserva información útil cuyo vínculo físico no está probado.
- `coverage_status` permanece `partial`: reunir las fuentes disponibles no demuestra que la cobertura sea completa.

El expediente declara expresamente `physical_read_only_proven=false` y `exclusive_access_proven=false`. Un handle abierto con permisos de lectura no demuestra que ningún otro proceso pueda escribir al disco. El archivo no autoriza reparación de arranque, montaje, descifrado, formateo, particionado, borrado, copia automática ni ejecución de cargadores.

La huella pseudónima es correlacionable entre capturas y debe tratarse como dato técnico sensible. El técnico debe guardar el JSON en un destino controlado y separado del disco averiado.

## Validación

La suite `npm test` comprueba que:

1. las evidencias UEFI/EFI/BCD y NTFS se adjuntan solo ante coincidencias exactas;
2. los LBA discordantes, las particiones duplicadas y las identidades de otro disco no se correlacionan;
3. Windows offline permanece separado cuando no hay vínculo físico por extents;
4. las capturas ausentes aparecen como `not_collected`;
5. el expediente nunca afirma protección física read-only ni exclusividad.

La exportación está limitada a 64 MiB para evitar bloquear la interfaz con un JSON excesivo. Las pruebas de contrato no sustituyen ensayos con discos físicos reales ni validación en WinPE.
