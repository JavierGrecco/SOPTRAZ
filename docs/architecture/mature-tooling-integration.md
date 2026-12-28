# SOPTRAZ — Integración de proyectos maduros

**Decisión de arquitectura — 28 de diciembre de 2026**

SOPTRAZ mantiene como propio el flujo del técnico: interfaz, identidad física, correlación de evidencia, preflight, consentimiento, journal, auditoría, informes y verificación posterior. Los motores especializados se reutilizan mediante adaptadores tipados, sin shell ni argumentos libres. Un motor solo se promueve tras fijar versión/arquitectura/hash/licencia, generar SBOM/source bundle, pasar tests de contrato y completar laboratorio.

## Decisión por plataforma

| Área | Proyecto maduro seleccionado | Papel |
|---|---|---|
| Windows preboot | WinPE + Windows ADK | Reparación offline, servicing DISM, setup y recuperación |
| Linux live rescue | SystemRescue 13.04 (candidato) | Base Linux de rescate y particionado |
| Particiones | GParted + GNU Parted (ya incluidos en SystemRescue) | Crear, borrar, mover, copiar, redimensionar y comprobar filesystems soportados |
| Imagen/clonación | Clonezilla + Partclone (incluidos) | Imagen y clonado con formatos probados |
| Recuperación | GNU ddrescue, TestDisk, PhotoRec, fsarchiver | Copia con errores, recuperación de particiones/archivos y filesystem |
| Salud de discos | smartmontools, nvme-cli, lsscsi, sg3_utils | SMART ATA/SCSI/NVMe e inventario de storage |
| Memoria/rendimiento | memtest86+, stress-ng y utilidades incluidas | Pruebas controladas cuando hardware/termales lo permiten |
| Inventario transversal | osquery | Fuente adicional de consultas locales, no sustituye APIs nativas |
| Drivers Windows | DISM + PnPUtil | Exportar, inyectar offline y restaurar online INF |

## Windows / WinPE

WinPE se usa para reparar el Windows instalado que no inicia, servir imágenes, cargar drivers de storage/red e instalar Windows. ADK se instala en la estación de build; el técnico recibe una imagen WIM ya creada. Los instaladores ADK no se incluyen.

Microsoft limita WinPE a deployment/recovery y desaconseja validación de hardware; por eso no corremos stress benchmarks dentro de WinPE. Las pruebas genéricas de memoria/CPU/almacenamiento se hacen desde SystemRescue o el OS instalado. La redistribución pública de la imagen WinPE requiere revisión de licencia.

## Linux / SystemRescue

SystemRescue 13.04 para AMD64 (19-12-2026) lista GParted 1.8.1, Parted 3.8, Clonezilla 5.21.14, Partclone 0.3.56, ddrescue 1.30, TestDisk 7.2, smartmontools 7.5, nvme-cli 3.3, stress-ng 0.22.03 y memtest86+ 9.10. Su ISO figura con 1384 MiB y SHA-256 oficial 0bceef177de6a39b7088a2625ab9100b953470d02948a03fe81f5ee9dba68938.

El pin está en toolpacks/rescue-media/systemrescue-13.04.lock.json y es candidato, no integración terminada. La lista de herramientas fijadas es solo el primer inventario funcional; no equivale al listado completo de paquetes de la ISO. Faltan exportar y fijar la lista completa del release, firma GPG/huella primaria, licencia por paquete, fuente/PKGBUILD de cada release, SBOM, source bundle, personalización con SOPTRAZ y pruebas de USB/Secure Boot/hardware. Su upstream recomienda reconstruir con paquetes/PKGBUILDs/fuentes correspondientes a la fecha de release, nunca desde repositorios flotantes. La ISO actual es AMD64; Linux live ARM64 no está cubierto aún.

No se incluye una segunda ISO Rescuezilla en la primera entrega: SystemRescue ya incluye Clonezilla/Partclone, así que otra ISO añadiría una plataforma y motor duplicados. SOPTRAZ hará su propia UX alrededor de los motores integrados; Rescuezilla queda como referencia futura para estudiar su GUI.

## Independencia del upstream

- No submódulos, tags flotantes, latest, APIs ni gestores de paquetes durante la intervención.
- Adquisición solo en build station; versión/tag/commit, asset, SHA-256, firma y licencia fijados.
- Los wrappers son Go propio, argumentos tipados, sin shell ni glob; dispositivo/target se revalida antes/después.
- Binarios/ISO grandes se distribuyen como artefactos firmados; no se guardan en Git.
- Cada cambio upstream exige revisión de seguridad, compatibilidad, licencias, pruebas y laboratorio; el técnico mantiene la última release comprobada.
- Tool packs importables quedan bajo TUF/last-known-good. La Issue #121 sigue bloqueando su ejecución offline persistente.
- El medio funciona localmente: runtime, UI, herramientas, catálogo, drivers aprobados, informes y documentación van preinstalados. Red y cloud son opcionales y requieren acción explícita.

## Orden de implementación

1. Completar CI/laboratorio de la restauración INF offline en WinPE.
2. Auditar y personalizar SystemRescue; integrar runtime/menu SOPTRAZ y congelar source packages.
3. Crear el USB multiimagen (UEFI/BIOS, Secure Boot, partición DATA, drivers y recuperación del medio).
4. Adaptar GParted/Parted/Clonezilla/Partclone con dry-run, identidad de disco, journal, rollback y post-verificación.
5. Integrar ddrescue/TestDisk/fsarchiver con origen protegido, mapa persistente, destino independiente y reanudación.
6. Cerrar osquery/smartmontools como paquetes locales auditados por OS, sin servicios ni red obligatoria.
7. Añadir benchmarks Linux/OS instalado con límites térmicos; nunca en WinPE.
8. Catálogo OEM, aplicaciones y perfiles con procedencia/firma y restauración aprobada.

## Referencias oficiales

- Microsoft WinPE: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro
- SystemRescue release/package list/building: https://www.system-rescue.org/Download/ · https://www.system-rescue.org/Detailed-packages-list/ · https://www.system-rescue.org/manual/Building_SystemRescue_from_Source/
- GParted: https://gparted.org/features.php
- osquery: https://github.com/osquery/osquery/releases
- Rescuezilla (referencia UI): https://github.com/rescuezilla/rescuezilla
- DISM/PnPUtil: https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14 · https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-command-syntax
