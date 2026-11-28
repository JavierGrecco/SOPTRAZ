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

**Etapa: fundación arquitectónica y núcleo inicial.** La CLI Go permite consultar versión, información no identificable del host, validar manifiestos, acciones, intervenciones, eventos, checkpoints y descriptores de artefactos, y generar un informe local de perfil del dispositivo mediante `soptraz device-profile [--json]`. Este inventario inicial es de solo lectura: consulta chasis SMBIOS, energía/batería, dispositivos touch/pen y estado convertible/dock cuando está disponible; conserva la incertidumbre como `unknown` y no aplica optimizaciones. El resolver local verifica archivos ya instalados bajo una raíz confinada. El catálogo TUF dispone de una primera capa online que autentica targets y delegaciones mediante go-tuf. PR #22 y #23 integran la root-chain persistente y `NewPersistentTUFClient`, que reproduce las raíces desde el pin bootstrap y conserva rotaciones verificadas aun cuando falle metadata posterior. PR #25 añade el store SQLite v2 de generaciones, metadata por rol, delegaciones, high-water con procedencia inmutable y `active_generation`. PR #27 conecta este store al flujo persistente de `TUFClient`: después de resolver un descriptor firmado, captura los bytes originales de la caché de go-tuf, los compara con el estado confiable en memoria, reproduce la cadena con `trustedmetadata` y activa la generación mediante el commit transaccional; evita commits redundantes y falla cerrado ante divergencias. Solo incluye delegaciones realmente recorridas, no declara completo el grafo del repositorio. PR #29 agrega un directorio de trabajo aislado por refresh persistente, rehidrata metadata desde la generación SQLite activa cuando su root coincide y deja que el updater online oficial vuelva a validarla; los refreshes fallidos descartan su stage y conservan la generación confirmada. `TUFClient.Close()` limpia el workspace. PR #50 integra replay criptográfico compartido, resolución de delegaciones y una primitiva interna de replay offline desde el snapshot SQLite, sin emitir aún `VerifiedTarget` offline ni habilitar descarga/ejecución. PR #53 añade la política pura de aceptación de tiempo confiable. PR #54 incorpora diagnósticos TXT locales para fallos importantes y cierres inesperados; PR #55 endurece la admisión de rutas y ACL del trust store SQLite. PR #57 integró exclusión interproceso del repositorio TUF y limpieza segura de stages huérfanos tras terminación abrupta; CI #443 aprobó 6/6 en el head `b307ce706e152092b27d06d9689d7067359b43d3`, y el merge commit es `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`. PR #59 integró el registro selectivo de incidentes del Artifact Resolver y TUFClient mediante interfaces opcionales, con mensajes redactados y operación best-effort. PR #63 integra un proveedor de evidencias Roughtime RFC 10049 v1 en modo estricto, con testigos Ed25519 fijados, medición causal en dos pasadas, fallback UDP/TCP y backoff; permanece experimental y opt-in, sin servidores ni claves predeterminados ni inyección al flujo TUF. El composition root todavía no los inyecta automáticamente en todos los flujos. Siguen pendientes la orquestación offline de producción y binding artifact v1, provisión autenticada de testigos/operadores Roughtime, persistencia v3 de `LastAcceptedTrustedTime` y backoff, NTS, composición/inyección del tiempo aceptado en TUF, recuperación ante fallos físicos y bootstrap/custodia de claves de producción. `UnsafeLocalMode` permanece deshabilitado. El catálogo aún no descarga ni ejecuta herramientas externas. El dominio de auditoría y su adaptador SQLite permiten anexar y verificar eventos encadenados por intervención; el decodificador JSON compartido rechaza claves duplicadas, UTF-8 inválido, escapes UTF-16 aislados, documentos concatenados y anidamiento excesivo, y el fuzzing comprueba la idempotencia del payload de auditoría. El primer bloque de checkpoint Ed25519 está implementado con resolución de claves mediante interfaz externa; la custodia real de claves y el anclaje remoto siguen pendientes. Todavía no hay reparaciones de sistemas ni UI de Field/Hub.


## Continuidad y estado operativo

El estado resumido de arriba no sustituye la cola de implementación. Para conocer exactamente qué se está haciendo, qué ya pasó, qué falló, en qué rama continuar y qué pruebas faltan, empezá por la **[guía de trabajo activo y continuidad](docs/roadmap/active-work.md)**. Es la única lista operativa de M1.4: cuando una etapa se integra con sus pruebas y CI verde en el SHA exacto, se retira de pendientes y queda en el historial de hitos.

**M1.4 continúa abierto.** PR #50 ya está integrado en `main` como commit `7a095c827e6312fa369da7702e8ecea8282b0924` (CI #429 6/6). Aporta replay compartido, resolución de delegaciones y una primitiva offline interna sin red. No debe confundirse con un `OfflineCatalogVerifier` de producción: faltan la orquestación desde `LoadOfflineSnapshot`, el provisionamiento autenticado de testigos temporales, persistencia v3 y binding completo de artifact v1; el flujo offline todavía no emite `VerifiedTarget`. PR #53 aporta la política pura de tiempo, #54 los informes locales y #55 la admisión segura de rutas SQLite. PR #31 sigue draft y divergente; sus bloques ya integrados no se reimportarán. La recuperación de locks/stages quedó integrada mediante [PR #57](https://github.com/JavierGrecco/SOPTRAZ/pull/57), con CI 6/6. La instrumentación selectiva de incidentes de integridad y confianza quedó integrada por [PR #59](https://github.com/JavierGrecco/SOPTRAZ/pull/59), también con CI 6/6. El proveedor Roughtime experimental quedó integrado por [PR #63](https://github.com/JavierGrecco/SOPTRAZ/pull/63), merge commit `20055e3d63d58def54859404218afa217bd1096a`, CI #473 6/6. Su integración no habilita el uso productivo ni el catálogo offline.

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
