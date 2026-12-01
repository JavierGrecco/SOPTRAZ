# Estrategia de calidad y pruebas

## Principios

- Una rutina no termina porque el comando devuelve código cero.
- Cambios pequeños se prueban antes de integrar.
- Cada módulo tiene pruebas unitarias y de contrato.
- Reparaciones primero en VMs/laboratorio.
- Compatibilidad declarada por SO, versión y arquitectura.
- Toda falla genera evidencia reproducible.

## Niveles

1. Formato y análisis estático.
2. Pruebas unitarias.
3. Pruebas de contratos.
4. Integración con simuladores/fixtures.
5. Flujo completo de intervención.
6. Seguridad: permisos, argumentos, paths, secretos e integridad.
7. Compatibilidad por plataforma.
8. Resiliencia: timeout, cancelación, pérdida de red, cuota y reintento.
9. Offline.
10. Recuperación tras interrupción/rollback.

## Operaciones peligrosas

No ejecutar automáticamente en runners operaciones de borrado, particionado, reparación destructiva, firmware o cambios de arranque. Usar VMs, discos virtuales y simuladores.

Cada procedimiento mutante requiere detección de objetivo, confirmación de dispositivo/volumen, fixture de respaldo, resultado esperado, prueba de recuperación y auditoría.

## Diagnóstico/IA

- Fixtures de incidentes conocidos.
- Evidencia citada por hallazgo.
- Hechos separados de hipótesis.
- Medición de falsos positivos/negativos.
- Output JSON validado.
- Recomendaciones limitadas a acciones registradas.
- Pruebas de prompt injection en logs y salidas.
- IA nunca amplía permisos.

## Persistencia de confianza TUF y tiempo

- Verificar migraciones SQLite con fixtures de cada versión soportada y demostrar que timestamps de pared históricos no se convierten en evidencia autenticada.
- Probar compare-and-swap, escritores obsoletos, no-retroceso, triggers SQL, JSON estricto/canónico, digest, reapertura y snapshot consistente del high-water temporal.
- Inyectar fallos de escritura/sync del rollback journal mediante VFS de prueba y comprobar rollback completo; etiquetar por separado `SQLITE_FULL` simulado, ENOSPC físico y pérdida real de energía.
- No tratar una base restaurada desde una imagen antigua como resistente a rollback externo: la limitación debe probarse y documentarse.

### Verificador offline TUF y FreshBatch (PR #68)
- Probar `TimedTrustedTimeBatchProvider`: el marcador monotónico debe quedar entre el inicio y el retorno de la llamada; un proveedor que solo implemente `ObserveBatch` se rechaza antes de ejecutarse cuando se solicita `FreshBatch`.
- Demostrar que el RTT/latencia y la proyección interna del proveedor quedan contabilizados exactamente una vez. El proveedor proyecta ambos límites hasta `TimedEvidenceBatch.completedAtNanos`; `FreshBatch` solo avanza el límite superior por el tiempo posterior. Verificar que el límite inferior no se mueve durante ese envejecimiento.
- Probar marcadores anteriores al inicio, posteriores al retorno, reloj suspend-aware fallido/retrocedido, lote vacío, consumo doble y demora posterior al proveedor; asegurar que ninguna ruta de compatibilidad invente un instante de finalización.
- La deriva máxima de frecuencia (`phi`) y la edad máxima de observación deben mantenerse como dimensiones separadas de `MaximumUncertainty`. No convertir tests de latencia ni los contadores suspend-aware en una garantía de estabilidad de frecuencia; hasta que exista un límite documentado/provisionado, no inventar un ppm por defecto.

