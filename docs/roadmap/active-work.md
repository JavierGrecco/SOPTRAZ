# Trabajo activo y guía de continuidad

**Actualizado:** 2026-11-29  
**Estado global:** SOPTRAZ sigue en desarrollo. El núcleo del verificador offline M1.4 ya está integrado; M1.4 no está aceptado para producción porque siguen pendientes provisión de confianza, orquestación de producción y pruebas/garantías externas.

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

- **main (corte de código):** último commit con cambios de código `94832dc05e4f23fe573e617330282eaf973245b5` (PR #98). PR #94 aporta revalidación de identidad del mismo objeto de filesystem; PR #96 estabiliza el fixture UDP→TCP usado por Race Detector. PR #98 convierte OfflineVerifiedArtifact en token opaco emitido solo con el resolver concreto, mantiene metadata TUF + descriptor + archivo en RevalidatedOfflineArtifact y conecta el flujo con supervisor.NewProcessPreflight/RevalidateBeforeLaunch, sin lanzar procesos. CI del PR #98 aprobó 6/6 en el SHA `41a6507` (run [46293260236](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46293260236)); CI post-merge de main aprobó 6/6 (run [46293494503](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46293494503)) y la higiene post-merge pasó.
- PR #49 integró el snapshot SQLite consistente para lectura offline; por sí solo no autentica firmas ni habilita verificación offline.
- PR #50 quedó integrado en `main` y CI #429 aprobó 6/6. Incluye replay criptográfico compartido, resolución canónica de delegaciones, rechazo de metadata en la frontera exacta `expires <= referenceTime` y la primitiva interna `replayOfflineTargetMetadata` sin red.
- PR #51 integró esta guía de continuidad.
- PR #53 integró la política pura de aceptación de tiempo confiable: allowlist, assurance, quorum de operadores, incertidumbre, intersección y no-retroceso. PR #63 integró el proveedor batch Roughtime RFC 10049 v1 experimental; PR #66 el high-water SQLite v3; PR #68 el `OfflineCatalogVerifier`; PR #70 separa la finalización de la tanda del tiempo posterior, evitando volver a sumar RTT/latencia que el provider ya proyectó.
- PR #54 integró diagnósticos TXT locales para errores importantes, panics y cierres inesperados; incluye `soptraz diagnostics-path`.
- PR #55 integró admisión reforzada de rutas del trust store SQLite: canonicalización, validación de ancestros, symlinks/reparse points, hard links y ACL por plataforma. No cambia esquema ni durabilidad; quedan revisiones operativas de ACL en Windows administrado.
- PR #56 integró la actualización documental de README y continuidad; CI #432 6/6.
- PR #57 integró locks interproceso por repositorio y recuperación segura de stages huérfanos. Merge commit `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`; CI #443 aprobó 6/6.
- PR #58 actualizó README, roadmap, ADR-0017 y arquitectura tras #57; merge commit `e638234f5c92e874fa3e91fc2a90f7c61119397c`.
- PR #59 conectó el logger local con el Artifact Resolver y el cliente TUF mediante interfaces optativas; merge commit `35913a65f6c71dde1eb12c3a88c945472a9fe1ec`, CI #455 aprobó 6/6 sobre el head `844ea5ca6e58722fc382c6eef0edba7f6882ef0b`.
- PR #63 integró el proveedor experimental Roughtime batch; merge commit `20055e3d63d58def54859404218afa217bd1096a`, CI #473 6/6 sobre head `51509e18c190431b825ee69318e802532dc05b7e`. Implementa RFC 10049 v1 estricto, claves fijadas, medición causal, UDP→TCP y backoff por testigo. PR #66 integró el high-water temporal SQLite v3; PR #70 exige `TimedTrustedTimeBatchProvider` para crear un `FreshBatch` y conserva `ObserveBatch` para consumidores directos. El backoff continúa volátil.
- **Límite funcional actual:** `OfflineCatalogVerifier.VerifyDescriptor` reproduce y autentica root/timestamp/snapshot/targets/delegaciones desde un `OfflineSnapshot` consistente y binding Artifact v1, con `FreshBatch` único y high-water CAS. PR #89 añade `VerifyInstalledArtifact`: primero autentica el descriptor y después invoca `artifact.Resolver` para validar plataforma, ruta confinada, archivo regular, tamaño y SHA-256 de los bytes locales. Solo entrega `OfflineVerifiedArtifact` si ambas puertas pasan; si el archivo falta o no coincide, devuelve resultado vacío. El high-water temporal válido no se revierte por un fallo de archivo. La comprobación es puntual, no una capacidad de ejecución: cualquier futuro supervisor debe volver a abrir y validar bajo la raíz gestionada justo antes de crear el proceso. Sigue pendiente conectar esta API al composition root y definir fallback offline→online con sesiones nuevas; no descarga, instala ni ejecuta.

### Líneas de trabajo abiertas

| Línea | Estado comprobado | Próxima acción |
|---|---|---|
| [PR #31 — recuperación y diagnósticos históricos](https://github.com/JavierGrecco/SOPTRAZ/pull/31) | Abierto, draft, `mergeable=false`; head `90028e81a6a392d8285f3218ce0854cb9370cfbf`; comparación al corte: 185 commits adelante, 73 atrás y 51 archivos. CI #343 corresponde a ese head histórico, no a una conciliación con el main actual. | No fusionar en bloque. Los bloques #50, #53–#55, #57, #59 y #63–#91 ya fueron rescatados e integrados; PR #87 añade fuzzing al catálogo; PR #89 conecta metadata con bytes locales; PR #90 sincroniza documentación; PR #91 añade captura y validación acotada de salida para M1.5. Revisar únicamente lo restante, en unidades cortas y desde `main`. |
| **main** | Base funcional en `94832dc`; PR #98 une evidencia TUF/bytes/identidad con el perfil mediante un preflight opaco. No existe todavía un runner que inicie procesos. | Es la única base para nuevas tareas. |

Inventario observado tras PR #98 y antes de esta actualización documental: 3 ramas (`main` en `94832dc`, `fix/tuf-crash-stage-recovery` para PR #31 abierto y `docs/offline-verifier-status` con commits documentales exclusivos). La higiene post-merge retiró las ramas exactas de PR #87, #89, #90, #91, #92, #93, #94, #96 y #98 tras comprobar sus SHA integrados; se preservan PR #31 y la rama documental histórica porque tienen contenido exclusivo. Las nuevas tareas deben partir de `main`.

**Advertencia sobre PR #31:** no reintroducir desde esa rama el replay TUF (#50), la política pura de tiempo (#53), los diagnósticos básicos (#54), la admisión segura de rutas SQLite (#55), locks/stage recovery (#57), hooks de diagnósticos Artifact/TUF (#59), el proveedor Roughtime experimental (#63), los tests VFS SQLite (#65), el high-water temporal persistente (#66), el verificador offline/FreshBatch/contadores suspend-aware/Artifact v1 (#68), el contrato `TimedEvidenceBatch`/fin monotónico/no-doble-conteo (#70), la integridad del grafo persistido (#71/#72), los roles compartidos en replay offline (#75), la semántica firmada `terminating`/candidato ausente (#76) ni la comparación firmada `path_hash_prefixes`/orden con go-tuf (#79), la delegación anidada y el límite exacto de profundidad (#82), ni el fuzz target acotado de grafos del resolver (#84). PR #87 solo agrega fuzzing de propiedades del digest del manifiesto SQLite y un paso CI; no altera lógica productiva. Permanecen pendientes la provisión autenticada de testigos, backoff durable, modelo de deriva, composición online del tiempo con TUF, gobernanza de root, pruebas físicas de ENOSPC/corte eléctrico y otras capacidades restantes. No hacer merge masivo ni cherry-pick indiscriminado de los 185 commits.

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
| #478 | `19516b8127f17e957b4077acd46a81866672b908` | 6/6 aprobado | PR #65: fallos VFS de escritura/sync del rollback journal y rollback atómico, además de `SQLITE_FULL`; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197896825). |
| #488 | `141fc12038fafc685cae63d9a517283bdf03e9f0` | 6/6 aprobado | PR #66: migración SQLite v2→v3, high-water temporal persistente, JSON estricto, tests de regresión y snapshot consistente; Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. Integrado por squash como `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46198870628).
| #526 | `9d9bc0d0224f166e30a8534edfeeeb48b0195672` | 6/6 aprobado | PR #68: OfflineCatalogVerifier, FreshBatch de un solo uso, envejecimiento monotónico suspend-aware (Linux/macOS/Windows), binding Artifact v1; Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. Merge squash `a1536c8fa21b610ce392bd3bebbef8217d7c3221`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46201548214).
| #532 | `bb0c1108982f0389db0ae6984cc7b73745db70ad` | 6/6 aprobado | PR #70: `TimedEvidenceBatch`, referencia monotónica exacta del provider, `FreshBatch` suma solo el tiempo posterior, pruebas de latencia sin doble conteo e integración Roughtime→FreshBatch→Policy. Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. Merge squash `dd9780ac7f71cf967704865e03af77f012027ced`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46203304206). |
| #552 | `9d5b894b554ffafdc9b4032c270e7a19bfc314d8` | Falló 3/6; formato | El squash de PR #71 dejó sin alineación canónica `gofmt` tres campos del fixture SQLite. Windows, macOS y Ubuntu fallaron en la puerta de formato antes de ejecutar `go vet`/tests; Race Detector, fuzzing e higiene aprobaron. Corregido por PR #72. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204330924). |
| #553 | `2603c28d4ad509b44d1ce84dff9ed5bd73a18cef` | 6/6 aprobado | PR #72: restaura el espaciado canónico `gofmt` en el fixture de corrupción de delegaciones. Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204465911). |
| #555 | `db822895b3e4609650040e23b05ae115796cfe21` | 6/6 aprobado | Verificación posterior al squash de PR #72 sobre el `main` actual: Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204595153). |
| #560 | `54a213fbc013524091c6cfe205af5e53ac8aaabd` | 6/6 aprobado | PR #75: rol delegado compartido alcanzado a través de dos padres en replay firmado offline; servidor cerrado y sin solicitudes nuevas. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205347451). |
| #561 | `70990f64fddf6ffe6c819da1e8ff66927c9579a8` | 6/6 aprobado | CI posterior al squash de PR #75 sobre `main`; Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205523006). |
| #562 | `98b7daa0b5743b2839ed3c4d51fb5496d02345b8` | 6/6 aprobado | PR #76: `terminating` bloquea fallback y el primer candidato firmado ausente falla cerrado; servidor cerrado y sin solicitudes nuevas. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205614310). |
| #563 | `0eaae329fd07467657a6e3ef55e892adcc5779e9` | 6/6 aprobado | Verificación posterior al squash de PR #76 sobre el `main` actual; Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205734715). |
| #576 | `b3f1631ff2fb32d351c8f8055341ff8ec75418a4` | Falló 3/6 por formato | El fixture de PR #79 requería dos alineaciones `gofmt` (mapa de metadata y struct de casos); Windows, macOS y Ubuntu se detuvieron antes de vet/tests. Race, fuzzing e higiene aprobaron. Corregido en el head siguiente. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46224855914). |
| #577 | `19ffe3e7c70650897f01ccd6272c7c13b4255b28` | 6/6 aprobado | PR #79: comparación firmada online/offline de `path_hash_prefixes`, glob y orden de candidatos; Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46224909774). |
| #578 | `9937e52667a2bb8a5158b2bd9794d3f24ebb3ff6` | 6/6 aprobado | Verificación post-squash de PR #79 en `main`: Windows, macOS ARM64, Ubuntu, Race Detector, fuzzing e higiene de política. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225045164). |
| #582 | `fbff9382c2cd2e87c8c5ee70997f5e9657429130` | 6/6 aprobado | PR #82: replay TUF firmado anidado `targets → team → osquery`, paridad de `TargetFiles` con go-tuf, presupuesto de profundidad exacto y rechazo de presupuesto insuficiente. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225788914). |
| #583 | `19c8fa1464beb9fee99534901c4d995fbc5622f9` | 6/6 aprobado | CI posterior al squash de PR #82 en `main`: Windows, macOS ARM64, Ubuntu, Race Detector, fuzzing e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225942918). |
| #588 | `4c7790d2f51c90cb0983c34efecfef8d9ef8dff5` | 6/6 aprobado | PR #84: fuzz bounded de grafos TUF, Windows/macOS ARM64/Ubuntu, Race Detector, fuzzing de audit y del catálogo, higiene. Audit: 205.830 execs; graph: 149.940 execs, sin fallos. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46226897965). |
| #589 | `17bc4dbee2d0e395bbe5a1389672acf72b088ae8` | 6/6 aprobado | CI post-squash de PR #84 en `main`; audit fuzz 54.403 execs y delegation graph fuzz 70.144 execs/47 interesantes nuevos; Windows/macOS ARM64/Ubuntu, Race Detector e higiene. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46227031388). |
| Branch hygiene #55 | `17bc4dbee2d0e395bbe5a1389672acf72b088ae8` | Aprobado | 14/14 tests; `deleted=1, skipped=3`: eliminó `test/fuzz-bounded-delegation-graphs` tras PR #84 en el SHA exacto; conservó PR #31, `docs/offline-verifier-status` y `main`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46227031366). |
| Branch hygiene #53 | `19c8fa1464beb9fee99534901c4d995fbc5622f9` | Aprobado | 14/14 tests; `deleted=1, skipped=3`: eliminó `test/offline-nested-delegation-depth` tras PR #82 en su SHA exacto; conservó PR #31, `docs/offline-verifier-status` y `main`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225942922). |
| Branch hygiene #50 | `9a00581de3c904257e71b200d28c07e6d46ccd81` | Aprobado | 14/14 tests; `deleted=1, skipped=3`: eliminó rama del PR #77 ya integrado; conservó PR #31, `docs/offline-verifier-status` y `main`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46207087496). |
| Branch hygiene #51 | `9937e52667a2bb8a5158b2bd9794d3f24ebb3ff6` | Aprobado | 14/14 tests; `deleted=1, skipped=3`: eliminó `test/offline-path-hash-priority` tras PR #79 en su SHA exacto; conservó PR #31, `docs/offline-verifier-status` y `main`. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225045155). |
| Branch hygiene #48 | `0eaae329fd07467657a6e3ef55e892adcc5779e9` | Falló por red transitoria | Pasó 9/9 tests de política; durante `GET /compare/...` GitHub cerró el socket (`UND_ERR_SOCKET`). No hubo borrados posteriores al error. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205734674). |
| Branch hygiene #49 | `be9a0ff6595da0ce661b0b94ce051c09261d8a96` | Aprobado | PR #78 agrega tres intentos, backoff, respeto literal de `Retry-After` y DELETE idempotente. El workflow pasó sus 14 tests de política y completó `deleted=2`: eliminó solo la rama de PR #78 ya integrado y `test/offline-terminating-delegation` (0 commits ahead); conservó PR #31 y `docs/offline-verifier-status` por sus commits exclusivos. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46206644030). |
| #571 | `be9a0ff6595da0ce661b0b94ce051c09261d8a96` | 6/6 aprobado | CI posterior al squash de PR #78: Windows, macOS ARM64, Ubuntu, Race Detector, fuzzing e higiene de política. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46206644031). |

Los resultados históricos solo validan el SHA indicado. PR #66/#68/#70 se integraron tras CI #488/#526/#532; PR #71/#72 validaron integridad SQLite (#552/#553/#555); PR #75/#76 validaron delegaciones compartidas, `terminating` y candidato ausente (#560–#563). PR #78 corrigió reintentos de API y pasó #568/#571; las podas #49/#50/#51 aprobaron sus 14 tests y retiraron solo ramas integradas. PR #79 pasó 6/6 en #577/#578; PR #82 en #582/#583; PR #84 en #588/#589. El workflow #589 ejecutó el fuzz del grafo (70.144 casos, 47 interesantes nuevos) y el fuzz de auditoría (54.403 execs), ambos PASS. El PR #87 añade fuzzing del binding de campos del manifiesto; su CI específico pasó 6/6 en Windows/macOS/Ubuntu, Race Detector, política de ramas y fuzzing (run #46229436982). El CI post-squash sobre `main` aprobó 6/6 (run [46229608552](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46229608552)). La higiene post-merge aprobó sus 14 pruebas y eliminó la rama exacta de PR #87 (run #46229608577). Las podas #49–#55 aprobaron 14/14 tests y retiraron solo ramas ya integradas.

## 3. Objetivo inmediato: terminar M1.4 sin debilitar TUF

M1.4 entrega un catálogo de artefactos autenticado; no un instalador ni un supervisor de procesos. La implementación debe usar go-tuf v2.5.0 como autoridad criptográfica, mantener el modo estricto y no introducir un verificador de firmas propio.

**Hito integrado — PR #50:** `replayVerifiedGeneration` comparte el replay criptográfico de root, timestamp, snapshot, targets y roles delegados; `resolveTargetPath` usa el recorrido de go-tuf; `replayOfflineTargetMetadata` autentica las delegaciones desde `OfflineSnapshot`, sin red y sin confiar en `Parents`. Se aplica `expires <= referenceTime` de forma conservadora a metadata top-level y delegada. El commit integrado es `7a095c827e6312fa369da7702e8ecea8282b0924`; CI #429 pasó 6/6. PR #68 compone esta primitiva en el `OfflineCatalogVerifier` de metadata/descriptor; véase el hito PR #68.

### Cola activa, en este orden

1. **Completar la matriz adversarial del resolver offline de delegaciones.** PR #68 integra `LoadOfflineSnapshot`, replay root → timestamp → snapshot → targets → delegaciones y binding Artifact v1. PR #71/#72 añadió tres regresiones sobre relaciones persistidas en SQLite: reparentado a otro rol delegado válido (digest del manifiesto), relación borrada y ciclo (`ErrGenerationCorrupt`). PR #75 prueba el rol compartido firmado desde dos padres; PR #76 prueba `terminating` y fallo cerrado ante metadata candidata ausente. PR #79 añade dos variantes de integración firmada: `path_hash_prefixes` antes del glob y glob antes del prefijo, más un candidato con prefijo incorrecto. En ambos casos el updater oficial `GetTargetInfo` y el replay offline seleccionan el mismo primer rol válido y el target idéntico, sin red durante el replay. PR #82 cubre el árbol firmado `targets → team → osquery`: compara el target y el recorrido depth-first con el updater oficial al presupuesto exacto `maxDelegations=2`, y exige `ErrTargetDelegationLimitExceeded` con presupuesto 1. Ambos recorridos offline verifican cero tráfico de red. PR #84 agrega `FuzzResolveTargetPathBoundedDelegationGraphs` al CI: genera grafos acotados con ciclos, auto-referencias, múltiples padres/roles compartidos, rutas coincidentes/no coincidentes, `terminating`, targets presentes/ausentes y presupuestos variados. Verifica ausencia de panic, referencias solo a roles generados, límite de visitas `maxDelegations+1`, errores tipados y pertenencia del target al rol devuelto. El job ejecuta 10 s por campaña; en #589 recorrió 70.144 casos, encontró 47 entradas interesantes nuevas y terminó `PASS`. Queda extender el fuzz hacia árboles firmados completos y mayores anchura/profundidad, con combinaciones complejas de múltiples padres y delegaciones coincidentes; además, incorporar campañas para metadata firmada y snapshots SQLite. PR #87 añade `FuzzGenerationManifestDigestBindsCanonicalFields`: genera generaciones válidas acotadas, confirma que reordenar roles/padres conserva el digest y que cambiar repositorio, IDs, root, rol, versión, expiración, bytes, padres o pertenencia del conjunto altera el hash. El target corre 5 s/2 workers en CI. El fuzz de resolver y el de manifiesto cubren capas distintas; ninguno sustituye el fuzz de metadata firmada completa ni el de snapshots SQLite persistidos. El próximo paso es generar fixtures de generaciones comprometidas, mutar filas/relaciones/manifest/high-water de snapshots y exigir fallo cerrado/cero target ante cualquier corrupción; preservar el replay offline sin tráfico de red.
   - coincidencia por paths y path_hash_prefixes usando primitivas de go-tuf;
   - orden firmado de roles y recorrido depth-first pre-order;
   - prioridad exacta y orden de recorrido en grafos con más de una delegación coincidente (terminating ya está cubierto por PR #76);
   - detección de ciclos/roles repetidos y límites de delegaciones;
   - ampliar los fixtures de candidato ausente para múltiples niveles y límites de delegación (el primer candidato ausente no terminante ya está cubierto por PR #76);
   - coincidencia con `Updater.GetTargetInfo` sobre los mismos fixtures.

   **No confiar en `VerifiedRoleMetadata.Parents` como fuente de autoridad.** Es un hint persistido; el camino debe reconstruirse desde declaraciones de delegación autenticadas. Sin demostrar el camino completo, no se devuelve target.

2. **Completar la composición de bytes locales y fallback offline→online.** PR #89 añade `OfflineCatalogVerifier.VerifyInstalledArtifact`, que compone replay TUF/Artifact v1 con el `artifact.Resolver` local y devuelve `OfflineVerifiedArtifact` únicamente cuando firma, descriptor y bytes instalados coinciden. Prueba archivo correcto, ausente, bytes alterados, resolver ausente/inconsistente y ausencia de tráfico al servidor TUF. El resultado local es de instante puntual y no autoriza ejecución. **Pendiente:** conectar la API al composition root/consumidor real y diseñar fallback offline→online: descartar cualquier estado parcial y crear un updater online nuevo; nunca mezclar sesiones ni bajar la exigencia de tiempo/firmas. No descargar, instalar ni ejecutar desde el verificador.

3. **Completar confianza temporal de producción y modelo de deriva.** La policy (#53), Roughtime experimental (#63), high-water SQLite v3 (#66), `OfflineCatalogVerifier` (#68) y contrato de finalización `TimedEvidenceBatch` (#70) ya están integrados. `RoughtimeProvider` entrega intervalos proyectados hasta un marcador monotónico exacto; `FreshBatch` agrega solo tiempo posterior a ese marcador. Los proveedores que no implementan `TimedTrustedTimeBatchProvider` no pueden alimentar verificaciones TUF frescas. No volver a sumar la latencia de adquisición. Faltan testigos/operadores reales independientes provisionados fuera de banda, vectores oficiales/interoperabilidad, rotación/revocación autenticada, backoff durable y composition root online mediante API soportada. **Siguiente trabajo temporal:** definir un límite de deriva documentado y configurable (`phi`) separado de (a) incertidumbre protocolar, (b) edad máxima de la muestra y (c) tiempo monotónico transcurrido; no inventar un ppm por defecto. Evaluar fuentes/capacidades reales por plataforma y cómo medir o aprovisionar ese límite. NTS sigue pendiente. Sin lote fresco válido, devolver `TrustedTimeUnavailable`; nunca usar UTC local ni high-water histórico como fallback. No usar `UnsafeSetRefTime` ni `UnsafeLocalMode`.

4. **Cerrar resiliencia física y composición de diagnósticos.** PR #57 añadió locks interproceso y recuperación de stages; PR #59 conectó diagnósticos selectivos; PR #65 demostró rollback de journal por VFS, incluida `SQLITE_FULL` simulada. Falta composition root del logger y pruebas físicas de ENOSPC real, apagado/corte eléctrico y recuperación sobre sistemas de archivos representativos. Restaurar una imagen antigua completa del disco puede retroceder el high-water; sin TPM/contador monotónico o witness externo no se promete anti-rollback fuerte.

5. **Completar bootstrap y gobernanza de la root de producción.** Definir el canal independiente de enrolamiento, pin, threshold, custodios, rotación, revocación, recuperación ante compromiso y actualización autenticada del root. Un root bootstrap de laboratorio no equivale a distribución productiva. No guardar claves privadas de producción en el repositorio.

6. **Auditoría final de dependencias y aceptación M1.4.** Revisar SBOM, avisos, licencias y dependencias transitivas go-tuf/Sigstore; mantener CI multiplataforma, Race Detector, fuzzing e higiene sobre el SHA exacto. Solo entonces proponer cerrar M1.4 y habilitar consumo desde M1.5. El catálogo nunca ejecutará por sí mismo un binario.

## 3.1. Preparación de M1.5 — supervisor de procesos

M1.5 sigue abierto y ningún perfil puede iniciar procesos. Ya están integradas cuatro piezas preparatorias:

1. **Contrato declarativo y límites (base previa):** ProcessProfile impone read_only, sin elevación, idempotencia, direct_argv, sin red, argumentos fijos, límites de tiempo/salida y exit codes declarados.
2. **Captura segura de salida (PR #91):** OutputCapture conserva un máximo por stream, sigue drenando al exceder el límite y notifica LimitReached; ValidateCapturedOutput valida none/text/JSON/JSONL con strictjson. CI del PR y post-merge 6/6 (runs [46287839415](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46287839415), [46288084689](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46288084689)).
3. **Identidad de archivo (PR #94):** Resolver.Revalidate vuelve a verificar SHA-256/tamaño bajo la misma raíz y exige os.SameFile, rechazando reemplazos con bytes idénticos. CI del PR y post-merge 6/6 (runs [46289866819](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46289866819), [46290066105](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46290066105)).
4. **Transferencia de confianza hasta supervisor (PR #98):** OfflineVerifiedArtifact ahora es opaco, se emite solo mediante OfflineCatalogVerifier junto al *artifact.Resolver concreto y conserva en privado metadata TUF, descriptor, ResolvedArtifact y resolver. Revalidate() devuelve RevalidatedOfflineArtifact, también opaco, manteniendo juntas ambas capas de evidencia. supervisor.NewProcessPreflight(profile, verified) comprueba el perfil read-only, artifactId, versión y SO/arquitectura; revalida antes de devolver ProcessPreflight. ProcessPreflight.RevalidateBeforeLaunch() permite repetir la operación justo antes del futuro inicio. CI del PR y post-merge 6/6 (runs [46293260236](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46293260236), [46293494503](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46293494503)); la higiene post-merge también pasó.

Los valores compuestos son opacos: getters entregan copias por valor, por lo que cambiar una copia no cambia los tokens internos. ProcessPreflight no es un permiso, no contiene una función de lanzamiento y no crea procesos. Todos los checks son puntuales; **la ventana TOCTOU entre la última revalidación y CreateProcess/execve aún existe**.

### Próximas puertas de M1.5

1. **Resolver el lanzamiento ligado al mismo archivo por sistema operativo.** Diseñar y probar la estrategia Windows/macOS/Linux para evitar que la ruta cambie después de validar. No dar por equivalente os.SameFile a ejecutar por handle; establecer la garantía real que permite cada API y fallar cerrado donde no pueda sostenerse.
2. Implementar el runner solo después de la puerta anterior: ruta absoluta gestionada, argv tipado sin shell/PATH, entorno mínimo, directorio privado y stdin cerrado/no heredado.
3. Aplicar timeout, cancelación y exceso de salida al árbol completo: Windows Job Objects antes de reanudar; Unix grupos/sesiones y terminación escalonada.
4. Asociar cada invocación a IDs de acción/intervención y registrar descriptor/hash, procedencia TUF, revisión de tiempo, perfil/versiones, argumentos sanitizados, duración, exit code, salida acotada y causa de terminación.
5. Probar carrera de reemplazo, hijos sobrevivientes, pipe que no cierra, salida infinita, timeout, cancelación, kill abrupto y recuperación en Windows/macOS/Linux; incluir pruebas de que ningún perfil no autenticado o desparejado llega a la creación del proceso.

**No integrar ni habilitar osquery como ejecutable** hasta completar esas puertas y una prueba end-to-end en laboratorio. El fixture actual sigue siendo un ejemplo de contrato, no una release de producción autenticada.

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
- **Pruebas de fallos del trust store SQLite:** PR #65, merge commit `313e1bff5f8e8144070149f175247d468a9fe53c`, CI #478 6/6 sobre head `19516b8127f17e957b4077acd46a81866672b908`. VFS de prueba inyecta fallos de escritura/sync del journal y demuestra rollback atómico, también ante `SQLITE_FULL`; `Open()` de producción sigue usando VFS del SO, journal DELETE y `synchronous=FULL`. No sustituye ENOSPC físico ni corte eléctrico. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46197896825).
- **High-water temporal persistente SQLite v3:** PR #66, merge commit `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`, CI #488 6/6 sobre head `141fc12038fafc685cae63d9a517283bdf03e9f0`. Migra v2→v3 sin convertir timestamps locales antiguos, persiste `LastAcceptedTrustedTime` con procedencia/digest y revisión compare-and-swap, impide retroceso y lo incorpora al `OfflineSnapshot`. No conecta todavía provider/policy/store con TUF ni aporta un ancla anti-rollback externa. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46198870628).
- **Verificador offline de metadata TUF y binding Artifact v1:** PR #68, merge squash `a1536c8fa21b610ce392bd3bebbef8217d7c3221`, CI #526 6/6 sobre head `9d9bc0d0224f166e30a8534edfeeeb48b0195672`. Integra `OfflineCatalogVerifier`, snapshot SQLite, lock interproceso, replay criptográfico de root/timestamp/snapshot/targets/delegaciones y comparación del descriptor Artifact v1 completo. Recibe `FreshBatch` externo de un solo uso; la capa de adquisición puede usar red, pero el verificador no consulta el repositorio por HTTP/DNS/sockets. El lote se envejece con reloj suspend-aware en Linux/macOS/Windows. Devuelve `OfflineVerifiedTarget` de metadata/descriptor, no confirma bytes locales ni autoriza ejecución: `artifact.Resolver` debe verificar el archivo antes de uso. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46201548214).
- **Regresiones de integridad de delegaciones persistidas:** PR #71, merge squash `9d5b894b554ffafdc9b4032c270e7a19bfc314d8`; PR #72 corrigió el formato Go 1.27, merge squash `db822895b3e4609650040e23b05ae115796cfe21`. Tres casos validan reparentado hacia otro rol delegado válido (el manifiesto debe detectar el cambio), eliminación de una relación y creación de ciclo (ambos deben fallar con `ErrGenerationCorrupt`). CI #553 pasó 6/6 sobre el head de PR #72 y CI #555 pasó 6/6 sobre el `main` post-squash. No cambió código de producción ni esquema SQLite. [PR #71](https://github.com/JavierGrecco/SOPTRAZ/pull/71) · [PR #72](https://github.com/JavierGrecco/SOPTRAZ/pull/72) · [CI #555](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204595153).
- **Replay offline de delegaciones compartidas y límites signed:** PR #75, merge squash `70990f64fddf6ffe6c819da1e8ff66927c9579a8`, CI #560 y #561 6/6. Un rol `shared` firmado está delegado por `left` y `right`; como no contiene el target, el flujo offline debe recorrer ambas rutas y terminar en `ErrTargetPathNotFound`, con HTTP cerrado y cero nuevas solicitudes. Solo cambia tests/fixtures.
- **Semántica `terminating` y candidato ausente en replay firmado:** PR #76, merge squash `0eaae329fd07467657a6e3ef55e892adcc5779e9`, CI #562 y #563 6/6. Un primer rol `terminating` vacío bloquea un candidato posterior que sí contiene el target (`ErrTargetPathNotFound`); un primer candidato no terminante cuyo metadata falta falla cerrado (`ErrTargetDelegationUnavailable`) en vez de saltar al siguiente. HTTP cerrado y cero nuevas solicitudes. Solo cambia tests/fixtures.
- **Fuzzing continuo del resolver de delegaciones TUF:** PR #84, merge squash `17bc4dbee2d0e395bbe5a1389672acf72b088ae8`; CI #588/#589 6/6. `FuzzResolveTargetPathBoundedDelegationGraphs` genera grafos de hasta seis roles, con ciclos/auto-referencias, múltiples padres, `terminating`, rutas que coinciden/no coinciden y distintos presupuestos. Invariantes: sin panic, el loader solo recibe roles existentes, visitas acotadas por `maxDelegations+1`, errores tipados y target perteneciente al rol seleccionado. El workflow mantiene dos campañas de 10 s (audit y catálogo); en #589 el catálogo recorrió 70.144 casos y halló 47 entradas interesantes nuevas sin fallos. No usa red ni modifica producción.
- **Delegación firmada anidada y presupuesto de profundidad:** PR #82, merge squash `19c8fa1464beb9fee99534901c4d995fbc5622f9`; CI #582 y #583 6/6. El árbol `targets → team → osquery` coincide con go-tuf en rol, `TargetFiles` y orden depth-first con `maxDelegations=2`; con presupuesto 1 se exige `ErrTargetDelegationLimitExceeded`. Ambos casos cierran servidor(es) antes del replay y comprueban cero solicitudes nuevas. Solo tests/fixtures.
- **Path-hash prefixes y orden firmado frente al updater oficial:** PR #79, merge squash `9937e52667a2bb8a5158b2bd9794d3f24ebb3ff6`; CI #577 6/6. Dos variantes signed configuran primero el rol por prefijo y luego el glob, y viceversa; un prefijo incorrecto se ignora. `Updater.GetTargetInfo` y el replay offline eligen el mismo primer candidato válido y producen el mismo `TargetFiles`; el servidor se cierra antes del replay y no aumenta el contador HTTP. Solo tests/fixtures, sin cambios de producción.
- **Contrato temporal de finalización exacta y no doble conteo:** PR #70, merge squash `dd9780ac7f71cf967704865e03af77f012027ced`, CI #532 6/6 sobre head `bb0c1108982f0389db0ae6984cc7b73745db70ad`. `TimedEvidenceBatch` conserva un marcador monotónico privado y no serializable; `RoughtimeProvider` proyecta sus intervalos hasta ese punto y `FreshBatch` amplía solo el extremo superior por el tiempo suspend-aware posterior. Se rechazan proveedores sin marcador explícito para consumo TUF; `ObserveBatch` continúa disponible para uso directo. No cambia esquema SQLite ni política de incertidumbre. [Run](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46203304206).

- **Fuzzing de vinculación del manifiesto de generación SQLite:** PR #87, merge squash `0963d61e450a09e1424695e90fb2ce39ec82782c`; CI del PR 6/6 sobre SHA `2a888bd50e4960e66acacd94d4672c6070f3edc1` (run [46229436982](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46229436982)). Comprueba invariancia frente al orden canónico y sensibilidad a cambios de cada campo que debe quedar ligado al digest; el fuzz target acota entradas a 256 bytes y ejecuta 5 s/2 workers en CI. Solo tests/CI; no cambió el código productivo ni el esquema. El CI post-squash sobre `main` queda registrado por separado cuando finalice.

- **Composición de verificación TUF offline + bytes instalados:** PR #89 añade `VerifyInstalledArtifact` y `OfflineVerifiedArtifact`. El método exige `FreshBatch`, completa el replay firmado y el binding Artifact v1 antes de verificar la copia local bajo raíz confinada. Devuelve resultado vacío ante archivo ausente, hash incorrecto, resolver ausente o resultado inconsistente; conserva el high-water temporal ya aceptado, porque un fallo del archivo no invalida evidencia temporal válida. Las pruebas de archivo real utilizan fixture firmado Linux/amd64; las pruebas sin dependencia de plataforma corren también en Windows/macOS. La salida no autoriza ejecución y exige revalidación justo antes de cualquier futuro `CreateProcess`.
- **Primera pieza del supervisor M1.5 — captura de salida acotada:** PR #91, squash `a20b3900683b5c4b44b2ed87cddb1914fce69671`. Integra `OutputCapture` y `ValidateCapturedOutput`, límites de memoria por stream, señal de exceso sin dejar de drenar, copias desacopladas y parsing estricto de text/JSON/JSONL. Añade fuzz `FuzzValidateCapturedOutputDoesNotPanic` al CI permanente. CI del PR y post-merge `main` aprobaron 6/6 (runs #46287839415 y #46288084689), incluidos Windows/macOS/Ubuntu, Race Detector y cinco campañas de fuzz. No crea ni ejecuta procesos; M1.5 sigue abierto.

- **Revalidación de identidad del artefacto antes de ejecutar:** PR #94, squash `e9ddcfec3cb528d7c08d0c7b66a019651303c0bf`. `ResolvedArtifact` conserva identidad de filesystem y snapshot privado; `Resolver.Revalidate` vuelve a verificar el descriptor y rechaza sustitución same-byte, resultados fabricados, de otro resolver o modificados. CI del PR y post-merge aprobaron 6/6 (runs #46289866819 y #46290066105), incluida la matriz Windows/macOS/Ubuntu, Race Detector, cinco campañas de fuzz e higiene. No crea procesos y no elimina por sí solo la ventana TOCTOU hacia `CreateProcess`/`execve`.

- **Fixture determinista de fallback Roughtime UDP→TCP:** PR #96, squash `a791e4eb5205c22b6e43df26f28f92466c95fe77`. Reserva un socket UDP silencioso en el mismo puerto que el servidor TCP para que el test observe timeout y fallback, sin exponerse a datagramas de procesos ajenos. Corrige la falla del Race Detector en `TestRoughtimeProviderFallsBackToTCPWhenUDPDoesNotRespond`; no cambia provider ni política criptográfica. CI del PR pasó 6/6 (run #46290897922) y la higiene pasó 14/14 (run #46291107023); CI post-merge está en curso (run #46291107036).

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
