# SOPTRAZ

**Intelligent IT Operations** — plataforma modular de diagnóstico, soporte, reparación, recuperación y gestión de operaciones IT.

SOPTRAZ se diseña como un producto propio que aprovecha herramientas y proyectos maduros. Su núcleo coordina módulos especializados, procedimientos verificables e integraciones; no intenta reimplementar herramientas que ya resuelven bien una necesidad concreta.

## Ediciones previstas

- **SOPTRAZ Field**: edición portátil, local y offline-first para técnicos.
- **SOPTRAZ Hub**: edición integrada para organizaciones, usuarios, equipos, activos, tareas, políticas y auditoría centralizada.

Ambas ediciones compartirán contratos, procedimientos, motor de ejecución, diagnóstico, seguridad y conectores. No serán dos productos con lógica duplicada.

## Principios no negociables

1. **Offline-first**: los diagnósticos y procedimientos locales fundamentales no dependen de Internet ni de una API de IA.
2. **Free-first AI**: la IA cloud usa únicamente proveedores/modelos gratuitos por defecto; no se permite gasto automático.
3. **Failover de IA**: cambia de proveedor ante cuota agotada, indisponibilidad o errores transitorios; Ollama/local es alternativa cuando esté instalado.
4. **Human-in-control**: la IA recomienda; el motor local valida; el técnico autoriza las operaciones según su riesgo.
5. **Un algoritmo, un núcleo canónico**: cada capacidad tiene una implementación responsable, contratos versionados y pruebas propias.
6. **Integrar antes que reinventar**: preferir proyectos maduros cuando su licencia, seguridad, compatibilidad y mantenimiento lo permitan.
7. **Trazabilidad completa**: toda intervención registra evidencia, decisiones, aprobaciones, operaciones y verificaciones, sin almacenar secretos.
8. **Mínimo privilegio**: no elevar privilegios ni modificar el equipo cuando no sea necesario.
9. **Reversibilidad**: respaldos, comprobaciones previas, planes de recuperación y validación posterior antes de reparar.
10. **Portabilidad verificable**: artefactos reproducibles, manifiestos, hashes, firmas y matriz explícita de compatibilidad.

## Decisiones arquitectónicas iniciales

- **Go**: núcleo de ejecución, CLI, servicios locales, orquestación, contratos, auditoría y adaptadores.
- **Wails v3**: contenedor de escritorio para Field y herramientas de escritorio compatibles.
- **TypeScript + React**: interfaz de usuario compartida.
- **Python**: motor canónico de analítica numérica, estadística y modelos; se incorpora cuando exista una capacidad analítica real que lo requiera.
- **PowerShell y herramientas nativas**: adaptadores del sistema operativo; no contienen reglas de negocio duplicadas.
- **SQLite**: almacenamiento local/portable, con el driver sin CGO `modernc.org/sqlite`.
- **PostgreSQL**: almacenamiento multiusuario de Hub.
- **JSON Schema / OpenAPI**: contratos versionados entre componentes y lenguajes.
- **Ollama**: adaptador opcional para modelos locales.

### Integraciones multiplataforma

SOPTRAZ separa la **captura nativa del host** del **análisis portable**. Cada sistema usa su API/adapter real y entrega un contrato versionado y normalizado al mismo motor de dominio; no fingimos que macOS es Linux/Windows ni usamos los datos de una VM como si fueran del anfitrión. Si una biblioteca upstream no cubre un OS, primero buscamos inyectar un provider nativo; si no es posible, aislamos un adapter/fork pequeño, o declaramos esa capacidad parcial/no disponible. La cobertura se valida por capacidad, sistema y arquitectura. [ADR-0024: adaptadores nativos y análisis portable](docs/decisions/ADR-0024-platform-native-adapters.md).

## Estado del proyecto

> **Estado general:** desarrollo activo; todavía no es un producto listo para producción.
>
> **Etapas actuales:** M1.4 — consolidar el núcleo de confianza. M1.5 — materializar herramientas verificadas de forma privada y preparar su futura integración segura.

