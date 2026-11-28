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

- **main:** HEAD `ef5d47af1f256dca93318aead21fbe2bba1f1fe9` (28-11-2026).
- PR #49 integró el snapshot SQLite consistente para lectura offline; por sí solo no autentica firmas ni habilita verificación offline.
- PR #50 quedó integrado en `main` y CI #429 aprobó 6/6. Incluye replay criptográfico compartido, resolución canónica de delegaciones, rechazo de metadata en la frontera exacta `expires <= referenceTime` y la primitiva interna `replayOfflineTargetMetadata` sin red.
- PR #51 integró esta guía de continuidad.
- PR #53 integró la política pura de aceptación de tiempo confiable: allowlist, assurance, quorum de operadores, incertidumbre, intersección y no-retroceso; todavía sin proveedores autenticados/frescos ni persistencia v3.
- PR #54 integró diagnósticos TXT locales para errores importantes, panics y cierres inesperados; incluye `soptraz diagnostics-path`. El logger aún no está conectado automáticamente al Resolver de artefactos ni a TUF.
- PR #55 integró admisión reforzada de rutas del trust store SQLite: canonicalización, validación de ancestros, symlinks/reparse points, hard links y ACL por plataforma. No cambia esquema ni durabilidad; quedan revisiones operativas de ACL en Windows administrado.
- PR #56 integró la actualización documental de README y continuidad; CI #432 6/6.
- PR #57 integró locks interproceso por repositorio y recuperación segura de stages huérfanos. Merge commit `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`; CI #443 aprobó 6/6 sobre el head `b307ce706e152092b27d06d9689d7067359b43d3`.
- **Límite funcional actual:** `main` ya dispone de una primitiva interna de replay offline, pero aún no hay `OfflineCatalogVerifier` de producción, binding completo de artifact v1 ni emisión offline de `VerifiedTarget`. El catálogo no descarga, instala ni ejecuta herramientas.

### Líneas de trabajo abiertas

