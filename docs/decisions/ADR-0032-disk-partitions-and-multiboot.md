# ADR-0032 — Administración segura de particiones y arranque multi-OS

- **Estado:** decisión de arquitectura aceptada. Inventario GPT/MBR read-only y primera vista previa GPT de creación en hueco interior están implementados en la rama de trabajo; no hay executor de particiones ni reparación multi-OS habilitados.
- **Fecha:** 2026-12-18
- **Ámbito:** Field Rescue / Disk & Boot Management.
- **Relacionado:** ADR-0030 (Registry offline), ADR-0031 (EVTX offline), Issue #148, Issue #5/M1.4, Issue #4/M1.5, #121 y #136.

## Contexto

Field Rescue debe recuperar Windows que no arranca, pero también administrar el almacenamiento y el ciclo de vida de los sistemas instalados. El técnico tiene que poder preparar un disco, crear y formatear particiones, quitar un sistema operativo sin destruir el arranque del que queda, o preparar espacio para instalar un segundo sistema operativo y ofrecer un menú al usuario al encender.

No es una sola operación. La partición que contiene los datos de un sistema, la partición EFI que contiene sus archivos de arranque y la entrada que el firmware usa para encontrarlos son objetos distintos. Una ESP puede alojar archivos de varios sistemas operativos. Borrar Linux no autoriza borrar la ESP completa ni EFI/Microsoft; borrar Windows no autoriza borrar el GRUB que permite arrancar Linux. Microsoft define el layout UEFI/GPT con ESP FAT32, MSR, partición Windows y recuperación; la partición EFI es administrada por el sistema y no debe convertirse en un volumen genérico de datos.

## Decisión

### 1. Separar cuatro capacidades

1. **Disk Inventory (solo lectura):** identifica discos físicos, controladores, particiones, volúmenes, cifrado, salud, instalaciones y relaciones de arranque.
2. **Partition Planner (sin escribir):** calcula un antes/después exacto, dependencias, espacio disponible, precondiciones y riesgos; genera un plan tipado y revisable.
3. **Partition Executor (escritura explícita):** ejecuta solo operaciones allowlisted y aprobadas sobre identidades revalidadas. No acepta shell, scripts arbitrarios ni argumentos libres.
4. **Boot Manager Repair (escritura explícita):** restaura o configura las cadenas de arranque de Windows/Linux y un menú multi-OS, sin reemplazar automáticamente el cargador elegido por el usuario.

El asistente IA puede resumir el inventario, explicar alternativas y redactar un plan. Nunca elige el disco final, autoriza, ejecuta, confirma ni amplía el alcance de una operación destructiva.

### 2. Modelo de inventario y procedencia

La identidad no puede depender solo de Disk 0, /dev/sda, letras de unidad o el orden de detección. El inventario debe incluir, según cobertura real:

- Identidad estable del disco: proveedor/modelo, serial/WWN/EUI cuando exista, PnP/devpath, bus/controlador, capacidad exacta, sector lógico/físico, GUID GPT o firma MBR, topología y estado de removible.
- Particiones: índice observado, GUID/MBR type, unique partition GUID, LBA inicial/final, tamaño exacto, atributos/flags, filesystem, UUID/label si es seguro, estado montado, cifrado y rol probable.
- Instalaciones: raíz Windows, hive SYSTEM/SOFTWARE, Linux root/boot, distro/version cuando pueda identificarse, cifrado LUKS/BitLocker, LVM/RAID y volúmenes dependientes.
- Arranque: modo UEFI/BIOS, Secure Boot, TPM visible, BootCurrent, BootOrder, BootNext, ESP(s), ficheros EFI, BCD, configuración GRUB/systemd-boot y relación entre cada entrada y la partición/disco destino.

La relación entre disco, partición, volumen, archivo EFI, entrada NVRAM y sistema operativo debe representarse como un grafo de dependencias. Los indicadores heurísticos no se convierten en certeza. Si la identidad física o la relación de arranque es ambigua, se permite inspeccionar pero no modificar.

### 3. Operaciones previstas y niveles de riesgo

| Operación | Alcance previsto | Puerta inicial |
|---|---|---|
| Crear partición | Crear en espacio no asignado, con tipo y tamaño explícitos | Disco exacto, layout y destino revalidados |
| Formatear | Crear filesystem en una partición seleccionada | Confirmación destructiva; comprobar que no es ESP/MSR/WinRE/OEM ni contiene un SO |
| Eliminar partición | Eliminar una partición de datos o una perteneciente a un SO ya identificado | Grafo de dependencias; nunca borrar por tamaño/label solamente |
| Reducir / ampliar | Redimensionar filesystem + partición en una secuencia compatible | FS limpio, desmontado cuando corresponda, espacio y backup comprobados |
| Mover / copiar | Mover o copiar particiones y actualizar referencias/UUID/boot si procede | Fase avanzada; laboratorio y recuperación de fallos |
| Crear tabla GPT/MBR | Reinicializar un disco explícitamente elegido | Operación de borrado de disco separada, doble confirmación |
| Sanear / borrado seguro | NVMe Sanitize, ATA Secure Erase o equivalente | Producto separado; nunca se equipara con borrar una partición o formatear |

