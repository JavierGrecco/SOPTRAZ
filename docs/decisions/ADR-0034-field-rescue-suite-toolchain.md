# ADR-0034 — Field Rescue como suite de rescate e integración de motores maduros

- Estado: Aceptada como dirección de producto; selección de herramientas por release y ejecución siguen sujetas a gates.
- Fecha: 2026-12-30
- Relacionado: ADR-0006, ADR-0007, ADR-0012, ADR-0015, ADR-0023, ADR-0029, ADR-0032 y ADR-0033; Issues #4, #5, #121, #136, #147 y #148.

## Contexto

SOPTRAZ necesita ser una suite de rescate real, no solo una capa de diagnóstico. Debe permitir iniciar un entorno offline, explorar y copiar archivos, recuperar datos/particiones, reparar arranque/sistema, comprobar hardware, clonar/restaurar discos y guiar al técnico con una interfaz moderna.

Implementar cada motor desde cero duplicaría trabajo de proyectos maduros y retrasaría la capacidad operativa. Reempaquetar una ISO completa indiscriminadamente tampoco es aceptable: licencias, componentes comerciales, procedencia, Secure Boot, dependencias y compatibilidad varían por herramienta.

## Decisión

1. **SOPTRAZ será dueño de la experiencia y el proceso:** clasificación, inventario/identidad del objetivo, selección de ruta, preflight, autorización, expediente, auditoría, verificación y UX guiada/avanzada.
2. **Los motores upstream harán el trabajo especializado:** preferir herramientas maduras por función y mantenerlas como paquetes/medios separados del Field Core.
3. **Windows-first:** WinRE/WinPE y herramientas nativas de Windows sostienen la primera suite arrancable. Linux Rescue mediante SystemRescue es el medio especializado para imagen y filesystem. macOS usa Recovery/Diagnostics/DFU oficiales; no se simula un WinPE universal.
4. **Medios separados:** Field Core, Offline Tool Packs y Field Recovery Media son artefactos con ciclo de vida/licencia propio. No incorporar Hiren's completo ni ISOs comerciales al instalador de SOPTRAZ.
5. **File Rescue:** el explorador puede apoyarse en Explorer++ o Double Commander tras auditoría; la copia/verificación y su manifiesto pertenecen al motor SOPTRAZ, con destino externo, no-overwrite por defecto, hash/read-back y reporte parcial por archivo.
6. **Boot/system repair:** usar APIs y herramientas nativas (BCDBoot/Bootrec, DISM/SFC, WinRE/System Restore), con backup, alcance exacto y autorización por acción. Registro offline comienza read-only y luego se habilita únicamente para cambios allowlisted con snapshot/rollback.
7. **Data recovery:** GNU ddrescue para adquirir medios dañados; TestDisk/PhotoRec sobre imagen; Recuva solo como opción para medios estables. Los resultados se guardan en un destino distinto. #136 permanece como gate físico.
8. **Imaging/partitioning:** Rescuezilla como primera UX de imaging, Clonezilla como opción/engine compatible y GParted dentro del medio Linux. AOMEI/Macrium son BYOL/manual; no se redistribuyen sin licencia.
9. **Hardware:** smartmontools/smartctl read-only, Memtest86+ y diagnósticos OEM curados. CrystalDiskInfo puede evaluarse como GUI opcional; HDDScan/Victoria no se redistribuyen ni ejecutan hasta auditar licencia/procedencia.
10. **Acceso a cuentas:** guiar mecanismos oficiales de recuperación local autorizada; no implementar un bypass genérico de autenticación ni prometer recuperación de BitLocker, EFS o DPAPI.
11. **Interfaz:** modo guiado y modo técnico avanzado deben compartir contratos y servicios. El Wails Desktop de Field no se supone compatible con WinPE; el host WinPE requerirá una interfaz Win32/Go validada por separado.
12. **Autorización:** el técnico puede aceptar riesgos anulables. La autorización no convierte identidad desconocida, corrupción/hash mismatch o ausencia de ejecutor en una garantía. Las operaciones destructivas requieren confirmación específica y registro durable.

## Gates no negociables

- M1.4 TUF / Issue #5 para procedencia y targets de medios/herramientas.
- M1.5 supervisor / Issue #4 para ejecución tipada y confinada, no shell libre.
- Offline Tool Packs / Issue #121 para uso real tras reiniciar sin Internet.
- Inventario físico / Issue #136 para origen/destino, ddrescue e imaging.
- Ensayos WinPE reales y revisión independiente para reparación/escritura.
- Auditoría append-only y registro de aprobación/resultado; ninguna aprobación supone éxito.

## Consecuencias

- El objetivo de Field Rescue se eleva a pilar central de Field, no a catálogo opcional.
- La primera entrega útil prioriza WinPE, explorador/copia verificada, informe offline y restauración de drivers/datos; luego reparaciones de boot/system; después SystemRescue, imaging y recuperación de datos.
- Cada herramienta se aprueba por release, plataforma, arquitectura, licencia, firma/hash, fuentes, SBOM, permisos y pruebas. No se autoriza automáticamente un proyecto completo porque una de sus herramientas sea libre.
- La matriz de selección y los flujos están en [Field Rescue Suite — toolchain y flujos](../research/field-rescue-suite-toolchain.md).
- El alcance no se considera terminado hasta que haya pruebas de extremo a extremo en VM y hardware representativo, incluidos casos de daño de medio, BitLocker, Secure Boot, distintos buses y varios fabricantes.