| Línea | Estado comprobado | Próxima acción |
|---|---|---|
| [PR #31 — recuperación de stages y diagnósticos históricos](https://github.com/JavierGrecco/SOPTRAZ/pull/31) | Abierto, draft, `mergeable=false`; head `90028e81a6a392d8285f3218ce0854cb9370cfbf`; comparación actual: 185 commits adelante, 31 atrás y 51 archivos. CI #343 corresponde a ese head histórico, no a una conciliación con el main actual. | No fusionar en bloque. Los bloques #50 y #53–#55 ya fueron integrados; el lock interproceso y recuperación de stages ya se rescataron mediante #57. Revisar solo lo restante, en unidades cortas. |
| **main** | Rama estable de integración; última integración técnica PR #57. | Es la única base para nuevas tareas. |

Inventario observado después de integrar #57: `main` y `fix/tuf-crash-stage-recovery` (PR #31). Las ramas cortas integradas se eliminan después de verificar que no conservan commits exclusivos; las ramas documentales temporales también se eliminan al completar su PR.

**Advertencia sobre PR #31:** no reintroducir desde esa rama el replay TUF (#50), la política pura de tiempo (#53), los diagnósticos básicos (#54), la admisión segura de rutas SQLite (#55) ni los locks/stage recovery (#57). El wiring selectivo del logger en Artifact Resolver/TUFClient y cualquier otra capacidad restante deben evaluarse por separado. No hacer merge masivo ni cherry-pick indiscriminado de los 185 commits.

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
| #441 | `c2a99cf9db1fc47c87329d33baf291f206c80c2c` | 5/6 aprobado; Windows falló | macOS, Ubuntu, Race Detector, fuzzing e higiene pasaron. Windows detectó fixtures offline que no cerraban el cliente persistente y dejaban el handle del lock abierto; corregido añadiendo `client.Close()` en `t.Cleanup`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46191685953). |
| #443 | `b307ce706e152092b27d06d9689d7067359b43d3` | 6/6 aprobado | Valida locks interproceso/stage recovery, fixtures Windows y test de identidad de path en Windows, macOS y Ubuntu, además de Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46191912382). |

Los resultados históricos solo validan el SHA indicado. PR #57 se integró únicamente después de que #443 aprobara los seis jobs en su head exacto.

## 3. Objetivo inmediato: terminar M1.4 sin debilitar TUF

M1.4 entrega un catálogo de artefactos autenticado; no un instalador ni un supervisor de procesos. La implementación debe usar go-tuf v2.5.0 como autoridad criptográfica, mantener el modo estricto y no introducir un verificador de firmas propio.

**Hito integrado — PR #50:** `replayVerifiedGeneration` comparte el replay criptográfico de root, timestamp, snapshot, targets y roles delegados; `resolveTargetPath` usa el recorrido de go-tuf; `replayOfflineTargetMetadata` autentica las delegaciones desde `OfflineSnapshot`, sin red y sin confiar en `Parents`. Se aplica `expires <= referenceTime` de forma conservadora a metadata top-level y delegada, también antes de emitir `VerifiedTarget` online. El commit integrado es `7a095c827e6312fa369da7702e8ecea8282b0924`; CI #429 pasó 6/6 en el head del PR. Esta primitiva no es aún el `OfflineCatalogVerifier` de producción y no emite `VerifiedTarget` offline. La política pura ADR-0020 (#53) ya existe, pero faltan proveedores autenticados/frescos, persistencia v3 de `LastAcceptedTrustedTime`, orquestación de producción desde `Store.LoadOfflineSnapshot` y binding de artifact v1.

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

3. **Completar evidencia temporal y migración del trust store.** La política pura `trustedtime.Policy` de ADR-0020 ya está integrada por PR #53: exige allowlist, assurance mínima, quorum de operadores, incertidumbre acotada, intersección y no-retroceso. Falta implementar/probar uno o más proveedores autenticados y frescos (NTS/Roughtime según decisión posterior), persistir la evidencia y `LastAcceptedTrustedTime` con procedencia en SQLite v3 y migrar sin convertir timestamps locales antiguos en evidencia confiable. Una operación usa una sola referencia temporal fija. Si la evidencia no alcanza para demostrar vigencia, devolver `TrustedTimeUnavailable`; no usar `time.Now()` implícito, tolerancias arbitrarias, `UnsafeSetRefTime` ni `UnsafeLocalMode`. La expiración se evalúa conservadoramente con el extremo superior del intervalo de incertidumbre.

4. **Construir OfflineCatalogVerifier completo.** Cero HTTP/DNS/sockets. Revalidar root → timestamp → snapshot → targets → delegaciones necesarias; resolver el target por su path auténtico; comprobar descriptor artifact v1 y la igualdad exacta de ruta, tamaño, SHA-256, versión, SO, arquitectura, licencia y procedencia. Solo entonces puede producir un VerifiedTarget. No descarga, instala ni ejecuta.

5. **Definir el fallback sin mezclar sesiones.** Si offline falla y hay red, descartar el updater, los roles y cualquier resultado parcial, crear un updater online nuevo y repetir todo el flujo desde el principio. Nunca continuar online sobre metadata/targets parciales obtenidos por la sesión offline. Cualquier modo histórico de metadata vencida, si se crea, será solo auditoría y jamás devolverá VerifiedTarget.

6. **Cerrar resiliencia física y diagnósticos integrados.** PR #57 ya añadió locks interproceso y recuperación de stages tras terminación de proceso, con CI #443 6/6; no reimplementar esa capacidad. PR #31 no debe fusionarse en bloque. Los diagnósticos TXT locales (#54) y la admisión segura de rutas SQLite (#55) ya están en `main` y no deben reimportarse. Rescatar por separado la inyección selectiva del logger en Artifact Resolver/TUFClient. Separar la inyección VFS/SQLite de las pruebas físicas de ENOSPC/corte eléctrico. Documentar la limitación: restaurar una copia completa antigua del mismo disco puede retroceder el high-water local; sin TPM/contador monotónico o witness externo no se promete anti-rollback fuerte.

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
