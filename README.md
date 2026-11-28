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

**Etapa: fundación arquitectónica y núcleo inicial.** La CLI Go permite consultar versión, información no identificable del host, validar manifiestos, acciones, intervenciones, eventos, checkpoints y descriptores de artefactos, y generar un informe local de perfil del dispositivo mediante `soptraz device-profile [--json]`. Este inventario inicial es de solo lectura: consulta chasis SMBIOS, energía/batería, dispositivos touch/pen y estado convertible/dock cuando está disponible; conserva la incertidumbre como `unknown` y no aplica optimizaciones. El resolver local verifica archivos ya instalados bajo una raíz confinada. El catálogo TUF dispone de una primera capa online que autentica targets y delegaciones mediante go-tuf. PR #22 y #23 integran la root-chain persistente y `NewPersistentTUFClient`, que reproduce las raíces desde el pin bootstrap y conserva rotaciones verificadas aun cuando falle metadata posterior. PR #25 añade el store SQLite v2 de generaciones, metadata por rol, delegaciones, high-water con procedencia inmutable y `active_generation`. PR #27 conecta este store al flujo persistente de `TUFClient`: después de resolver un descriptor firmado, captura los bytes originales de la caché de go-tuf, los compara con el estado confiable en memoria, reproduce la cadena con `trustedmetadata` y activa la generación mediante el commit transaccional; evita commits redundantes y falla cerrado ante divergencias. Solo incluye delegaciones realmente recorridas, no declara completo el grafo del repositorio. PR #29 agrega un directorio de trabajo aislado por refresh persistente, rehidrata metadata desde la generación SQLite activa cuando su root coincide y deja que el updater online oficial vuelva a validarla; los refreshes fallidos descartan su stage y conservan la generación confirmada. `TUFClient.Close()` limpia el workspace. PR #53 añade una política pura de aceptación de tiempo confiable (allowlist, assurance, quorum, incertidumbre, intersección y no-retroceso), todavía sin proveedores criptográficos ni persistencia. PR #54 incorpora diagnósticos TXT locales para fallos importantes y cierres inesperados; PR #55 endurece la admisión de rutas y ACL del trust store SQLite. Siguen pendientes la limpieza segura de stages huérfanos, coordinación multi-proceso, wiring selectivo del logger en Artifact Resolver/TUFClient, recuperación ante fallos físicos, un verificador offline de producción, proveedores/estado temporal persistente y bootstrap/custodia de claves de producción. `UnsafeLocalMode` permanece deshabilitado. El catálogo aún no descarga ni ejecuta herramientas externas. El dominio de auditoría y su adaptador SQLite permiten anexar y verificar eventos encadenados por intervención; el decodificador JSON compartido rechaza claves duplicadas, UTF-8 inválido, escapes UTF-16 aislados, documentos concatenados y anidamiento excesivo, y el fuzzing comprueba la idempotencia del payload de auditoría. El primer bloque de checkpoint Ed25519 está implementado con resolución de claves mediante interfaz externa; la custodia real de claves y el anclaje remoto siguen pendientes. Todavía no hay reparaciones de sistemas ni UI de Field/Hub.


## Continuidad y estado operativo

El estado resumido de arriba no sustituye la cola de implementación. Para conocer exactamente qué se está haciendo, qué ya pasó, qué falló, en qué rama continuar y qué pruebas faltan, empezá por la **[guía de trabajo activo y continuidad](docs/roadmap/active-work.md)**. Es la única lista operativa de M1.4: cuando una etapa se integra con sus pruebas y CI verde en el SHA exacto, se retira de pendientes y queda en el historial de hitos.

**M1.4 continúa abierto.** PR #50 sigue en draft y desarrolla el replay criptográfico compartido, el resolver de delegaciones y la primera primitiva offline desde SQLite. Su head `546507ef9f52e24b4a91cd208a980dc36c0d1faf` pasó CI #429 6/6; la comparación actual contra `main` marca 51 commits adelante y 1 atrás, por lo que queda pendiente verificar esa diferencia de historial y completar la revisión de seguridad. La política temporal pura ya está integrada por PR #53, pero siguen pendientes los proveedores autenticados, la persistencia v3 y la orquestación de producción. Todavía no existe un `OfflineCatalogVerifier` de producción, el flujo offline no emite `VerifiedTarget` y no se habilitan descargas ni ejecución. PR #31 continúa draft y muy divergente; sus bloques de diagnóstico básico y protección de rutas SQLite ya fueron rescatados por #54 y #55, así que no se fusionará en bloque ni se repetirán esos cambios.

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
