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

> **Estado general:** desarrollo activo; no se presenta como producto listo para producción.
>
> **Ediciones:** Field (portable, local y offline-first) y Hub (gestión organizacional). Comparten núcleo y contratos.

### Disponible actualmente en `main`

- Núcleo local en Go, CLI, contratos, auditoría, intervenciones y checkpoints.
- Catálogo TUF offline, trust store SQLite y validación de artefactos.
- `system-report`, `network-test` y `device-profile` como utilidades locales de solo lectura.
- Contrato y lock de Field Tool Pack; todavía no significa que osquery, smartmontools u otros binarios estén instalados o se ejecuten.

### En revisión: integración Field PR #133

El [PR #133](https://github.com/JavierGrecco/SOPTRAZ/pull/133) concentra el trabajo de Field en una sola rama: `feat/field-process-report`. Sigue abierto y en Draft; `main` no se modifica. Los conteos de commits y archivos se consultan en el PR para evitar cifras desactualizadas.

La rama reúne diagnósticos de sistema, procesos, servicios, batería, térmica, PC, almacenamiento/SMART, SCSI VPD, DNS, red e inventario de discos. `device-errors-report` lee códigos PnP en Windows. `event-log-report` dispone de adaptadores iniciales para Windows Event Log, macOS Unified Logging y crash reports macOS `.ips` (bug_type 309), además del journal de systemd en Linux (servicios y kernel). El proveedor Linux carga `libsystemd.so.0` con `purego`, sin CGO ni `journalctl`, y conserva solo metadatos estructurados; informa siempre cobertura parcial porque systemd puede omitir archivos inaccesibles. En macOS, los `.ips` se procesan sin CGO; Unified Logging requiere CGO y los panic logs `.panic` continúan pendientes. Cada sistema declara explícitamente capacidades parciales o no soportadas.

La CI #1296 aprobó 7/7 jobs para el commit `c74a061`, incluida la matriz Windows, Ubuntu, macOS Intel/Apple Silicon, Race Detector, fuzzing e higiene de ramas. Los cambios posteriores vuelven a requerir la matriz completa antes de considerarse validados. Las pruebas automatizadas no sustituyen ensayos con discos, baterías, sensores o controladores físicos.

### Puertas todavía abiertas

- Identidad física y topología APFS/RAID; proveedor de inventario físico Windows y pruebas con medios reales.
- SMART en hardware físico y compatibilidad por controlador.
- Verificación de bytes y firma del release real de smartmontools; fuentes, SBOM, avisos y Tool Pack offline completo.
- Revisión independiente del materializador, supervisor seguro y gates de ejecución.
- GNU ddrescue sigue deshabilitado: no se abren discos para rescate ni se permite ejecutar o escribir sobre ellos.
- Interfaz Field Desktop aún no conectada al core.

La [guía de trabajo activo](docs/roadmap/active-work.md) centraliza continuidad, evidencia y próximos gates. Límites por herramienta: [PC](docs/product/field-pc-check.md), [servicios](docs/product/field-service-report.md), [almacenamiento](docs/product/field-storage-report.md), [errores de dispositivos](docs/product/field-device-errors.md), [eventos del sistema](docs/product/field-event-log-report.md) y [recuperación](docs/product/field-recovery-plan.md).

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
