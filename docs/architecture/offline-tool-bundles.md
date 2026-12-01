# Distribución de herramientas y paquetes offline Field

**Estado:** arquitectura propuesta para implementation; ningún paquete de herramientas externas está todavía habilitado para ejecutarse desde Field.  
**Decisión relacionada:** [ADR-0023 — distribución offline de herramientas](../decisions/ADR-0023-offline-tool-distribution.md).  
**Objetivo:** que el técnico pueda instalar SOPTRAZ y trabajar sin conexión, sin tener que descargar una utilidad en el momento de diagnosticar.

## 1. Qué significa “100 % integrado y offline”

Una capacidad se considera integrada cuando el paquete de distribución de SOPTRAZ contiene o incorpora de forma reproducible:

- herramienta upstream y todas sus dependencias necesarias;
- perfiles/consultas aprobados y versiones fijadas;
- adaptador y parser de resultados real;
- licencias, avisos, fuente correspondiente cuando aplique y SBOM;
- metadatos de procedencia, hashes y firmas;
- documentación técnica local;
- pruebas por sistema operativo/arquitectura y validación en equipos reales.

No basta con que el README enlace a un proyecto, exista un fixture, o el programa pueda instalar la herramienta mediante Internet. Una vez importado el paquete, el flujo normal debe funcionar sin DNS, repositorios externos, servicios cloud ni descargas de runtime.

La integración mantiene el nombre, licencia y autoría del upstream. “Completa” no significa fusionar todos los repositorios de terceros en un solo código fuente ni perder la posibilidad de actualizar/reemplazar una herramienta.

## 2. Ediciones de distribución

### Field Core

Instalador pequeño por sistema operativo y arquitectura. Incluye el núcleo Go, UI, contratos, consultas nativas, almacenamiento local, auditoría, procedimientos, reportes y catálogo de herramientas. El diagnóstico nativo y la consulta de casos locales no requieren Internet.

### Field Offline Tool Pack

Paquete adicional versionado por plataforma/arquitectura con binarios externos y todo lo necesario para ejecutarlos sin descargar dependencias. La distribución debe poder incluir un pack de una plataforma específica o un vault multi-plataforma para un técnico que atiende Windows, macOS y Linux.

### Field Recovery Media

Conjunto independiente de imágenes Live/USB (SystemRescue, Rescuezilla, Ventoy u otras) y sus avisos/fuentes. No se mezcla con el instalador principal: el tamaño, ciclo de arranque y riesgo de escritura de discos son distintos. Se prepara antes de visitar un equipo y funciona sin Internet una vez creado.

### Field Local AI Pack

Modelos y runtime local (por ejemplo, Ollama) como paquete opcional separado. Los pesos de modelos pueden ocupar muchos GB y tienen sus propias licencias. El modo offline no depende de APIs cloud ni envía datos a proveedores.

## 3. Formato y contenido de un paquete

Los paquetes se publican como artefactos versionados fuera del historial Git (por ejemplo, release assets o repositorio de artefactos). No se guardan ejecutables grandes dentro de commits del código fuente.

Estructura conceptual del paquete:

```text
field-pack/
  pack-manifest.json
  tuf-metadata/
    timestamp.json
    snapshot.json
    targets.json
    delegated/
  tools/
    osquery/5.24.1/<os>/<arch>/...
    smartmontools/7.5/<os>/<arch>/...
    iperf2/<version>/<os>/<arch>/...
    system-informer/<version>/windows/<arch>/...
  profiles/
    osquery/<pack-version>/*.json
    smartctl/<pack-version>/*.json
    network/<pack-version>/*.json
  licenses/
    <tool-id>/LICENSE*
    <tool-id>/NOTICE*
  sources/
    <tool-id>/<version>/source.tar.*
  sbom/
    <tool-id>/<version>.spdx.json
  docs/
    <tool-id>/<version>/
```

Es una estructura conceptual, no un formato implementado todavía. El artefacto completo debe estar enlazado a metadata TUF firmada y al root provisionado en SOPTRAZ. No se crea un sistema paralelo de firmas/hashes: TUF autentica el paquete y sus targets; cada descriptor conserva tamaño, versión, plataforma, licencia y los hashes firmados. Las rutas extraídas se verifican de nuevo dentro de la raíz privada.

Los metadatos del paquete declaran, como mínimo: ID y versión del pack, plataforma/arquitectura, herramientas y versiones incluidas, dependencias, hashes/tamaños, licencia SPDX, URLs upstream, origen de cada binario, perfiles compatibles, capacidades, permisos, conectividad requerida, avisos y referencias de fuente/SBOM.

## 4. Ciclo de uso sin conexión

