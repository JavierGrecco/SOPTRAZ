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

### Verificación offline de metadata TUF (PR #68)

- Preparar `FreshBatch` fuera del verificador y comprobar que el objeto es opaco, no serializable y de un solo uso; copias del valor no deben permitir una segunda evaluación.
- Verificar que el marcador monotónico se capture antes de iniciar la consulta al proveedor, que incluya su latencia y que solo amplíe el extremo superior del intervalo.
- Probar los relojes de plataforma que incluyen suspensión: Linux `CLOCK_BOOTTIME`, macOS `mach_continuous_time` y Windows el origen monotónico del runtime Go 1.27.4 (`_INTERRUPT_TIME`); plataformas no soportadas deben fallar cerrado.
- Comprobar que `OfflineCatalogVerifier` no recibe un provider ni abre HTTP/DNS/sockets; la obtención de `FreshBatch` puede requerir red y debe probarse como paso separado.
- Verificar lock compartido con el updater online, snapshot estable, commit CAS del high-water, regresión/no progreso, expiración en el límite, delegaciones, bootstrap root y binding Artifact v1.
- Distinguir metadata/descriptor autenticados de bytes locales comprobados: el `OfflineVerifiedTarget` no es prueba de que el archivo exista, sea íntegro o esté autorizado para ejecución.
- Ampliar la matriz adversarial para roles delegados ausentes, ciclos/profundidad, metadata alterada, root pin/rotación/equivocation, snapshot concurrente, batch expirado/reutilizado y proveedor temporal no disponible.
- Mantener separadas las pruebas VFS/`SQLITE_FULL` de los ensayos físicos de ENOSPC, corte de energía, suspensión real e imagen antigua del disco.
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
