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

**Etapa: fundación arquitectónica y núcleo de confianza M1.4.** La CLI Go ya ofrece versión, perfil de dispositivo de solo lectura, validación de contratos, acciones, intervenciones, auditoría, checkpoints y diagnósticos locales. El resolver local verifica archivos instalados bajo una raíz confinada. El catálogo TUF usa go-tuf v2.5.0: PRs #22/#23 persisten y reproducen la root-chain desde un pin; #25 conserva generaciones y high-water por rol; #27 captura bytes confiables después de resolver descriptores; #29 añade staging privado; #50 incorpora replay criptográfico compartido; PR #68 integra `OfflineCatalogVerifier` y `OfflineVerifiedTarget` para metadata y descriptor Artifact v1, sin tráfico al repositorio TUF. PR #70 corrige el contrato temporal: `RoughtimeProvider` devuelve `TimedEvidenceBatch` con un marcador monotónico exacto, `FreshBatch` suma solo el tiempo posterior a esa finalización y rechaza proveedores sin ese marcador; la latencia de adquisición ya proyectada no se contabiliza dos veces. Se conservan relojes suspend-aware Linux/macOS/Windows. PR #53 aporta la política temporal; #63 el proveedor Roughtime RFC 10049 v1 experimental; #66 el high-water SQLite v3; #54 los diagnósticos TXT; #55 la admisión segura de rutas y ACL; #57 los locks/stage recovery; #59 los diagnósticos Artifact/TUF; #65 las pruebas VFS de rollback del journal y `SQLITE_FULL`. PR #71 añade tres regresiones de integridad sobre relaciones delegadas persistidas en SQLite; PR #72 corrige el formato canónico Go 1.27. PR #75 prueba el replay firmado de un rol compartido por dos padres; PR #76 prueba que `terminating` bloquea fallback y que un candidato no terminante ausente falla cerrado; PR #79 compara replay offline con go-tuf para `path_hash_prefixes`, glob, prefijo no coincidente y prioridad del orden firmado. PR #71/#72/#75/#76/#79/#82/#84 solo modifican tests/fixtures y CI; no cambian lógica productiva. CI #560/#561, #562/#563 y #577/#578 validaron los casos anteriores. PR #82 añade el árbol firmado `targets → team → osquery`, compara el resultado y el orden depth-first con go-tuf, y comprueba `maxDelegations=2` (éxito) frente a `1` (fallo cerrado); CI #582/#583 aprobó 6/6. PR #84 agrega `FuzzResolveTargetPathBoundedDelegationGraphs` y un segundo paso permanente de fuzzing en GitHub Actions. En #589 el fuzz de catálogo recorrió 70.144 casos en 10 s y encontró 47 entradas interesantes nuevas sin fallos; el fuzz de auditoría recorrió 54.403 casos y también pasó. La última lógica productiva integrada en `main` es PR #98 (`94832dc05e4f23fe573e617330282eaf973245b5`); PR #101 agregó únicamente probes de test y PR #102 recuperó/sincronizó documentación, sin modificar comportamiento productivo. El HEAD actual al corte es `32800d2f4a2cfb970a55e6e1d486b4ea95699379`. PR #103 solo endureció un fixture de tests; PR #104 solo sincronizó investigación/documentación; PR #105 incorporó un probe Darwin de presencia de propiedad ACL por descriptor y un paso CI verbose, sin conectar nada al supervisor ni cambiar lógica productiva. PR #87 añade fuzzing del digest del manifiesto SQLite (solo tests y CI), con CI específico y post-merge 6/6; PR #88 sincronizó la documentación. PR #89 añade `OfflineCatalogVerifier.VerifyInstalledArtifact`, que compone autenticación de metadata/descriptor con `artifact.Resolver` para comprobar presencia, raíz confinada, plataforma, tamaño y SHA-256 de los bytes locales. `OfflineVerifiedTarget` por sí solo acredita metadata/descriptor; `OfflineVerifiedArtifact` solo se devuelve cuando ambas comprobaciones pasan y sigue siendo evidencia puntual, no permiso de ejecución. PR #89 pasó CI 6/6 en su SHA exacto (run `46230521183`) y en el `main` post-merge (run `46230776231`); PR #90 sincronizó README/roadmap y pasó CI post-merge 6/6 (run `46286957212`). PR #91 añade `OutputCapture` y `ValidateCapturedOutput`: captura stdout/stderr con límite estricto, señaliza el exceso y valida formatos text/JSON/JSONL con `strictjson`. Su CI pasó 6/6 en el SHA exacto `b95bd8e` (run `46287839415`) y el CI post-merge aprobó 6/6 en `main` (run `46288084689`). El fuzz continuo incorpora la validación de salida. PR #92 alineó README, roadmap y arquitectura; CI del PR y post-merge aprobó 6/6 (runs `46288465828` y `46288630704`). PR #94 añade revalidación de identidad del archivo instalado: `ResolvedArtifact` conserva internamente el objeto de filesystem y una copia privada de descriptor/ruta/tamaño; `Resolver.Revalidate` reabre y vuelve a comprobar bytes y SHA-256 mediante la misma raíz, y exige que `os.SameFile` confirme que sigue siendo el mismo archivo. Rechaza sustituciones con bytes idénticos y resultados modificados por el llamador o emitidos por otro resolver. CI del PR #94 aprobó 6/6 en su SHA exacto `16ad46a` (run `46289866819`) y el CI post-merge aprobó 6/6 en `main` (run `46290066105`); la higiene aprobó 14/14 y retiró la rama exacta integrada (run `46290066128`). Esta revalidación es un preflight puntual, no una operación atómica con `CreateProcess`/`execve`; la ventana TOCTOU posterior todavía debe resolverse en el runner con protección de la raíz gestionada y garantías específicas por plataforma. PR #96 corrige el fixture de `TestRoughtimeProviderFallsBackToTCPWhenUDPDoesNotRespond`: reserva un socket UDP silencioso en el mismo puerto numérico que el servidor TCP, evitando que un datagrama ajeno convierta el timeout esperado en una respuesta Roughtime inválida. Solo modifica tests; no relaja la verificación del protocolo. CI del PR pasó 6/6 (run `46290897922`) y la higiene post-merge aprobó 14/14 (run `46291107023`); el CI post-merge de `main` aprobó 6/6 (run `46291107036`). La falla original se observó en el Race Detector del PR documental #95 (run `46290499299`) y quedó resuelta en el fixture dedicado. PR #98 endurece la unión entre catálogo y supervisor: `OfflineVerifiedArtifact` pasa a ser opaco y solo se emite con el `*artifact.Resolver` concreto; `Revalidate()` conserva unidos metadata TUF, descriptor y objeto de filesystem en `RevalidatedOfflineArtifact`. `supervisor.NewProcessPreflight` valida el perfil read-only, artifactId, versión y plataforma, y `ProcessPreflight.RevalidateBeforeLaunch()` repite la comprobación para el futuro runner. Los tokens no conceden permiso ni inician procesos. CI del PR #98 aprobó 6/6 en el SHA `41a6507` (run `46293260236`) y CI post-merge aprobó 6/6 en `main` (run `46293494503`); la higiene post-merge aprobó sus pruebas. PR #99 sincroniza la arquitectura y el roadmap después del preflight; PR #100 agrega la investigación de identidad de lanzamiento por plataforma; PR #101 agrega probes de test. Su CI #636 pasó 6/6 y el CI post-merge #637 pasó 6/6; branch hygiene #71 aprobó. PR #102 recupera y actualiza la investigación de seguridad de rutas SQLite, tiempo confiable y lanzamiento por SO, y preserva causas raíz históricas de CI; CI #641 y post-merge #642 aprobaron 6/6, y branch hygiene #72 también aprobó. PR #103 corrige el fixture de fallback Roughtime para que los sockets UDP y TCP usen puertos efímeros independientes: evita el bind TCP fallido en Windows sin relajar el timeout ni la validación firmada. CI del PR #644 y post-merge #645 aprobaron 6/6; branch hygiene #73 también aprobó. PR #104 recupera la causa raíz Windows en el historial CI y acota la alternativa de lanzamiento macOS path-based/ACL; CI #651 y post-merge #652 aprobaron 6/6, hygiene #74 aprobó. PR #105 agrega `internal/platform/darwinaclprobe`: consulta `fgetattrlist` + `fstatx_np` + `filesec_query_property` desde descriptor; macOS 26 ARM64 observó ausencia tras ACL de cero entradas y presencia para una ACE no vacía del owner. CI PR #670 y post-merge #671 aprobaron 6/6; hygiene #75 pasó. El probe está integrado como herramienta interna de laboratorio, sin consumidor del runner. PR #107 integra `InspectProtectedTree`: recorre ejecutable y ancestros con `openat(O_NOFOLLOW)`, exige ACL ausente y owner/modos seguros, rechaza hard links y revalida identidades; CI #674/#683 y post-merge #684 aprobaron 6/6, y hygiene #77 pasó. Es solo inspección: no detecta writers abiertos antes de proteger el árbol ni comprueba por sí mismo la raíz gestionada/descriptor/hash de `ResolvedArtifact`; exige un instalador privado desde el comienzo y un binding posterior al `artifact.Resolver`; no habilita lanzamiento. Política macOS v1 propuesta: rechazar cualquier ACL extendida presente en el ejecutable o sus ancestros; no parsear ni allowlistear ACE. Builds sin CGO o volúmenes sin soporte ACL quedan en capacidad no disponible. En esos probes Linux ejecutó el descriptor heredado `/proc/self/fd/3` aun después de sustituir el nombre; Windows bloqueó escritura/renombrado con un handle restrictivo y pudo iniciar con `CreateProcessW`; macOS rechazó `/dev/fd/3` con `EACCES`, por lo que no se considera soportado. Es evidencia de esos runners, no una API de producción ni una garantía universal. M1.4 sigue abierto: faltan testigos/operadores de producción provisionados por canal autenticado, vectores/interoperabilidad Roughtime, rotación/revocación y custodia de claves, backoff durable, modelo explícito de deriva del reloj, integración del tiempo con el updater online mediante API soportada, NTS, pruebas físicas de ENOSPC/corte eléctrico y ancla anti-rollback externa. M1.5 sigue abierto: todavía no hay runner multiplataforma, ningún perfil puede iniciar procesos y osquery no está integrado como herramienta ejecutable. La identidad del binario al momento del launch sigue bloqueada por una puerta específica de cada SO; véase la [investigación de lanzamiento](docs/research/process-launch-identity.md). `UnsafeLocalMode` permanece deshabilitado y el catálogo no descarga, instala ni ejecuta herramientas.


