# ADR-0019: Verificación offline explícita del catálogo TUF

- Estado: arquitectura aceptada; núcleo de `OfflineCatalogVerifier` integrado por PR #68 y contrato temporal de entrada corregido por PR #70. PR #71/#72/#75/#76/#79/#82 amplían la evidencia adversarial del snapshot y replay firmado; PR #84 añade fuzzing continuo del resolver puro de grafos delegados, integrado a CI junto al fuzz de auditoría. La activación productiva y el gobierno de confianza siguen pendientes.
- Fecha: 2026-11-28
- Relacionada: ADR-0015, ADR-0017, Issue #5 (M1.4), Issue #4 (M1.5).
- Alcance: validar metadata TUF previamente comprometida y descriptor de un artefacto. No descarga, instala ni ejecuta herramientas.

## Contexto

SOPTRAZ ya utiliza el `updater.Updater` oficial de go-tuf v2 para el flujo online y persiste:

- la raíz bootstrap fijada y la cadena completa de rotaciones verificadas;
- metadata timestamp, snapshot, targets y roles delegados recorridos;
- un manifiesto SHA-256, high-water por rol y una generación activa;
- las relaciones entre roles delegados y sus delegadores.

El staging aislado permite rehidratar una generación y volver a validarla durante un refresh online. PR #68 añade además un verificador explícito de metadata sobre el snapshot persistido; no activa por sí solo el flujo de producción ni verifica los bytes instalados.

