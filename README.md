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

**Etapa: fundación arquitectónica y núcleo de confianza M1.4.** La CLI Go ya ofrece versión, perfil de dispositivo de solo lectura, validación de contratos, acciones, intervenciones, auditoría, checkpoints y diagnósticos locales. El resolver local verifica archivos instalados bajo una raíz confinada. El catálogo TUF usa go-tuf v2.5.0: PRs #22/#23 persisten y reproducen la root-chain desde un pin; #25 conserva generaciones/high-water; #27 captura bytes confiables; #29 añade staging privado; #50 comparte el replay criptográfico y la resolución de delegaciones. PR #53 aporta la política temporal; #63 un proveedor Roughtime experimental; #66 persiste `LastAcceptedTrustedTime` en SQLite v3; #68 integra `OfflineCatalogVerifier`, que revalida una generación persistida y compara el descriptor Artifact v1 usando un `FreshBatch` temporal explícito, opaco y de un solo uso. El verificador de metadata no obtiene tiempo ni realiza conexiones: el llamador debe adquirir el lote aparte. El reloj monotónico que envejece el lote incluye suspensión en Linux, macOS y Windows; si no puede leerse, falla cerrado. `OfflineVerifiedTarget` autentica metadata/descriptor, no los bytes del archivo local ni permiso de ejecución: `artifact.Resolver` debe comprobar el archivo y M1.5 conserva la autorización de ejecución. Siguen pendientes testigos/operadores de producción e interoperabilidad Roughtime, backoff durable, orquestación productiva de adquisición temporal, bootstrap/custodia de claves, pruebas físicas de ENOSPC/corte eléctrico y ancla anti-rollback externa. PR #65 aporta pruebas VFS de rollback de journal, no ensayos físicos. `UnsafeLocalMode` permanece deshabilitado y el catálogo no descarga ni ejecuta herramientas. Diagnósticos TXT y auditoría encadenada están presentes, pero la custodia real y el anclaje remoto de checkpoints siguen pendientes. Todavía no hay reparaciones de sistemas ni UI de Field/Hub.


## Continuidad y estado operativo

El estado resumido de arriba no sustituye la cola de implementación. Para conocer exactamente qué se está haciendo, qué ya pasó, qué falló, en qué rama continuar y qué pruebas faltan, empezá por la **[guía de trabajo activo y continuidad](docs/roadmap/active-work.md)**. Es la única lista operativa de M1.4: cuando una etapa se integra con sus pruebas y CI verde en el SHA exacto, se retira de pendientes y queda en el historial de hitos.

**M1.4 continúa abierto.** PR #68 ya integra una primera ruta de verificación offline de metadata TUF: `OfflineCatalogVerifier.VerifyDescriptor` consume un `FreshBatch` de un solo uso, valida root-chain/delegaciones y el descriptor Artifact v1, y persiste el high-water. El lote se obtiene fuera del verificador, por lo que su adquisición puede requerir conectividad; en ausencia de evidencia fresca no se usa el reloj local ni el high-water como hora actual. No se verifican todavía los bytes instalados ni se habilita instalación/ejecución. Faltan adversarial coverage ampliada, orquestador de tiempo con testigos productivos, persistencia del backoff, integración con `artifact.Resolver`, fallback online en sesión nueva, bootstrap/custodia productiva y pruebas físicas de resiliencia. PR #65/#66 también integraron las pruebas de journal SQLite y el high-water temporal v3. La guía de [trabajo activo](docs/roadmap/active-work.md) mantiene la única cola operativa.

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
- [Optimización y mantenimiento modular de Windows (ADR-0016)](docs/decisions/ADR-0016-windows-optimization.md)
- [Perfil adaptativo de dispositivo Windows](docs/architecture/windows-device-profile.md)
- [Límites y contratos de módulos](docs/architecture/module-contracts.md)
- [Modelo de auditoría](docs/architecture/audit-model.md)
- [Diseño de checkpoints firmados y exportación Field → Hub](docs/architecture/audit-checkpoint-design.md)
- [Field y Hub](docs/architecture/editions.md)
- [Política de IA](docs/architecture/ai-policy.md)
- [Estrategia de integración](docs/architecture/integration-strategy.md)
- [Contratos ejecutables](docs/contracts/README.md)
- [Calidad y pruebas](docs/quality/testing-strategy.md)
- [Revisión de fallos de CI](docs/quality/ci-failure-review.md)
- [Checkpoint firmado y exportación Field → Hub](docs/architecture/audit-checkpoint-design.md)
- [Roadmap](docs/roadmap/README.md)
- [Registro de decisiones](docs/decisions/README.md)
- [Contribución](CONTRIBUTING.md)
- [Seguridad](SECURITY.md)

## Estado de calidad

No se declara ninguna capacidad como estable hasta contar con pruebas automatizadas, evidencia de compatibilidad y documentación. Las herramientas de terceros conservan su identidad, licencia y ciclo de actualización; una integración no implica que SOPTRAZ sea autor o garante del software externo.