- Probar `OfflineCatalogVerifier` con bootstrap independiente, snapshot SQLite consistente, root-chain consecutiva y delegaciones firmadas; manipular relaciones `Parents` persistidas no debe cambiar la autoridad ni permitir saltar un rol candidato.
- `TestLoadOfflineSnapshotRejectsTamperedPersistedDelegationEdges` debe conservar tres regresiones de almacenamiento: reparentar a otro rol delegado válido (el digest del manifiesto detecta el cambio), borrar una relación y crear un ciclo (el loader devuelve `ErrGenerationCorrupt`). El fixture debe crear/cargar antes una generación válida, retirar el trigger de inmutabilidad solo dentro del test y confirmar que la mutación afectó exactamente una fila. Estos tests prueban integridad de `OfflineSnapshot`/manifiesto; la autoridad TUF continúa dependiendo del replay de metadata firmada.
- `TestReplayOfflineTargetMetadataRevisitsSharedRoleFromEachSignedParent` debe conservar un grafo firmado `targets → left/right → shared`; el rol `shared` sin target se valida/recorre desde ambas rutas antes de `ErrTargetPathNotFound`. El fixture debe cerrar el servidor antes de replay y comprobar que no aumentan las solicitudes.
- `TestReplayOfflineTargetMetadataHonorsSignedTerminatingDelegation` debe impedir fallback a un segundo candidato que sí contiene el target cuando el primer rol firmado es `terminating`; el resultado esperado es `ErrTargetPathNotFound`, aun si la metadata del candidato posterior no está cargada localmente.
- `TestReplayOfflineTargetMetadataFailsClosedForMissingSignedCandidate` debe devolver `ErrTargetDelegationUnavailable` cuando el primer candidato no terminante está en la delegación/snapshot firmado pero falta en la generación local, aunque un candidato posterior contenga el target. No saltar candidatos necesarios ni usar red como fallback dentro del verificador.
- `TestReplayOfflineTargetMetadataMatchesGoTUFPathHashPrefixesAndSignedOrder` debe mantener dos fixtures TUF firmados: (a) el candidato `path_hash_prefixes` antes del glob; (b) el glob antes del prefijo hash. En ambos, una delegación con prefijo que no coincide precede a los dos candidatos válidos y no debe cargarse. El updater oficial `GetTargetInfo` y `replayOfflineTargetMetadata` deben seleccionar el mismo primer rol válido y devolver `TargetFiles` idénticos. Cerrar servidor(es) antes del replay offline y comprobar que no se generan solicitudes nuevas.
- `TestReplayOfflineTargetMetadataMatchesGoTUFWithNestedDelegations` debe usar metadata firmada para el árbol `targets → team → osquery → target`; el updater oficial y el replay offline deben conservar/recorrer los roles en preorden y producir `TargetFiles` idénticos. Con `maxDelegations=2` se debe resolver el target; el fixture cierra los servidores antes del replay y verifica que no aumenten las solicitudes.
- `TestReplayOfflineTargetMetadataFailsWhenNestedDelegationBudgetIsTooSmall` debe usar el mismo snapshot firmado con `maxDelegations=1` y exigir `ErrTargetDelegationLimitExceeded`, sin abrir red ni saltar el nivel delegado intermedio.
- `FuzzResolveTargetPathBoundedDelegationGraphs` debe mantenerse en el job continuo de fuzzing: genera hasta seis roles con ciclos/auto-referencias, múltiples padres, roles compartidos, rutas coincidentes/no coincidentes, delegaciones `terminating`, targets presentes/ausentes y presupuestos variados. Invariantes: el loader solo recibe roles generados; las visitas no superan `maxDelegations+1`; solo se aceptan errores tipados `ErrTargetPathNotFound` o `ErrTargetDelegationLimitExceeded`; un éxito apunta al target del último rol visitado y no registra ciclos en su propio camino. La campaña dura 10 s con dos workers; el job de CI ejecuta también el fuzz de normalización de auditoría. El fuzz es del resolver puro/sintético y complementa —no sustituye— los fixtures TUF firmados ni el fuzz futuro de snapshots y metadata autenticada.
- Verificar que el método offline no abra HTTP, DNS ni sockets al repositorio. La adquisición del `FreshBatch` es una etapa externa y puede requerir red; no mezclar sus resultados parciales con la consulta local.
- Probar ausencia/lote vacío, consumo doble, provider fallido, vencimiento durante espera, retroceso frente al high-water y límites de incertidumbre; nunca usar reloj de pared ni `LastAcceptedTrustedTime` como evidencia fresca.
- Validar que el lote envejece con contadores suspend-aware en Linux (`CLOCK_BOOTTIME`), macOS (`mach_continuous_time`) y Windows (`_INTERRUPT_TIME`/runtime Go); las pruebas automatizadas de avance no sustituyen una prueba manual de suspensión real del equipo.
- Probar el descriptor Artifact v1 completo (ID, versión, SO, arquitectura, licencia, origen, ruta, tamaño y SHA-256) contra `custom` TUF firmado. Probar por separado `artifact.Resolver` con archivo ausente, symlink, reemplazo concurrente, plataforma incorrecta, longitud y hash incorrectos.
- Confirmar que `OfflineVerifiedTarget` no se interpreta como bytes locales verificados ni autorización de ejecución. La descarga/instalación/ejecución permanece fuera del verificador y bajo las puertas M1.5.

## Auditoría

- Verificar secuencia, actor, previousHash, hash y cabecera final.
- Rechazar cambios y borrados SQL ordinarios de eventos.
- Probar detección de alteración del JSON, del hash indexado y de truncamiento.
- Rechazar claves JSON duplicadas en todos los niveles y bytes UTF-8 inválidos antes de canonicalizar; probar idempotencia del normalizador con fuzz seeds.
- Probar concurrencia de escritores y persistencia tras cerrar/reabrir la base.
- No confundir hash chain local con almacenamiento WORM; checkpoints externos firmados se probarán por separado.
- Ejecutar fuzzing acotado del normalizador JSON en CI y conservar los casos interesantes como corpus reproducible cuando se confirme una regresión.

## Analítica Python

- Fixtures JSON compartidos.
- Pruebas determinísticas y tolerancias justificadas.
- Datos límite/incompletos.
- Golden datasets no sensibles.
- Una sola implementación por modelo.
- Comparación con baselines.

## CI

Compilar/probar Go en runners Windows, macOS y Linux; ejecutar go vet, Race Detector y fuzzing acotado del normalizador JSON en Linux. La suite ordinaria ejecuta siempre los seeds de fuzz; el job dedicado agrega una corrida de 10 segundos sin caché. Ampliar los jobs al incorporar UI, Python y empaquetado.

## Auditoría de CI

El inventario de ejecuciones fallidas, sus causas raíz y las evidencias externas consultadas se mantiene en [Revisión de fallos de CI](ci-failure-review.md). CI debe ejecutar `go mod tidy -diff` y `go mod verify` además del formato, vet, pruebas multiplataforma y Race Detector.