El modo `UnsafeLocalMode` de go-tuf no será utilizado como atajo de producción. Aunque permite operar sin interacción de red con metadata local, SOPTRAZ necesita controlar explícitamente la raíz bootstrap, el replay de su cadena, la elegibilidad de la generación activa, la expiración, el estado anti-rollback, los límites y la resolución de delegaciones. La documentación de go-tuf describe `TrustedMetadata` como la abstracción que mantiene una colección de metadata confiable durante el flujo TUF; el updater oficial utiliza esa misma capa para validar roles. Véase [go-tuf v2.5.0 updater](https://github.com/theupdateframework/go-tuf/blob/v2.5.0/metadata/updater/updater.go) y [TUF Specification](https://theupdateframework.github.io/specification/latest/).

La sesión `MetadataSession` existente valida una secuencia top-level (timestamp, snapshot y targets) y permite consultar targets top-level. No cubre el grafo de delegaciones persistido ni debe presentarse como un verificador offline completo.

## Decisión

Mantener un `OfflineCatalogVerifier` explícito dentro de `internal/modules/catalog`, basado en `trustedmetadata` oficial y en una generación SQLite previamente comprometida. El replay de metadata es local, read-only respecto de los artefactos y no realiza HTTP, DNS ni sockets. La obtención de evidencia temporal se hace por separado: puede usar un proveedor con red, pero el lote se entrega al verificador como token `FreshBatch` de un solo uso.

No se creará un segundo formato de firmas, un verificador criptográfico propio ni una ruta de ejecución alternativa.

### 1. Entrada y resultado

La API recibirá, como mínimo:

- un `TrustAnchor` construido desde un root cuyo SHA-256 esté fijado por el binario o por un enrolamiento independiente ya verificado;
- el almacén de confianza SQLite y el ID del repositorio TUF configurado;
- un descriptor artifact v1 que se desea validar;
- límites de delegación definidos por configuración confiable de SOPTRAZ;
- un `trustedtime.FreshBatch` opaco y de un solo uso, obtenido previamente mediante `ObserveFreshBatch(ctx, provider)`. La adquisición puede usar Roughtime u otro proveedor y requerir red; el verificador no tiene una dependencia de proveedor ni puede iniciar ese tráfico. El high-water persistido se usa solo como piso anti-retroceso, nunca como evidencia fresca.

El resultado integrado por PR #68 es `OfflineVerifiedTarget`, que envuelve `VerifiedTarget` y añade repositorio, generación, root version/hash, revisión temporal y referencia UTC conservadora. El detalle de roles/expiración se obtiene del replay y de la metadata firmada; el caller conserva por separado el nivel de assurance del lote según ADR-0020.

El resultado **no** es autorización para ejecutar ni demuestra que el archivo exista o tenga esos bytes en disco. `artifact.Resolver` debe verificar por separado ruta confinada, plataforma real, tamaño y SHA-256 del archivo instalado. M1.5 sigue siendo requisito para cualquier ejecución externa.

### 2. Snapshot consistente de SQLite y exclusión mutua

El verificador adquiere el mismo lock de repositorio que serializa los clientes TUF online. No puede validar una mezcla de una root-chain leída antes de una actualización y una generación leída después.

El almacén expone `LoadOfflineSnapshot`, que obtiene, dentro de una única transacción SQLite de lectura:

- configuración y pin bootstrap registrados para el repositorio;
- cadena root completa y latest-root version/hash;
- generación activa, todos sus blobs, relaciones, high-water y manifiesto;
- estado estructurado de evidencia temporal confiable y último instante atestiguado aceptado, cuando exista.

La lectura valida integridad estructural, tamaños, digests, manifiesto, referencias y high-water. Ningún resultado de SQLite se considera autenticado criptográficamente hasta que el catalog replay complete.

Una generación cuyo `RootState` no sea exactamente igual a la última raíz verificada se rechaza. No se recupera una generación anterior para mejorar disponibilidad.

### 3. Reconstrucción de la raíz confiable

- Empezar siempre desde el root bootstrap original y su pin independiente, no desde el root final almacenado.
- Reproducir cada rotación de forma consecutiva con `trustedmetadata.UpdateRoot`, verificando cada transición mediante go-tuf.
- Rechazar huecos de versión, firma/threshold inválidos, cadena alterada, raíz equivoca o divergencia entre la última raíz reproducida y el high-water local.
- Exigir que el root final coincida byte por byte (versión y SHA-256) con el root de la generación activa.
- Comprobar la expiración del root con la misma hora de referencia que se utilizará en timestamp, snapshot y targets.

No se acepta un root descargado o contenido en la caché como bootstrap de confianza.

### 4. Replay de la generación

Crear un `trustedmetadata.TrustedMetadata` nuevo y aislado desde el root final reproducido. Fijar una única `RefTime` para toda la validación; no consultar el reloj por separado entre roles.

Revalidar, en orden:

1. `timestamp`: firma, expiración, versión y límites;
2. `snapshot`: firma, expiración, versión y consistencia con timestamp;
3. `targets` top-level: firma, expiración, versión y consistencia con snapshot;
4. los roles delegados necesarios: firma del rol padre, autorización, versión, expiración, hash/tamaño declarados por snapshot y relación de delegación.

Los bytes originales son los almacenados en la generación. La metadata no se vuelve a serializar antes de verificar firmas o hashes.

Se reutilizará y refactorizará el replay ya presente en `captureAndVerifyGenerationMetadata` para evitar que el flujo online y el offline desarrollen algoritmos de validación divergentes. La persistencia solo almacena bytes y relaciones; el paquete `catalog` sigue siendo responsable de autenticarlos.

### 5. Resolución correcta de delegaciones

Para el `RelativePath` del descriptor:

- reproducir el recorrido depth-first pre-order definido por TUF, respetando el orden firmado de las delegaciones;
- respetar patrones de rutas, prioridades, roles terminating y máximo de delegaciones;
- verificar cada rol recorrido con el padre autorizado antes de inspeccionar sus targets;
- resolver solo con roles incluidos en la generación activa y criptográficamente reproducidos;
- si un rol candidato requerido no está en la generación, está expirado o no puede validarse, devolver `offline target unavailable` y fallar cerrado. No saltar silenciosamente al siguiente rol: podría existir allí un target de mayor prioridad;
- detectar ciclos y limitar la cantidad/tamaño de metadata igual que en el flujo online.

La generación actual contiene solo los roles que fueron recorridos por descriptores resueltos previamente; no se afirma que incluya todo el grafo del repositorio. Por tanto, el modo offline solo podrá validar targets cuyo recorrido completo esté disponible en esa generación.

El algoritmo de recorrido debe compartirse con la ruta de captura online o verificarse mediante fixtures equivalentes. No crear una interpretación distinta del orden de delegaciones.

### 6. Descriptor artifact v1

El target seleccionado debe contener el descriptor en `custom`, autenticado por el rol que lo publica. Aplicar el decoder JSON estricto existente, rechazar claves duplicadas, escapes Unicode inválidos y campos desconocidos, y exigir igualdad completa entre descriptor solicitado y descriptor firmado.

También deben coincidir exactamente:

- `relativePath`;
- `sizeBytes` con la longitud TUF;
- `sha256` del descriptor con el hash TUF;
- versión, SO, arquitectura, licencia y procedencia según el contrato artifact v1.

El verificador no convierte un descriptor provisto por la UI o por IA en una fuente de confianza. Solo lo compara con metadata que ya superó el replay criptográfico.

### 7. Expiración, reloj y nivel de assurance

La política temporal de esta arquitectura se define y queda supersedida por [ADR-0020 — Fuente de tiempo confiable y recuperación ante relojes incorrectos](ADR-0020-trusted-time-and-clock-recovery.md).

Se mantienen estas invariantes del verificador offline:

- Todos los roles requeridos deben estar vigentes en una misma referencia temporal por operación.
- La referencia debe proceder de evidencia temporal admitida por la política de assurance; un timestamp SQLite generado con el reloj local no constituye por sí solo un reloj seguro.
- Una expiración nunca se extiende para compensar un reloj incorrecto. Cuando exista incertidumbre temporal, la comprobación usa el extremo superior conservador del intervalo.
- Una anomalía del reloj local no invalida automáticamente el repositorio ni bloquea globalmente SOPTRAZ. La recuperación online intenta restablecer hora confiable; offline falla con `TrustedTimeUnavailable` cuando no puede demostrar vigencia.
- La migración SQLite v2→v3 no convierte `created_at`, `committed_at` ni `activated_at` históricos en un piso temporal confiable. El estado temporal se guarda con procedencia, y puede quedar vacío hasta obtener la primera evidencia aceptada. PR #68 usa `LastAcceptedTrustedTime` solo como piso y exige un `FreshBatch` nuevo para cada verificación.
- No se usa `UnsafeSetRefTime` de go-tuf en producción. Hasta disponer de una API soportada para inyectar hora, el updater oficial requiere que el reloj efectivo del sistema haya sido corregido por el mecanismo temporal configurado.

El nivel de assurance y las condiciones de disponibilidad offline se informan por separado del resultado criptográfico TUF. La restauración integral de una imagen antigua del mismo disco sigue siendo una limitación cuando no existe contador hardware monotónico o witness externo.

### 8. Límites operativos

- Cero HTTP, DNS, sockets o fallback a red dentro de `OfflineCatalogVerifier`.
- Cero `UnsafeLocalMode`.
- No reconstruir metadata desde un descriptor aislado ni aceptar TOFU.
- No aceptar generaciones inactivas, antiguas, incompletas, con root distinto o con metadata faltante.
- No leer ejecutables desde `PATH`, descargar, instalar, extraer ni lanzar procesos.
- No alterar el target instalado ni su directorio; la verificación del archivo queda en el resolver.
- Cualquier fallo produce una causa tipada y una capacidad offline no disponible; no cambia silenciosamente el estado de confianza.
- La IA/UI no puede elevar límites, escoger otro repositorio o desactivar controles.

## Consecuencias

**Beneficios**

- El offline se apoya en el mismo root, reglas y metadata TUF que el flujo online.
- Se evita depender del comportamiento especial de `UnsafeLocalMode`.
- Las delegaciones conservan prioridad y terminating; no se aceptan targets de roles no cargados.
- La generación comprometida sigue siendo el registro autoritativo y se puede reconstruir una caché de lectura sin confiar en el directorio temporal.
- El límite anti-rollback local se declara sin fingir protección hardware.

**Costos**

- PR #71 añade pruebas del snapshot SQLite ante tres alteraciones de `generation_role_parents`: reparentado hacia otro rol delegado válido (el manifiesto debe detectar el cambio), eliminación de una arista y ciclo (el loader debe devolver `ErrGenerationCorrupt`). PR #72 restaura el formato canónico de Go 1.27. Esto cubre integridad de almacenamiento, pero no reemplaza el replay TUF firmado ni cierra la matriz adversarial: siguen pendientes varios padres/roles compartidos, candidatos ausentes, prioridad/terminating y generaciones incompletas.
- SQLite v3 y `LoadOfflineSnapshot` ya están integrados por PR #66; no se debe reintroducir un backfill desde fechas locales. El store no reautentica respuestas Roughtime históricas.
- Offline no puede validar un target cuyo recorrido delegado no esté incluido en la generación actual.
- `FreshBatch` envejece su límite superior con contadores monotónicos que incluyen suspensión: Linux `CLOCK_BOOTTIME`, macOS `mach_continuous_time`, Windows `_INTERRUPT_TIME` usado por Go 1.27.4. No es UTC, no autentica testigos y no sustituye evidencia fresca tras reiniciar; sin lote válido se falla cerrado.

## Implementación integrada — PR #68/#70/#71/#72

- `OfflineCatalogVerifier` recibe el `TrustAnchor`, store SQLite, repository ID, policy explícita y un `FreshBatch` ya adquirido. La verificación no tiene dependencia del proveedor ni realiza HTTP/DNS/sockets.
- `FreshBatch` es opaco y de un solo uso. PR #70 introduce `TimedEvidenceBatch` con un marcador monotónico suspend-aware privado y no serializable; el provider debe proyectar sus intervalos hasta ese instante.
- `RoughtimeProvider.ObserveTimedBatch` incluye RTT y proyecta ambos límites hasta el marcador de finalización. `FreshBatch.Evaluate` solo avanza el extremo superior por el tiempo posterior al marcador; no vuelve a sumar la latencia del provider.
- `ObserveFreshBatch` exige `TimedTrustedTimeBatchProvider`; un proveedor que solo devuelva `[]Evidence` se rechaza para esta ruta. `ObserveBatch` se conserva para consumidores directos que no necesitan un token FreshBatch.
- Los relojes suspend-aware incluyen suspensión en Linux (`CLOCK_BOOTTIME`), macOS (`mach_continuous_time`) y Windows (`_INTERRUPT_TIME` del runtime Go 1.27.4). La obtención del lote puede requerir red; sin lote fresco se falla cerrado.
- El verificador comparte el lock interproceso con el updater, lee `LoadOfflineSnapshot`, compara el high-water, persiste el nuevo estado por CAS, recarga el snapshot y revalida root-chain y delegaciones con `trustedmetadata`.
- El target TUF debe contener el descriptor Artifact v1 completo en `custom`; ruta, longitud y SHA-256 se comparan además con el target firmado. `VerifyDescriptor` devuelve `OfflineVerifiedTarget`: acredita metadata/descriptor, no la presencia de bytes ni autorización para ejecutar. PR #89 añade `VerifyInstalledArtifact`, que compone esa verificación con `artifact.Resolver` y devuelve `OfflineVerifiedArtifact` solo tras comprobar el archivo local bajo raíz confinada, plataforma, longitud y SHA-256. La resolución sigue siendo puntual: no es un handle estable ni permiso para crear un proceso.
- La evidencia compuesta `OfflineVerifiedArtifact` dejó de exponer campos construibles por el caller: ahora conserva metadata TUF, `ResolvedArtifact` y el `*artifact.Resolver` concreto en campos privados. `Revalidate()` exige de nuevo digest e identidad de filesystem y devuelve `RevalidatedOfflineArtifact`, también opaco. El supervisor consume ese tipo con `NewProcessPreflight`, que une la evidencia con un perfil read-only y comprueba artifactId/version/plataforma. `ProcessPreflight.RevalidateBeforeLaunch()` permite una última revalidación, pero no ejecuta ni autoriza procesos; la ventana entre ese retorno y `CreateProcess`/`execve` permanece.
- PR #98 cierra la frontera de transferencia al supervisor: `OfflineVerifiedArtifact` deja de ser un struct público construible, almacena el `*artifact.Resolver` concreto y entrega `RevalidatedOfflineArtifact` solo después de revalidar digest e identidad del mismo objeto. `supervisor.NewProcessPreflight` une el token con un perfil read-only y comprueba ID/versión/plataforma; `RevalidateBeforeLaunch` repite la verificación. Esto no elimina la carrera entre el retorno y la API nativa de creación del proceso ni crea una autorización. CI del PR y post-merge aprobó 6/6 (runs `46293260236`, `46293494503`).
- `VerifyInstalledArtifact` (PR #89) no realiza red ni mutaciones del archivo: después de `VerifyDescriptor`, exige que el resolver local devuelva el mismo descriptor, ruta autenticada, tamaño y digest. Si falla la resolución local, entrega un error envuelto y resultado vacío; el high-water temporal recién aceptado permanece comprometido. Un supervisor futuro deberá reabrir/revalidar el archivo bajo la raíz gestionada antes de ejecución.
- CI #526 aprobó 6/6 sobre head `9d9bc0d0224f166e30a8534edfeeeb48b0195672`; merge squash `a1536c8fa21b610ce392bd3bebbef8217d7c3221`. El merge no cambia el esquema SQLite.
- CI #532/PR #70 aprobó 6/6 sobre head `bb0c1108982f0389db0ae6984cc7b73745db70ad`; merge squash `dd9780ac7f71cf967704865e03af77f012027ced`. El cambio no altera esquema SQLite ni el replay de metadata.
- PR #71 añade `TestLoadOfflineSnapshotRejectsTamperedPersistedDelegationEdges`: primero verifica una generación correcta, desactiva solo el trigger de inmutabilidad dentro del fixture y luego modifica una fila persistida. Comprueba que un padre alternativo pero válido no evade el digest del manifiesto, que borrar la relación se rechaza y que una relación cíclica produce `ErrGenerationCorrupt`. Merge squash `9d5b894b554ffafdc9b4032c270e7a19bfc314d8`.
- PR #72 corrige únicamente la alineación `gofmt` del fixture. CI #553 pasó 6/6 sobre head `2603c28d4ad509b44d1ce84dff9ed5bd73a18cef`; CI #555 pasó 6/6 sobre el `main` post-squash `db822895b3e4609650040e23b05ae115796cfe21`. El CI #552 previo detectó el formato antes de ejecutar `go vet`/tests; su causa raíz y resolución se registran en `docs/quality/ci-failure-review.md`. PR #71/#72 no modifican lógica productiva ni esquema SQLite.

## Plan de implementación y aceptación

1. [x] Definir la evidencia y la política temporal, integrar el provider Roughtime experimental y persistir `LastAcceptedTrustedTime` en SQLite v3 sin backfill de timestamps locales (PR #53, #63 y #66).
2. [x] Extraer y reutilizar replay criptográfico de root-chain/generación con hora explícita (PR #50) y componerlo en el verificador offline (PR #68).
3. [x] Implementar el resolver offline de delegaciones reutilizando el orden y límites del recorrido online (PR #50/#68); ampliar la matriz adversarial sigue pendiente.
4. [x] Vincular el descriptor Artifact v1 completo con `custom` firmado y los datos de target TUF (PR #68).
5. [x] Probar verificación top-level/delegada después de cerrar el cliente y sin tráfico al repositorio (PR #68, CI #526).
6. Probar fallos por root pin incorrecto, cadena no consecutiva, high-water, generación/root mismatch, rollback/equivocation, timestamp/snapshot/targets/delegación alterados, descriptor discrepante, expiración límite, evidencia temporal atrasada/contradictoria/ausente, rol ausente, ciclo y exceso de delegaciones. PR #71/#72 cubre la integridad estructural del snapshot para reparentado válido, arista ausente y ciclo. PR #75 prueba metadata firmada de un rol compartido por dos padres y confirma que el replay offline recorre ambos caminos sin red. PR #76 prueba metadata firmada: un rol `terminating` impide fallback a una delegación posterior y un primer candidato no terminante sin metadata falla con `ErrTargetDelegationUnavailable`. PR #79 añade dos órdenes firmados para roles por `path_hash_prefixes` y glob; el candidato con prefijo incorrecto se ignora y el resultado coincide con `Updater.GetTargetInfo` en rol elegido y `TargetFiles`. PR #82 prueba el árbol firmado `targets → team → osquery`: el replay offline visita los tres roles en preorden, coincide con go-tuf en el target y respeta el límite exacto (2 resuelve; 1 devuelve `ErrTargetDelegationLimitExceeded`). PR #84 incorpora `FuzzResolveTargetPathBoundedDelegationGraphs` al job de CI: grafos sintéticos acotados con ciclos, auto-referencias, múltiples padres, roles compartidos, `terminating`, rutas coincidentes/no coincidentes y presupuestos variados; comprueba ausencia de panic, loader restringido a roles generados, límite de visitas y errores/salidas tipados. En CI #589 el target recorrió 70.144 casos y descubrió 47 entradas interesantes nuevas sin fallos. Quedan semillas y propiedades para árboles más anchos/profundos y fuzzing de metadata firmada y snapshots persistidos; el fuzz puro del resolver no sustituye esas capas.
7. [x] Probar que un delegado candidato ausente no se salta en favor de una delegación posterior (PR #76; CI #562/#563).
8. Demostrar con un test explícito que restaurar una copia antigua integral del mismo SQLite no se detecta sin ancla independiente; documentarlo como limitación, no como éxito de seguridad.
9. [x] Ejecutar Windows, macOS ARM64 y Ubuntu, Race Detector, fuzzing e higiene; CI #526 validó PR #68; CI #553/#555 PR #72; CI #560/#561 PR #75; CI #562/#563 PR #76; CI #577/#578 PR #79; CI #582/#583 PR #82; CI #588/#589 PR #84 y el `main` `17bc4dbee2d0e395bbe5a1389672acf72b088ae8`. El job de fuzzing ejecuta 10 s la normalización de auditoría y 10 s el grafo TUF.
10. [x] Verificar que el verificador no descarga, instala ni ejecuta herramientas; M1.5 conserva esa autorización como puerta separada (PR #68).

PR #68 completó el núcleo de replay offline y binding Artifact v1; PR #70 fijó el contrato temporal exacto; PR #71/#72 añadió regresiones de integridad SQLite; PR #75/#76 amplió la matriz firmada de roles compartidos, `terminating` y candidato ausente; PR #79 añadió `path_hash_prefixes` y orden firmado; PR #82 añadió el árbol anidado y el límite exacto; PR #84 añade fuzzing continuo de grafos acotados. CI #526, #532, #553/#555, #560/#561, #562/#563, #577/#578, #582/#583 y #588/#589 aprobaron 6/6 en heads y/o `main` post-merge; squash PR #84 `17bc4dbee2d0e395bbe5a1389672acf72b088ae8`. M1.4 no se cierra hasta completar la provisión autenticada de testigos, el backoff durable, un límite de deriva y edad máxima documentados, la composición temporal del updater online mediante API soportada, bootstrap/threshold/custodia/rotación de root, assurance externo/anti-rollback y revisión SBOM. El verificador es una primitiva integrada, no una ruta de instalación activada por defecto.
