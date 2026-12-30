# Planificador inicial de particiones GPT (solo vista previa)

**Estado:** el primer planificador read-only está implementado en la rama de trabajo. Solo calcula una propuesta de partición de datos nueva dentro de un hueco interior GPT; no hay executor, no hay escritura y no formatea.

## Comando

En Windows/WinPE:

```sh
soptraz partition-plan --select sha256:<huella-del-disco> --start-lba 536576 --size-bytes 16777216 --type windows-data --json
```

Tipos admitidos en esta etapa:

- `windows-data`: GPT Microsoft Basic Data.
- `linux-filesystem`: GPT Linux Filesystem Data.

La herramienta vuelve a enumerar el almacenamiento, selecciona por huella SHA-256 estable y relee el disco físico. No acepta `PhysicalDriveN` como identidad seleccionada, tamaños de sector inferidos ni una captura aportada manualmente como sustituto del adaptador nativo.

## Condiciones para producir una propuesta

- Enumeración física completa; identidad estable y bus admitidos.
- Relectura de la tabla del mismo disco, con capacidad y geometría coincidentes.
- Handle de consulta compartido de solo lectura y sin mutaciones reportadas.
- GPT con copias primaria y de respaldo verificadas, arrays coincidentes y estado `valid`.
- Sector lógico de 512 o 4096 bytes.
- Inicio alineado a 1 MiB.
- Rango solicitado completamente dentro de un hueco libre **interior**, limitado por dos particiones existentes. Esta primera versión no propone espacio anterior a la primera partición ni posterior a la última: el parser aún no expone los límites usables GPT de forma independiente para ese cálculo.
- Rango y tamaño expresados en LBA inclusivo/bytes y sin desbordamientos, solapamientos ni inconsistencias.
- Cada entrada existente debe tener un número de slot GPT no nulo, dentro del límite del parser y sin duplicados; los Type GUID y Unique GUID deben ser válidos/no nulos, y los Unique GUID no pueden repetirse.

El informe muestra el layout actual, el hueco comprobado, la partición hipotética y el layout posterior ordenado. Los números de entrada GPT y el GUID único todavía no se asignan. El filesystem se informa como `not_created`.

## Integración en Field Desktop

La Toolbox de Field incorpora un panel de vista previa de nueva partición GPT debajo del inventario del disco seleccionado. El técnico indica el LBA inicial, el tamaño en MiB y el tipo de datos. Al solicitar el cálculo, Desktop vuelve a enumerar el almacenamiento mediante la huella estable y relee la tabla; reutiliza el mismo `partitionplan.Build` que la CLI, sin implementar un segundo algoritmo.

El resultado muestra el hueco que verificó el backend, el rango propuesto, el layout posterior y los findings. Si cambia la identidad física, capacidad o bus durante la revalidación, el estado queda bloqueado y se elimina también la propuesta visual; no se conserva un hueco ni una partición hipotética basada en una captura discrepante.

El panel solo permite **calcular una vista previa**. No ofrece botón de aplicar, borrar, formatear, mover, inicializar ni reparar el arranque. El estado de ejecución y escrituras permanece en `false`; tampoco demuestra exclusividad ni reserva un número de entrada GPT.

## Respaldo verificable de metadatos GPT (Windows/WinPE)

La Toolbox permite generar un archivo ZIP de preservación a partir del disco seleccionado por su huella estable. El capturador vuelve a abrir el disco con acceso de solo lectura, valida identidad, capacidad, bus y ambas copias GPT, y conserva estos cinco rangos originales:

1. Sector MBR protector completo (LBA 0).
2. Sector del encabezado GPT primario (LBA 1).
3. Array de entradas GPT primario, incluyendo el padding hasta el sector lógico.
4. Array de entradas GPT de respaldo, incluyendo el padding hasta el sector lógico.
5. Sector del encabezado GPT de respaldo (último LBA).

El manifiesto `manifest.json` registra huella pseudonimizada, Disk GUID, geometría, rangos LBA, tamaños válidos/capturados y SHA-256 de cada región. El ZIP también tiene un SHA-256 global. Antes de entregar el archivo, SOPTRAZ vuelve a parsear la tabla, relee los cinco rangos y rechaza la captura si detecta cambios durante el proceso.

