# Field Rescue — particiones, sistemas operativos y arranque multi-OS

**Investigación:** 2026-12-18  
**Estado:** requerimiento incorporado al alcance de Field Rescue y arquitectura definida en ADR-0032. No hay motor de particionado ni reparación multi-OS implementados.  
**Seguimiento:** [Issue #148 — Field Rescue](https://github.com/JavierGrecco/SOPTRAZ/issues/148).

## 1. Capacidad requerida

El USB booteable SOPTRAZ debe incluir un centro de almacenamiento y arranque que pueda:

- Inspeccionar discos físicos, particiones, volúmenes, filesystems, cifrado y sistemas operativos.
- Crear y eliminar particiones; formatear volúmenes seleccionados; reducir y ampliar particiones cuando la combinación filesystem/controlador esté probada.
- Preparar discos nuevos, vacíos o espacio sin asignar con layouts de instalación validados.
- Eliminar un sistema operativo conservando el otro y dejando sano su cargador/firmware.
- Preparar espacio para instalar un segundo sistema y dejar un menú claro para que el usuario elija SO al iniciar.
- Diagnosticar y reparar de forma acotada Windows Boot Manager/BCD/EFI y GRUB/systemd-boot, preservando los demás sistemas.
- Verificar la cadena de arranque real después de cada cambio.

No debe tratar «formatear», «borrar partición», «borrar sistema operativo» y «sanear físicamente un disco» como sinónimos.


## 1.1. Arquitectura del medio USB de 128–512 GB

La capacidad de un pendrive de 128, 256 o 512 GB **sí se aprovecha**. No hay motivo para limitar SOPTRAZ a un USB de 8/16 GB: el volumen arrancable debe ser pequeño y el espacio restante funciona como almacén de contenido offline.

### Perfil inicial recomendado

| Capacidad nominal del USB | BOOT — FAT32 | DATA — NTFS |
|---|---:|---:|
| 128 GB | 2–4 GB | Todo el espacio restante |
| 256 GB | 2–4 GB | Todo el espacio restante |
| 512 GB | 2–4 GB | Todo el espacio restante |

El valor de BOOT es un punto de partida, no un tamaño rígido: el preparador calculará el espacio real ocupado por WinPE, componentes opcionales, controladores de arranque y margen de actualización antes de crear el medio. El ejemplo de Microsoft para WinPE usa una partición FAT32 de 2 GB y una segunda partición NTFS para imágenes. Los números disponibles que muestre Windows serán ligeramente inferiores a la capacidad comercial nominal.

**BOOT (FAT32):** contiene el cargador UEFI firmado y el conjunto mínimo de WinPE. UEFI debe poder leerlo directamente. FAT32 admite archivos de hasta 4 GB; el formato de medios WinPE documentado por Microsoft también impone una limitación de 32 GB a la partición que prepara su herramienta. Por tanto, no alojaremos aquí ISO/WIM grandes ni catálogos completos.

**DATA (NTFS):** contiene los recursos grandes y se lee después de que WinPE inicia:
- `SOPTRAZ/Runtime/<arch>/`: aplicaciones y módulos de SOPTRAZ compatibles con la arquitectura arrancada.
- `Images/Windows/<release>/<arch>/`: ISO importadas, `install.wim`, `install.esd`, `boot.wim` y material de servicing.
- `Drivers/OEM/<vendor>/<model>/<arch>/`: controladores OEM firmados para storage, VMD/RST, NVMe, Ethernet y hardware objetivo.
- `Packages/Offline/<bundle-id>/`: paquetes verificados y sus metadatos de procedencia.
- `Catalogs/Offline/`: inventarios de compatibilidad, manifiestos y documentación offline en español.
- `Cases/<case-id>/`: informes y evidencia exportada, sin secretos.

Al iniciar, SOPTRAZ descubrirá DATA por una marca de volumen y un manifiesto validado; **nunca asumirá que el volumen es D:, E: o una letra fija**. La identidad del USB y el manifiesto se comprobarán antes de usar sus archivos. Si DATA falta, está dañada o no valida, el entorno debe seguir en modo diagnóstico limitado y explicar qué contenido no está disponible.

### Límites de arquitectura y red

- El USB multi-partición requiere WinPE y PC técnico compatibles; Microsoft documenta soporte a partir de Windows 10, versión 1703, para el escenario multi-partición.
- El medio UEFI debe incluir la arquitectura correcta: x64 para equipos UEFI x64 y ARM64 para equipos UEFI ARM64. No se asume arranque cruzado entre arquitecturas.
- El ADK y su complemento WinPE se instalan por separado y los componentes opcionales deben coincidir en versión y arquitectura con la imagen. A fecha de esta revisión, Microsoft publica ADK 10.1.26100.9457 (septiembre de 2026) para Windows 11 26H2/25H2/24H2 y anteriores soportados, y ADK 10.1.28000.3481 (octubre de 2026) para Windows 11 26H1 x64/Arm64. La selección final seguirá la compatibilidad del equipo destino, no solo la versión más nueva.
- Para la cadena UEFI 2023 CA, Microsoft documenta `MakeWinPEMedia /UFD ... /bootex` desde ADK 10.1.26100.2454 en adelante. El preparador deberá comprobar el estado de revocación/firmware y probar ambas cadenas firmadas antes de publicar perfiles.
- WinPE ofrece Ethernet como ruta de red base, sujeto al controlador. **No ofrece conectividad inalámbrica general**. `WinPE-WiFi-Package` se usa en la imagen base de WinRE y no se distribuye como componente autónomo de WinPE. `WinPE-RNDIS` puede servir para tethering USB solo en dispositivos que implementen RNDIS; `WinPE-Dot3Svc` es 802.1X cableado, no Wi-Fi. No prometemos navegador/descargas inalámbricas desde el WinPE propio.
- Wi-Fi de recuperación y navegación general son necesidades distintas. La conectividad Wi-Fi de WinRE es limitada a escenarios y perfiles compatibles; para navegación/descarga general se evaluará un entorno externo licenciado y probado, o tethering RNDIS/Ethernet, sin convertir esa excepción en requisito universal.
- Para operaciones de lectura/escritura intensiva de imágenes, el técnico debe preferir un SSD externo USB 3.x probado frente a un pendrive económico. El USB de rescate no será la única copia de seguridad del usuario: un respaldo crítico requiere otro dispositivo físico o destino independiente.

### Seguridad del preparador

El preparador modifica el propio USB y por tanto también es una operación destructiva. Debe identificar el medio por una selección física revalidada, mostrar modelo/capacidad/interfaz/huella y el contenido que se perderá, exigir confirmación explícita, crear BOOT y DATA, escribir el bootloader de Microsoft/WinPE según perfil, verificar firmas y hashes y hacer una lectura de comprobación al finalizar. Si hay discos/USB ambiguos, la tarea se bloquea. Nunca ejecutará `clean` sobre el primer disco removible encontrado ni confundirá el medio de rescate con el disco interno averiado.

**Estado:** arquitectura y límites documentados; el preparador no está implementado. No se ha escrito ni arrancado un USB SOPTRAZ real.

## 2. Por qué el mapa de particiones no alcanza

Una instalación Windows UEFI/GPT típica puede contener ESP FAT32, MSR, Windows NTFS y una partición Windows RE. Linux puede instalar GRUB/shim o systemd-boot en la misma ESP. Además, el firmware mantiene entradas NVRAM Boot#### y un BootOrder separado de los archivos que están dentro de ESP. Por eso el técnico necesita un grafo completo de dependencias, no un botón «borrar Linux» basado en el tamaño de una partición.

Una partición EFI puede servir a varios sistemas. Debe preservarse el árbol EFI completo mientras quede algún SO que dependa de él. Igualmente se debe conservar la partición WinRE y las particiones OEM cuyo rol no se haya demostrado.

## 3. Diferencia de las operaciones

| Acción | Efecto | Nivel |
|---|---|---|
| Crear partición | Reserva una región del disco | Alto |
| Formatear | Crea un filesystem nuevo; los datos anteriores se consideran perdidos | Destructivo |
| Eliminar partición | Quita su entrada de la tabla; no equivale a borrado seguro del medio | Destructivo |
| Reducir/ampliar | Cambia filesystem y límites de partición; puede mover metadatos/datos | Muy alto |
| Mover/copiar | Reubica bloques o clona una región y puede cambiar UUID/boot references | Muy alto |
| Reinicializar GPT/MBR | Sustituye la estructura de particiones del disco | Destrucción del disco |
| Reparar bootloader | Modifica ESP, BCD, GRUB, systemd-boot o NVRAM | Alto |
| Saneamiento | Intenta eliminar datos de forma física/criptográfica | Capacidad separada |

GParted ofrece create/delete/resize/move/copy y herramientas para varios filesystems, pero su manual advierte que un fallo de software, hardware o energía puede provocar pérdida de datos. La existencia de una GUI madura no sustituye backup, preflight ni autorización.

## 4. Escenarios dual-boot que el sistema debe resolver

### 4.1 Eliminar Linux y conservar Windows

1. Identificar las particiones Linux (ext4/Btrfs/XFS, swap, LUKS, LVM o RAID) y asociarlas a una instalación concreta.
2. Localizar la ESP usada por Windows y Linux. Puede estar en otro disco.
3. Confirmar que existe EFI/Microsoft/Boot/bootmgfw.efi válido y que la instalación Windows corresponde a esa ESP.
4. Planificar solo la eliminación de las particiones Linux aprobadas. No formatear ni borrar la ESP.
5. Si Windows Boot Manager está roto, restaurar desde el Windows offline revalidado con BCDBoot, con opción de preservar el BootOrder según el plan.
6. Retirar una entrada UEFI de Linux solo si se confirma que ya no apunta a otra instalación. Verificar reinicio a Windows.

### 4.2 Eliminar Windows y conservar Linux

1. Reconocer Windows NTFS, MSR, WinRE y posibles particiones OEM; no clasificar solo por tamaño.
2. Comprobar si GRUB/systemd-boot y Windows comparten ESP.
3. Preservar root Linux, /boot, LUKS/LVM/RAID y todos los archivos EFI del Linux restante.
4. Planificar eliminación exclusiva de las particiones Windows seleccionadas.
5. Revalidar UUID/configuración y menú Linux; retirar archivos/entradas Microsoft solo tras demostrar que otra instalación Windows no los usa.
6. Reiniciar y validar que Linux continúa arrancando.

### 4.3 Instalar Linux junto a Windows

- Verificar GPT/UEFI, espacio, estado NTFS, salud del SSD y BitLocker.
- Si BitLocker está activo, no asumir que Linux puede leer Windows. La documentación Ubuntu indica que el instalador no puede mapear de forma segura el volumen cifrado y que la instalación alongside no es segura en ese estado. La alternativa es resolverlo desde el Windows propietario o instalar en otro disco no cifrado.
- Reducir la partición Windows mediante un camino compatible y dejar espacio no asignado.
- Guiar al instalador Linux oficial; reutilizar la ESP como punto de montaje y **no formatearla**.
- Después, validar Secure Boot y el gestor de arranque; crear un menú visible con ambos SO solo después de verificar los cargadores.

### 4.4 Instalar Windows junto a Linux

- Confirmar espacio, layout GPT/UEFI y ubicación de ESP.
- Preservar particiones Linux y su ESP; instalar Windows desde medio oficial en el destino seleccionado.
- Releer BootOrder tras la instalación porque Windows Boot Manager puede quedar en la primera posición.
- Restaurar el menú/gestor preferido sin borrar la entrada Linux. Si se elige GRUB, debe ser una instalación firmada compatible con Secure Boot.
- Verificar ambos SO después de reiniciar.

## 5. Menú al encender

El menú de selección puede vivir en un gestor ya soportado, no en un bootloader propio de SOPTRAZ:

- **GRUB2:** alternativa general para Linux + Windows cuando se requiere menú visible, timeout y selección por usuario. Debe generarse con entradas identificadas de forma explícita. No se confiará la detección a escaneos indiscriminados.
- **systemd-boot:** opción para sistemas Linux UEFI que usan Boot Loader Specification; sus archivos/entries deben residir en ESP o XBOOTLDR. No cubre el escenario Legacy BIOS ni todas las distribuciones.
- **Windows Boot Manager:** ruta nativa preferida para varios Windows y para reparar boot files de Windows; no se presenta como administrador universal de Linux.
- **Menú UEFI del firmware:** alternativa de recuperación y fallback cuando el usuario prefiere elegir desde el equipo.

Con Secure Boot, mantener la cadena firmada es condición de aceptación. Ubuntu documenta shim firmado por Microsoft, GRUB firmado por Canonical y kernel firmado; SOPTRAZ no deshabilitará Secure Boot por defecto. Cambios de firmware/BCD/BootOrder pueden activar recuperación BitLocker, por lo que se debe comprobar previamente que el dueño/organización dispone de la clave y no almacenarla dentro de SOPTRAZ.

## 6. Tecnología / proyecto maduro

| Capa | Base propuesta | Uso |
|---|---|---|
| Windows Offline | WinPE + ADK, DiskPart/Storage nativo, BCDBoot | Diagnóstico y operaciones partición/arranque Windows; scripts fijos generados por SOPTRAZ |
| Linux Offline | GParted/libparted + herramientas filesystem | GUI madura para create/delete/format/resize/move/copy y soporte de filesystems |
| Rescue Linux extendido | SystemRescue como modo/medio separado | Cuando se requiera entorno Linux general, filesystem/RAID/LUKS y herramientas adicionales |
| Boot Windows | BCDBoot/BCD | Recuperar archivos EFI y configuración Windows |
| Boot Linux | GRUB2/shim o systemd-boot | Preservar/configurar entradas Linux firmadas y menú |
| Orquestación | Go SOPTRAZ | Inventario, grafo, plan/diff, aprobación, journal, guardrails y verificación |

GParted declara GPL-2.0-or-later y GParted Live publica una imagen live para x86. Si SOPTRAZ redistribuye GParted o una imagen basada en ella, se necesita un inventario de paquetes/dependencias, cumplimiento GPL, fuentes correspondientes, avisos, hashes/firma, revisión supply chain y análisis de compatibilidad. El primer enfoque puede ser enlazar/obtener la imagen upstream oficial en el medio de un catálogo validado, en vez de reempaquetarla a ciegas.

El Wails Desktop actual no se presume ejecutable dentro de WinPE. La experiencia de rescate puede requerir un shell específico de WinPE/Go y otra interfaz para el entorno Linux, manteniendo el motor y contratos comunes. Nada de esto se resuelve copiando el frontend actual dentro de una ISO.

## 7. Seguridad y límites no negociables

- Primera fase solo lectura: identidad, layout GPT/MBR, estado de filesystems, BitLocker/LUKS, ESP, BCD/GRUB, UEFI BootOrder.
- No permitir target por nombre volátil (Disk 0, /dev/sda, C:) sin identidad persistente y revalidación.
- No borrar/formatear ESP, MSR, WinRE, OEM recovery, particiones de origen/destino o el USB SOPTRAZ por defecto.
- Antes de cualquier resize/move/format/delete: copia verificada de datos en otro dispositivo, snapshot de tabla GPT/MBR, backup de boot config y estado de cifrado.
- Si SMART indica falla física, detener particionado; primero preservar/imaging según gates #136.
- Si BitLocker está bloqueado, no inferir contenido ni intentar desbloquearlo automáticamente. La clave pertenece al propietario/organización.
- RAID, VMD/RST, Storage Spaces, dynamic disks, LUKS, LVM, 4Kn y multi-disk se habilitan por matriz validada; lo no soportado se bloquea.
- Presentar un antes/después exacto, precondiciones, advertencias y consecuencias. La IA no aprueba ni ejecuta.
- El journal se almacena fuera del disco objetivo y no promete rollback de datos.
- Cada operación se añade mediante un gate independiente de TUF M1.4/#5, supervisor M1.5/#4, ejecución offline #121 e identidad/preservación #136.

## 8. Etapas propuestas

1. **P0:** inventario físico estable + layout GPT/MBR + grafo de arranque, read-only.
2. **P1:** backup de tabla/boot config y planificador visual antes/después.
3. **P2:** preparar disco nuevo/vacío y crear/formatear particiones nuevas.
4. **P3:** operaciones de datos y resize de combinaciones probadas.
5. **P4:** reparación del bootloader de un solo sistema (Windows y Linux) con verificación.
6. **P5:** retirar un sistema conservando el otro e instalación guiada de segundo SO con menú multi-boot.
7. **P6:** mover/copiar, LUKS/LVM/RAID/Storage Spaces, MBR avanzado, saneamiento y clonación.

## 9. Pruebas

Laboratorio de VMs con snapshots y discos desechables; después equipos físicos de distintos fabricantes. Cubrir GPT/MBR, UEFI/Legacy, Secure Boot, BitLocker/TPM, NTFS/ext4/Btrfs/XFS, ESP compartida y separada, Windows 10/11, Linux x64/ARM64 soportado, SATA/NVMe/USB, 512e/4Kn, VMD/RST/RAID, más de un disco y errores de energía/fallo a mitad de la secuencia. Debe probarse que el otro sistema arranca tras cada eliminación y que el menú sigue visible después de actualizaciones/Windows Update/kernel updates.

## 10. Fuentes consultadas

- Microsoft WinPE: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro
- Microsoft UEFI/GPT layout: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/configure-uefigpt-based-hard-drive-partitions?view=windows-11
- Microsoft BCDBoot y BootOrder: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/bcdboot-command-line-options-techref-di?view=windows-11
- Microsoft BitLocker recovery: https://learn.microsoft.com/en-us/windows/security/operating-system-security/data-protection/bitlocker/faq
- Ubuntu instalar junto a Windows / BitLocker: https://ubuntu.com/os/docs/latest/reference/storage/bitlocker-during-ubuntu-installation/
- Ubuntu Secure Boot: https://documentation.ubuntu.com/security/security-features/platform-protections/secure-boot/
- Ubuntu GRUB2: https://ubuntu.com/os/docs/latest/explanation/system-management/boot-process/about-grub2/
- systemd-boot: https://www.freedesktop.org/software/systemd/man/latest/systemd-boot.html
- GParted features/licence: https://gparted.org/features.php
- GParted manual/riesgos: https://gparted.org/display-doc.php?name=help-manual
- GParted Live: https://gparted.org/livecd.php
- SystemRescue: https://www.system-rescue.org/
- sfdisk table backup: https://www.man7.org/linux/man-pages/man8/sfdisk.8.html
