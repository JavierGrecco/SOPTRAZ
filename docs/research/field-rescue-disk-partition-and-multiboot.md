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