El selector de destino exige un directorio local verificable en otro disco físico. El archivo se crea con permisos restrictivos, usando creación exclusiva (no sobrescribe), se sincroniza y se vuelve a leer para comprobar tamaño y SHA-256. Si falla la verificación posterior del destino o del archivo, el parcial que creó SOPTRAZ se elimina.

**Alcance actual del exportador GPT de Desktop:** Windows/WinPE y GPT con ambas copias completas y coincidentes. No restaura, no modifica el origen y no demuestra exclusividad del handle compartido. El manifiesto declara `restore_enabled=false` y `disk_writes_enabled=false`. El ZIP es una captura de preservación, no un botón ni una instrucción de recuperación automática.

## Preservación MBR/EBR y verificador desechable

La misma rama incorpora ahora un lector MBR que recorre la cadena EBR desde una única partición extendida. Reconoce las variantes extendidas MBR habituales `0x05`, `0x0F` y `0x85`; calcula el inicio de cada volumen lógico con el desplazamiento relativo al EBR actual y calcula el siguiente EBR con el desplazamiento relativo al inicio de la partición extendida. El recorrido se limita a 128 sectores EBR y valida firmas, slots reservados, tipos, indicadores de arranque, rangos dentro del contenedor, ciclos, solapamientos y sectores EBR que caigan dentro de datos lógicos.

Las particiones lógicas aparecen numeradas desde 5 y vinculadas a la partición extendida padre. Una cadena inválida, ambigua, cíclica, fuera de rango o con múltiples particiones extendidas deja el inventario en `partial` con un blocker; no se presenta una lista parcial como si fuera completa y el capturador rechaza esos casos.

El motor `BuildMBRMetadataBackup` conserva únicamente el sector lógico LBA 0 completo y cada sector EBR alcanzable por la cadena validada. El ZIP contiene el manifiesto, el rango LBA y SHA-256 de cada región, conteos de particiones lógicas/EBR y un SHA-256 del archivo completo. Antes de aceptar el archivo, SOPTRAZ vuelve a interpretar la tabla y relee los sectores para detectar cambios concurrentes. El proveedor nativo de Windows abre el disco seleccionado con acceso compartido de solo lectura y compara identidad, geometría y mapa antes/después.

El verificador `VerifyMBRMetadataBackupRestoreOnVirtualDisk` trabaja exclusivamente sobre un archivo de imagen raw temporal y privado (`.img`), creado con nombre exclusivo y permisos restringidos; no acepta rutas provistas por el usuario, no monta la imagen y no abre handles de dispositivos físicos. Comprueba geometría, restaura en ese archivo los sectores preservados, sincroniza, vuelve a leer, parsea el mapa y compara los bytes. Las pruebas inyectan una escritura parcial y un fallo de rollback, distinguiendo `rolled_back` de `rollback_unverified`. El archivo temporal se elimina al cerrar el objeto. Es una prueba de E/S sobre una imagen de laboratorio, no una prueba de fiabilidad de un dispositivo físico ni todavía una validación con VHD/VHDX montado por Windows.

**Estado de exposición:** El lector y el archivo MBR/EBR están conectados al backend de Field Desktop y al comando CLI. `soptraz partition-backup --scheme mbr|gpt --select sha256:<huella> --destination <archivo-nuevo.zip> [--json]` preserva el esquema indicado explícitamente: MBR guarda LBA 0 + EBR alcanzables; GPT conserva las cinco regiones validadas. Toolbox y CLI reutilizan el mismo escritor de archivos verificados y el mismo proveedor nativo Windows para revalidar el destino físico antes y después; ambos rechazan sobrescrituras, comprueban el SHA-256 por lectura posterior y exigen un destino en otro disco físico. Los capturadores físicos son Windows-only en esta entrega; Linux y macOS devuelven no soportado.

**Límites:** MBR es evidencia estructural, no cuenta con CRC como GPT. El archivo MBR/EBR no conserva datos de particiones, filesystem, sectores ajenos a LBA 0/cadena EBR ni garantiza arranque; aunque guarda los bytes del código MBR/EBR, no repara el bootloader. No hay restauración sobre discos físicos, ni escritura habilitada en CLI, Desktop o API pública. El manifiesto conserva `restore_enabled=false` y `disk_writes_enabled=false`.

### Comparación de capturas MBR/EBR y GPT

