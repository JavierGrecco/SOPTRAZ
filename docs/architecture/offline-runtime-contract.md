# Contrato de ejecución local y offline

**Política aprobada; USB multiimagen todavía no publicado. 28-12-2026.**

El técnico debe poder arrancar SOPTRAZ, diagnosticar, recuperar datos, reparar/reinstalar Windows, realizar operaciones de almacenamiento aprobadas y generar informes sin conexión a Internet, sin cuenta cloud y sin descargas durante la intervención. La red, el navegador, las pruebas de conectividad y los proveedores de IA cloud son extras voluntarios, nunca prerequisitos del flujo central.

## Reglas de independencia

- El motor de flujo, UI, identidad física, preflight, aprobación, journal, auditoría, informes y recuperación de errores son propios de SOPTRAZ.
- Los motores externos se fijan por versión/tag/commit/arquitectura/hash/licencia. No se permiten submódulos, versiones latest, ramas flotantes ni APIs upstream en runtime.
- Solo la estación de build puede adquirir paquetes. Allí se verifican SHA-256 y firmas publicadas, procedencia, licencias, SBOM y código fuente correspondiente.
- El USB final incluye runtime Go, menú SOPTRAZ, paquetes aprobados, drivers seleccionados, catálogo local, documentación y destino de informes. El técnico no requiere instalar Go, Node, Python, Git, ADK ni un package manager.
- Los wrappers Go usan argumentos tipados y allowlisted, sin shell, glob ni órdenes aportadas por el paquete. SOPTRAZ revalida el disco y el destino, muestra el plan, requiere aprobación y verifica el resultado.
- Una actualización upstream no llega a campo hasta revisión, regresión y ensayo de hardware. El técnico conserva la última imagen probada.
- Los tool packs importables mantienen TUF y last-known-good. La Issue #121 sigue abierta y bloquea ejecutar packs importados offline después de reiniciar.
- IA local es opcional; ninguna API cloud ni validación remota de licencia es requerida por los flujos principales.

## Dos entornos de rescate

### Windows: WinPE + ADK

WinPE es el entorno principal para reparar el Windows instalado que no inicia, servir imágenes offline, cargar drivers de storage/red y lanzar instalación/recuperación. ADK se instala en la estación de build; el USB lleva la imagen WIM ya generada y sus controladores verificados. No se empaquetan los instaladores de ADK.

Microsoft limita WinPE a deployment/recovery; no es un OS general ni debe usarse para validación de hardware. Por eso no ejecutamos benchmarks de estrés dentro de WinPE. Las pruebas genéricas de memoria/CPU/almacenamiento van en SystemRescue o en el OS instalado, con límites térmicos y de salud. La redistribución pública de una imagen WinPE requiere revisión específica de licencia.

### Linux: SystemRescue 13.04 como base candidata

La lista oficial de SystemRescue 13.04 incluye GParted, GNU Parted, Clonezilla, Partclone, ddrescue, TestDisk, smartmontools, nvme-cli, stress-ng y memtest86+, entre otras herramientas. Esto permite evitar desarrollar motores propios y también evita sumar una ISO completa de Rescuezilla que duplicaría Clonezilla/Partclone. SOPTRAZ construirá su propio menú y UX por encima de estos motores.

El pin de SystemRescue 13.04 se guarda en toolpacks/rescue-media/systemrescue-13.04.lock.json. Su SHA-256 oficial está registrado, pero la imagen sigue en estado candidato: falta confirmar la huella GPG primaria, validar la firma, auditar licencias, obtener fuentes/PKGBUILDs de la fecha de release, generar SBOM y source bundle, personalizar y probar USB real. La ISO publicada cubre AMD64; Linux rescue ARM64 queda pendiente.

### macOS

El agente nativo funciona sobre macOS instalado según la cobertura de cada adaptador. No se distribuye una ISO de macOS de terceros; las operaciones de recuperación se mantienen dentro de las opciones de Apple y los adaptadores nativos.

## Qué debe estar disponible localmente

| Recurso | USB/disco local | Internet durante la intervención |
|---|---:|---:|
| Runtime Go de SOPTRAZ + UI | Sí | No |
| WinPE generado, DISM y drivers seleccionados | Sí | No |
| SystemRescue aprobado | Sí | No |
| Tool packs, manifest, avisos y documentación | Sí | No |
| Paquetes OEM descargados y verificados de antemano | Cuando la licencia lo permite | No para instalar el archivo local |
| Logs e informes | Sí | No |
| Modelos locales de IA | Opcional | No |
| Actualización, descarga nueva y proveedor cloud | No requeridos | Solo al elegirlos expresamente |

## Gates abiertos

1. CI y laboratorio para la inyección INF offline mediante DISM.
2. Verificación GPG independiente de SystemRescue 13.04, revisión de su huella y licencia por paquete.
3. SBOM, fuente correspondiente, recetas/PKGBUILDs y patches del contenido que redistribuimos.
4. Customizar la ISO, añadir runtime/menu de SOPTRAZ y desactivar actualizaciones/package managers/servicios de red por defecto.
5. Builder USB multiimagen, arranque UEFI/BIOS, Secure Boot por cadena verificada, partición DATA local y ensayos en equipos reales.
6. Definir una imagen Linux rescue ARM64 y completar cobertura de arquitectura.
7. Cerrar Issue #121 antes de habilitar tool packs importados tras reinicio.

## Validación local

```sh
node scripts/toolpacks/validate-offline-runtime-policy.mjs
node --test scripts/toolpacks/validate-offline-runtime-policy.test.mjs
node scripts/toolpacks/validate-upstream-lock.mjs
```

Las validaciones de política no demuestran que las imágenes o binarios candidatos hayan sido integrados o ensayados.