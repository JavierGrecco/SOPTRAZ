# Descubrimiento de instalaciones Windows offline

**Estado:** implementación read-only en CLI + Toolbox Desktop dentro de la rama feat/macos-nvme-controller-identify. El núcleo CLI/adaptador pasó CI general 7/7 y Desktop 4/4 sobre `ce25605`; el binding Wails y la vista React se agregaron después y deben superar su propia matriz. Ninguna CI sustituye un laboratorio WinPE.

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

El resultado es una lista de volúmenes e instalaciones candidatas para que el técnico pueda seleccionar la correcta en una etapa posterior. El timeout del comando es cooperativo: las llamadas nativas del sistema son síncronas y no se puede garantizar que un controlador o volumen que quede bloqueado responda dentro de ese plazo. No habilita lectura de logs ni reparación.

## Vista Toolbox Desktop

El panel `R4a-1` llama al mismo motor Go a través de un binding Wails. Muestra volumen GUID, letra asignada si existe, sistema de archivos, cobertura de inspección, carpeta candidata y los cuatro indicadores de presencia. En plataformas que no sean Windows el binding devuelve `unsupported`; no finge una lista vacía. La pantalla no ofrece desbloqueo, montaje, lectura de logs, ni botones de reparación.

## Siguiente incremento

El siguiente incremento es permitir que el técnico seleccione explícitamente una instalación por el ID local asignado dentro de ese informe y recopilar build/edición desde un adaptador offline de Registro estrictamente de solo lectura. Después se integrará la lectura EVTX por ruta absoluta con allowlist, redacción y límites, manteniendo separado el Windows instalado del entorno WinPE que ejecuta SOPTRAZ.
