# Contrato de evidencia de tiempo confiable

Estado: contratos puros de evidencia y política implementados; proveedor Roughtime experimental en PR #63 (draft); persistencia SQLite v3, provisión autenticada e integración TUF pendientes.
Relacionado: [ADR-0020](../decisions/ADR-0020-trusted-time-and-clock-recovery.md).

## Alcance de esta primera entrega

El paquete internal/platform/trustedtime establece un límite pequeño y sin efectos secundarios:

- Interval representa un intervalo UTC [Earliest, Latest], no una hora puntual con precisión ficticia.
- Source identifica de forma estable el proveedor, su operador administrativo, el mecanismo y la clase de garantía declarada.
- Evidence agrupa el intervalo y su procedencia.
- TrustedTimeProvider define Observe(context.Context) para muestras individuales; TrustedTimeBatchProvider define ObserveBatch(context.Context) para mediciones de varios testigos, como Roughtime.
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
5. persistir la evidencia aceptada con su procedencia mediante una migración atómica;
6. para TUF, considerar vencida la metadata cuando expires <= Interval.Latest; nunca usar la incertidumbre para extender su vigencia.

Los errores del proveedor no deben filtrar respuestas crudas, secretos, tokens ni material criptográfico. Toda operación de red futura deberá respetar el context, timeout y límites de tamaño. Ningún proveedor cambiará el reloj del sistema automáticamente.

## Proveedor Roughtime experimental (PR #63)

El draft PR #63 añade `RoughtimeProvider`, que implementa `TrustedTimeBatchProvider` con RFC 10049 versión 1 en modo estricto. El constructor exige entre tres y ocho testigos configurados localmente, claves Ed25519 de 32 bytes, `KeyID` igual a SHA-256 de la clave, `Source.ID`/`OperatorID`/`TrustAnchorID` únicos y endpoints UDP/TCP normalizados. No hay lista pública predeterminada ni clave aprendida de DNS o de la respuesta.

Cada medición usa dos pasadas en el mismo orden aleatorio, nonces nuevos encadenados con `protocol.Chain`, verificación de firma/delegación y orden causal. Cada evidencia conserva el digest SHA-256 de la respuesta firmada. El intervalo se proyecta hasta el final de la medición con tiempo monotónico transcurrido y RTT; la hora de pared no se convierte en una referencia confiable. El consumidor aún debe aplicar `Policy.Evaluate` con una allowlist y un quorum explícitos.

El proveedor intenta UDP primero y hace fallback a TCP cuando no recibe respuesta. Implementa backoff exponencial por testigo conforme a RFC 10049 §5: 1 segundo inicial, factor 1,5 y máximo 24 horas; no borra la espera ante una respuesta inválida y la reinicia solo después de una respuesta correctamente firmada. Si un testigo está en espera, puede omitirse únicamente cuando quedan al menos tres testigos disponibles. **La espera es volátil y vive en la instancia del provider**: el composition root debe conservar una instancia durante la vida del cliente. Aún falta persistir ese estado para escenarios donde se reconstruya el provider tras reiniciar.

RFC 10049 es Experimental y no está en el track de estándares de Internet. Este adaptador sigue siendo opt-in y no constituye por sí solo una fuente de tiempo de producción. Antes de habilitarlo se necesitan claves provisionadas por un canal autenticado, servidores operados por administradores realmente independientes, vectores/interoperabilidad oficiales, revisión de la dependencia, persistencia del high-water temporal y del estado de reintentos, y un punto de composición que entregue `AcceptedTime` al flujo online de TUF. Véase [RFC 10049](https://www.rfc-editor.org/rfc/rfc10049.html).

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

**Límites que siguen vigentes:** `Policy.Evaluate` no verifica firmas de NTS/Roughtime, nonces, frescura protocolar ni independencia real de operadores; solo evalúa evidencia que los proveedores ya autenticaron y que el llamador obtuvo como observaciones nuevas. No debe usarse para revalidar evidencia histórica deserializada como si acabara de llegar. Tampoco calcula tiempo transcurrido offline, no identifica reinicios ni proporciona un contador monotónico. Por eso esta política todavía no habilita el catálogo TUF ni sustituye la persistencia v3/ADR-0020.

## Lo que todavía no está implementado

- Adaptadores nativos de solo lectura para Windows, macOS y Linux y el contrato SystemTimeDiagnostics de ADR-0021; la sincronización puede permanecer unknown si la plataforma no la expone con seguridad.
- Pruebas de NTS y Roughtime en laboratorio, incluidas claves/raíces, nonce, replay, incertidumbre, fuentes contradictorias y rotación.
- Integración/orquestación de `Policy.Evaluate` con proveedores reales y política de selección de fuentes provisionadas.
- Persistencia SQLite v3 de `LastAcceptedTrustedTime` y migración v2 → v3 sin convertir fechas locales antiguas en evidencia.
- Recuperación temporal online y conexión al flujo de actualización.
- Referencia temporal compatible con go-tuf. El Updater oficial actual no recibe este contrato; esta entrega no altera su reloj de referencia ni introduce UnsafeSetRefTime.

Por tanto, la creación del paquete no habilita el catálogo offline, no devuelve VerifiedTarget y no cambia el estado de aceptación de M1.4.
