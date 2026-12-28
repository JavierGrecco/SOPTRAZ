# SOPTRAZ — Integración de proyectos maduros

**Decisión de arquitectura — 28 de diciembre de 2026**

## Principio

SOPTRAZ no debe reimplementar motores maduros de particionado, clonación, rescate, inventario o servicing de Windows. Debe controlar el flujo de trabajo del técnico y reutilizar motores especializados mediante adaptadores propios.

La interfaz, el diagnóstico correlacionado, la identidad estable de los dispositivos, los prechecks, el consentimiento, la auditoría, los informes, las políticas de seguridad y la recuperación ante errores son responsabilidad de SOPTRAZ. La lectura/escritura especializada de un filesystem, el particionado, el clonado o la manipulación de imágenes debe delegarse a motores probados.

Una integración se considera completa únicamente cuando tiene adaptador con versión/arquitectura verificadas; argumentos tipados y allowlisted (sin shell ni órdenes arbitrarias); identidad estable de dispositivo revalidada antes/después; preflight, plan/diff, aprobación y estado de mutación explícito; registro de herramienta, versión, hashes y salida normalizada; pruebas automatizadas y de laboratorio; y revisión de licencia, redistribución, avisos, SBOM y procedencia de binarios.

## Matriz de integración

| Dominio | Motor/proyecto maduro | Uso previsto | Responsabilidad adicional de SOPTRAZ |
|---|---|---|---|
| Windows preboot y reparación | Microsoft WinPE + Windows ADK | Medio x64/ARM64 para diagnósticos, servicing DISM, instalación y recuperación | Builder del USB, shell propio, drivers de storage/red, inventario, selección Windows offline, planes e informes |
| Particiones Linux | GParted / GNU Parted | GPT/MBR, crear, eliminar, mover, copiar, redimensionar y comprobar particiones/filesystems soportados | Identidad estable, dry-run, detección BitLocker/RAID/LVM, bloqueos, autorización, journal y post-verificación |
| Entorno Linux de rescate | SystemRescue | Segunda imagen arrancable con GParted, herramientas filesystem, red y recuperación | Menú unificado, casos de uso, informes y paquetes verificados |
| Imagen y clonación | Rescuezilla / Clonezilla | Captura/restauración de imágenes, clonación disco a disco y exploración de imágenes | Identidad de origen/destino, anti-sobrescritura, espacio/hash, autorización y post-verificación |
| Inventario transversal | osquery | Consultas comunes de hardware/software, procesos, módulos, red, hashes y estado Windows/macOS/Linux | Queries revisadas, límites de privacidad, cobertura parcial y correlación nativa |
| Drivers Windows | DISM y PnPUtil | Exportación, agregado offline y agregado/aplicación online de INF | Selección de imagen/dispositivo, bundle verificado, revalidación, informe y aprobación |
| Salud de almacenamiento | smartmontools, nvme-cli y APIs nativas | SMART ATA/SCSI/NVMe, self-tests e inventario de controladoras | Identidad física, interpretación prudente, historial y prohibición de pruebas destructivas en discos sospechosos |
| Recuperación de datos | GNU ddrescue, TestDisk, PhotoRec, fsarchiver | Imagen con errores, recuperación de particiones y filesystem | Origen protegido, mapa persistente, destino independiente, consentimiento y trazabilidad |
| Rendimiento | stress-ng y suites específicas CPU/GPU/storage | Pruebas controladas y reproducibles cuando la salud previa lo permite | Baseline, temperatura, límites, parada ante thermal/fallo y no estresar medios sospechosos |

## División por plataforma

### Windows / WinPE

WinPE será la primera plataforma del producto arrancable. Se usará WinPE/ADK y sus componentes oficiales; no se recreará un sistema operativo mínimo propio. SOPTRAZ será el shell principal y sumará componentes de red, PowerShell, Storage y drivers cuando el perfil de hardware lo requiera.

Los drivers preboot esenciales (storage VMD/RAID/NVMe y red) se tratarán como paquetes firmados independientes. Antes de instalar Windows, SOPTRAZ debe poder inyectar un INF exacto en una imagen offline y demostrar que DISM terminó; no prometerá que el primer arranque o la activación PnP están garantizados.

### Linux rescue

SystemRescue es un candidato fuerte para la segunda imagen arrancable. GParted/Parted, fsarchiver, herramientas filesystem, red y ddrescue resuelven capacidades que sería costoso recrear. SOPTRAZ conserva su interfaz y su capa de política. Los binarios se empaquetarán de forma transparente; no se copiará una imagen completa sin evaluación de licencias.

### Windows/macOS/Linux instalados

osquery refuerza el inventario transversal, pero no reemplaza APIs nativas, Event Log/EVTX, PnP, IOKit, SMART, registros de servicios ni diagnóstico específico. Será una fuente adicional versionada y con consultas revisadas. Si no está instalado o una tabla no está soportada, SOPTRAZ reflejará cobertura parcial.

## Orden de ejecución recomendado

1. **Cerrar continuidad Windows**: backup INF → reinstalación Windows → inyección DISM offline → primer arranque → validación de dispositivos; después catálogo OEM y aplicaciones.
2. **Asegurar USB WinPE**: builder reproducible, drivers storage/red, conectividad, herramientas de descarga y runtime.
3. **Integrar imagen/clonación**: Rescuezilla/Clonezilla, después ddrescue/TestDisk/PhotoRec con protección de origen y destino.
4. **Habilitar particionado real**: backend Linux con GParted/Parted; backend Windows Storage APIs/DiskPart con transacciones y verificaciones propias.
5. **Completar diagnóstico cotidiano**: smartmontools/NVMe, osquery, memoria, CPU/GPU, eventos, batería, red, impresoras, servicios y pruebas de rendimiento.
6. **Unificar UX**: el mismo motor Go y los mismos casos de uso desde CLI, Desktop, menú Windows y WinPE; no mantener cuatro implementaciones.

## Qué no hacer

- No crear un particionador propio para reemplazar GParted/Parted.
- No crear un sistema de imágenes/clonado propio para sustituir Clonezilla/Rescuezilla.
- No integrar un live ISO completo sin controlar versiones, licencias, configuración y superficie de ataque.
- No permitir que una herramienta externa elija el disco por número temporal o etiqueta.
- No ejecutar acciones destructivas mientras SOPTRAZ todavía identifica el disco.
- No afirmar que «driver restaurado» equivale a «dispositivo operativo» o «Windows arrancable».

## Referencias oficiales

- Microsoft WinPE: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro
- GParted: https://gparted.org/features.php
- SystemRescue: https://www.system-rescue.org/manual/Overview/
- Rescuezilla: https://rescuezilla.com/features.html
- osquery: https://osquery.readthedocs.io/en/stable/
- DISM Driver Servicing: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14
- PnPUtil: https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-command-syntax