1. **Preparación:** un equipo conectado o el pipeline de releases reúne versiones fijadas y sus metadatos, firmas, fuentes/avisos y SBOM. No se descargan binarios en la PC del cliente durante el diagnóstico.
2. **Transferencia:** el técnico transporta el pack mediante USB/disco o red local controlada. El archivo conserva su metadata de confianza; no se acepta un ZIP arbitrario por tener un hash copiado en el mismo USB.
3. **Importación:** SOPTRAZ valida procedencia, plataforma, firmas, tamaños, hashes, licencias y compatibilidad antes de promover el contenido al área privada. No extrae rutas absolutas, traversal, enlaces ni archivos especiales.
4. **Ejecución local:** el adaptador usa la ruta privada resuelta por el catálogo, perfil tipado y runner; nunca `PATH`, shell ni argumentos escritos libremente. La salida tiene cuotas y se guarda con la intervención.
5. **Repetición:** los binarios, perfiles, query packs, parsers, fuentes locales y manuales quedan disponibles offline. Se vuelve a comprobar la identidad/hash del ejecutable antes de cada uso.
6. **Actualización offline:** se importa otro pack firmado desde medio extraíble; se valida antes de cambiar la versión activa y se conserva la versión anterior para rollback controlado.
7. **Auditoría:** la intervención registra herramienta/versión, pack, procedencia, fecha de última verificación, perfil, permisos, duración, estado y límites.

## 5. Bloqueo actual: confianza offline después de reiniciar

El replay de metadata de `OfflineCatalogVerifier` es local y no realiza HTTP/DNS/sockets, pero `VerifyDescriptor` exige consumir un `FreshBatch` obtenido previamente por un proveedor temporal confiable. Ese lote no puede sustituirse por un timestamp SQLite ni por la hora local del equipo.

Por lo tanto, hoy no es correcto afirmar que la aceptación de un nuevo pack y la revalidación de sus metadata se pueden completar indefinidamente en un equipo totalmente aislado. El proveedor Roughtime actual también está marcado experimental y la provisión de testigos de producción sigue pendiente.

Se separan dos operaciones que no deben confundirse:

- **Importar/actualizar un nuevo artefacto:** exige metadata TUF autenticada, política de tiempo y anti-rollback aceptada. No se permite TOFU ni un bypass de expiración.
- **Usar una herramienta ya importada en una sesión offline:** requiere una política explícita de último estado conocido, ligada a un artefacto previamente aceptado, bytes revalidados y un aviso visible de que no se han podido comprobar revocaciones/actualizaciones nuevas. Debe persistir la fecha/revisión de la última verificación y fallar si el archivo cambió.

La segunda política todavía no está implementada ni aceptada. Debe definirse en Issue #121 con límites para herramientas read-only y reglas más estrictas para instalación, drivers y reparaciones. Una restauración completa de una imagen antigua puede revertir estado local; no se afirmará protección absoluta contra rollback del disco sin un ancla independiente.

**No habilitar uso offline de ejecutables externos desde Field hasta resolver Issue #121.** La CLI, el catálogo y el materializador no equivalen al runner.

## 6. Selección inicial de herramientas empaquetables

