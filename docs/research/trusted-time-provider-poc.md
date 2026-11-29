# Investigación de proveedores y confianza temporal

**Revisión:** 2026-11-29.  
**Estado:** la policy, el proveedor Roughtime experimental, el high-water SQLite v3, el verificador offline y el contrato de finalización temporal exacta están integrados en `main`. No está habilitada la sincronización temporal productiva ni existe una provisión de testigos/operadores de producción.

Esta nota actualiza y reemplaza el estado histórico que figuraba en la rama draft del PR #31. La implementación original fue trasladada y ampliada por PR #53, #63, #66, #68 y #70; no hay que recuperar el código viejo de #31.

## Resumen ejecutivo

SOPTRAZ mantiene dos funciones diferentes:

1. **Roughtime RFC 10049 v1** es un candidato de bootstrap aproximado cuando el reloj local puede estar mal. El servidor debe autenticarse con una clave anclada previamente; el nonce y la cadena de respuestas limitan replay y permiten detectar inconsistencias. La firma prueba qué afirmó el servidor, no que su hora sea correcta.
2. **NTS (RFC 8915)** autentica NTP mediante NTS-KE sobre TLS y AEAD para los mensajes NTP posteriores. Es útil como fuente autenticada una vez que el cliente puede validar TLS normalmente, pero no resuelve por sí solo el primer contacto cuando el reloj está tan adelantado o atrasado que rompe la validación de certificados.

Roughtime ya cuenta con un adaptador de laboratorio en el código principal. NTS sigue siendo investigación; no se incorporó una dependencia ni un adaptador. No existen servidores, raíces ni credenciales de tiempo de producción provisionados por defecto.

## Estado real implementado

### Política pura y fuentes admitidas

`internal/platform/trustedtime` define intervalos UTC `[Earliest, Latest]`, fuentes con identidad administrativa y evidencia con procedencia. La policy usa `SourcePolicy`, `Policy.Evaluate` y `AcceptedTime`:

- compara la fuente observada con la allowlist local, incluidos ID, operador, mecanismo, assurance y trust anchor;
- no considera la hora del sistema (`system`) como evidencia criptográfica;
- exige operadores independientes según la política configurada; distintos nombres DNS o claves no prueban independencia organizativa;
- rechaza evidencia duplicada, incompatibilidad de intervalos, incertidumbre excesiva y retrocesos respecto del último tiempo aceptado;
- calcula una aceptación conservadora sin convertir una incertidumbre en margen para extender expiración.

La policy es pura: no realiza red, no persiste estado y no cambia el reloj del sistema.

### Proveedor Roughtime experimental (PR #63 y seguimiento)

El adaptador usa Roughtime RFC 10049 v1 estricto y la biblioteca `github.com/tannerryan/roughtime`. La configuración local exige un conjunto limitado de testigos y valida identidades/anclas distintas; no hay endpoints ni claves de producción predeterminados.

La implementación actual:

- hace dos pasadas secuenciales en el mismo orden aleatorio, con nonces nuevos encadenados a respuestas verificadas;
- valida versión, firma, delegación, nonce y orden causal antes de devolver cada evidencia;
- admite UDP y fallback a TCP, timeouts, cancelación y límites de incertidumbre; un lote inválido o incompleto no entrega evidencia parcial;
- proyecta los intervalos al final de la medición usando tiempo monotónico y RTT;
- aplica backoff exponencial por testigo (1 segundo inicial, factor 1,5, máximo 24 horas), conservado en memoria de la instancia; no es durable;
- entrega `TimedEvidenceBatch` con el marcador monotónico exacto de finalización.

Los servidores y claves que usan las pruebas son de laboratorio y se construyen con la misma biblioteca que valida las respuestas. Esto comprueba el contrato interno, pero aún no acredita interoperabilidad independiente ni una flota de operadores administrativamente independientes.

### High-water SQLite v3 y verificación offline

PR #66 incorporó persistencia versionada del `LastAcceptedTrustedTime`, con procedencia y actualización condicional para impedir que dos escritores acepten revisiones incompatibles. El almacén conserva estructura y continuidad; no verifica firmas ni convierte datos históricos en evidencia fresca.

PR #68 conectó el tiempo aceptado con `OfflineCatalogVerifier`. PR #70 introdujo `TimedTrustedTimeBatchProvider` y `FreshBatch` de un solo uso: el proveedor declara el instante monotónico hasta el que proyectó sus intervalos y el consumidor agrega solamente el tiempo transcurrido después de ese marcador. No se debe volver a sumar RTT ni duración de adquisición.

Para TUF, el extremo superior conservador del intervalo es el que se compara con expiración: `expires <= Interval.Latest` implica rechazo. El high-water histórico no reemplaza una tanda fresca, y el UTC local no se usa como fallback cuando no hay evidencia suficiente.

**Límite relevante:** restaurar una imagen antigua completa del disco puede retroceder también la base SQLite. Sin TPM/contador monotónico o witness externo no se afirma resistencia fuerte a rollback de todo el almacenamiento.

## Por qué Roughtime sigue siendo experimental

RFC 10049 fue publicado en octubre de 2026 como categoría **Experimental**, no como Internet Standards Track. El RFC busca sincronización aproximada incluso cuando el cliente carece de hora inicial y un formato para reportar inconsistencias entre servidores. También deja fuera de alcance la gobernanza completa del ecosistema: cómo distribuir y mantener listas de servidores confiables y cómo tratar informes de comportamiento malicioso.

Por eso SOPTRAZ no debe aprender una clave pública de la respuesta temporal que pretende autenticar. Las claves, los IDs de fuente, OperatorID, los trust anchors y su rotación/revocación deben llegar mediante un canal independiente y autenticado.