## Continuidad y estado operativo

El estado resumido de arriba no sustituye la cola de implementación. Para conocer exactamente qué se está haciendo, qué ya pasó, qué falló, en qué rama continuar y qué pruebas faltan, empezá por la **[guía de trabajo activo y continuidad](docs/roadmap/active-work.md)**. Es la única lista operativa de M1.4/M1.5: cuando una etapa se integra con sus pruebas y CI verde en el SHA exacto, se retira de pendientes y queda en el historial de hitos.

**M1.4 continúa abierto.** PR #68 integra verificación offline de metadata y descriptor Artifact v1; PR #70 corrige el doble conteo temporal. PR #71/#72 cubre corrupción de relaciones persistidas; PR #75/#76 añade replay firmado para rol compartido, `terminating` y candidato ausente; PR #79 compara `path_hash_prefixes`/glob y orden con el updater oficial; PR #82 cubre delegaciones anidadas y presupuesto exacto; PR #84 agrega fuzzing continuo de grafos acotados; PR #87 agrega fuzzing de la vinculación de todos los campos canónicos del manifiesto de generación SQLite. PR #89 compone replay TUF con verificación de bytes instalados y cubre archivo correcto, ausente, alterado y resultados inconsistentes. PR #91 incorpora captura limitada de salida y validación estricta, sin crear procesos ni autorizar ejecución. El nuevo fuzz target de PR #87 ejercita ciclos, múltiples padres, roles compartidos, rutas, `terminating` y límites, con invariantes de ausencia de panic, referencias válidas y errores tipados. CI #588 pasó 6/6 en el head y CI #589 pasó 6/6 sobre `main` (`17bc4dbee2d0e395bbe5a1389672acf72b088ae8`); PR #87 pasó CI 6/6 en su SHA exacto (run `46229436982`) y se integró como `0963d61e450a09e1424695e90fb2ce39ec82782c` (CI post-squash 6/6 aprobado en run `46229608552`); en este último ambos fuzz targets pasaron, con 70.144 ejecuciones del grafo TUF y 54.403 de auditoría. La higiene #55 pasó 14/14 y retiró la rama ya fusionada. Todo este bloque amplía tests y CI, no lógica productiva. PR #89 añade la API compuesta metadata+bytes locales, pero todavía falta conectarla al composition root y definir fallback offline→online con sesiones nuevas y sin mezclar estado parcial. No descarga, instala ni ejecuta. Persisten la provisión y rotación autenticada de testigos, backoff durable, deriva del reloj documentada, integración del tiempo en el updater online, NTS y bootstrap/custodia de root. El PR #31 fue cerrado como supersedido el 2026-11-29 después de revisar sus 51 archivos y rescatar la documentación útil en PR #102 (integrado en `4808688`). Su rama `fix/tuf-crash-stage-recovery` se conserva como archivo histórico (185 commits adelante y 82 detrás de `main` al corte `32800d2`); no debe mergearse, cherry-pickearse ni usarse como base.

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
