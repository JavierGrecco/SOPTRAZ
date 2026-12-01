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

## Estado del proyecto

> **Estado general:** desarrollo activo; todavía no es un producto listo para producción.
>
> **Etapas actuales:** M1.4 — consolidar el núcleo de confianza. M1.5 — materializar herramientas verificadas de forma privada y preparar su futura integración segura.

### Qué está integrado en `main`

- **Base operativa local:** CLI Go, perfil de dispositivo de solo lectura, contratos, acciones, intervenciones, auditoría, checkpoints y diagnósticos locales.
- **Primer contrato de Field Offline Tool Pack:** manifiesto versionado, validación JSON Schema/semántica y comando `soptraz validate tool-pack`. Valida referencias, rutas, licencia, fuente GPL y SBOM declarados; no contiene ni ejecuta las herramientas.
- **Upstream lock Field v0.1:** referencias exactas de osquery 5.24.1 y smartmontools 7.5, assets por plataforma, SHA-256 y referencia de firma OpenPGP. PR #129 (abierto, CI 6/6) agrega el archivo de clave pública de smartmontools fijado también por SHA-256; la firma del fuente todavía no se verifica con GPG. El lock no proporciona por sí solo binarios instalados. [Ver lock y puertas de build](toolpacks/field-v0.1/README.md).
- **Confianza y catálogo:** almacenamiento SQLite del estado TUF, cadena de raíces fijada, generaciones y delegaciones verificables, catálogo offline y comprobaciones de integridad de artefactos ya presentes en el equipo.
- **Tiempo confiable:** política de aceptación, registro anti-retroceso y proveedor Roughtime experimental. Sigue siendo una capacidad en desarrollo, no una garantía temporal de producción.
- **Seguridad y calidad:** controles de rutas, recuperación de estados incompletos, registro de errores críticos y pruebas automatizadas en Windows, macOS y Linux.
- **Diagnóstico nativo Field:** informe técnico local de equipo y prueba TCP dirigida por el técnico, ambas disponibles desde la CLI y sin necesidad de Hub.
- **Preparación del supervisor:** perfiles y preflight de solo lectura, captura y validación acotada de salidas. Estas piezas no inician procesos.

### En revisión, todavía fuera de `main`

El [PR #109](https://github.com/JavierGrecco/SOPTRAZ/pull/109) incorpora la primera descarga online TUF y materialización privada de artefactos verificados. Incluye hash set completo, staging, publicación atómica, revalidación de identidad y controles de permisos privados en Linux/macOS. **Windows permanece deshabilitado y falla de forma segura** hasta contar con controles DACL, handles y publicación no-replace auditados.

El PR sigue en borrador y necesita revisión de seguridad independiente. La cabeza actual es `57347e0326b2266268c877c7f5e04d579d8e36ad`, seis commits detrás de `main`; no hay CI asociada a ese SHA. La última CI consultada (#873, run [46572689099](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46572689099)) pasó 6/6 sobre un head anterior. Los tests del helper no prueban las puertas DACL/traversal/File ID/share modes/durabilidad ni habilitan materialización Windows.


El [PR #129](https://github.com/JavierGrecco/SOPTRAZ/pull/129) añade en una rama de revisión el asset de clave pública smartmontools y exige su SHA-256 en el lock. Su CI 6/6 pasó, pero todavía no se integró ni ejecuta GPG: la validación criptográfica de la firma sigue pendiente.

### Diagnósticos nativos Field disponibles en main

- **Informe técnico —** `soptraz system-report`: reúne sistema operativo/arquitectura, CPU, RAM y memoria virtual, volúmenes y adaptadores de red. Ofrece texto y JSON. Es de solo lectura; las IP se omiten por defecto y no recopila hostname, ID de host ni MAC.
- **Prueba de conectividad —** `soptraz network-test --target host:puerto`: resuelve DNS cuando se indica un nombre o salta DNS cuando se indica una IP literal; realiza un solo intento TCP contra un único destino. El límite configurable es 500 ms–10 s. No escanea puertos, no reintenta ni cambia la configuración. Es una prueba activa y solo se ejecuta cuando el técnico indica expresamente el destino.

Ejemplos:

```sh
go run ./cmd/soptraz system-report
go run ./cmd/soptraz system-report --json
go run ./cmd/soptraz network-test --target 192.168.1.1:443
go run ./cmd/soptraz network-test --target servidor.local:443 --timeout 5s --json
```

Estas utilidades ya están en `main` y tienen CI multiplataforma aprobada. No equivalen todavía a una Field Desktop: la interfaz Wails/React sigue pendiente. Tampoco sustituyen los verticales de gateway/rutas, configuración DNS, SMART, eventos/logs, procesos/servicios e intervención exportable.

### Adquisición de assets upstream disponible en main (estación de build)

El comando `node scripts/toolpacks/acquire-upstream-lock.mjs` descarga únicamente assets seleccionados del lock y nunca los ejecuta:

```sh
node scripts/toolpacks/acquire-upstream-lock.mjs --asset osquery-linux-amd64 --output .field-toolpack-artifacts
node scripts/toolpacks/acquire-upstream-lock.mjs --tool soptraz.smartmontools --output .field-toolpack-artifacts
```

Aplica HTTPS, redirecciones manuales a hosts/sufijos allowlisted, límites de saltos/tiempo/tamaño, SHA-256 en streaming, publicación atómica sin reemplazo y rollback de archivos si falla una selección múltiple. El recibo incluye el SHA-256 del lock y de cada asset, y marca `executed=false`. CI del PR #128 aprobó 6/6 en Windows/macOS/Linux, Race Detector, fuzzing e higiene.

**Límite:** se probó con respuestas de red simuladas, no mediante descarga real de los releases en esta sesión. No extrae ni ejecuta, no verifica todavía la firma OpenPGP de smartmontools, no genera SBOM/NOTICE/source bundles, no construye smartctl y no crea un paquete TUF importable. PR #129, aún en revisión, agrega la clave pública fijada por hash a los inputs descargables; no cambia este límite criptográfico. No debe confundirse con un descargador en runtime del equipo del técnico.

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
- [Paquetes de herramientas offline Field](docs/architecture/offline-tool-bundles.md)
- [ADR-0023: distribución offline de herramientas](docs/decisions/ADR-0023-offline-tool-distribution.md)
- [Contratos ejecutables](docs/contracts/README.md)
- [Calidad y pruebas](docs/quality/testing-strategy.md)
- [Roadmap](docs/roadmap/README.md)
- [Registro de decisiones](docs/decisions/README.md)
- [Contribución](CONTRIBUTING.md)
- [Seguridad](SECURITY.md)

## Estado de calidad

No se declara ninguna capacidad como estable hasta contar con pruebas automatizadas, evidencia de compatibilidad y documentación. Las herramientas de terceros conservan su identidad, licencia y ciclo de actualización; una integración no implica que SOPTRAZ sea autor o garante del software externo.

## Recursos de la entrega Field

- [Informe técnico local de Field](docs/product/field-system-report.md)
- [Avisos y licencias de terceros](THIRD_PARTY_NOTICES.md)

## Diagnósticos de red

- [Prueba de conectividad TCP de Field](docs/product/field-network-test.md)
