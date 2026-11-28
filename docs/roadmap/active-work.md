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

- **main:** HEAD verificado: `01951052d93a9873f139a60be77ba53d54b4c505` (28-11-2026).
- PR #49 integró el snapshot SQLite consistente para lectura offline; no autentica firmas ni habilita por sí solo la verificación offline.
- PR #51 integró esta guía de continuidad y el enlace desde README.
- **PR #53** integró una política explícita de aceptación de tiempo confiable en memoria: allowlist, assurance mínima, operadores independientes, incertidumbre, intersección y rechazo de retroceso. No implementa proveedores autenticados, frescura criptográfica, persistencia v3 ni integración con go-tuf.
- **PR #54** integró la primera unidad de diagnósticos TXT locales: errores importantes, panics, detección de cierre inesperado en el siguiente inicio y `soptraz diagnostics-path`. No existe todavía wiring automático del logger en Artifact Resolver/TUFClient ni telemetría global.
- **PR #55** integró la admisión reforzada de rutas del trust store SQLite: canonicalización y validación de ancestros, symlinks/reparse points, hard links y permisos/ACL por plataforma. No cambia el esquema ni sustituye las pruebas operativas de ACL en Windows administrado.
- El último cambio técnico observado en `main` endurece la admisión de rutas SQLite. CI #427 pasó 6/6 en el head del PR #55; la cabeza actual de `main` es el SHA indicado arriba.
- `main` todavía no contiene un `OfflineCatalogVerifier` de producción, no emite `VerifiedTarget` desde el flujo offline y no descarga ni ejecuta herramientas.

### Líneas de trabajo abiertas

