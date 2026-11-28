# Trabajo activo y guía de continuidad

**Actualizado:** 2026-11-28  
**Estado global:** SOPTRAZ sigue en desarrollo. M1.4 no está aceptado y todavía no existe un catálogo offline de producción.

> **Empezá por este archivo.** El README enlaza aquí para explicar qué se está construyendo, dónde continuar, qué ya está hecho y qué condiciones permiten cerrar cada etapa. Este documento es la única lista operativa de trabajo en curso; los ADR definen las decisiones, los issues conservan el seguimiento y los PR contienen los cambios revisables.

## 1. Cómo orientarse en cinco minutos

1. [README principal](../../README.md): producto, principios y estado resumido.
2. **Este documento:** prioridad actual, ramas activas y secuencia de trabajo.
3. [Contribuir](../../CONTRIBUTING.md): ramas, commits, PR y reglas de integración.
4. [Desarrollo local](../development/local-development.md): Go fijado, configuración en macOS/Windows/Linux y comandos reproducibles.
5. [Estrategia de pruebas](../quality/testing-strategy.md) y [revisión de fallos CI](../quality/ci-failure-review.md): matriz de calidad y causas raíz.

Para M1.4, las decisiones que no deben reinterpretarse en código están en [ADR-0015 TUF](../decisions/ADR-0015-tuf-artifact-catalog.md), [ADR-0017 SQLite](../decisions/ADR-0017-tuf-sqlite-trust-store.md), [ADR-0019 verificador offline](../decisions/ADR-0019-offline-tuf-catalog-verifier.md), [ADR-0020 tiempo confiable](../decisions/ADR-0020-trusted-time-and-clock-recovery.md), [ADR-0021 diagnóstico horario del SO](../decisions/ADR-0021-os-time-diagnostics.md), [persistencia TUF](../architecture/tuf-state-persistence.md) y [contrato de tiempo confiable](../architecture/trusted-time-provider.md).

## 2. Estado real al corte

### Rama estable

- **main:** HEAD `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33` (28-11-2026). PR #66 es la última integración técnica.
- PR #49 integró el snapshot SQLite consistente para lectura offline; por sí solo no autentica firmas ni habilita verificación offline.
- PR #50 quedó integrado en `main` y CI #429 aprobó 6/6. Incluye replay criptográfico compartido, resolución canónica de delegaciones, rechazo de metadata en la frontera exacta `expires <= referenceTime` y la primitiva interna `replayOfflineTargetMetadata` sin red.
- PR #51 integró esta guía de continuidad.
- PR #53 integró la política pura de aceptación de tiempo confiable: allowlist, assurance, quorum de operadores, incertidumbre, intersección y no-retroceso. PR #63 integró un proveedor batch Roughtime RFC 10049 v1 experimental. PR #66 añadió persistencia SQLite v3 del último intervalo aceptado, su procedencia y lectura dentro del snapshot offline; aún faltan provisión de testigos de producción, persistencia del backoff y composición.
- PR #54 integró diagnósticos TXT locales para errores importantes, panics y cierres inesperados; incluye `soptraz diagnostics-path`.
- PR #55 integró admisión reforzada de rutas del trust store SQLite: canonicalización, validación de ancestros, symlinks/reparse points, hard links y ACL por plataforma. No cambia esquema ni durabilidad; quedan revisiones operativas de ACL en Windows administrado.
- PR #56 integró la actualización documental de README y continuidad; CI #432 6/6.
- PR #57 integró locks interproceso por repositorio y recuperación segura de stages huérfanos. Merge commit `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`; CI #443 aprobó 6/6.
- PR #58 actualizó README, roadmap, ADR-0017 y arquitectura tras #57; merge commit `e638234f5c92e874fa3e91fc2a90f7c61119397c`.
- PR #59 conectó el logger local con el Artifact Resolver y el cliente TUF mediante interfaces optativas; merge commit `35913a65f6c71dde1eb12c3a88c945472a9fe1ec`, CI #455 aprobó 6/6 sobre el head `844ea5ca6e58722fc382c6eef0edba7f6882ef0b`.
- PR #63 integró el proveedor experimental Roughtime batch; merge commit `20055e3d63d58def54859404218afa217bd1096a`, CI #473 6/6 sobre head `51509e18c190431b825ee69318e802532dc05b7e`. Implementa RFC 10049 v1 estricto, claves fijadas, medición causal, UDP→TCP y backoff por testigo. PR #66 integró el high-water temporal SQLite v3; el backoff continúa volátil.
- **Límite funcional actual:** `main` dispone de replay offline interno, hooks de diagnóstico selectivos, proveedor Roughtime opcional y persistencia SQLite v3 del último tiempo aceptado. Todavía no hay `OfflineCatalogVerifier` de producción, binding completo de artifact v1 ni emisión offline de `VerifiedTarget`. El composition root aún no conecta automáticamente provider → policy → store → TUF ni inyecta el recorder en todos los flujos. El backoff Roughtime sigue en memoria; tampoco existe un ancla monotónica externa contra la restauración de una imagen completa antigua del disco. El catálogo no descarga, instala ni ejecuta herramientas.

