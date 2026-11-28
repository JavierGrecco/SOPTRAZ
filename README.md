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

**Etapa: fundación arquitectónica y núcleo de confianza M1.4.** La CLI Go ya ofrece versión, perfil de dispositivo de solo lectura, validación de contratos, acciones, intervenciones, auditoría, checkpoints y diagnósticos locales. El resolver local verifica archivos instalados bajo una raíz confinada. El catálogo TUF usa go-tuf v2.5.0: PRs #22/#23 persisten y reproducen la root-chain desde un pin; #25 conserva generaciones y high-water por rol; #27 captura bytes confiables después de resolver descriptores; #29 añade staging privado por refresh; #50 incorpora replay criptográfico compartido. PR #68 integra `OfflineCatalogVerifier`: revalida localmente root-chain, timestamp, snapshot, targets y delegaciones desde `OfflineSnapshot`, compara el descriptor artifact v1 completo y devuelve un `OfflineVerifiedTarget` cuando recibe un `FreshBatch` temporal de un solo uso. El verificador no consulta el repositorio TUF por HTTP/DNS/sockets; la obtención previa del lote puede usar un proveedor externo como Roughtime y, si no hay evidencia temporal fresca, la operación falla cerrada. `FreshBatch` envejece el límite superior con relojes monotónicos que incluyen suspensión en Linux, macOS y Windows. PR #53 aporta la política pura de tiempo; #63 el proveedor experimental Roughtime RFC 10049 v1 con backoff en memoria; #66 persiste `LastAcceptedTrustedTime` en SQLite v3 sin convertir timestamps locales históricos en evidencia. PR #54 agrega diagnósticos TXT para fallos importantes y cierres inesperados; #55 endurece rutas y ACL; #57 coordina procesos y recupera stages; #59 conecta diagnósticos selectivos con Artifact Resolver/TUFClient; #65 añade inyección VFS de fallos de journal SQLite y prueba rollback atómico, incluidos fallos `SQLITE_FULL`. El verificador autentica metadata y descriptor, no la presencia ni los bytes instalados: antes de cualquier uso, `artifact.Resolver` aún debe verificar archivo, ruta, plataforma, tamaño y SHA-256. M1.4 sigue abierto: faltan testigos/operadores de producción provisionados por canal autenticado, vectores oficiales e interoperabilidad Roughtime, rotación/revocación y custodia de claves, backoff durable, integración del tiempo confiable con el updater online por una API soportada, NTS, pruebas físicas de ENOSPC/corte eléctrico y un ancla anti-rollback externa. `UnsafeLocalMode` permanece deshabilitado y el catálogo no descarga, instala ni ejecuta herramientas. El dominio de auditoría usa eventos encadenados y JSON estricto; los checkpoints Ed25519 tienen resolución de claves externa, pero la custodia real y el anclaje remoto siguen pendientes. Todavía no hay reparaciones de sistemas ni UI de Field/Hub.


## Continuidad y estado operativo

El estado resumido de arriba no sustituye la cola de implementación. Para conocer exactamente qué se está haciendo, qué ya pasó, qué falló, en qué rama continuar y qué pruebas faltan, empezá por la **[guía de trabajo activo y continuidad](docs/roadmap/active-work.md)**. Es la única lista operativa de M1.4: cuando una etapa se integra con sus pruebas y CI verde en el SHA exacto, se retira de pendientes y queda en el historial de hitos.

**M1.4 continúa abierto.** PR #68 integra el núcleo de `OfflineCatalogVerifier` y la emisión de `OfflineVerifiedTarget` para metadata y descriptor artifact v1, usando un `FreshBatch` externo de un solo uso y un replay local sin tráfico al repositorio. El resultado no comprueba los bytes instalados; esa validación sigue en `artifact.Resolver`, y no hay descarga/instalación/ejecución. CI #526 aprobó 6/6 sobre `9d9bc0d0224f166e30a8534edfeeeb48b0195672`; merge commit `a1536c8fa21b610ce392bd3bebbef8217d7c3221`. Persisten la provisión y rotación autenticada de testigos, el backoff durable, la composición del tiempo confiable con el updater online, NTS, bootstrap/custodia de root y un ancla anti-rollback externa. PR #31 sigue draft y divergente; sus bloques ya integrados no se reimportarán. La guía de trabajo activo mantiene la única cola operativa y el detalle de pruebas.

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
