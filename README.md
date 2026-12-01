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
- **Upstream lock Field v0.1:** referencias exactas de osquery 5.24.1 y smartmontools 7.5, assets por plataforma, SHA-256 y firma OpenPGP del fuente. El lock se valida en CI; todavía no descarga, construye ni distribuye binarios. [Ver lock y puertas de build](toolpacks/field-v0.1/README.md).
- **Confianza y catálogo:** almacenamiento SQLite del estado TUF, cadena de raíces fijada, generaciones y delegaciones verificables, catálogo offline y comprobaciones de integridad de artefactos ya presentes en el equipo.
- **Tiempo confiable:** política de aceptación, registro anti-retroceso y proveedor Roughtime experimental. Sigue siendo una capacidad en desarrollo, no una garantía temporal de producción.
- **Seguridad y calidad:** controles de rutas, recuperación de estados incompletos, registro de errores críticos y pruebas automatizadas en Windows, macOS y Linux.
- **Preparación del supervisor:** perfiles y preflight de solo lectura, captura y validación acotada de salidas. Estas piezas no inician procesos.

### En revisión, todavía fuera de `main`

El [PR #109](https://github.com/JavierGrecco/SOPTRAZ/pull/109) incorpora la primera descarga online TUF y materialización privada de artefactos verificados. Incluye hash set completo, staging, publicación atómica, revalidación de identidad y controles de permisos privados en Linux/macOS. **Windows permanece deshabilitado y falla de forma segura** hasta contar con controles DACL, handles y publicación no-replace auditados.

El PR sigue en borrador y necesita revisión de seguridad independiente. Su CI de código aprobó la matriz multiplataforma, Race Detector y fuzzing; una CI verde no sustituye esa revisión.


### Primera utilidad de Field en revisión

La rama de entrega feat/field-system-report agrega el comando **soptraz system-report**: un informe local de CPU, RAM, volúmenes y adaptadores de red mediante APIs multiplataforma. La captura es de solo lectura, no abre conexiones de red ni ejecuta binarios externos. Las IP se omiten por defecto; no se incluyen hostname, ID de host ni MAC. **La utilidad aún no forma parte de main hasta que su PR y la matriz de CI sean aprobados.** SMART, eventos detallados, diagnóstico activo de red, procesos individuales e interfaz Field siguen siendo entregas posteriores.

### Diagnóstico de red en revisión

La rama feat/field-network-probe agrega soptraz network-test: resolución DNS opcional y una única conexión TCP al destino host:puerto expresamente elegido por el técnico. No escanea, reintenta ni cambia la red. Sigue fuera de main hasta aprobar su PR y CI.

### Estado de las integraciones Field

El catálogo de confianza usa go-tuf v2.6.0, pero **no hay todavía herramientas externas de diagnóstico incorporadas como ejecutables en `main`**. osquery, smartmontools, iperf2 y System Informer están bajo evaluación/planificación de paquetes, no se deben presentar como disponibles. La estrategia seleccionada es entregar un Field Offline Tool Pack con binarios, dependencias, perfiles, licencias, fuentes exigidas, SBOM y documentación, importable desde USB. La política para importar y usar esos paquetes tras reiniciar totalmente offline está abierta en [Issue #121](https://github.com/JavierGrecco/SOPTRAZ/issues/121).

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