| Línea | Estado comprobado | Próxima acción |
|---|---|---|
| [PR #50 — replay TUF compartido](https://github.com/JavierGrecco/SOPTRAZ/pull/50) | Abierto, draft; head `546507ef9f52e24b4a91cd208a980dc36c0d1faf`; 9 archivos Go. CI #429 aprobó 6/6 en ese SHA (Windows, macOS, Ubuntu, Race Detector, fuzzing e higiene). La comparación actual contra `main` marca 51 commits adelante y 1 atrás. | Revisar la diferencia de historial frente al último commit de `main`, completar la revisión de seguridad y la orquestación offline/tiempo confiable; mantener draft hasta cumplir todos los criterios. |
| [PR #31 — recuperación de stages y locks TUF](https://github.com/JavierGrecco/SOPTRAZ/pull/31) | Abierto, draft, `mergeable=false`; head `90028e81a6a392d8285f3218ce0854cb9370cfbf`; 185 commits adelante, 30 atrás y 51 archivos en la comparación actual. CI #343 pasó en ese head histórico, pero no valida la conciliación con el `main` actual. | No fusionar en bloque. Rescatar únicamente las unidades restantes, en PRs pequeños desde `main`, sin repetir los bloques ya integrados por #53, #54 y #55. |
| **main** | Rama estable de integración; única base de nuevas tareas. | Mantenerla verde y sincronizada. |

Inventario observado: `main`, `feat/tuf-shared-generation-replay` y `fix/tuf-crash-stage-recovery` (tres ramas). No abrir ramas adicionales para separar documentación que pertenece al mismo cambio funcional.

**Advertencia sobre PR #31:** los diagnósticos locales básicos ya se rescataron por PR #54 y la protección de rutas SQLite por PR #55; la política pura de aceptación temporal se integró por PR #53. No se deben volver a importar esos bloques desde la rama antigua. Permanecen por revisar los locks interproceso TUF y recuperación de stages huérfanos, la inyección selectiva del logger en Artifact Resolver/TUFClient, proveedores temporales autenticados y las pruebas de durabilidad/fallos físicos. Cada bloque requiere comparación con el código actual, pruebas propias y un PR corto; no hacer merge masivo ni cherry-pick indiscriminado de los 185 commits.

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
| #417 | `019ae793039d91960f8789082afe5d567013a862` | 6/6 aprobado | Política pura ADR-0020: allowlist, assurance, quorum, incertidumbre, intersección y no-retroceso; sin proveedores ni persistencia. |
| #422 | `8872cd0fd1e4fa60d3cf1ee24391d038f5bab9c2` | 6/6 aprobado | Diagnósticos TXT locales y recuperación de cierre inesperado (PR #54). |
| #427 | `de98d72bb6ee8c598d6cabedd6c7f0cedf941757` | 6/6 aprobado | Admisión segura de rutas/ACL del trust store SQLite (PR #55). |
| #429 | `546507ef9f52e24b4a91cd208a980dc36c0d1faf` | 6/6 aprobado | Replay TUF compartido después de incorporar el endurecimiento de rutas SQLite; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46190059969). |

El head actual de PR #50 quedó validado por #402. #400 valida la nueva prueba online en el head funcional anterior; #402 valida la cabeza sincronizada final.

## 3. Objetivo inmediato: terminar M1.4 sin debilitar TUF

M1.4 entrega un catálogo de artefactos autenticado; no un instalador ni un supervisor de procesos. La implementación debe usar go-tuf v2.5.0 como autoridad criptográfica, mantener el modo estricto y no introducir un verificador de firmas propio.

**Avance en PR #50 (todavía pendiente de aceptación):** `replayVerifiedGeneration` comparte el replay criptográfico de root, timestamp, snapshot, targets y roles delegados; `resolveTargetPath` delega el matching y recorrido de roles a go-tuf; `replayOfflineTargetMetadata` reconstruye y autentica las delegaciones desde `OfflineSnapshot`, sin red y sin confiar en `Parents`. La regla conservadora `expires <= referenceTime` se aplica a metadata top-level y delegada, incluida la comprobación online antes de emitir `VerifiedTarget`. CI #429 aprobó 6/6 en el head actual del PR. La política pura de aceptación de evidencia temporal ya está integrada por PR #53, pero no hay todavía proveedor autenticado/fresco, persistencia v3 de `LastAcceptedTrustedTime`, orquestación de producción desde `Store.LoadOfflineSnapshot` ni binding completo de artifact v1 en el flujo offline. Por eso sigue siendo una primitiva interna, no un `OfflineCatalogVerifier` de producción, y no emite `VerifiedTarget` offline.

### Cola activa, en este orden

1. **Cerrar correctamente la revisión de PR #50.** Revisar `replayVerifiedGeneration`, `resolveTargetPath`, `replayOfflineTargetMetadata`, la captura online y los tests; confirmar CI en el SHA exacto final y revisión manual de seguridad. La primitiva offline ya resuelve un target desde un snapshot SQLite sin red, pero sigue siendo interna y requiere que el llamador aporte un bootstrap pin independiente y una referencia temporal aceptada. No es aún el `OfflineCatalogVerifier` completo, no integra el proveedor ADR-0020 ni emite `VerifiedTarget`. Mantener el PR en draft hasta cerrar esa revisión.

2. **Completar la orquestación y la integración del loader offline.** El helper `replayOfflineTargetMetadata` ya consume el `OfflineSnapshot`, reproduce el bootstrap/root-chain, verifica timestamp → snapshot → targets y autentica cada rol candidato con `UpdateDelegatedTargets` contra el padre alcanzado por `resolveTargetPath`. Falta integrar `Store.LoadOfflineSnapshot` en un verificador de extremo a extremo, fijar el suministro de `TrustedTimeEvidence` a través de ADR-0020 y completar la cobertura con fixtures firmados. No permitir que el llamador provea una hora arbitraria en una API de producción. El resolver reproduce estas reglas de recorrido:
   - coincidencia por paths y path_hash_prefixes, usando las primitivas de go-tuf;
   - orden firmado de roles y recorrido depth-first pre-order;
   - comportamiento de terminating y prioridades sin saltar un rol candidato;
   - detección de ciclos/roles repetidos y límites máximos de delegaciones;
   - rechazo cerrado si falta metadata de un rol candidato necesario;
   - coincidencia del resultado con Updater.GetTargetInfo sobre los mismos fixtures.
   
   **No confiar en VerifiedRoleMetadata.Parents como fuente de autoridad.** Es un dato persistido/hint; el resolver debe reconstruir el camino desde las declaraciones de delegación incluidas en los roles autenticados. Si no puede demostrar el camino completo para una ruta, no devuelve target.

3. **Completar pruebas de delegaciones offline adversariales.** Ya hay recorrido diferencial con glob/hash-prefix/succinct roles, prioridad, DFS, terminating, ciclos, varios padres en el helper y tests de firma no autorizada, rol ausente, bytes alterados, pin distinto y root rotation. La frontera de expiración exacta está probada en replay, offline y online (CI #402). Falta cerrar la matriz del loader offline con grafo incompleto/varios padres y corrupción real de relaciones persistidas/leída desde SQLite, además de fuzz/property tests del grafo. Mantener las pruebas deterministas y demostrar cero tráfico de red.

4. **Integrar la lectura SQLite ya disponible con el replay estricto.** Una operación offline deberá consumir un único LoadOfflineSnapshot: bootstrap pin/origen, root chain, high-water, generación activa, blobs y relaciones tomados en una sola transacción. Reproducir siempre la root-chain desde el anchor independiente con replayStoredRootChain; el hash local de SQLite no constituye trust anchor. Ninguna relación o blob del store se considera autenticada por estar almacenada.

5. **Completar evidencia temporal y migración del trust store.** La política pura `trustedtime.Policy` de ADR-0020 ya está integrada por PR #53: exige allowlist, assurance mínima, quorum de operadores, incertidumbre acotada, intersección y no-retroceso. Falta implementar/probar uno o más proveedores autenticados y frescos (NTS/Roughtime según decisión posterior), persistir la evidencia y `LastAcceptedTrustedTime` con procedencia en SQLite v3 y migrar sin convertir timestamps locales antiguos en evidencia confiable. Una operación usa una sola referencia temporal fija. Si la evidencia no alcanza para demostrar vigencia, devolver `TrustedTimeUnavailable`; no usar `time.Now()` implícito, tolerancias arbitrarias, `UnsafeSetRefTime` ni `UnsafeLocalMode`. La expiración se evalúa conservadoramente con el extremo superior del intervalo de incertidumbre.

6. **Construir OfflineCatalogVerifier completo.** Cero HTTP/DNS/sockets. Revalidar root → timestamp → snapshot → targets → delegaciones necesarias; resolver el target por su path auténtico; comprobar descriptor artifact v1 y la igualdad exacta de ruta, tamaño, SHA-256, versión, SO, arquitectura, licencia y procedencia. Solo entonces puede producir un VerifiedTarget. No descarga, instala ni ejecuta.

7. **Definir el fallback sin mezclar sesiones.** Si offline falla y hay red, descartar el updater, los roles y cualquier resultado parcial, crear un updater online nuevo y repetir todo el flujo desde el principio. Nunca continuar online sobre metadata/targets parciales obtenidos por la sesión offline. Cualquier modo histórico de metadata vencida, si se crea, será solo auditoría y jamás devolverá VerifiedTarget.

8. **Cerrar resiliencia y recuperación.** Recuperar del PR #31, en cambios pequeños, locks entre procesos TUF y limpieza segura de stages huérfanos tras terminación externa; mantener las pruebas de identidad de repositorio y recuperación idempotente. Los diagnósticos TXT locales y la admisión segura de rutas SQLite ya están en `main` mediante PR #54 y #55 y no deben reimportarse. Rescatar por separado la inyección selectiva del logger en Artifact Resolver/TUFClient. Separar la inyección VFS/SQLite de las pruebas físicas de ENOSPC/corte eléctrico. Documentar la limitación: restaurar una copia completa antigua del mismo disco puede retroceder el high-water local; sin TPM/contador monotónico o witness externo no se promete anti-rollback fuerte.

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
- **Lectura offline consistente:** PR #49, commit bddb1a271dcf8e8947f8b501c9d89bc581d224ab. LoadOfflineSnapshot agrupa root chain, high-water, generación y blobs en una lectura SQLite consistente; es lectura, no autenticación ni autorización offline.
- **Continuidad de desarrolladores y cola única:** PR #51, merge commit `e4a4fe9addfc327b5b9c26702a5891193a9ec239`. README enlaza a esta guía, y el roadmap M1.4 ya no duplica pendientes.
- **Política de aceptación de tiempo confiable:** PR #53, head `019ae793039d91960f8789082afe5d567013a862`, CI #417 6/6. Implementa validación de evidencia y política in-memory; no verifica protocolos ni persiste el último tiempo.
- **Diagnósticos locales y recuperación de cierre inesperado:** PR #54, head validado `8872cd0fd1e4fa60d3cf1ee24391d038f5bab9c2`, CI #422 6/6. La CLI conserva informes TXT locales y permite localizar su carpeta.
- **Admisión segura de ruta SQLite:** PR #55, head validado `de98d72bb6ee8c598d6cabedd6c7f0cedf941757`, CI #427 6/6. Valida ancestros, enlaces y ACL antes de abrir el trust store; no cambia el esquema/durabilidad.
- **Replay criptográfico compartido:** PR #50 sigue en revisión/draft, no integrado. Su head actual `546507ef9f52e24b4a91cd208a980dc36c0d1faf` pasó CI #429 6/6. No moverlo a esta lista hasta que se integre.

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