El formateo, el borrado de una partición y el saneamiento físico/criptográfico no son equivalentes. El motor no prometerá recuperación de datos ni un rollback de datos tras borrar o formatear. Una copia de la tabla de particiones tampoco es una copia de los archivos.

### 4. Protección del origen y autorización

Antes de cualquier escritura:

1. Enumerar todos los discos y marcar el medio USB desde el que está ejecutándose SOPTRAZ; excluirlo del conjunto de destinos salvo un flujo de preparación de medios independiente.
2. Seleccionar un único disco por identidad estable y mostrar marca/modelo/capacidad/interfaz/identificador y layout completo. El número de disco o letra no basta.
3. Revalidar identidad, GUID, geometría y particiones inmediatamente antes de cada etapa. Si cambia cualquier condición, abortar.
4. Comprobar SMART/health y errores de lectura. Un disco inestable, con desconexiones o condición crítica bloquea las operaciones de particionado; primero debe evaluarse preservación/imagen y posible derivación.
5. Detectar BitLocker, LUKS, FileVault, LVM, RAID, Storage Spaces, discos dinámicos, VMD/RST y volúmenes montados/hibernados. Lo no soportado queda bloqueado y explicado, nunca forzado.
6. Exigir una copia de seguridad independiente y verificada de los datos importantes. La exportación de GPT/MBR y sus sectores críticos es evidencia auxiliar, no backup de datos.
7. Mostrar diff de layout antes/después, cada partición afectada, datos que se perderán, efectos sobre ESP/BCD/GRUB/WinRE y pasos posteriores.
8. Exigir aprobación humana separada del plan IA y confirmación escrita del tipo de operación y del disco destino. Para borrar/format/reinicializar se requiere segunda confirmación explícita; el texto debe identificar exactamente el objeto afectado.
9. Guardar journal de operación/checkpoints en el USB SOPTRAZ u otro destino no afectado. El registro no incluye claves, contraseñas ni nombres de archivos personales.
10. Tras ejecutar, volver a enumerar y verificar tabla, filesystem, UUID, ESP, archivos de arranque, entradas y sistemas. El técnico debe probar el reinicio y confirmar el resultado.

No hay botón universal «deshacer». Una operación incompleta puede dejar el equipo sin arranque; el journal solo registra y ayuda a diagnosticar, no revierte automáticamente datos o movimientos. La cancelación solo detiene en límites seguros y nunca interrumpe una escritura nativa en mitad de una operación sin un estado conocido.

### 5. Reglas de preservación para UEFI/GPT

- Para equipos UEFI modernos, GPT es el camino normal. El layout Windows suele incluir ESP FAT32, MSR de 16 MB, Windows NTFS y partición WinRE/Recovery. El ESP no se comparte como disco de datos y nunca se formatea durante una instalación dual-boot si contiene archivos de otro sistema.
- En GPT/UEFI, cada SO debe tener un conjunto de archivos de arranque dentro de una ESP identificada. Se conserva todo el árbol EFI no relacionado con la operación; no se eliminan carpetas EFI/Microsoft, EFI/ubuntu, EFI/systemd u otras por conjetura.
- Se preservan WinRE, MSR, particiones OEM y particiones desconocidas hasta demostrar su función. Una partición pequeña no es automáticamente descartable.
- BIOS/MBR se trata como modo heredado separado. No se mezclan reparaciones UEFI con MBR ni se convierte GPT↔MBR automáticamente.
- No se asume que la ESP del SO esté en el mismo disco que su partición root. El inventario debe detectar ESPs y boot files en otros discos antes de eliminar una unidad.
- Las operaciones sobre NVRAM preservan BootOrder/BootNext y las entradas ajenas. No se hace clear ni reset general del firmware como reparación.

### 6. Flujos multi-OS requeridos

**Quitar Linux y conservar Windows**
- Identificar root Linux, /boot, LUKS/LVM/RAID, swap y cualquier ESP relacionada.
- Confirmar si la ESP es compartida o si el Windows Boot Manager reside en un segundo disco.
- Eliminar solo las particiones Linux seleccionadas; preservar ESP y los archivos/entradas Windows.
- Si el cargador Windows está dañado, restaurar archivos y entrada Windows mediante BCDBoot desde WinPE con origen/ESP revalidados; no formatear ESP por defecto.
- Retirar referencias de arranque Linux solo cuando se compruebe que ya no las necesita otra instalación. Verificar BootOrder y reinicio a Windows.