### Qué está integrado en `main`

- **Base operativa local:** CLI Go, perfil de dispositivo de solo lectura, contratos, acciones, intervenciones, auditoría, checkpoints y diagnósticos locales.
- **Primer contrato de Field Offline Tool Pack:** manifiesto versionado, validación JSON Schema/semántica y comando `soptraz validate tool-pack`. Valida referencias, rutas, licencia, fuente GPL y SBOM declarados; no contiene ni ejecuta las herramientas.
- **Upstream lock Field v0.1:** referencias exactas de osquery 5.24.1 y smartmontools 7.5, assets por plataforma, SHA-256 y firma OpenPGP fijada. PR #129 quedó integrado como `2b37b31431907a245d06a26a8c1a9b59cf30f641`: la clave pública smartmontools también está fijada como asset por SHA-256 y se adquiere junto al fuente y la firma. La firma todavía no se verifica con GPG y el lock no proporciona por sí solo binarios instalados. [Ver lock y puertas de build](toolpacks/field-v0.1/README.md).
- **Confianza y catálogo:** almacenamiento SQLite del estado TUF, cadena de raíces fijada, generaciones y delegaciones verificables, catálogo offline y comprobaciones de integridad de artefactos ya presentes en el equipo.
- **Tiempo confiable:** política de aceptación, registro anti-retroceso y proveedor Roughtime experimental. Sigue siendo una capacidad en desarrollo, no una garantía temporal de producción.
- **Seguridad y calidad:** controles de rutas, recuperación de estados incompletos, registro de errores críticos y pruebas automatizadas en Windows, macOS y Linux.
- **Diagnóstico nativo Field:** informe técnico local de equipo y prueba TCP dirigida por el técnico, ambas disponibles desde la CLI y sin necesidad de Hub.
- **Preparación del supervisor:** perfiles y preflight de solo lectura, captura y validación acotada de salidas. Estas piezas no inician procesos.

### Integración consolidada en revisión, todavía fuera de `main`

