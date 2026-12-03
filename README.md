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

> **Estado general:** desarrollo activo; SOPTRAZ todavía no es un producto listo para producción.
>
> **Etapas:** M1.4 — consolidar el núcleo de confianza. M1.5 — integrar herramientas offline verificadas y preparar su futura ejecución segura.

### Qué está disponible en `main`

- Núcleo local en Go, CLI, contratos versionados, auditoría, checkpoints e intervenciones.
- Catálogo TUF offline, almacenamiento SQLite de confianza, verificación de metadata y validación de artefactos.
- Contrato de Field Offline Tool Pack y lock de upstream con versiones, fuentes y hashes fijados; **el contrato y el lock no significan que las herramientas externas estén instaladas o se ejecuten**.
- Informe técnico local del equipo (`system-report`) y prueba TCP dirigida por el técnico (`network-test`), ambas de solo lectura.

### Integración consolidada en revisión: PR #133

El [PR #133 — integración Field consolidada](https://github.com/JavierGrecco/SOPTRAZ/pull/133) reúne el trabajo anterior de #109, #132 y #133 en una sola rama activa: `feat/field-process-report`. A la última verificación, el PR sigue abierto y en draft; `main` no se modificó. La comparación registra **235 commits delante y 0 detrás** antes de esta sincronización documental.

**CI #1243 aprobó 7/7 jobs** sobre el código `ee98d8b9997c9bd8662fd0dbd3367779898ebdfa`: Windows, Ubuntu, macOS Apple Silicon, macOS Intel, Race Detector, fuzzing/auditoría e higiene. La CI valida compilación y pruebas automatizadas, no sustituye pruebas sobre discos, baterías ni otros equipos físicos.

La rama incorpora, entre otras piezas, informes locales de procesos y servicios, DNS, diagnóstico inicial del PC (`pc-check`), informes independientes de batería (`battery-report`) y térmica (`thermal-report`), normalización y captura SMART nativa macOS ATA/NVMe, planes de preservación y primera capa de inventario físico de discos. `pc-check` captura ahora cinco fuentes en paralelo: sistema, procesos, servicios, batería y térmica. En macOS la fuente térmica informa presión general del sistema, no grados; en Linux muestra zonas térmicas del kernel; Windows declara esa fuente no soportada hasta disponer de un proveedor nativo fiable. No se inventan umbrales de temperatura universales. La batería sigue informando carga, no salud, ciclos, degradación ni autonomía. La proyección APFS de macOS sigue sin resolver identidad física verificable; Windows aún no tiene proveedor nativo de inventario físico.

### Qué sigue bloqueado

- Probar SMART y batería sobre hardware físico real; el runner macOS no acredita compatibilidad universal con SSD internos ni controladores concretos.
- Verificar OpenPGP con el archivo fuente oficial de smartmontools realmente adquirido y completar fuentes, licencias, SBOM, builds y Tool Pack offline.
- Cerrar identidad física, exclusividad de escritura, supervisor y recuperación antes de habilitar rescate ejecutable. GNU ddrescue continúa deshabilitado.
- Ampliar eventos/logs, sensores térmicos y ventiladores por plataforma, drivers, integridad y proveedor de almacenamiento Windows. La captura térmica actual no equivale a inventario completo de sensores.
- Construir la interfaz Field Desktop; la CLI no se presenta como una aplicación gráfica terminada.

El detalle de funcionalidades, plataformas, evidencia, límites y próximos gates está centralizado en la [guía de trabajo activo y continuidad](docs/roadmap/active-work.md). Los contratos y límites de cada utilidad se describen en [diagnóstico inicial](docs/product/field-pc-check.md), [batería y alimentación](docs/product/field-battery-report.md), [temperatura y estado térmico](docs/product/field-thermal-report.md), [SMART y almacenamiento](docs/product/field-storage-report.md) y [prevalidación de rescate](docs/product/field-recovery-plan.md).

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