| Herramienta | Uso y modo offline | Licencia / distribución | Decisión actual |
|---|---|---|---|
| [osquery](https://github.com/osquery/osquery) | Inventario de hardware/software, procesos, servicios, sesiones y señales de red. CLI standalone, query packs locales, sin daemon residente ni extensiones en v0.1 | Ofrece alternativa Apache-2.0 o GPL-2.0-only; SOPTRAZ elegirá y preservará expresamente Apache-2.0. Assets publicados para Windows x64/ARM64, Linux x64/ARM64 y macOS ARM64 en 5.24.1 | Primer candidato de integración empaquetada |
| [smartmontools](https://github.com/smartmontools/smartmontools) | `smartctl` en JSON para ATA/SATA, SCSI/SAS y NVMe; consulta de lectura. No usar `smartd` como servicio ni iniciar self-tests en v0.1 | GPL-2.0. Distribuir fuente correspondiente, avisos y modificaciones si las hubiera; release 7.5 documenta builds reproducibles con SOURCE_DATE_EPOCH | Primer candidato de integración empaquetada |
| [iperf2](https://sourceforge.net/projects/iperf2/) | Throughput TCP/UDP, pérdida, jitter y pruebas a un peer LAN confirmado; modo local offline si hay otro extremo en la red | La publicación incluye binarios Windows y fuentes; el árbol tiene avisos de licencia por componente, por lo que se debe auditar el conjunto exacto antes de redistribuir o compilar | Candidato condicionado a auditoría de licencia y matrices x64/ARM64 |
| [System Informer](https://github.com/winsiderss/systeminformer) | Herramienta avanzada Windows para procesos, módulos, handles y actividad del sistema; apertura local/manual | El proyecto declara MIT. La versión 4.0 incorpora driver kernel, Process Monitor y función OnlineChecks; revisar componentes, firmas, permisos y desactivar/aislar la funcionalidad online antes de incluir | Alternativa abierta a Sysinternals, piloto condicionado; no forma parte del primer pack hasta revisar driver |
| [Sysinternals](https://learn.microsoft.com/sysinternals/) | Utilidades avanzadas Windows | Microsoft prohíbe distribuirlas con software de terceros sin permiso | **Excluido del bundle**. Se sustituye por herramientas abiertas; no se copia ni redistribuye |
| [Wireshark/TShark](https://www.wireshark.org/) | Captura y análisis profundo de paquetes; requiere permisos, cuotas y redacción | GPLv2; en Windows hay que evaluar también Npcap y sus términos/licencia | Pack avanzado opcional, no base |
| [Ventoy](https://www.ventoy.net/) + [SystemRescue](https://www.system-rescue.org/) + [Rescuezilla](https://rescuezilla.com/) | Preparar USB de arranque, rescate y clonación/imagen; funciona desde medios locales una vez preparado | Ventoy es GPLv3+ y tiene componentes de terceros; Rescuezilla GPLv3; SystemRescue requiere inventario/licencias de su imagen completa | Recovery Media separado; empaquetar el medio oficial con su cadena de licencias y fuentes |

### Versiones de referencia investigadas (no fijación definitiva)

- osquery 5.24.1: release publicada el 29-10-2026. Incluye paquetes Windows x64/ARM64, Linux x64/ARM64 y macOS ARM64; el pipeline debe elegir ZIP/TAR standalone cuando esté disponible y probar su ejecución local.
- smartmontools 7.5: release upstream actual consultada; soporta ATA/SATA, SCSI/SAS y NVMe, pero cobertura efectiva depende del controlador/bridge y permisos.
- iperf2 2.2.2: versión estable expuesta por SourceForge en la consulta; no cerrar distribución hasta auditar licencias y builds por plataforma.
- System Informer 4.0.26241.138: release consultada; su nueva funcionalidad basada en driver aumenta el nivel de revisión requerido.

Las versiones son referencias de la investigación de 2026-12-01. Cada release de SOPTRAZ tendrá lockfile propio con versiones y digests inmutables; no se usa `latest` en producción.

## 7. Qué no entra en el primer Tool Pack

- GLPI/Fleet/Action1/PDQ/MeshCentral: conectores o servidores Hub, no dependencias offline de Field.
- Sysinternals: no se puede redistribuir; se sustituye por alternativa abierta con pruebas suficientes.
- Wireshark/Npcap: pack avanzado por privilegios, privacidad y licencias combinadas.
- Ventoy/SystemRescue/Rescuezilla: medios Recovery separados, no herramientas de escritorio ni dependencias del instalador.
- Modelos de IA: pack opcional con su propia licencia, pesos y tamaño; la aplicación no debe requerirlos.
- Cualquier proyecto que no supere evaluación de licencia, firma, procedencia, dependencias, plataformas, seguridad y mantenimiento.

## 8. Condiciones de aceptación del Field Offline Kit

No se declara “offline completo” hasta que un técnico pueda, con una máquina recién instalada y sin conexión a Internet:

- instalar Field Core y cargar un Tool Pack desde USB/disco;
- validar firmas/procedencia y hashes sin TOFU ni Internet;
- consultar inventario con osquery y ejecutar el perfil SMART de lectura con smartctl cuando el hardware lo soporte;
- inspeccionar procesos sin servicios residentes ni conexiones cloud;
- ejecutar diagnóstico local de red; medir throughput solo con un segundo extremo/peer en LAN;
- repetir cada diagnóstico, comparar salidas y crear una intervención;
- exportar un informe con evidencia y licencias/versiones, sin secretos;
- actualizar el pack por importación offline y volver a la versión anterior de forma controlada;
- verificar con captura de red que, durante los casos offline, no hay solicitudes externas inesperadas;
- completar la matriz Windows x64/ARM64, macOS ARM64/x64 y Linux x64/ARM64 según soporte real de cada upstream.

Si una herramienta no tiene una release compatible con un destino, Field debe indicar `unsupported` y usar un adaptador nativo alternativo; no descargar un binario no oficial ni marcar la cobertura como completa.

## 9. Regla de producto

SOPTRAZ debe distribuir un **Field Offline Kit** coherente, no una aplicación vacía que pide a cada técnico resolver dependencias. La integración se aprueba cuando el usuario recibe herramienta + dependencias + perfiles + documentación + licencias + procedencia + pruebas en un paquete instalable e importable sin Internet.
