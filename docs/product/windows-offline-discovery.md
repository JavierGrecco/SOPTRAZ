# Descubrimiento de instalaciones Windows offline

**Estado:** descubrimiento y selección revalidada en CLI + Toolbox Desktop; validador REGF y captura inmutable acotada implementados como núcleo de memoria en la rama. `77e2420` pasó CI general 7/7 y Desktop 4/4. Ninguna CI sustituye un laboratorio WinPE.

## Propósito

Cuando Windows no inicia, el técnico debe poder localizar la instalación afectada sin asumir que corresponde a C:. El comando enumera referencias Volume GUID que el entorno Windows/WinPE actual puede ver e inspecciona cada volumen accesible con límites estrictos.

## Qué inspecciona

Por volumen consulta el sistema de archivos, las letras asignadas y una cantidad limitada de entradas del directorio raíz. Para carpetas de primer nivel que no sean puntos de reanálisis, comprueba únicamente la presencia de:

- System32\Config\SYSTEM;
- System32\Config\SOFTWARE;
- System32\ntoskrnl.exe;
- System32\kernel32.dll.

Dos hives presentes generan un candidato. Si también aparecen los dos archivos del sistema, se clasifica como probable. Esa clasificación no confirma build, edición, arquitectura, integridad, posibilidad de arranque ni causa del fallo.

## Controles y límites

- Solo se consultan metadatos y atributos. No se abren ni leen el contenido de hives, EVTX, registros, perfiles ni archivos de usuario.
- Solo se recorren entradas de primer nivel, con límites por volumen y presupuesto global.
- Se rechazan directorios y archivos marcados como reparse points para no seguir junctions/symlinks.
- Un volumen no accesible permanece parcial/desconocido; no se interpreta como ausencia de Windows.
- No solicita, almacena ni prueba claves BitLocker. No intenta desbloquear volúmenes.
- No monta/desmonta, modifica particiones, escribe discos ni ejecuta herramientas externas.
- No muestra etiquetas de volumen ni números de serie. Las letras solo se muestran si Windows las asignó; la referencia Volume GUID permite distinguir volúmenes sin asumir una letra.

## Comando

En Windows o WinPE:

    soptraz windows-offline-discovery
    soptraz windows-offline-discovery --json
    soptraz windows-offline-discovery --select win-<sha256>
    soptraz windows-offline-discovery --select win-<sha256> --json

La opción --select vuelve a enumerar los volúmenes y comprueba que el ID corresponde a un candidato todavía visible. Si ya no existe, rechaza la selección y pide repetir el descubrimiento. La confirmación no lee el hive ni prueba que Windows pueda arrancar.

El ID de cada instalación se deriva de SHA-256 sobre la referencia Volume GUID normalizada y el nombre normalizado de la carpeta Windows. El token es determinista para ese par dentro del entorno, pero no representa identidad física del disco ni un ID persistente de expediente. El timeout del comando es cooperativo: las llamadas nativas del sistema son síncronas y no se puede garantizar que un controlador o volumen que quede bloqueado responda dentro de ese plazo.

## Vista Toolbox Desktop

El panel `R4a-1` llama al mismo motor Go a través de un binding Wails. Muestra volumen GUID, letra asignada si existe, sistema de archivos, cobertura de inspección, carpeta candidata y los cuatro indicadores de presencia. En plataformas que no sean Windows el binding devuelve `unsupported`; no finge una lista vacía. La pantalla permite seleccionar un candidato; el binding vuelve a enumerar y confirma que sigue presente antes de devolverlo. La pantalla no ofrece desbloqueo, montaje, lectura de hives/EVTX ni botones de reparación. El validador REGF y `CaptureRegistryHiveSnapshot` son funciones del núcleo Go para bytes ya disponibles mediante `io.ReaderAt`; aún no hay apertura nativa de archivos ni conexión con esta pantalla.

## Siguiente incremento

La selección explícita y revalidada está implementada en la rama. `CaptureRegistryHiveSnapshot` copia un rango acotado desde un `io.ReaderAt`, rechaza lecturas cortas y conserva un SHA-256; el buffer no se expone. El validador clasifica los topes internos de bins/celdas o el tamaño declarado excesivo como `unsupported`, porque detener la inspección no demuestra corrupción. Esto todavía no abre archivos nativos, no prueba que el origen permanezca estable durante la copia ni lee claves/valores. El siguiente incremento es un adaptador WinPE con política NTFS de LastAccess, handle read-only, ruta final allowlisted e identidad pre/post, y recién después un parser de valores licenciado según ../research/windows-offline-registry-parsers.md. EVTX va después.