**Quitar Windows y conservar Linux**
- Identificar NTFS Windows, MSR y WinRE que realmente pertenecen a esa instalación; no asumir que Recovery/OEM son Windows sobrante sin comprobarlo.
- Preservar ESP compartida y archivos del cargador Linux.
- Revalidar GRUB/systemd-boot, root y UUIDs después del cambio. Regenerar configuración Linux desde el sistema/medio compatible solo con aprobación.
- Eliminar el directorio EFI/Microsoft o entrada NVRAM de Windows solo después de verificar que no existe otra instalación Windows que los use.

**Agregar Linux a un Windows existente**
- Primero comprobar firmware UEFI/GPT, ESP, espacio libre, BitLocker y salud del disco.
- Reducir Windows usando un camino compatible con NTFS y dejar espacio no asignado; nunca mover la partición cifrada/hibernada por el camino genérico.
- Preparar destino para el instalador oficial; preservar ESP existente y montarla sin formatear.
- Guiar al técnico al instalador/distro oficial y verificar su salida. No incluir una instalación autónoma de Linux genérica ni descargar una ISO no validada.
- Después de instalar, detectar el nuevo cargador y configurar el menú elegido, dejando Windows y Linux verificables.

**Agregar Windows a Linux existente**
- Identificar espacio libre y layout Linux, LUKS/LVM/RAID y ESP.
- Preparar el espacio solo tras backup y plan. Guiar al instalador Windows oficial.
- Windows puede cambiar el orden UEFI; revisar y restaurar el gestor preferido sin borrar las entradas Linux.
- Revalidar GRUB/systemd-boot y archivos EFI después de la instalación.

### 7. Menú de arranque y cadena de confianza

No se desarrollará un cargador de sistema operativo propio. SOPTRAZ administrará y verificará cargadores maduros del sistema:

- Windows Boot Manager / BCD y BCDBoot para instalaciones Windows. BCDBoot también puede reparar la partición de sistema y agregar opciones Windows; por defecto puede mover Windows Boot Manager al inicio del orden UEFI, por lo que el plan debe decidir y verificar preservación de BootOrder.
- GRUB2 para escenarios mixtos Windows/Linux con menú y timeout, manteniendo shim/GRUB/kernel firmados cuando Secure Boot esté activo.
- systemd-boot para instalaciones Linux compatibles UEFI y entries conforme a Boot Loader Specification; no es una solución universal de todas las distros ni de Legacy BIOS.
- UEFI firmware boot entries como mecanismo de fallback/selección cuando convenga, sin reordenar ni borrar las entradas existentes por defecto.

La detección de otros sistemas no se confiará a un escaneo indiscriminado que monte todas las particiones. SOPTRAZ preferirá detectar explícitamente archivos EFI y sus firmas/rutas, leer configuraciones permitidas y generar un plan tipado. La incorporación de os-prober exige una evaluación separada de seguridad, porque su comportamiento puede montar otras particiones para detectar sistemas.

Para el usuario final, el asistente debe ofrecer: menú visible en cada inicio con timeout configurable, SO por defecto, y posibilidad de volver al menú/firmware. La configuración final depende del cargador instalado y de Secure Boot; se valida sobre hardware y distros concretas. No se desactiva Secure Boot automáticamente ni se registra una clave MOK sin un procedimiento separado y explicado.

### 8. Matriz de bloqueo

Bloquear cambios y ofrecer solo diagnóstico/orientación cuando:

- disco físico o partición objetivo no se puede identificar inequívocamente;
- la unidad es el USB activo, un disco con evidencia de daño físico o un miembro de RAID/Storage Spaces/dynamic disk no soportado;
- el volumen está montado, hibernado, sucio, bloqueado por cifrado, o no se conocen las claves de recuperación disponibles para el propietario;
- la tabla GPT/MBR es inconsistente, se detectan entradas solapadas, geometría desconocida o sector 4Kn no validado;
- hay dependencias de ESP/BCD/GRUB o sistemas operativos que el análisis no puede asociar;
- no hay backup de datos verificado para operaciones de movimiento/reducción/formateo/borrado;
- Secure Boot/TPM o la cadena de confianza no puede preservarse;
- se desconoce la licencia, hash, firma, versión o integridad de una herramienta auxiliar.

### 8.1 Autorización del técnico y bloqueos anulables

La matriz anterior clasifica precondiciones conservadoras; no convierte cada una en una prohibición permanente. Desde ADR-0033, cada hallazgo debe declararse como advertencia, bloqueo anulable por el técnico o límite de capacidad/integridad.

