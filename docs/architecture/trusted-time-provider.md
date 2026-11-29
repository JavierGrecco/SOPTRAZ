# Contrato de evidencia de tiempo confiable

Estado: `trustedtime.Policy` (PR #53), proveedor Roughtime experimental (PR #63), high-water SQLite v3 (PR #66), `OfflineCatalogVerifier` (PR #68) y contrato de finalización temporal exacta sin doble conteo (PR #70) integrados. La provisión autenticada de testigos, backoff durable y activación productiva siguen pendientes.
Relacionado: [ADR-0020](../decisions/ADR-0020-trusted-time-and-clock-recovery.md). Véase también la [investigación de Roughtime/NTS y las puertas de producción](../research/trusted-time-provider-poc.md), que refleja el estado posterior a PR #53/#63/#66/#68/#70.

## Alcance de esta primera entrega

El paquete internal/platform/trustedtime establece un límite pequeño y sin efectos secundarios:

- Interval representa un intervalo UTC [Earliest, Latest], no una hora puntual con precisión ficticia.
- Source identifica de forma estable el proveedor, su operador administrativo, el mecanismo y la clase de garantía declarada.
- Evidence agrupa el intervalo y su procedencia.
- `TrustedTimeProvider` define `Observe(context.Context)` para muestras individuales; `TrustedTimeBatchProvider` mantiene `ObserveBatch(context.Context)` para consumidores directos. Para alimentar `FreshBatch` se exige además `TimedTrustedTimeBatchProvider`, que declara el instante monotónico de finalización al que ya están proyectados los intervalos.
- Validate comprueba únicamente invariantes estructurales.
- Canonical devuelve una copia en UTC y elimina lecturas monotónicas locales antes de serializar o persistir.

Los tipos Evidence y Policy permanecen puros. El adaptador experimental Roughtime añade red y verificación criptográfica mediante la biblioteca externa `github.com/tannerryan/roughtime`; no añade almacenamiento, no lee ni modifica el reloj del sistema y no selecciona fuentes automáticamente. La dependencia solo permite construir el adaptador; no se incorporan claves ni servidores predeterminados.

## Semántica de la evidencia

Earliest y Latest son los límites del intervalo informado por el proveedor. La anchura se obtiene mediante Interval.Uncertainty().

Clases de garantía:

- system: estado o señal de sincronización del servicio horario del sistema operativo; no equivale a una atestación criptográfica.
- authenticated: intercambio autenticado por el protocolo, por ejemplo una asociación NTS válida.
- attested: afirmación temporal firmada y verificada con una clave anclada por configuración independiente.

Tipos de fuente admitidos: system, nts, roughtime y custom. Los tipos integrados tienen una clase estructural fija: system/system, nts/authenticated y roughtime/attested. Cualquier combinación incoherente se rechaza; custom permite adaptadores propios que deben documentar su semántica y seguir las mismas obligaciones de confianza.

Source.ID es un identificador local estable, no un valor copiado de la respuesta remota. OperatorID identifica quién administra realmente la fuente. Si está vacío, la independencia del operador es desconocida: dos hosts o nombres DNS diferentes no prueban que existan operadores independientes. TrustAnchorID identifica el ancla configurada fuera de la respuesta de tiempo y es obligatorio para las clases authenticated y attested.

## Obligaciones del consumidor

Una evidencia que pasa Validate sigue siendo una afirmación, no una autorización. Antes de utilizarla para decisiones de seguridad, el consumidor debe:

1. aplicar una allowlist de IDs, mecanismos y anclas provisionadas de forma independiente;
2. verificar la autenticidad protocolar y la prueba criptográfica en el adaptador, antes de devolver evidencia autenticada o atestada;
3. aplicar política de frescura, incertidumbre máxima y diversidad real de operadores;
4. contrastar intervalos con LastAcceptedTrustedTime y rechazar retrocesos/replays sin convertir time.Now() en un ancla confiable;
5. aplicar `Policy.Evaluate` y persistir el `AcceptedTime` resultante mediante `Store.CommitLastAcceptedTrustedTime`, conservando su procedencia y revisión; el store no verifica firmas ni convierte evidencia histórica en una observación fresca;
6. para TUF, considerar vencida la metadata cuando expires <= Interval.Latest; nunca usar la incertidumbre para extender su vigencia.

Los errores del proveedor no deben filtrar respuestas crudas, secretos, tokens ni material criptográfico. Toda operación de red de los proveedores debe respetar el context, timeout y límites de tamaño. Ningún proveedor cambiará el reloj del sistema automáticamente.

## Proveedor Roughtime experimental integrado (PR #63)

El adaptador experimental implementa mediciones Roughtime por lotes conforme a RFC 10049 v1.

Cada medición usa dos pasadas en el mismo orden aleatorio, nonces nuevos encadenados con `protocol.Chain`, verificación de firma/delegación y orden causal. Cada evidencia conserva el digest SHA-256 de la respuesta firmada. El intervalo se proyecta hasta el final de la medición con tiempo monotónico transcurrido y RTT; la hora de pared no se convierte en una referencia confiable. El consumidor aún debe aplicar `Policy.Evaluate` con una allowlist y un quorum explícitos.

El proveedor intenta UDP primero y hace fallback a TCP cuando no recibe respuesta. Implementa backoff exponencial por testigo conforme a RFC 10049 §5: 1 segundo inicial, factor 1,5 y máximo 24 horas; no borra la espera ante una respuesta inválida y la reinicia solo después de una respuesta correctamente firmada. Si un testigo está en espera, puede omitirse únicamente cuando quedan al menos tres testigos disponibles. **La espera es volátil y vive en la instancia del provider**: el composition root debe conservar una instancia durante la vida del cliente. Aún falta persistir ese estado para escenarios donde se reconstruya el provider tras reiniciar.

RFC 10049 es Experimental y no está en el track de estándares de Internet. PR #63 quedó integrado en `main` como `20055e3d63d58def54859404218afa217bd1096a`; CI #473 aprobó 6/6 sobre el head `51509e18c190431b825ee69318e802532dc05b7e`.

### Persistencia SQLite v3 del último tiempo aceptado (PR #66)

El trust store migra v2→v3 y agrega `trusted_time_state` por repositorio. `CommitLastAcceptedTrustedTime` almacena el intervalo UTC de precisión nanosegundo y las observaciones canónicas, con SHA-256 de su JSON; utiliza una revisión compare-and-swap, rechaza writers obsoletos y no permite retroceso del límite superior. Triggers SQLite exigen que la primera revisión sea 1, impiden borrado, saltos de revisión y retrocesos. `LoadLastAcceptedTrustedTime` valida digest, JSON estricto (UTF-8, claves duplicadas, escapes sustitutos), campos conocidos, canonicalización e intersección exacta; rechaza IDs de repositorio desconocidos. `LoadOfflineSnapshot` incorpora ese estado en la misma transacción de lectura que root-chain y generación.

La migración no transforma `created_at`, `committed_at` ni `activated_at` de v2 en evidencia: el high-water queda vacío hasta que una muestra nueva sea autenticada por el provider y aceptada por `Policy`. El valor recuperado es solo un piso histórico anti-rollback, no una nueva observación, y no demuestra por sí mismo frescura tras reinicio. CI #488 aprobó 6/6 en el head `141fc12038fafc685cae63d9a517283bdf03e9f0`; merge commit `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`.

### FreshBatch y finalización exacta de proveedor (PR #68/#70)

`TimedEvidenceBatch` conserva evidencia canónica junto con un marcador monotónico suspend-aware privado, no serializable. El proveedor debe proyectar los intervalos hasta ese punto. `RoughtimeProvider.ObserveTimedBatch` lo establece después de verificar toda la cadena causal, medir los RTT y proyectar las respuestas hasta el cierre de la tanda. `ObserveBatch()` sigue disponible como wrapper compatible para consumidores directos que no requieren un token temporal fresco.

`ObserveFreshBatch(ctx, provider)` exige que el proveedor implemente `TimedTrustedTimeBatchProvider`; una fuente sin marcador explícito se rechaza mediante `ErrUntimedTrustedTimeBatchSource`. No se adivina el instante de finalización al volver de una llamada antigua, porque eso podría volver a sumar una latencia ya incorporada o dejar parte de ella sin contabilizar.

`FreshBatch.Evaluate` consume el lote una sola vez y avanza solo el extremo superior por el tiempo monotónico suspend-aware transcurrido **después** de `TimedEvidenceBatch.completedAtNanos`. La latencia de consulta, el RTT y la proyección interna de Roughtime ya pertenecen al intervalo devuelto por el proveedor y no se suman nuevamente. El extremo inferior permanece como límite inferior conservador. Si el marcador está fuera de la llamada, el reloj retrocede/falla o la incertidumbre final excede `MaximumUncertainty`, la evaluación falla cerrada.

El reloj suspend-aware continúa siendo Linux `CLOCK_BOOTTIME`, macOS `mach_continuous_time` y Windows `_INTERRUPT_TIME` del runtime Go 1.27.4. Estos contadores sirven para medir envejecimiento durante el mismo arranque; no son UTC, no autentican testigos ni sustituyen evidencia fresca tras reinicio. La adquisición del batch puede usar red; el replay TUF local no.

**Separación todavía pendiente:** la incertidumbre protocolar, la edad máxima admisible de una observación y la deriva de frecuencia del reloj son dimensiones distintas. PR #70 evita doble contabilización, pero aún no introduce un límite de deriva `phi` ni un `MaximumAge` separado. No inventar un ppm predeterminado: primero documentar la fuente/límite de frecuencia por plataforma y la base para provisionarlo o medirlo.
### `OfflineCatalogVerifier` integrado (PR #68)

`NewOfflineCatalogVerifier` recibe el `TrustAnchor` independiente, `sqlitetuf.Store`, ID de repositorio, `trustedtime.Policy` y límite explícito de delegaciones. `VerifyDescriptor(ctx, descriptor, freshBatch)` no contiene ni invoca un proveedor: consume un `FreshBatch` adquirido por una capa exterior. Dentro del verificador se adquiere el mismo lock exclusivo del updater online, se lee `LoadOfflineSnapshot`, se contrasta `LastAcceptedTrustedTime` como piso anti-retroceso, se aplica la política, se confirma el nuevo high-water con CAS y se recarga el snapshot para detectar cambios concurrentes.

Después reproduce root-chain, timestamp, snapshot, targets y las delegaciones necesarias con `trustedmetadata`, partiendo del bootstrap independiente. Las relaciones `Parents` persistidas no se usan como autoridad. El descriptor solicitado debe coincidir con el `custom` Artifact v1 firmado y con ruta, longitud y SHA-256 del target TUF. El resultado `OfflineVerifiedTarget` incluye la metadata autenticada, repositorio, generación, root, revisión de tiempo y referencia UTC conservadora.

El método del verificador no realiza HTTP, DNS ni sockets y no activa `UnsafeLocalMode`. El proveedor utilizado antes de llamarlo puede tener su propio transporte (por ejemplo Roughtime). Si no existe un lote temporal fresco válido, falla con `TrustedTimeUnavailable`; el high-water persistido y la hora UTC local nunca sustituyen la evidencia fresca. El resultado autentica metadata y descriptor, no el archivo instalado ni sus bytes: `artifact.Resolver` debe verificar localmente el archivo, la raíz confinada, plataforma, tamaño y hash antes de cualquier uso. No descarga, instala ni ejecuta herramientas.

Este hito es una primitiva integrada, no la habilitación productiva de M1.4: faltan testigos Roughtime reales provisionados y rotados por un canal autenticado, vectores oficiales/interoperabilidad, backoff durable, NTS, composición online con el updater mediante una API soportada y bootstrap/custodia/threshold de la root de producción.

## Diagnóstico nativo del sistema operativo (ADR-0021)

El diagnóstico del reloj del SO será una capa separada de Evidence: no convertirá time.Now() en un intervalo de incertidumbre cero ni elevará el estado de un servicio a authenticated/attested. Distinguirá estado del servicio y estado de sincronización, y permitirá unknown cuando la plataforma no exponga datos suficientes sin privilegios. Los adaptadores no modificarán el reloj ni la configuración y no habilitarán TUF. La política por plataforma y sus límites están en [ADR-0021](../decisions/ADR-0021-os-time-diagnostics.md).

## Contrato SystemTimeDiagnostics (ADR-0021)

El tipo `SystemTimeDiagnostics` está implementado como DTO puro y separado de `Evidence`. Contiene `WallClockObservedAt`, `ServiceState`, `SynchronizationState`, `Mechanism` y un `LastSyncAt` opcional. No contiene una fuente de autenticación, un intervalo de incertidumbre ni un nivel de assurance.

`Validate()` comprueba estados y mecanismo conocidos; `Canonical()` normaliza timestamps a UTC y elimina datos monotónicos locales. No compara `LastSyncAt` con `WallClockObservedAt`, porque una discrepancia puede ser precisamente el diagnóstico que se necesita preservar. Los estados de servicio y sincronización son independientes: no se deduce uno del otro.

El DTO no consulta el sistema operativo, no modifica el reloj y no puede actualizar `LastAcceptedTrustedTime`, validar expiración TUF ni habilitar el catálogo offline. El adaptador Linux del kernel está implementado como primera integración read-only: usa `unix.Adjtimex` con `Modes=0`, conserva `ServiceState=unknown`, no inventa `LastSyncAt` y reporta únicamente el estado de disciplina que publica el kernel. Un error o estado no reconocido produce `unknown` y `ErrSystemTimeDiagnosticsUnavailable`, sin filtrar el error nativo. En Windows el adaptador consulta exclusivamente el estado de W32Time mediante Service Control Manager con `SC_MANAGER_CONNECT` y `SERVICE_QUERY_STATUS`, sin elevar privilegios ni enviar controles. `SERVICE_RUNNING` se informa como active; stopped, paused o servicio ausente como inactive; estados transitorios o errores de acceso como unknown. `SynchronizationState` sigue en unknown porque `QueryServiceStatusEx` no acredita una sincronización efectiva ni una fuente temporal. No se consultan configuración, peers, registro ni event logs. En macOS el proveedor por ahora devuelve `unknown` sin ejecutar comandos ni leer estado privado. El adaptador Linux no autentica el servidor ni eleva assurance fuera de `system`.

## Adaptador Windows W32Time (ADR-0021)

El adaptador Windows está implementado en modo read-only. Usa SCM local con `SC_MANAGER_CONNECT`, abre `W32Time` con `SERVICE_QUERY_STATUS` y consulta `SERVICE_STATUS_PROCESS` mediante `QueryServiceStatusEx`. Solo informa `ServiceState`: running=active, stopped/paused/no existe=inactive, transiciones o acceso denegado=unknown. `SynchronizationState` y `LastSyncAt` permanecen desconocidos/vacíos. Los errores SCM se convierten en `ErrSystemTimeDiagnosticsUnavailable` sin exponer detalles. No se eleva, no muestra UAC y no ejecuta `w32tm`, controles, configuración o lecturas de peers/registro.

## Política de aceptación de evidencia

`Policy` y `AcceptedTime` son una capa pura de decisión, separada de los proveedores y del almacenamiento:

- La allowlist fija ID, operador administrativo, mecanismo, assurance, trust anchor y claves permitidas por fuente.
- Cada deployment debe configurar explícitamente `MinimumAssurance`, `MinimumIndependentOperators` y `MaximumUncertainty`; la garantía mínima debe ser `authenticated` o `attested`. Una señal `system` nunca puede autorizar expiración TUF. No hay quorum ni tolerancia predeterminados.
- Una misma fuente no cuenta dos veces, el mismo digest de atestación no puede presentarse como dos fuentes y varios endpoints bajo un mismo operador no incrementan la diversidad.
- Las observaciones autorizadas deben tener intervalos compatibles. La política calcula su intersección; si discrepan o la intersección tiene anchura cero, rechaza el conjunto en vez de elegir silenciosamente una fuente o fingir precisión puntual.
- La incertidumbre de cada observación se contrasta con el máximo configurado.
- `AcceptedTime.ReferenceTime()` devuelve el extremo superior de la intersección. Para TUF se usa ese límite conservador y la expiración debe rechazar `expires <= ReferenceTime`.
- Al comparar con el último estado aceptado no se permite que el extremo superior retroceda; no se agrega un margen arbitrario. `AcceptedTime.Canonical/Validate` vuelve a comprobar estas invariantes al reconstruir el estado, incluida la intersección y los digests duplicados.

**Límites que siguen vigentes:** `Policy.Evaluate` no verifica firmas de NTS/Roughtime, nonces, frescura protocolar ni independencia real de operadores; solo evalúa evidencia que los proveedores ya autenticaron y que el llamador obtuvo como observaciones nuevas. No debe usarse para revalidar evidencia histórica deserializada como si acabara de llegar. El high-water SQLite v3 conserva procedencia y evita retrocesos mientras la base vigente permanezca intacta, pero no demuestra frescura tras reiniciar ni resiste la restauración de una imagen antigua completa del disco. PR #70 separa correctamente la latencia proyectada por el provider del tiempo posterior al batch, pero aún falta un modelo explícito y documentado de deriva del reloj y edad máxima, sin asumir valores por defecto.

## Lo que todavía no está implementado

- Completar pruebas y límites operativos de los adaptadores nativos de solo lectura ya presentes: Linux consulta el estado de disciplina que expone el kernel; Windows consulta el estado del servicio W32Time; macOS permanece `unknown` hasta contar con una señal verificable. Ninguno eleva assurance por inferencia ni modifica el reloj.
- Vectores oficiales e interoperabilidad independiente de Roughtime; pruebas de NTS en laboratorio, rotación/revocación de claves y gestión autenticada del conjunto de testigos.
- Provisión autenticada de testigos/operadores Roughtime y NTS, vectores oficiales e interoperabilidad independiente, rotación/revocación y actualización autenticada de claves; el proveedor actual sigue siendo experimental.
- Persistencia durable del backoff por testigo Roughtime; actualmente el contador y `retryAt` viven en memoria de cada instancia.
- Límite de deriva de frecuencia documentado/configurable (`phi`) y `MaximumAge` independiente de `MaximumUncertainty`; obtener sus valores mediante garantías/documentación de plataforma o provisionamiento verificable, no con una cifra arbitraria.
- Composition root online que seleccione fuentes provisionadas, obtenga `FreshBatch`, aplique la política y transporte una única `ReferenceTime` al updater TUF mediante una API soportada. No usar `UnsafeSetRefTime`.

PR #68 integra `OfflineCatalogVerifier` y `OfflineVerifiedTarget`; PR #70 corrige el contrato temporal: Roughtime devuelve `TimedEvidenceBatch` proyectado hasta un marcador monotónico exacto y `FreshBatch` suma únicamente el tiempo posterior. CI #532 aprobó 6/6 sobre head `bb0c1108982f0389db0ae6984cc7b73745db70ad`; merge `dd9780ac7f71cf967704865e03af77f012027ced`. El backoff sigue volátil, y la integración productiva con el updater online, la provisión de testigos y el modelo de deriva/antigüedad continúan pendientes.