El [PR #133 — integración Field consolidada](https://github.com/JavierGrecco/SOPTRAZ/pull/133) reúne en **una sola rama activa** los cambios que antes estaban separados en #109, #132 y #133. La última cabeza de código validada por CI es `d6dbc8ed3555a1b76047ad2f04494ba143b2953f` (165 commits ahead, 0 behind y 141 archivos frente a `main`); CI #1187 aprobó **7/7 jobs**: Ubuntu, Windows, macOS Apple Silicon, macOS Intel, Race Detector, fuzzing/auditoría e higiene. Los runners macOS completaron smoke APFS y `go test -count=1 ./...`; Windows también pasó vet y suite Go. Se añadió el parser offline del log NVMe SMART/Health (512 bytes) a `storage-report`, con contadores de 128 bits sin pérdida. El runner Apple Silicon sigue observando VirtIO virtual, no SSD físico. El PR permanece en draft; la sincronización documental posterior requiere CI propia sobre su SHA.

Incluye capacidades que deben seguir diferenciadas por su nivel de habilitación:

- **Materialización privada de artefactos TUF:** staging, hash set completo, revalidación de identidad y publicación controlada. Linux/macOS tienen cobertura específica; **Windows permanece deshabilitado y fail-closed** hasta completar DACL, handles, traversal/reparse, File ID, share modes, no-replace y durabilidad NTFS, además de revisión independiente.
- **Verificación OpenPGP de smartmontools en estación de build:** el verificador y sus tests están incluidos, pero todavía no se ha acreditado la firma de los bytes del release real ni generado el paquete completo con SBOM, fuentes y avisos. No habilita smartctl ni ejecución en equipos cliente.
- **Informe local de procesos:** `soptraz process-report [--limit 1..100] [--json]`, con PID, nombre, estado, RAM residente/virtual, hilos y CPU acumulada. En macOS consulta `libproc` directamente; no invoca `ps`. Es read-only y no recopila argumentos, entorno, usuarios, rutas ejecutables ni archivos abiertos. La CI ahora compila Darwin ARM64/Intel desde Ubuntu y prueba macOS ARM64 e Intel; la recuperación automática solo reintentará jobs sin runner asignado (`runner_id=0`), sin pasos, con anotación explícita de fallo de adquisición y una respuesta completa de la API, cuando esa política esté integrada en `main`.
- **Inventario local de servicios (en desarrollo, fuera de `main`):** `soptraz service-report [--limit 1..500] [--json]`. Windows consulta SCM y marca la salida `partial` porque Windows puede omitir silenciosamente servicios no consultables; Linux usa systemd por D-Bus sin `systemctl`; macOS declara `unsupported` hasta que haya una API pública general. Es read-only y no cambia servicios.
- **Prueba DNS (en revisión, fuera de `main`):** `soptraz dns-test --name host [--timeout 500ms..10s] [--json]`. Consulta el resolver del sistema para un nombre explícito, informa direcciones IPv4/IPv6 y códigos de error normalizados, limita la salida a ocho direcciones y no cambia la configuración DNS.
- **Normalizador SMART (en revisión, fuera de `main`):** `soptraz storage-report` procesa capturas locales `smartctl -j -x` y, con `--format nvme-health-log`, un volcado binario NVMe SMART/Health LID `0x02` de exactamente 512 bytes previamente adquirido. El parser binario conserva los contadores de 128 bits como cadenas decimales exactas y no infiere por sí solo un estado de salud. No invoca smartctl, no llama IOKit, no abre dispositivos y no obtiene datos en vivo. Omite serial/WWN/argv/ruta en el informe normalizado; genera además un plan de preservación advisory, siempre con ejecución deshabilitada. Para automatizar captura siguen pendientes el Tool Pack verificado y un runner seguro; en macOS también falta validar el ABI nativo y permisos/provider. [Guía SMART](docs/product/field-storage-report.md) · [Plan de preservación](docs/product/field-preservation-plan.md).
- **Prevalidación del rescate (en revisión, fuera de `main`):** `soptraz recovery-plan --input plan-rescate.json [--json]` comprueba que el origen y destino no declaren la misma identidad, que la imagen y el mapfile estén dentro del destino, que no se sobrescriban archivos en un rescate nuevo y que el espacio declarado alcance para una imagen completa más reserva. La identidad y el espacio siguen siendo declaraciones manuales: no se consultan discos ni se ejecuta GNU ddrescue. El modo reanudación exige declarar las identidades esperadas y conservar imagen/mapfile; el contenido del mapfile aún requiere verificación. La reserva preliminar de espacio se calcula como el mayor entre 1 GiB y el 1 % de la capacidad del origen. GNU ddrescue 1.30 está seleccionado como candidato upstream, todavía sin incorporar al lock ni distribuir. [Guía de prevalidación de rescate](docs/product/field-recovery-plan.md).

Las antiguas PR #109 y #132 se cerraron como supersedidas por la consolidación; su contenido queda preservado en #133. **Nada de esto convierte el catálogo en runner:** no hay ejecución de herramientas externas, shell libre ni reparaciones habilitadas. CI #1181 registró un fallo exclusivo de `gofmt` en las fixtures Embedded NVMe; se corrigió en #1182 (7/7). CI #1186 detectó formato pendiente en los dos archivos nuevos del parser y fue reemplazada por la corrección de #1187, que aprobó 7/7. La cabeza documental posterior debe recibir CI exacta propia. Siguen pendientes la revisión independiente, gates de seguridad de materialización, verificación real de releases y pruebas físicas de inventario/rescate.

### Diagnósticos nativos Field disponibles en main

- **Informe técnico —** `soptraz system-report`: reúne sistema operativo/arquitectura, CPU, RAM y memoria virtual, volúmenes y adaptadores de red. Ofrece texto y JSON. Es de solo lectura; las IP se omiten por defecto y no recopila hostname, ID de host ni MAC.
- **Prueba de conectividad —** `soptraz network-test --target host:puerto`: resuelve DNS cuando se indica un nombre o salta DNS cuando se indica una IP literal; realiza un solo intento TCP contra un único destino. El límite configurable es 500 ms–10 s. No escanea puertos, no reintenta ni cambia la configuración.

Ejemplos:

```sh
go run ./cmd/soptraz system-report
go run ./cmd/soptraz system-report --json
go run ./cmd/soptraz network-test --target 192.168.1.1:443
go run ./cmd/soptraz network-test --target servidor.local:443 --timeout 5s --json
```

Estas utilidades ya están en `main` y tienen CI multiplataforma aprobada. No equivalen todavía a una Field Desktop: la interfaz Wails/React sigue pendiente. Tampoco sustituyen los verticales de gateway/rutas, configuración DNS, captura SMART integrada, eventos/logs, procesos/servicios e intervención exportable.

### Siguiente vertical de Field

El orden de trabajo de Field empieza por la **salud local del PC**. El PR consolidado #133 incorpora `soptraz pc-check`, el normalizador de capturas SMART ATA/NVMe y la primera capa de `soptraz disk-inventory`. El inventario físico Linux identifica los medios que respaldan origen y destino y bloquea relaciones ambiguas o compartidas. El contrato `schema_version=1.1.0` separa `device_instance_id` local de la huella física; el JSON se valida con `soptraz validate disk-inventory-report archivo.json`.

**macOS ya descubre los Physical Stores APFS, captura el grafo IOService y lo proyecta estructuralmente al resolvedor.** `soptraz disk-inventory` observa montajes con `getfsstat(MNT_NOWAIT)`, comprueba ascendencia Disk Arbitration/IOKit, enumera cada Physical Store y valida `Content` por capa. `native_darwin_projection.go` aplica una whitelist explícita que incluye `IOGUIDPartitionScheme`, conserva las ramas APFS/RAID y separa providers de transporte; bloquea clases desconocidas, referencias o aristas ausentes/duplicadas y ciclos. El reporte publica contadores de cobertura (`StorageProjectionComplete`, nodos y aristas), nunca valores crudos de identidad. **CI #1179 aprobó el smoke de proyección en Intel y Apple Silicon:** en ambos casos un Store se proyectó a 3 nodos y 2 aristas desde un grafo vivo de 15 nodos, sin ciclos. En Intel el provider `IOAHCIBlockStorageDevice` expuso producto/revisión/serial, pero no Vendor Name ni GUID; el serial aislado no produjo huella. En Apple Silicon el provider observado fue `AppleVirtIODiskStorageDevice` (VirtIO) y no publicó Vendor, producto, revisión, serial, GUID ni EUI utilizables. Es una validación ARM64 real del código sobre el entorno virtual del runner, no una prueba con SSD físico de un Mac. Por eso `resolveDarwinRegistryGraph` sigue bloqueando la resolución física: el reporte mantiene `collection_status=partial`, `assessment=blocked`, no completa `PhysicalMedia`, no marca `PhysicalLeaf` y conserva el finding bloqueante. `Whole=true` y la ausencia de `Virtual Interface` no prueban hardware físico.

El parser offline del log NVMe LID `0x02` se complementa ahora con una lectura nativa macOS a nivel de controlador mediante `IONVMeSMARTInterface.SMARTReadData`; no llama a `GetLogPage` ni `GetIdentifyData`, no usa NSID y no atribuye el resultado a un namespace físico concreto. **El PR #133 ya incorpora captura SMART nativa y read-only ATA/NVMe en macOS:** `soptraz storage-report --device disk0 [--json]`. La ruta resuelve únicamente el disco completo seleccionado, intenta primero el provider NVMe y, si no existe, busca ATA. En NVMe llama exclusivamente a `IONVMeSMARTInterface.SMARTReadData` y reporta telemetría del controlador sin NSID y limita el parser a los campos Apple definidos hasta el byte 191, ignorando los 320 bytes reservados; en ATA llama a `SMARTReadData` y, si está disponible, `SMARTReadDataThresholds`. No consulta identidad, no usa Identify ni estado global, no activa SMART, escribe ni ejecuta self-tests. Las CI #1227 y #1229 aprobaron 7/7 jobs en Windows, Ubuntu, macOS Intel y Apple Silicon, además de Race Detector, fuzzing/auditoría e higiene. La evaluación distingue el bit ATA de pre-fallo de un atributo advisory: un umbral actual alcanzado en pre-fallo se informa como crítico; un advisory como aviso; y un peor valor histórico que alcanzó el umbral, aunque el actual se haya recuperado, como aviso histórico. Ninguno de estos datos aislados certifica el estado global del disco. Esto no es una prueba sobre discos físicos: el runner ARM64 usa VirtIO; las lecturas nativas todavía deben probarse con SSD/HDD físicos y controladores reales. La presencia de un provider NVMe en el SSD interno de un Mac Apple Silicon todavía debe comprobarse con hardware físico; no se afirma compatibilidad universal. El resolvedor permanece `partial/blocked`, no prueba exclusividad ni ausencia de escritores y no habilita GNU ddrescue.

Windows continúa `unsupported`: la especificación de Volume/Disk IOCTL y los bloqueos de Storage Spaces/RAID/SAN están documentados, pero falta su proveedor nativo. El normalizador SMART tampoco ejecuta smartctl. Después se completarán eventos/logs integrados, temperatura, batería, drivers y comprobaciones de integridad; recién con el equipo caracterizado se avanzará a DNS, gateway, rutas y conectividad.

### Adquisición de assets upstream disponible en main (estación de build)

El comando `node scripts/toolpacks/acquire-upstream-lock.mjs` descarga únicamente assets seleccionados del lock y nunca los ejecuta:

```sh
node scripts/toolpacks/acquire-upstream-lock.mjs --asset osquery-linux-amd64 --output .field-toolpack-artifacts
node scripts/toolpacks/acquire-upstream-lock.mjs --tool soptraz.smartmontools --output .field-toolpack-artifacts
```

Aplica HTTPS, redirecciones manuales a hosts/sufijos allowlisted, límites de saltos/tiempo/tamaño, SHA-256 en streaming, publicación atómica sin reemplazo y rollback de archivos si falla una selección múltiple. El recibo incluye el SHA-256 del lock y de cada asset, y marca `executed=false`. CI del PR #128 aprobó 6/6 en Windows/macOS/Linux, Race Detector, fuzzing e higiene.

**Límite:** se probó con respuestas de red simuladas, no mediante descarga real de los releases en esta sesión. No extrae ni ejecuta, no verifica todavía la firma OpenPGP de smartmontools, no genera SBOM/NOTICE/source bundles, no construye smartctl y no crea un paquete TUF importable. Tras PR #129, los inputs de smartmontools incluyen fuente, firma y clave pública fijados por SHA-256; esto no equivale a comprobar criptográficamente la firma. No debe confundirse con un descargador en runtime del equipo del técnico.

### Estado de las integraciones Field

El catálogo de confianza usa go-tuf v2.6.0. **osquery 5.24.1 y smartmontools 7.5 ya tienen referencias upstream, assets por plataforma y hashes fijados en el lock integrado**, pero sus bytes todavía no se descargan ni se publican como Offline Tool Pack y ninguno de esos binarios se ejecuta desde SOPTRAZ. iperf2, System Informer y otros proyectos siguen en evaluación. La siguiente etapa es materializar, verificar, licenciar y empaquetar los binarios con SBOM y dependencias, importables desde USB. La política de importación y uso last-known-good tras reiniciar totalmente offline está abierta en [Issue #121](https://github.com/JavierGrecco/SOPTRAZ/issues/121).

### Qué falta para cerrar estas etapas

- **M1.4 — confianza de producción:** provisión autenticada, rotación y revocación de testigos/operadores; interoperabilidad y vectores Roughtime; backoff durable y modelo de deriva del reloj; NTS; pruebas físicas de pérdida de energía/espacio y un ancla anti-rollback externa.
- **M1.5 — herramientas y ejecución segura:** cerrar los controles Windows y las garantías de identidad/TOCTOU por sistema operativo; completar la composición de componentes y los roles TUF de borde; diseñar, revisar y probar el futuro runner y su aislamiento. La integración ejecutable de osquery todavía no existe.

### Límite de seguridad actual

**SOPTRAZ no ejecuta comandos ni binarios.** No hay runner, shell, resolución por `PATH` ni autorización de lanzamiento. La descarga y materialización propuestas en el PR #109 guardan bytes verificados dentro de una raíz privada; no lanzan esos binarios, instalan servicios ni realizan reparaciones en el host.

## Continuidad y estado operativo

El README presenta el producto y resume su estado; no es el historial de desarrollo. La [guía de trabajo activo y continuidad](docs/roadmap/active-work.md) es la única lista operativa: indica qué está terminado, qué está en curso, la rama vigente, los SHA validados, los fallos conocidos y el siguiente paso. Los [ADR](docs/decisions/README.md) conservan las decisiones técnicas y sus motivos.

## Diagnóstico local del reloj

La CLI permite consultar las señales horarias que expone el sistema operativo:

```sh
go run ./cmd/soptraz time-status
go run ./cmd/soptraz time-status --json
```

El comando es de solo lectura. Distingue estado del servicio y estado de sincronización; cuando la plataforma no ofrece una señal segura, informa `unknown` o `unavailable`. La hora observada y el estado del servicio son datos operativos, no evidencia temporal criptográfica ni autorización para verificar metadata TUF expirada.

## Documentación

- [Visión y alcance](docs/product/vision.md)
- [Arquitectura general](docs/architecture/overview.md)
- [Selección tecnológica](docs/architecture/technology-strategy.md)
- [Catálogo autenticado TUF (ADR-0015)](docs/decisions/ADR-0015-tuf-artifact-catalog.md)
- [Almacén durable de confianza TUF (ADR-0017)](docs/decisions/ADR-0017-tuf-sqlite-trust-store.md)
- [Seguridad de rutas del trust store SQLite](docs/architecture/sqlite-trust-store-path-security.md)
- [Investigación de proveedores de tiempo confiable](docs/research/trusted-time-provider-poc.md)
- [Identidad del ejecutable en el lanzamiento (M1.5)](docs/research/process-launch-identity.md)
- [Revisión de fallos y evidencia CI](docs/quality/ci-failure-review.md)
- [Optimización y mantenimiento modular de Windows (ADR-0016)](docs/decisions/ADR-0016-windows-optimization.md)
- [Perfil adaptativo de dispositivo Windows](docs/architecture/windows-device-profile.md)
- [Límites y contratos de módulos](docs/architecture/module-contracts.md)
- [Modelo de auditoría](docs/architecture/audit-model.md)
- [Diseño de checkpoints firmados y exportación Field → Hub](docs/architecture/audit-checkpoint-design.md)
- [Field y Hub](docs/architecture/editions.md)
- [Política de IA](docs/architecture/ai-policy.md)
- [Estrategia de integración](docs/architecture/integration-strategy.md)
- [Modelo operativo de integración Field](docs/architecture/field-tool-integration-model.md)
- [Catálogo integral de herramientas para el técnico](docs/research/technician-toolbox-catalog.md)
- [Prevalidación del rescate de discos](docs/product/field-recovery-plan.md)
- [Paquetes de herramientas offline Field](docs/architecture/offline-tool-bundles.md)
- [ADR-0023: distribución offline de herramientas](docs/decisions/ADR-0023-offline-tool-distribution.md)