Un técnico podrá continuar sin backup independiente, con evidencia parcial o sin rollback automático cuando el ejecutor exista, el objetivo esté identificado y el plan exacto sea revisable. Debe aceptar los hallazgos concretos, declarar el motivo, escribir la confirmación del objeto y quedar auditado.

No se puede usar esta facultad para transformar una identidad desconocida en conocida, reutilizar un plan tras cambiar el disco, ignorar discrepancias de hash ni ejecutar una operación para la cual SOPTRAZ no tiene adaptador. En esos casos se ofrece una selección/reidentificación nueva, otra ruta o intervención manual registrada. La política completa está en ADR-0033-technician-risk-override.md.

### 9. Tecnología elegida y límites

**Windows-first:** WinPE + ADK como entorno de ejecución principal. DiskPart/Storage nativo para leer y aplicar particiones con un wrapper de acciones fijas; BCDBoot para boot files; DISM para operaciones de servicing específicas. No se ejecutan scripts DiskPart libres ni se habilita clean como herramienta cotidiana.

**Linux complementario:** GParted como referencia madura para GUI y libparted/filesystem tools; GParted Live o SystemRescue como candidatos a un segundo modo arrancable, no como sustituto de WinPE. GParted soporta creación/borrado/redimensionado/movimiento/copias y múltiples filesystems, pero su manual advierte de pérdida de datos por fallos de software/hardware/energía. La licencia de GParted es GPL-2.0-or-later; cualquier distribución integrada requiere revisar el conjunto de paquetes/dependencias, avisos, fuentes correspondientes, supply chain, hashes y licencias de la imagen completa. La web de GParted Live declara soporte para equipos x86; ARM64 queda por validar y no se presume disponible.

**Orquestación compartida:** motor Go tipado y agnóstico al SO para inventario, plan, confirmación, journal, guardrails y validación. Adaptadores nativos por plataforma. UI de técnico explica las decisiones en español. No depender de la GUI de Wails dentro de WinPE hasta comprobar runtime/WebView/dependencias; puede requerirse un shell de rescate separado.

### 10. Entrega por etapas

- **P0 — inventario de disco y grafo de arranque, solo lectura:** resolver identidad física (#136), GPT/MBR, roles y ESPs; detectar OS/volúmenes/cifrado; capturar BCD/UEFI/GRUB de forma limitada.
- **P1 — backup de metadatos y planificador:** la vista previa GPT read-only de creación en un hueco interior está implementada en `partition-plan`; el backup verificable de metadatos, el snapshot persistente y el grafo de dependencias siguen pendientes.
- **P2 — preparación de discos vacíos/nuevos:** GPT/MBR y particiones con templates explícitos para destino limpio; formato de particiones recién creadas. Nunca borrar un disco interno para instalar sin confirmación.
- **P3 — gestión simple de particiones de datos:** crear/eliminar/formatear particiones no-SO y no-boot; crecimiento/reducción solo para combinaciones filesystem/plataforma probadas.
- **P4 — reparación de arranque de un solo SO:** Windows BCD/EFI y Linux GRUB/systemd-boot, preservando las otras entradas y probando la cadena completa.
- **P5 — retiro/instalación guiada multi-OS:** Windows→Linux, Linux→Windows, eliminar un SO conservando el otro, shared ESP, menú de selección y rollback operativo documentado.
- **P6 — avanzado:** mover/copiar particiones, LUKS/LVM/RAID/Storage Spaces, discos dinámicos, restauración compleja de GPT, saneamiento y clonación. Requiere gates independientes.

### 11. Aceptación de laboratorio

Matriz de VMs con discos desechables y snapshots, más equipos físicos representativos: UEFI y Legacy, Secure Boot activo/inactivo, TPM/BitLocker, GPT/MBR, 512e/4Kn, SATA/NVMe, Intel VMD/RST, RAID soportado y no soportado, varios discos, USB, ESP compartida y separada, Windows 10/11 y distribuciones Linux soportadas. Casos de prueba incluyen particiones solapadas/dañadas, falta de energía simulada en disco descartable, cancelación en límites seguros, reboot real, BootOrder alterado, BitLocker recovery y arranque de ambos SO. Un build o test unitario no habilita uso en producción.

## Consecuencias

El particionado y el multiboot pasan a ser funciones de producto obligatorias de Field Rescue, pero **no se habilitan todavía**. Los bloqueos existentes de TUF M1.4/#5, supervisor M1.5/#4, ejecución offline #121 e identidad/preservación #136 siguen siendo requisitos. Primero se completa inventario físico y grafo de arranque de solo lectura; luego planificador/backup; finalmente se abre cada operación destructiva por su gate propio.