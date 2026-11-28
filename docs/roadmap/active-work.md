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

- **main:** SHA `7a095c827e6312fa369da7702e8ecea8282b0924`.
- Hitos recientes integrados: PR #50 (replay TUF compartido, resolución delegada y replay offline interno), PR #53 (política pura de aceptación de tiempo confiable), PR #54 (diagnósticos TXT locales/recuperación de crash) y PR #55 (endurecimiento de rutas SQLite). CI de PR #50 #429: 6/6; PR #54 #422: 6/6; PR #55 #427: 6/6; PR #53 #417: 6/6.
- PR #49 sigue aportando el snapshot SQLite consistente para lectura offline.
- `main` todavía no tiene un `OfflineCatalogVerifier` de producción, no emite `VerifiedTarget` offline y no descarga, instala ni ejecuta artefactos desde el catálogo. La política temporal pura tampoco incluye proveedor autenticado, persistencia SQLite v3 ni orquestación.

### Líneas de trabajo abiertas

| Línea | Estado comprobado | Próxima acción |
|---|---|---|
| [PR #56 — lock interproceso y recuperación de stages](https://github.com/JavierGrecco/SOPTRAZ/pull/56) | En revisión/draft; rescata del PR #31 el lock local por repositoryID, exclusividad de TUFClient persistente y limpieza de stages huérfanos con tests de proceso terminado externamente. | Terminar CI completo y revisión de ciclo de vida (`NewPersistentTUFClient`, `Refresh`, `Close`); no integrar hasta comprobar Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. |
| [PR #31 — rama antigua de recuperación y diagnósticos](https://github.com/JavierGrecco/SOPTRAZ/pull/31) | Abierto, draft, no mergeable. Head `90028e81a6a392d8285f3218ce0854cb9370cfbf`; conserva 185 commits divergentes y 51 archivos. | Cerrar después de documentar qué bloques se rescataron y cuáles se descartan; no fusionar los 185 commits. |
| **main** | Rama estable de integración, SHA `7a095c827e6312fa369da7702e8ecea8282b0924`. | Es la única base para nuevas ramas cortas. |

Inventario operativo a esta revisión: `main`, `feat/tuf-cross-process-stage-recovery` y la rama divergente `fix/tuf-crash-stage-recovery`. Las ramas de política temporal, diagnósticos, path hardening y replay compartido ya se integraron y retiraron. Al cerrar PR #56, la rama antigua #31 se conciliará/cerrará y el inventario debe quedar reducido a `main`.

**Conciliación de PR #31:** sus diagnósticos TXT se rescataron en PR #54; el endurecimiento de rutas SQLite en PR #55; la política temporal pura en PR #53; y el replay compartido/offline interno de catálogo en PR #50. PR #56 rescata ahora locks y stages. No se integrará el PR #31 completo ni sus cambios de TUFClient antiguos, que divergen del resolver/replay actual. Tras aceptar #56, se cerrará #31 con una lista explícita de bloques integrados, pendientes o descartados.


## 2.1. Evidencia CI reciente de la línea M1.4

| CI | SHA evaluado | Resultado | Lectura correcta |
|---|---|---|---|
| #387 | `385de982ecbef2b0c3f1f18850249db80c54b03c` | 6/6 aprobado | Loader offline y prueba de firma no autorizada pasaron en esta cabeza. |
| #388 | `cf73ca3ba3f1d4cb4490fc3645b4c92c764539f1` | Fallo de formato | Una línea en blanco extra en el nuevo test de rotación root; no llegó a vet/tests. Corregido en el head siguiente. |
| #389 | `7e7ebb7e8f0d8e2fb647025cff7e135d83a237a9` | 6/6 aprobado | Confirma el formato y la prueba de replay root v1→v2, además de la matriz multiplataforma. |
| #394 | `7fa4107c44f394fac110fbba8a7f06e8b4025097` | Fallo de formato | Dos líneas en blanco extra en los nuevos tests de expiración; corregidas antes del siguiente head. |
| #396 | `7252bb2734e1445f6cf484eca294a72e60f33e88` | 6/6 aprobado | Valida regla conservadora de igualdad en replay compartido y loader offline. |
| #398 | `86e9befe0f61482caa33c624cd9fd6411af77fb6` | Fallo de formato | Una línea en blanco extra en la prueba online; corregida antes de #400, no llegó a compilar. |
| #400 | `a6238ad239044ac8a2f78bf6505be4756a6a2742` | 6/6 aprobado | Valida igualdad exacta en `TUFClient.ResolveDescriptor` y el rechazo antes de emitir `VerifiedTarget`. |
| #402 | `a5adda3b116e560857a2434c88733a2d5cd8420b` | 6/6 aprobado | Confirma el mismo código tras sincronizar la rama con main; incluye Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene de ramas. |
| #417 | `019ae793039d91960f8789082afe5d567013a862` | 6/6 aprobado | Política pura de tiempo confiable: mínimo de assurance autenticada/atestada, quorum de operadores elegibles e invariantes de intersección/digests. |
| #422 | `8872cd0fd1e4fa60d3cf1ee24391d038f5bab9c2` | 6/6 aprobado | Diagnósticos TXT locales, recuperación de crash y ciclo de vida de CLI. |
| #427 | `de98d72bb6ee8c598d6cabedd6c7f0cedf941757` | 6/6 aprobado | Admisión segura de la ruta SQLite, symlink/hardlink/DACL y matrices de plataforma. |
| #429 | `546507ef9f52e24b4a91cd208a980dc36c0d1faf` | 6/6 aprobado | Replay compartido TUF, delegaciones y replay offline interno en head sincronizado. |

PR #50 quedó integrado mediante `7a095c827e6312fa369da7702e8ecea8282b0924` y CI #429 6/6. Los PR #53/#54/#55 también quedaron integrados con las matrices #417/#422/#427 6/6.

## 3. Objetivo inmediato: terminar M1.4 sin debilitar TUF

M1.4 entrega un catálogo de artefactos autenticado; no un instalador ni un supervisor de procesos. La implementación debe usar go-tuf v2.5.0 como autoridad criptográfica, mantener el modo estricto y no introducir un verificador de firmas propio.

**Avance integrado por PR #50:** `replayVerifiedGeneration`, `resolveTargetPath` y `replayOfflineTargetMetadata` autentican root-chain, metadata top-level y delegaciones desde `OfflineSnapshot`, sin red y sin confiar en `Parents`. El resolver coincide con el recorrido de go-tuf v2.5.0; las fronteras `expires <= referenceTime` se rechazan de forma conservadora. La primitiva offline sigue siendo interna y no hay `OfflineCatalogVerifier` de producción ni `VerifiedTarget` offline. PR #53 integró la política pura de tiempo: permite mínimos `authenticated`/`attested`, cuenta solo operadores elegibles y rechaza digest duplicado, intervalos contradictorios, anchura cero y retroceso. No incluye todavía proveedores autenticados ni persistencia temporal SQLite v3.

### Cola activa, en este orden

1. **Integrar la recuperación interproceso (PR #56).** Validar lock por repositorio, liberación por muerte del proceso, limpieza de stages exclusivamente bajo el lock correspondiente y ciclo `NewPersistentTUFClient`/`Refresh`/`Close`. Tras CI y revisión manual, cerrar PR #31 y eliminar la rama antigua; no copiar el resto de sus commits.

2. **Completar la orquestación del catálogo offline de producción.** El replay interno de PR #50 ya consume `OfflineSnapshot`, revalida root-chain, timestamp, snapshot, targets y roles delegados sin red, pero no produce `VerifiedTarget`. Falta unirlo a la política ADR-0020, una referencia temporal autorizada de producción, binding artifact v1 y una API `OfflineCatalogVerifier` fail-closed.

3. **Completar pruebas de delegaciones offline adversariales.** El helper `replayOfflineTargetMetadata` ya consume el `OfflineSnapshot`, reproduce el bootstrap/root-chain, verifica timestamp → snapshot → targets y autentica cada rol candidato con `UpdateDelegatedTargets` contra el padre alcanzado por `resolveTargetPath`. Falta integrar `Store.LoadOfflineSnapshot` en un verificador de extremo a extremo, fijar el suministro de `TrustedTimeEvidence` a través de ADR-0020 y completar la cobertura con fixtures firmados. No permitir que el llamador provea una hora arbitraria en una API de producción. El resolver reproduce estas reglas de recorrido:
   - coincidencia por paths y path_hash_prefixes, usando las primitivas de go-tuf;
   - orden firmado de roles y recorrido depth-first pre-order;
   - comportamiento de terminating y prioridades sin saltar un rol candidato;
   - detección de ciclos/roles repetidos y límites máximos de delegaciones;
   - rechazo cerrado si falta metadata de un rol candidato necesario;
   - coincidencia del resultado con Updater.GetTargetInfo sobre los mismos fixtures.
   
   **No confiar en VerifiedRoleMetadata.Parents como fuente de autoridad.** Es un dato persistido/hint; el resolver debe reconstruir el camino desde las declaraciones de delegación incluidas en los roles autenticados. Si no puede demostrar el camino completo para una ruta, no devuelve target.

3. **Completar pruebas de delegaciones offline adversariales.** Ya hay recorrido diferencial con glob/hash-prefix/succinct roles, prioridad, DFS, terminating, ciclos, varios padres en el helper y tests de firma no autorizada, rol ausente, bytes alterados, pin distinto y root rotation. La frontera de expiración exacta está probada en replay, offline y online (CI #402). Falta cerrar la matriz del loader offline con grafo incompleto/varios padres y corrupción real de relaciones persistidas/leída desde SQLite, además de fuzz/property tests del grafo. Mantener las pruebas deterministas y demostrar cero tráfico de red.

4. **Integrar la lectura SQLite ya disponible con el replay estricto.** Una operación offline deberá consumir un único LoadOfflineSnapshot: bootstrap pin/origen, root chain, high-water, generación activa, blobs y relaciones tomados en una sola transacción. Reproducir siempre la root-chain desde el anchor independiente con replayStoredRootChain; el hash local de SQLite no constituye trust anchor. Ninguna relación o blob del store se considera autenticada por estar almacenada.

5. **Completar evidencia temporal y migración del trust store.** Aplicar ADR-0020, persistir evidencia con procedencia en el esquema previsto v3 y no convertir timestamps locales antiguos en evidencia confiable. Una operación usa una sola referencia temporal fija. Si la evidencia no alcanza para demostrar vigencia, devolver TrustedTimeUnavailable; no usar time.Now() implícito, tolerancias arbitrarias, UnsafeSetRefTime ni UnsafeLocalMode. La expiración se evalúa conservadoramente con el extremo superior del intervalo de incertidumbre.

6. **Construir OfflineCatalogVerifier completo.** Cero HTTP/DNS/sockets. Revalidar root → timestamp → snapshot → targets → delegaciones necesarias; resolver el target por su path auténtico; comprobar descriptor artifact v1 y la igualdad exacta de ruta, tamaño, SHA-256, versión, SO, arquitectura, licencia y procedencia. Solo entonces puede producir un VerifiedTarget. No descarga, instala ni ejecuta.

7. **Definir el fallback sin mezclar sesiones.** Si offline falla y hay red, descartar el updater, los roles y cualquier resultado parcial, crear un updater online nuevo y repetir todo el flujo desde el principio. Nunca continuar online sobre metadata/targets parciales obtenidos por la sesión offline. Cualquier modo histórico de metadata vencida, si se crea, será solo auditoría y jamás devolverá VerifiedTarget.

8. **Cerrar resiliencia física y anti-rollback externo.** PR #56 cubre lock/stage tras kill y coordinación local multi-proceso. Siguen pendientes disco lleno, fallos reales de journal/fsync/corte eléctrico, corrupción integral y prueba de restauración de backup. Documentar que una copia completa antigua del mismo disco puede retroceder el high-water; sin TPM/contador monotónico o witness externo no se promete anti-rollback fuerte.

9. **Bootstrap y gobernanza de la root de producción.** Definir canal independiente de enrolamiento, pin, threshold, custodios, rotación, revocación y respuesta a compromiso. No generar ni guardar claves privadas de producción en el repositorio. Un root bootstrap de laboratorio no equivale a una política de distribución productiva.

10. **Auditoría final de dependencias y aceptación.** Revisar SBOM, avisos, licencia Apache-2.0 y dependencias transitivas de go-tuf/Sigstore; ejecutar la matriz completa Windows, macOS y Ubuntu, Race Detector, fuzzing y branch hygiene; completar la revisión manual. Solo entonces proponer cerrar M1.4 y habilitar el consumo desde M1.5. El catálogo nunca ejecutará por sí mismo un binario.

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
- **Lectura offline consistente:** PR #49, commit `bddb1a271dcf8e8947f8b501c9d89bc581d224ab`. `LoadOfflineSnapshot` agrupa root chain, high-water, generación y blobs en una lectura SQLite consistente; es lectura, no autenticación ni autorización offline.
- **Replay criptográfico compartido:** PR #50, merge commit `7a095c827e6312fa369da7702e8ecea8282b0924`; replay común de metadata, resolver de delegaciones y replay offline interno sin emisión de `VerifiedTarget`.
- **Política pura de tiempo confiable:** PR #53, merge commit `123f98e737437624023c9cc6c944107281b466e4`; allowlist/assurance/quorum/intersección con invariantes, sin proveedores autenticados ni persistencia v3.
- **Diagnósticos locales y crash recovery:** PR #54, merge commit `2340d0993f6d268c5f3526efd0cc7ad8af4a51b8`; informes TXT, salida fatal runtime, detección de cierre abrupto y `diagnostics-path`.
- **Admisión segura SQLite:** PR #55, merge commit `01951052d93a9873f139a60be77ba53d54b4c505`; validación de rutas Unix/Windows, symlink/hardlink y DACL.
- PR #56 queda pendiente de aceptación para locks interproceso y limpieza de stages.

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