Una respuesta Roughtime firmada no demuestra que el operador sea honesto, que su reloj esté bien disciplinado ni que sea independiente de los demás testigos. Un conjunto de servidores administrados por una misma organización o alimentados por una misma fuente ascendente puede fallar de forma correlacionada. La cantidad de testigos no sustituye la revisión de independencia real.

Antes de considerar el proveedor para producción se necesitan, como mínimo:

- vectores oficiales del RFC 10049 e interoperabilidad con una implementación independiente;
- revisión de seguridad de la biblioteca, sus transitivas, su mantenimiento y avisos;
- operadores y raíces provisionados fuera de banda, con inventario, custodios, rotación, revocación y recuperación de compromiso;
- pruebas de colusión, mayoría comprometida, respuestas antiguas coherentes, DNS/infraestructura compartida y contradicción entre testigos;
- política de frescura y deriva medible, separada de incertidumbre protocolar y edad máxima de la muestra;
- backoff durable o una decisión explícita sobre su pérdida al reiniciar;
- composition root que coordine obtención, aceptación, persistencia y consumo temporal sin recurrir al reloj local como ancla.

## NTS: candidato posterior, no bootstrap

RFC 8915 es un estándar de Internet para proteger NTP con TLS y AEAD. NTS-KE negocia claves y cookies a través de TLS; luego los campos de extensión NTP autentican y protegen la sincronización.

La validación de certificados de NTS-KE debe conservar las reglas X.509 normales. Si la hora local está muy equivocada, un certificado legítimo puede aparecer como todavía no válido o vencido. No se debe resolver esto con `InsecureSkipVerify`, tolerancias generales para certificados ni una excepción temporal en TUF. El bootstrap experimental de Roughtime podría proporcionar un intervalo que permita una validación TLS ordinaria; NTS podría aportar después muestras autenticadas.

No hay una implementación NTS aprobada en SOPTRAZ. Cualquier futura evaluación debe fijar revisión y licencia, revisar NTS-KE, cookies, AEAD, IDs únicos, autenticación de respuesta, transitivas, mantenimiento y compatibilidad de servidores de laboratorio. Un servidor NTS autenticado sigue siendo un operador que puede estar comprometido o mal configurado.

## Secuencia de recuperación prevista

1. Consultar el diagnóstico read-only del sistema operativo. Su clase sigue siendo `system`; el estado del servicio horario no se convierte en atestación criptográfica.
2. Si el reloj no es usable y hay conectividad, consultar solo testigos Roughtime cuya clave y operador estén provisionados localmente.
3. Verificar cada respuesta y formar el lote completo con nonce fresco, firma, delegación, orden causal e incertidumbre acotada.
4. Aplicar allowlist, diversidad administrativa real, intersección compatible, frescura y límites de deriva. Si no hay evidencia suficiente, rechazar el lote completo y preservar el último tiempo aceptado.
5. Persistir el resultado aceptado con procedencia mediante el high-water transaccional. Un fallo de commit no debe reemplazar el último valor durable.
6. Construir `FreshBatch` solo desde un proveedor que declare el instante monotónico exacto de finalización.
7. Pasar esa evidencia al verificador TUF; jamás prolongar `expires`, desactivar TLS o usar UTC local/high-water histórico como sustituto de una muestra fresca.
8. Si se requiere recuperación online, iniciar un flujo nuevo y explícito; no mezclar estados parciales offline y online.

## Puertas pendientes de M1.4

| Puerta | Estado |
|---|---|
| Policy pura, allowlist, operadores, incertidumbre e intervalo común | Integrada (PR #53) |
| Proveedor Roughtime experimental v1, UDP/TCP y backoff volátil | Integrado (PR #63) |
| High-water temporal SQLite v3 | Integrado (PR #66) |
| Verificador offline con tiempo fresco de un solo uso | Integrado (PR #68) |
| Marcador temporal exacto y no doble conteo | Integrado (PR #70) |
| Provisionar testigos/operadores y trust anchors reales fuera de banda | Pendiente |
| Vectores oficiales e interoperabilidad independiente Roughtime | Pendiente |
| Rotación/revocación autenticada y recuperación de compromiso | Pendiente |
| Modelo de deriva configurable y política de frescura productiva | Pendiente |
| Backoff durable y composition root temporal del updater online | Pendiente |
| NTS y pruebas de interoperabilidad | Pendiente |
| Resistencia a rollback de imagen completa mediante ancla externa | Pendiente; no se promete sin TPM/contador/witness externo |

## Referencias normativas

- [RFC 10049 — Roughtime: A Protocol for Rough Time Synchronization](https://www.rfc-editor.org/rfc/rfc10049.html) — Experimental, octubre de 2026.
- [RFC 8915 — Network Time Security for the Network Time Protocol](https://www.rfc-editor.org/rfc/rfc8915.html) — Standards Track.
- [ADR-0020: fuente de tiempo confiable y recuperación de reloj](../decisions/ADR-0020-trusted-time-and-clock-recovery.md).
- [Contrato de evidencia de tiempo confiable](../architecture/trusted-time-provider.md).
- [Persistencia del estado TUF](../architecture/tuf-state-persistence.md).

## Evidencia histórica de CI

Los siguientes runs validan los SHA concretos indicados, no un estado posterior del repositorio:

- [#473](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46196515680): proveedor Roughtime experimental, PR #63.
- [#488](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46198870628): migración SQLite v2→v3 y high-water, PR #66.
- [#526](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46201548214): verificador offline y FreshBatch, PR #68.
- [#532](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46203304206): referencia temporal exacta y no doble conteo, PR #70.