El núcleo incorpora `ComparePartitionMetadataBackups`: valida ambos ZIP, exige la misma huella física estable, capacidad y tamaño de sector lógico, y reconstruye los mapas desde las regiones preservadas, sin leer el disco actual. Excluye el contenedor extendido MBR del conteo de volúmenes y compara rangos LBA inclusivos entre particiones primarias/lógicas y entradas GPT. El resultado lista rangos coincidentes, exclusivos de MBR y exclusivos de GPT; conserva los tipos de partición de ambos formatos y registra qué captura fue cronológicamente anterior según sus marcas de tiempo.

`layout_ranges_identical` significa que todas las particiones de datos tienen exactamente los mismos límites LBA en ambas capturas; no significa que los tipos, filesystem, contenido o arranque sean equivalentes. La cronología solo ordena las capturas: no prueba que haya ocurrido una conversión correcta ni que no existan escrituras intermedias.

**Estado de exposición:** la API está conectada al comando CLI `partition-compare`; la pantalla/expediente Field Rescue Case todavía está pendiente. Ejemplo:

```sh
soptraz partition-compare --mbr-backup antes-mbr.zip --gpt-backup despues-gpt.zip --json
```

El comando lee dos ZIP locales acotados, exige rutas distintas y valida ambos archivos completos sin extraer contenido a carpetas. Compara la misma huella, capacidad, sector lógico, rangos y marcas de tiempo. La comparación no habilita restauración, no modifica archivos de respaldo ni escribe sobre discos.

## Bloqueos deliberados

Esta entrega no permite borrar, formatear, redimensionar, mover, copiar ni inicializar discos. El planificador de nuevas particiones continúa siendo GPT-only y solo propone un hueco interior; que el parser pueda leer MBR/EBR no habilita un plan ni una operación sobre ese formato.

GPT parcial, copias GPT discrepantes, identidad ambigua, sectores no admitidos, cadenas EBR dudosas y layouts con rangos solapados permanecen bloqueados. RAID, Storage Spaces, LVM, volúmenes compuestos, cifrado, discos dinámicos y relaciones de arranque sin resolver no se consideran simples huecos libres.

Aunque una partición aparezca como ESP, MSR, WinRE, Linux o datos, las etiquetas son evidencia del tipo GPT y no demuestran por sí solas el contenido ni sus dependencias. Por eso el comando solo propone una partición nueva de datos en espacio libre verificado: no elimina ni modifica objetos existentes.

## Garantías y límites

El contrato `partition-plan` declara siempre:

- `execution_enabled=false`
- `disk_writes_enabled=false`
- `mutations_applied=false`
- `entry_slot_assigned=false`
- `filesystem_state=not_created`

El handle de lectura compartido no demuestra exclusividad: Windows u otro proceso puede cambiar el disco después de la captura. Un futuro executor deberá volver a enumerar y revalidar identidad, Disk GUID, geometría y layout inmediatamente antes de cada operación. También necesita backup de metadatos en un destino independiente, revisión de dependencias EFI/BCD/GRUB, autorización humana separada, journal y verificación posterior.

## Siguiente secuencia

1. Completar la matriz de laboratorio: fallos de lectura/escritura, cancelación durante la captura, enlaces EBR múltiples, cadenas al límite de 128 entradas, sectores 4Kn y restauración/rollback sobre imágenes raw temporales.
2. Conectar `partition-compare` al expediente Field Rescue Case y a Toolbox para cargar dos ZIP ya validados y presentar rangos coincidentes/exclusivos sin depender de la terminal.
3. Incorporar topología de volúmenes, BitLocker/cifrado y grafo de arranque antes de planificar eliminación o formato.
4. Evaluar una siguiente capa de integración de VHD/VHDX o loop devices dentro de una VM de laboratorio para comprobar interacción con los drivers del sistema operativo. Mantener el ejecutor de laboratorio separado de dispositivos físicos y usar únicamente imágenes desechables.
5. Mantener la restauración física bloqueada hasta demostrar rollback robusto, comparación posterior de cada región, revalidación de identidad justo antes de escribir, exclusión de escritores, autorización humana independiente y revisión de seguridad. Nunca aceptar scripts DiskPart libres ni invocar herramientas desde la IA.

Esta etapa es una vista previa para técnico, no una autorización ni una promesa de que un disco pueda modificarse con seguridad.