### Líneas de trabajo abiertas

| Línea | Estado comprobado | Próxima acción |
|---|---|---|
| [PR #31 — recuperación y diagnósticos históricos](https://github.com/JavierGrecco/SOPTRAZ/pull/31) | Abierto, draft, `mergeable=false`; head `90028e81a6a392d8285f3218ce0854cb9370cfbf`; comparación actual: 185 commits adelante, 44 atrás y 51 archivos. CI #343 corresponde a ese head histórico, no a una conciliación con el main actual. | No fusionar en bloque. Los bloques #50, #53–#55, #57, #59 y #63–#66 ya fueron rescatados e integrados. Revisar únicamente lo restante, en unidades cortas y desde `main`. |
| **main** | Rama estable de integración; última integración técnica PR #66 (SQLite trusted-time v3). | Es la única base para nuevas tareas. |

Inventario observado al corte: ramas de código `main` y `fix/tuf-crash-stage-recovery` (PR #31); el resto son ramas temporales de documentación/continuidad. Las ramas de feature #63 y #66 ya desaparecieron tras la integración y no deben usarse como base de trabajo.

**Advertencia sobre PR #31:** no reintroducir desde esa rama el replay TUF (#50), la política pura de tiempo (#53), los diagnósticos básicos (#54), la admisión segura de rutas SQLite (#55), locks/stage recovery (#57), hooks de diagnósticos Artifact/TUF (#59), el proveedor Roughtime experimental (#63), los tests VFS SQLite (#65) ni el high-water temporal persistente (#66). Permanecen pendientes la provisión autenticada de testigos, persistencia del backoff, composición del tiempo confiable con TUF, pruebas físicas de ENOSPC/corte eléctrico y otras capacidades restantes. No hacer merge masivo ni cherry-pick indiscriminado de los 185 commits.

## 2.1. Evidencia CI reciente

| CI | SHA evaluado | Resultado | Lectura correcta |
|---|---|---|---|
| #387 | `385de982ecbef2b0c3f1f18850249db80c54b03c` | 6/6 aprobado | Loader offline y prueba de firma no autorizada pasaron en esta cabeza. |
| #388 | `cf73ca3ba3f1d4cb4490fc3645b4c92c764539f1` | Fallo de formato | Una línea en blanco extra en el nuevo test de rotación root; corregido en el head siguiente. |
| #389 | `7e7ebb7e8f0d8e2fb647025cff7e135d83a237a9` | 6/6 aprobado | Confirma formato, replay root v1→v2 y matriz multiplataforma. |
| #394 | `7fa4107c44f394fac110fbba8a7f06e8b4025097` | Fallo de formato | Dos líneas en blanco extra en tests de expiración; corregidas antes del siguiente head. |
| #396 | `7252bb2734e1445f6cf484eca294a72e60f33e88` | 6/6 aprobado | Valida igualdad conservadora en replay compartido y loader offline. |
| #398 | `86e9befe0f61482caa33c624cd9fd6411af77fb6` | Fallo de formato | Una línea en blanco extra en la prueba online; corregida antes de #400. |
| #400 | `a6238ad239044ac8a2f78bf6505be4756a6a2742` | 6/6 aprobado | Valida igualdad exacta en `TUFClient.ResolveDescriptor` antes de emitir `VerifiedTarget`. |
| #402 | `a5adda3b116e560857a2434c88733a2d5cd8420b` | 6/6 aprobado | Confirma el replay compartido en la cabeza sincronizada previa a su integración. |
| #417 | `019ae793039d91960f8789082afe5d567013a862` | 6/6 aprobado | Política pura ADR-0020; sin proveedores ni persistencia. |
| #422 | `8872cd0fd1e4fa60d3cf1ee24391d038f5bab9c2` | 6/6 aprobado | Diagnósticos TXT locales y recuperación de cierre inesperado (PR #54). |
| #427 | `de98d72bb6ee8c598d6cabedd6c7f0cedf941757` | 6/6 aprobado | Admisión segura de rutas/ACL del trust store SQLite (PR #55). |
| #429 | `546507ef9f52e24b4a91cd208a980dc36c0d1faf` | 6/6 aprobado | Head final de PR #50 antes de integrarse; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46190059969). |
| #432 | `a2896c158fe81bb0b9254c7e7c4733a7947d7e6e` | 6/6 aprobado | Documentación de continuidad de PR #56; integrado en main mediante squash. |
| #441 | `c2a99cf9db1fc47c87329d33baf291f206c80c2c` | 5/6 aprobado; Windows falló | Fixtures offline no cerraban el cliente persistente y dejaban el handle del lock abierto; corregido con `client.Close()` en `t.Cleanup`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46191685953). |
| #443 | `b307ce706e152092b27d06d9689d7067359b43d3` | 6/6 aprobado | Locks interproceso/stage recovery, Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46191912382). |
| #445 | `072753ac7c4bdc1421fbeadbeca3e438cc8d4425` | 6/6 aprobado | PR #58: sincronización documental tras PR #57; README, roadmap, ADR-0017 y arquitectura. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46192427770). |
| #451 | `f739bd26d1396f01b7e944035108a1ed3df6f079` | Falló formato y Race Detector | El test de hash esperaba el texto de SHA-256, pero el fixture cambiaba también el tamaño; se ajustó a bytes alterados de igual longitud y se corrigió el formato. |
| #454 | `8e8db15846837da81df60f1500d73fc5de47e092` | Falló formato | Una línea en blanco extra entre tests de captura root; corregida antes de #455. |
| #455 | `844ea5ca6e58722fc382c6eef0edba7f6882ef0b` | 6/6 aprobado | PR #59: diagnósticos de integridad de artefactos y confianza TUF; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46193288899). |
| #473 | `51509e18c190431b825ee69318e802532dc05b7e` | 6/6 aprobado | PR #63: proveedor Roughtime RFC 10049 v1 experimental; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46196515680). |
| #475 | `4ed3d1fdbedd56f8d049c2405009264bb1d22400` | 6/6 aprobado | PR #64: sincronización documental de Roughtime y ADR-0020. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197131949). |
| #478 | `19516b8127f17e957b4077acd46a81866672b908` | 6/6 aprobado | PR #65: inyección de fallos VFS del rollback journal y rollback de transacciones SQLite. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197896825). |
| #478 | `19516b8127f17e957b4077acd46a81866672b908` | 6/6 aprobado | PR #65: fallos VFS de escritura/sync del rollback journal y rollback atómico, además de `SQLITE_FULL`; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197896825). |
| #488 | `141fc12038fafc685cae63d9a517283bdf03e9f0` | 6/6 aprobado | PR #66: migración SQLite v2→v3, high-water temporal persistente, JSON estricto, tests de regresión y snapshot consistente; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. Integrado por squash como `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46198870628).

Los resultados históricos solo validan el SHA indicado. PR #66 se integró después de que CI #488 aprobara los seis jobs sobre su head exacto; el merge commit en `main` es `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`.

## 3. Objetivo inmediato: terminar M1.4 sin debilitar TUF

M1.4 entrega un catálogo de artefactos autenticado; no un instalador ni un supervisor de procesos. La implementación debe usar go-tuf v2.5.0 como autoridad criptográfica, mantener el modo estricto y no introducir un verificador de firmas propio.

**Hito integrado — PR #50:** `replayVerifiedGeneration` comparte el replay criptográfico de root, timestamp, snapshot, targets y roles delegados; `resolveTargetPath` usa el recorrido de go-tuf; `replayOfflineTargetMetadata` autentica las delegaciones desde `OfflineSnapshot`, sin red y sin confiar en `Parents`. Se aplica `expires <= referenceTime` de forma conservadora a metadata top-level y delegada, también antes de emitir `VerifiedTarget` online. El commit integrado es `7a095c827e6312fa369da7702e8ecea8282b0924`; CI #429 pasó 6/6 en el head del PR. Esta primitiva no es aún el `OfflineCatalogVerifier` de producción y no emite `VerifiedTarget` offline. La política pura ADR-0020 (#53) y la persistencia del high-water temporal v3 (#66) ya existen; faltan proveedores provisionados y frescos, backoff durable, orquestación de producción desde `Store.LoadOfflineSnapshot` y binding de artifact v1.

### Cola activa, en este orden

1. **Completar la orquestación y la integración del loader offline.** El helper `replayOfflineTargetMetadata` ya consume el `OfflineSnapshot`, reproduce el bootstrap/root-chain, verifica timestamp → snapshot → targets y autentica cada rol candidato con `UpdateDelegatedTargets` contra el padre alcanzado por `resolveTargetPath`. Falta integrar `Store.LoadOfflineSnapshot` en un verificador de extremo a extremo, fijar el suministro de `TrustedTimeEvidence` a través de ADR-0020 y completar la cobertura con fixtures firmados. No permitir que el llamador provea una hora arbitraria en una API de producción. El resolver reproduce estas reglas de recorrido:
   - coincidencia por paths y path_hash_prefixes, usando las primitivas de go-tuf;
   - orden firmado de roles y recorrido depth-first pre-order;
   - comportamiento de terminating y prioridades sin saltar un rol candidato;
   - detección de ciclos/roles repetidos y límites máximos de delegaciones;
   - rechazo cerrado si falta metadata de un rol candidato necesario;
   - coincidencia del resultado con Updater.GetTargetInfo sobre los mismos fixtures.
   
   **No confiar en VerifiedRoleMetadata.Parents como fuente de autoridad.** Es un dato persistido/hint; el resolver debe reconstruir el camino desde las declaraciones de delegación incluidas en los roles autenticados. Si no puede demostrar el camino completo para una ruta, no devuelve target.

2. **Completar pruebas de delegaciones offline adversariales.** Ya hay recorrido diferencial con glob/hash-prefix/succinct roles, prioridad, DFS, terminating, ciclos, varios padres en el helper y tests de firma no autorizada, rol ausente, bytes alterados, pin distinto y root rotation. La frontera de expiración exacta está probada en replay, offline y online (CI #402). Falta cerrar la matriz del loader offline con grafo incompleto/varios padres y corrupción real de relaciones persistidas/leída desde SQLite, además de fuzz/property tests del grafo. Mantener las pruebas deterministas y demostrar cero tráfico de red.

3. **Completar composición de tiempo confiable en producción.** La política pura `trustedtime.Policy` (PR #53), el proveedor experimental Roughtime batch (PR #63) y la persistencia SQLite v3 de `LastAcceptedTrustedTime` con procedencia (PR #66) ya están integrados. El store migró v2→v3 sin convertir `created_at`, `committed_at` ni `activated_at` locales en evidencia; rechaza revisiones obsoletas y retrocesos, valida digest/JSON canónico y transporta el high-water dentro de `LoadOfflineSnapshot`. No habilitar el provider en producción todavía: faltan testigos/operadores reales provisionados por canal autenticado e independientes, vectores oficiales e interoperabilidad externa, política autenticada de rotación/revocación/actualización de claves y persistencia durable del backoff por testigo. Falta además el composition root que conecte provider → `Policy.Evaluate` → `CommitLastAcceptedTrustedTime`, recupere el estado por `LoadOfflineSnapshot` y pase un único `AcceptedTime.ReferenceTime()` al flujo TUF mediante una API soportada. NTS sigue pendiente. Sin red y tras reinicio, no inferir paso del tiempo usando timestamps de pared ni afirmar frescura: cuando no se pueda demostrar vigencia, devolver `TrustedTimeUnavailable`. No usar tolerancias arbitrarias, `UnsafeSetRefTime` ni `UnsafeLocalMode`; la expiración se evalúa conservadoramente con el extremo superior del intervalo.

4. **Construir OfflineCatalogVerifier completo.** Cero HTTP/DNS/sockets. Revalidar root → timestamp → snapshot → targets → delegaciones necesarias; resolver el target por su path auténtico; comprobar descriptor artifact v1 y la igualdad exacta de ruta, tamaño, SHA-256, versión, SO, arquitectura, licencia y procedencia. Solo entonces puede producir un VerifiedTarget. No descarga, instala ni ejecuta.

5. **Definir el fallback sin mezclar sesiones.** Si offline falla y hay red, descartar el updater, los roles y cualquier resultado parcial, crear un updater online nuevo y repetir todo el flujo desde el principio. Nunca continuar online sobre metadata/targets parciales obtenidos por la sesión offline. Cualquier modo histórico de metadata vencida, si se crea, será solo auditoría y jamás devolverá VerifiedTarget.

6. **Cerrar resiliencia física restante y composición de diagnósticos.** PR #57 ya añadió locks interproceso y recuperación de stages tras terminación de proceso; PR #59 ya conecta el logger a incidentes seleccionados del Resolver y TUFClient. PR #65 añadió VFS de prueba para inyectar fallos de escritura/sync del rollback journal y demostró rollback atómico, incluida la cobertura SQLITE_FULL; CI #488 valida esa unidad. No reimplementar esas capacidades. Falta decidir e implementar el composition root para inyectar el logger en todos los flujos de producción y realizar pruebas físicas de ENOSPC real, apagado/corte eléctrico y recuperación sobre sistemas de archivos representativos. PR #31 no debe fusionarse en bloque. Restaurar una copia completa antigua del mismo disco puede retroceder el high-water local; sin TPM/contador monotónico o witness externo no se promete anti-rollback fuerte.

7. **Bootstrap y gobernanza de la root de producción.** Definir canal independiente de enrolamiento, pin, threshold, custodios, rotación, revocación y respuesta a compromiso. No generar ni guardar claves privadas de producción en el repositorio. Un root bootstrap de laboratorio no equivale a una política de distribución productiva.

8. **Auditoría final de dependencias y aceptación.** Revisar SBOM, avisos, licencia Apache-2.0 y dependencias transitivas de go-tuf/Sigstore; ejecutar la matriz completa Windows, macOS y Ubuntu, Race Detector, fuzzing y branch hygiene; completar la revisión manual. Solo entonces proponer cerrar M1.4 y habilitar el consumo desde M1.5. El catálogo nunca ejecutará por sí mismo un binario.

## 4. Criterio objetivo para retirar una tarea de la cola

La cola anterior contiene únicamente trabajo pendiente. Una tarea se retira de la cola activa solo cuando:

1. el comportamiento queda implementado y documentado en la misma unidad de cambio;
2. hay pruebas positivas, negativas, límites y regresiones relevantes;
3. el paquete afectado y la suite completa pasan localmente cuando el entorno lo permite;
4. CI pasa en el SHA exacto final del PR: Windows, macOS, Ubuntu, Race Detector, fuzzing e higiene de ramas;
5. la revisión de seguridad no deja un bypass ni una limitación sin declarar;
6. el PR se integra a main.

Al retirarla, agregar un registro de una línea en “Hitos integrados” con fecha, PR, commit y enlace al CI. No dejar tareas terminadas mezcladas con las pendientes ni borrar la evidencia histórica. Si una prueba falla, se conserva en la cola con causa raíz y evidencia; no se marca completada por haber aplicado un cambio.

## 5. Hitos integrados que ya no deben repetirse

- **Cliente online oficial y resolución delegada:** PR #8. TUFClient usa go-tuf v2.5.0, descriptor artifact v1, fetcher acotado y serialización dentro del proceso; no descarga ni ejecuta binarios.
- **Root trust store:** PRs #22 y #23. Root bootstrap/origen, cadena consecutiva verificada y persistencia; las rotaciones aceptadas sobreviven al reinicio.
- **Generaciones y high-water:** PR #25. SQLite v2, metadata inmutable por rol, manifiesto, relaciones, versiones y generación activa.
- **Captura y commit de metadata:** PR #27. Bytes de caché comparados con el updater oficial, replay con trustedmetadata y activación transaccional.
- **Staging online aislado:** PR #29. Cada refresh usa workspace privado, revalida online y descarta stages ante errores ordinarios; esto no cubre por sí solo muerte abrupta ni modo offline.
- **Lectura offline consistente:** PR #49, commit bddb1a271dcf8e8947f8b501c9d89bc581d224ab. LoadOfflineSnapshot agrupa root chain, high-water, generación y blobs en una lectura SQLite consistente; es lectura, no autenticación ni autorización offline.
- **Continuidad de desarrolladores y cola única:** PR #51, merge commit `e4a4fe9addfc327b5b9c26702a5891193a9ec239`. README enlaza a esta guía, y el roadmap M1.4 ya no duplica pendientes.
- **Política de aceptación de tiempo confiable:** PR #53, head `019ae793039d91960f8789082afe5d567013a862`, CI #417 6/6. Implementa validación de evidencia y política in-memory; no verifica protocolos ni persiste el último tiempo.
- **Diagnósticos locales y recuperación de cierre inesperado:** PR #54, head validado `8872cd0fd1e4fa60d3cf1ee24391d038f5bab9c2`, CI #422 6/6. La CLI conserva informes TXT locales y permite localizar su carpeta.
- **Admisión segura de ruta SQLite:** PR #55, head validado `de98d72bb6ee8c598d6cabedd6c7f0cedf941757`, CI #427 6/6. Valida ancestros, enlaces y ACL antes de abrir el trust store; no cambia el esquema/durabilidad.
- **Replay criptográfico compartido y primitiva de replay offline:** PR #50, integrado en `main` como `7a095c827e6312fa369da7702e8ecea8282b0924`, CI #429 6/6. Replay online/offline interno, resolver de delegaciones basado en go-tuf y frontera estricta de expiración; aún no es un verificador offline de producción.
- **Continuidad documental y cola operativa:** PR #56, merge commit `17655dea77d2d2a0cb625aea6a313fdcf0e7dbcc`, CI #432 6/6. README y guía de trabajo activo centralizan el estado del proyecto y las condiciones para retirar tareas.
- **Exclusión interproceso y recuperación de stages:** PR #57, merge commit `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`, CI #443 6/6 sobre head `b307ce706e152092b27d06d9689d7067359b43d3`. Locks nativos Linux/macOS/Windows por repositorio y trust store, liberación automática al morir el proceso, cleanup selectivo bajo lock y cobertura de `Close()`/reacquisition. No cubre fallos físicos ni lock distribuido.
- **Actualización documental posterior a locks TUF:** PR #58, merge commit `e638234f5c92e874fa3e91fc2a90f7c61119397c`. Sincronizó README, roadmap, ADR-0017 y arquitectura de persistencia.
- **Instrumentación local de integridad y confianza:** PR #59, merge commit `35913a65f6c71dde1eb12c3a88c945472a9fe1ec`, CI #455 6/6 sobre head `844ea5ca6e58722fc382c6eef0edba7f6882ef0b`. Registra eventos redactados del Artifact Resolver y TUFClient mediante interfaces opcionales; no altera decisiones de seguridad y no constituye telemetría global.
- **Proveedor Roughtime de evidencias temporales:** PR #63, merge commit `20055e3d63d58def54859404218afa217bd1096a`, CI #473 6/6 sobre head `51509e18c190431b825ee69318e802532dc05b7e`. Adaptador opcional RFC 10049 v1 estricto con testigos Ed25519 fijados, dos pasadas causales, verificación de firma/delegación, digest, fallback UDP→TCP y backoff exponencial. No incluye servidores ni claves de producción; el backoff es volátil por instancia y no se conecta aún al flujo TUF.
- **Sincronización documental del proveedor temporal:** PR #64, merge commit `59c614bc255f8aa8c2bd653660627662c6f519ef`, CI #475 6/6. Sincronizó README, ADR-0020, arquitectura de tiempo y roadmap tras integrar Roughtime.
- **Pruebas de fallos del trust store SQLite:** PR #65, merge commit `313e1bff5f8e8144070149f175247d468a9fe53c`, CI #478 6/6. VFS de prueba inyecta fallos de escritura/sync del journal y demuestra rollback atómico; `Open()` de producción sigue usando VFS del SO, journal DELETE y `synchronous=FULL`. No sustituye ENOSPC físico ni corte eléctrico.
- **High-water temporal persistente SQLite v3:** PR #66, merge commit `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`, CI #488 6/6. Migra v2→v3 sin convertir timestamps locales antiguos, persiste `LastAcceptedTrustedTime` con procedencia/digest y revisión compare-and-swap, impide retroceso y lo incorpora al `OfflineSnapshot`. No conecta todavía provider/policy/store con TUF ni aporta un ancla anti-rollback externa.
- **Fallos de escritura/sync del trust store SQLite:** PR #65, integrado en `main` como `313e1bff5f8e8144070149f175247d468a9fe53c`; CI #478 aprobó 6/6 sobre head `19516b8127f17e957b4077acd46a81866672b908`. Un VFS de prueba inyecta fallos de journal rollback y demuestra rollback completo de commits sensibles, además de `SQLITE_FULL`; no simula pérdida física de energía ni ENOSPC de un dispositivo real. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197896825).
- **High-water de tiempo confiable SQLite v3:** PR #66, squash merge `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`, CI #488 6/6 sobre head `141fc12038fafc685cae63d9a517283bdf03e9f0`. Migra v2→v3 sin convertir timestamps locales en evidencia, guarda `LastAcceptedTrustedTime` con procedencia/JSON estricto/revisión monotónica y lo incluye en `LoadOfflineSnapshot`.

## 6. Cómo continuar desde un clon limpio

~~~bash
git clone https://github.com/JavierGrecco/SOPTRAZ.git
cd SOPTRAZ
git switch main
git pull --ff-only
git status --short
~~~

Usar la versión Go fijada en go.mod (al corte: **1.27.4**) y seguir [Desarrollo local](../development/local-development.md). Para una nueva tarea, crear rama corta desde el main actualizado; no usar como base la rama divergente del PR #31.

Comandos habituales del core:

~~~bash
export GOTOOLCHAIN=local
go mod download
go mod verify
go mod tidy -diff
gofmt -l .
go vet ./...
go test -count=1 ./...
go test -race ./...
~~~

Para continuar la parte TUF, empezar por:

- internal/modules/catalog/tufgeneration_replay.go
- internal/modules/catalog/tufgeneration.go
- internal/storage/sqlitetuf/generation.go
- internal/storage/sqlitetuf/offline_snapshot.go (si se necesita revisar la API de lectura integrada en PR #49)
- las pruebas de fixtures del paquete internal/modules/catalog.

No es requisito disponer de gh; revisar PR/CI desde GitHub web o la integración GitHub. No cambiar dependencias ni la versión de Go sin una decisión documentada.

## 7. Límite de seguridad que debe conservar cada desarrollador

- El repositorio SQLite y su caché son datos no confiables hasta el replay criptográfico.
- Root final solo es confiable después de reproducir la cadena desde el pin bootstrap independiente.
- El campo Parents guardado no reemplaza las declaraciones firmadas de delegación.
- Una generación completa no implica que incluya todos los roles del repositorio.
- Metadata expirada o tiempo no confiable significa no emitir VerifiedTarget.
- Un target verificado no es permiso para ejecutarlo; M1.5 y su supervisor de procesos son una puerta distinta.
- Una copia antigua completa del disco puede revertir estado local; se debe declarar el nivel de protección real.

## 8. Referencias externas y decisiones ya investigadas

La investigación TUF/offline, Sigstore strict-offline, discusiones python-tuf, Uptane y los análisis formales de rollback/freeze quedaron registrados en [Issue #5](https://github.com/JavierGrecco/SOPTRAZ/issues/5) y en el comentario de investigación de [PR #50](https://github.com/JavierGrecco/SOPTRAZ/pull/50#issuecomment-7243257394). Consultar esas fuentes antes de reabrir la discusión de expiración/offline; no reemplazan las ADR ni las pruebas del repositorio.

---

**Regla de mantenimiento:** cada vez que se integre un hito, actualizar este archivo y el resumen del README en el mismo PR. Sacar la tarea completada de la cola activa, añadirla a “Hitos integrados” y dejar una referencia objetiva. Cuando la cola quede vacía, M1.4 solo se cierra después de verificar todos sus criterios de aceptación y la revisión final de seguridad.
