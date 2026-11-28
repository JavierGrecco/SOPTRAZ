# Modelo de persistencia, anti-rollback y recuperación del catálogo TUF

- Estado: root-chain, generaciones, captura/replay online, locks interproceso, rutas seguras, high-water temporal SQLite v3, `OfflineCatalogVerifier` y contrato temporal de finalización exacta integrados en `main` (PR #22, #23, #25, #27, #29, #55, #57, #66, #68 y #70). PR #65 añade inyección determinista de fallos VFS del rollback journal y pruebas de rollback/SQLITE_FULL. La activación productiva, provisión de tiempo confiable, composición temporal del updater online y pruebas físicas de durabilidad siguen pendientes.
- Fecha: 2026-11-28
- Relacionado: ADR-0015, ADR-0017, Issue #5 (M1.4), Issue #4 (M1.5).
- Alcance: metadata de confianza y caché del catálogo; no targets ejecutables.

## 1. Resumen

SOPTRAZ ya cuenta con una primera capa online de TUF basada en el `updater.Updater` oficial de go-tuf v2.5.0. El cliente recibe un `TrustAnchor` previamente fijado, resuelve roles delegados, verifica el descriptor artifact v1 y no descarga ni ejecuta el binario.

El contrato de generaciones SQLite está conectado al `TUFClient`: después de resolver un descriptor, el cliente captura bytes originales aceptados por go-tuf, los compara con su estado confiable, reproduce la cadena con `trustedmetadata` y activa el conjunto en una transacción. PR #29 agrega un workspace privado por refresh; al iniciar un updater persistente, copia allí los roles de la generación activa solo si su root coincide con la raíz durable actual. El updater oficial sigue el flujo online y vuelve a validar la caché; ante un error se elimina el stage candidato y permanece la generación SQLite anterior. `Close()` elimina el workspace en cierres ordenados. PR #68 compone además una consulta de metadata offline sobre el snapshot persistido; no reemplaza el updater online ni demuestra por sí sola la integridad del archivo instalado.

El diseño separa cuatro propiedades que no son equivalentes:

1. **Autenticidad:** firmas, thresholds, hashes y delegaciones TUF prueban quién autorizó metadata/targets.
2. **Consistencia:** timestamp, snapshot y targets enlazan la vista del repositorio, evitando mezclar metadata de generaciones diferentes.
3. **Persistencia local:** la última generación completamente verificada se conserva de manera transaccional y se recupera tras cierre/reinicio.
4. **Anti-rollback fuerte:** recordar versiones superiores evita retroceder mientras ese recuerdo permanece intacto. Si un atacante restaura una imagen completa del disco que contiene tanto la caché como ese recuerdo, el estado local por sí solo no puede demostrar que fue retrocedido.

El núcleo de verificación offline está integrado por PR #68, pero no se activa por defecto ni se declara cerrado M1.4: siguen pendientes el provisionamiento de fuentes temporales de producción, el composition root y la gobernanza bootstrap/custodia.

## 2. Hechos actuales del código y de TUF

### 2.1 SOPTRAZ hoy

- `NewTUFClient` recibe un `TrustAnchor` ya fijado; no hace bootstrap de una raíz desconocida.
- `NewPersistentTUFClient` (PR #23, integrado) recibe un almacén SQLite abierto, registra el origen/pin y reproduce la cadena histórica desde el root bootstrap inmutable con `trustedmetadata.UpdateRoot` antes de crear el updater online.
- En modo persistente, un transporte captura únicamente respuestas `N.root.json` del mismo origen y reenvía exactamente esos bytes al fetcher de go-tuf. La capa catalog verifica de nuevo el prefijo y exige que su versión final coincida con la versión aceptada por el updater oficial antes del commit SQLite.
- Los roots validados se comprometen aun cuando una etapa posterior del refresh falle; el updater queda invalidado y una nueva instancia puede continuar desde el root durable. El constructor legacy `NewTUFClient` conserva el comportamiento de persistencia solo en memoria.
- El cliente crea el `Updater` oficial, ejecuta un refresh online, usa HTTPS excepto loopback explícito de tests y desactiva redirects.
- Las llamadas a `Updater` se serializan; la librería no es segura para concurrencia y permite un único `Refresh()` por instancia.
- Un refresh fallido invalida la instancia del updater en memoria para que la aplicación no continúe consultando metadata vieja de esa instancia.
- PR #20 conserva también el último root que go-tuf dejó verificado como base de los refreshes siguientes dentro del mismo proceso. Si el refresh falla después de una rotación, el updater queda invalidado para consultas, pero la raíz verificada se conserva en memoria. No sobrevive todavía a reinicios ni a la recreación de la aplicación.
- El updater puede persistir archivos de metadata en el directorio de caché. La implementación oficial escribe cada metadata mediante archivo temporal, cierra, renombra y relee para comparar bytes. Esto protege la escritura individual frente a truncamiento lógico, pero no equivale a una transacción única de todo el conjunto root/timestamp/snapshot/targets/delegaciones ni documenta por sí solo una garantía de durabilidad frente a pérdida súbita de energía.
- El esquema SQLite v3 conserva las generaciones inmutables, metadata por rol/delegación, high-water de roles y `active_generation` que introdujo PR #25; PR #66 añade `trusted_time_state` por repositorio para el último intervalo temporal aceptado y su procedencia. PR #27 conecta `TUFClient` con el store: tras `ResolveDescriptor` exitoso, compara los bytes originales de la caché con los objetos confiables en memoria, revalida con `trustedmetadata` y compromete la generación. PR #29 añade staging privado por intento y rehidrata desde SQLite solo si la root coincide. PR #68 consume `LoadOfflineSnapshot` para el replay local de metadata; no cambia el esquema SQLite ni convierte el trust store en autoridad criptográfica. La limpieza de stages y exclusión entre procesos están integradas mediante PR #57; los fallos físicos y el anti-rollback externo siguen pendientes.

### 2.2 Reglas del protocolo

El flujo TUF requiere metadata firmada por los roles correctos, versiones monotónicas, expiración, hashes y tamaños enlazados entre timestamp, snapshot y targets. El cliente debe persistir metadata aceptada. La expiración ayuda a detectar metadata congelada, pero solo limita la ventana de frescura: no equivale a conocer el estado remoto actual cuando el equipo está desconectado.

La rotación de root debe ser consecutiva: cada root siguiente es verificado contra el root confiable anterior y contra el threshold del nuevo root. SOPTRAZ ya tiene un test de integración del updater oficial que cubre el salto v1→v2 con ambos thresholds y rechaza una rotación sin firma de la raíz anterior.

## 3. Modelo de amenazas

### Protecciones que TUF más el store local pueden ofrecer

- Alteración de metadata sin claves autorizadas: rechazada por firmas, hashes y schemas TUF.
- Mezcla de snapshot/targets de repositorios o generaciones distintas: rechazada por hashes/versiones enlazadas.
- Reproducción de una versión anterior mientras el high-water confiable permanece intacto: rechazada por versiones monotónicas.
- Metadata vencida o congelada más allá de su expiración: rechazada.
- Interrupción durante la preparación de una actualización: la generación anterior confirmada permanece disponible si la nueva todavía no fue comprometida.
- Corrupción parcial de un archivo/registro: checksum, verificación TUF y validación del manifiesto deben fallar de manera cerrada.

### Riesgos que no se resuelven únicamente en el mismo disco

- Restaurar un backup antiguo que incluya a la vez metadata, high-water marks, base local y claves/software de la aplicación.
- Retroceder el reloj del sistema para hacer parecer vigente metadata expirada, cuando no hay una fuente temporal confiable.
- Comprometer el sistema operativo con privilegios suficientes para modificar el almacén y su proceso de validación.
- Comprometer las claves de firma del repositorio por encima de sus thresholds.

SOPTRAZ no debe afirmar que un registro SQLite, un HMAC almacenado en el mismo equipo o un hash chain por sí solos impiden la restauración integral de una imagen de disco antigua. Un secreto local también puede restaurarse junto con el backup que lo contiene.

### Niveles de assurance a informar

| Nivel | Ancla anti-rollback | Garantía declarable |
|---|---|---|
| Local | High-water state en el almacén protegido de SOPTRAZ | Detecta retroceso si el almacén vigente se conserva; no detecta restauración integral del mismo disco |
| Hardware | Contador/estado monotónico protegido por plataforma cuando exista soporte comprobable | Puede detectar restauración del disco por debajo del valor anclado; depende de soporte, provisionamiento, permisos y pruebas del dispositivo |
| Externo | Witness remoto/HUB o servicio de transparencia con último estado visto | Puede detectar retroceso respecto del último checkpoint externo conocido; requiere conectividad en el momento de consultar/confirmar |

La falta de un ancla de hardware o externa no debe disfrazarse como anti-rollback fuerte. El reporte debe nombrar el nivel real y la limitación.

## 4. Persistencia por generaciones

### 4.1 Staging aislado implementado para el flujo online (PR #29)

Cada refresh persistente trabaja sobre un directorio temporal privado creado bajo la raíz local de caché. Se inicializa con los roles de la generación activa de SQLite solo cuando el root version/hash coincide con la root durable actual; si no hay generación compatible, comienza vacío. `UpdaterConfig.LocalMetadataDir` apunta al stage, por lo que el updater oficial de go-tuf escribe allí y no altera la carpeta base ni el snapshot comprometido. El flujo sigue siendo online: go-tuf valida la metadata local y consulta el repositorio remoto según el protocolo normal.

Si la inicialización o el refresh falla, el stage de ese intento se descarta y la generación activa anterior no cambia. `TUFClient.Close()` elimina el workspace en un cierre ordenado. Una caída abrupta puede dejar un directorio `.soptraz-tuf-stage-*` huérfano. PR #57 integra lock nativo por repositorio y limpieza selectiva bajo exclusividad; la prueba de proceso muerto confirma liberación del lock y recuperación del stage. La materialización desde SQLite no habilita `UnsafeLocalMode` ni consultas offline.

- Un solo escritor por repositorio, protegido por lock de proceso y coordinación entre instancias.
- Staging en el mismo volumen del store para que los movimientos de archivos no crucen volúmenes.
- Límite de bytes y cantidad de metadata antes de materializar.
- Nombres de roles normalizados, sin traversal ni nombres de archivo arbitrarios.
- No permitir symlinks/reparse points, archivos especiales ni directorios controlados por usuarios no confiables.
- Si falla refresh, verificación, delegación solicitada, escritura o lectura posterior, se descarta staging y se conserva la generación anterior.
- La generación nueva no se considera aceptada solo porque `Refresh()` retorne éxito: para los targets delegados que la aplicación va a usar, debe haberse ejecutado `GetTargetInfo()` y completado la cadena de delegación correspondiente.

### 4.2 Registro de generación

Cada generación comprometida por `CommitGeneration` tiene un manifiesto SHA-256 determinista sobre repositorio, IDs, root, roles, versiones, expiración, bytes y relaciones padre/hijo. PR #27 suministra esos roles desde la caché del updater oficial únicamente después de compararlos con el estado confiable y reproducir la cadena con `trustedmetadata`. El manifiesto cubre:

- `repository_id` y origen configurado del repositorio.
- `generation_id` único y número monotónico local.
- Versión y SHA-256 exacto de root, timestamp, snapshot, targets y cada metadata delegada cargada.
- `expires` y `version` validados por cada rol.
- Roles padre/delegados y cadena de delegación para los targets consultados.
- Fecha de refresh y hora de referencia usada en la validación.
- Versión de SOPTRAZ, versión de go-tuf y versión del formato de persistencia.
- High-water marks previos y nuevos que se comprometen con esa misma generación.
- Resultado de validación y número de bytes/archivos.

No confiar en fechas locales como prueba de orden; usar versiones TUF firmadas. El identificador local de generación es para recuperación y concurrencia, no sustituye los contadores TUF.

### 4.3 Commit atómico (decisión tomada por ADR-0017)

Se selecciona un SQLite separado (`catalog-trust.sqlite`), no `audit.sqlite`. PR #25 integra el esquema v2 y la API transaccional: BLOBs para metadata original, manifiesto por generación, relaciones de delegación, high-water por rol con procedencia inmutable y puntero `active_generation`. PR #27 conecta `TUFClient` a esta API: captura metadata solo tras una resolución exitosa, compara los bytes de caché con los objetos confiables de go-tuf, reproduce roles superiores y delegaciones recorridas mediante `trustedmetadata` y después llama a `CommitGeneration`. La transacción valida root actual, monotonicidad y CAS, actualiza high-water y cambia el puntero; si cualquier operación falla, todo revierte.

La cadena de root tiene un commit separado e independiente:
- Después de un intento de refresh, la capa `catalog` recupera los roots que go-tuf efectivamente verificó y los reproduce desde el trust anchor independiente con `trustedmetadata.UpdateRoot`.
- Una transacción agrega los roots consecutivos validados y actualiza latest-root version/hash mediante compare-and-swap.
- Este commit se realiza aun cuando timestamp/snapshot/targets posteriores hayan fallado: una raíz ya verificada debe sobrevivir ese fallo.
- La generación activa anterior permanece almacenada, pero no es elegible offline si su root version/hash ya no coincide con latest-root. El catálogo queda en estado `refresh_required` hasta comprometer una generación completa bajo la raíz actual.

El proceso online restaura la generación activa compatible en un staging privado, ejecuta el updater oficial y resuelve los roles delegados requeridos. Solo después de validar tamaños, nombres de rol, versiones, hashes, expiraciones y manifiesto, `CommitGeneration` actualiza SQLite. El filesystem temporal es solo espacio de trabajo; SQLite sigue siendo el registro autoritativo. El stage puede descartarse y reconstruirse desde la última generación confirmada.

La base usa `modernc.org/sqlite` sin CGO, una conexión de escritura, transacciones `BEGIN IMMEDIATE`, foreign keys, busy timeout acotado, `synchronous=FULL`, `trusted_schema=OFF` y journaling rollback `DELETE`. El esquema v3 conserva la root-chain y añade `trusted_time_state` con intervalo UTC de precisión nanosegundo, observaciones canónicas, SHA-256, revisión compare-and-swap y triggers monotónicos/no-delete; no convierte fechas locales de v2 en evidencia. La VFS de fallos de PR #65 se limita a pruebas y no cambia `Open()` de producción. El archivo queda separado de auditoría; carpeta de datos y ACL se configuran con mínimo privilegio. No se habilita WAL hasta contar con pruebas de recovery/sidecar en Windows, macOS y Linux.

No combinar una transacción SQLite y un rename de filesystem suponiendo que ambos forman una transacción distribuida. La actualización del root chain puede confirmarse sin avanzar la generación; la generación activa solo avanza cuando metadata completa y high-water están en la misma transacción.

La base conserva todos los roots intermedios requeridos para reproducir la cadena desde el pin inicial. La integridad criptográfica se revalida al cargar; no se confía en el root final aislado. Un cambio de pin de bootstrap requiere migración explícita. El store no debe importarse ni sincronizarse como datos ordinarios de Field → Hub.

### 4.4 Admisión segura de la ruta SQLite

El acceso al trust store comienza antes de que SQLite abra el archivo. `sqlitetuf.Open` delega la preparación de ruta a `prepareTrustStorePath`, que:

- Normaliza la ruta absoluta y resuelve aliases intencionales del directorio padre (por ejemplo, el alias de sistema de macOS) para que las comprobaciones y SQLite utilicen el mismo path canónico.
- Inspecciona todos los directorios ancestros, no solo el directorio inmediato del archivo.
- En Linux/macOS, abre cada componente con descriptor de directorio y `O_NOFOLLOW`; rechaza symlinks en el recorrido, componentes que no sean directorios y ancestros escribibles por grupo/otros sin sticky bit. Un directorio compartido con sticky bit, como `/tmp`, se permite porque impide a otros usuarios reemplazar entradas que no les pertenecen.
- En Windows, abre los componentes con `FILE_FLAG_OPEN_REPARSE_POINT`, rechaza reparse points y revisa las DACL para no admitir permisos de escritura/eliminación concedidos a principales amplios (Everyone, Users, Authenticated Users, etc.). Los tipos de ACE no soportados se rechazan en lugar de ignorarse.
- Abre el archivo final sin seguir symlinks/reparse points, exige archivo regular y un único hard link, y restringe permisos Unix a `0600`. En Windows, valida la DACL del archivo sin reescribir ACLs existentes.
- En otros sistemas operativos no hay fallback permisivo: la apertura falla cerrada hasta que exista un validador nativo revisado.

No cambia el esquema v3, el modo de journal, `synchronous=FULL`, la política de transacciones ni los permisos de directorios existentes.

### 4.5 High-water temporal confiable en SQLite v3 (PR #66)

El estado temporal se almacena separado de los high-water de versiones TUF y de la auditoría:

- `trusted_time_state` mantiene un registro por repositorio: revisión, límites UTC con formato fijo de nanosegundos, observaciones aceptadas y SHA-256 del JSON canónico.
- `CommitLastAcceptedTrustedTime` exige una revisión esperada (compare-and-swap), rechaza writers obsoletos y retrocesos del límite superior. Los triggers impiden el borrado, exigen revisión inicial 1 y avance de una unidad por actualización.
- `LoadLastAcceptedTrustedTime` comprueba digest, JSON estricto, forma canónica, estructura de cada observación e intersección exacta. Leer ese registro no vuelve a autenticar la respuesta de red ni crea una observación fresca.
- `LoadOfflineSnapshot` lee el high-water temporal en la misma transacción que pin, root-chain y generación. Eso evita una vista compuesta de distintas revisiones SQLite, pero no demuestra cuánto tiempo pasó desde la última atestación.
- La migración v2→v3 deja el registro vacío. No deriva tiempo confiable de `created_at`, `committed_at` ni `activated_at`. Solo una muestra nueva autenticada por el provider y aceptada por `trustedtime.Policy` puede inicializarlo.

PR #66 quedó integrado por merge `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`; CI #488 aprobó 6/6 sobre el head `141fc12038fafc685cae63d9a517283bdf03e9f0`. El estado no es un contador monotónico externo: restaurar una copia antigua completa del disco puede retroceder también este registro.

## 5. High-water marks y protección anti-rollback

La base persistente deberá guardar, por rol y repositorio:

- último root version confiable y hash exacto;
- último timestamp version/hash/expiry;
- último snapshot version/hash/expiry;
- último targets version/hash/expiry;
- última versión/hash/expiry de cada rol delegado que se haya autenticado;
- relación firmada snapshot → targets delegados;
- generación local que comprometió el estado.

Reglas:

- Nunca aceptar una versión menor que el high-water confiable.
- Si una versión es igual, el contenido debe ser exactamente el mismo que el previamente aceptado; una misma versión con bytes diferentes es corrupción/conflicto.
- Root solo avanza mediante rotaciones consecutivas y thresholds TUF.
- No bajar high-water al recuperar datos de un backup.
- Una generación vieja se puede conservar para análisis, pero no restaurar como activa.
- Si el almacén no puede demostrar que el estado actual cumple monotonicidad, bloquear la confianza del catálogo hasta un refresh online verificado o enrolamiento/recuperación de confianza.
- Si la política usa un ancla hardware/externa, cualquier diferencia entre el high-water del store y el ancla debe disparar bloqueo y procedimiento de recuperación; no auto-reparar reduciendo el contador.

Un SHA-256 local detecta cambios respecto de un hash esperado, pero no impide que un atacante reemplace a la vez el archivo y el hash persistido. La autenticidad proviene de TUF; el high-water y el ancla anti-rollback cumplen otra función.

## 6. Política offline: separada del refresh online

No configurar `UpdaterConfig.UnsafeLocalMode` como solución productiva. La documentación de go-tuf dice expresamente que ese flujo se aparta del workflow TUF. No debe confundirse con modo offline seguro.

SOPTRAZ mantendrá dos operaciones diferentes:

- **Refresh online:** antes de llamar al updater, comprueba que el reloj efectivo del proceso es utilizable según ADR-0020. Si hay una anomalía, intenta recuperar el tiempo por el proveedor configurado y la sincronización del sistema operativo; no desactiva TLS ni las expiraciones. Cuando la hora está corregida, fija una única referencia temporal al inicio del workflow TUF y ejecuta root → timestamp → snapshot → targets, con delegaciones bajo demanda. Solo una generación completamente aceptada se compromete.
- **Consulta offline estricta:** `OfflineCatalogVerifier` (PR #68) lee una generación previamente comprometida y vuelve a verificar root chain, timestamp, snapshot, targets, delegaciones, expiración, versiones monotónicas, hashes y high-water con `trustedmetadata`. El método no hace HTTP/DNS/sockets y no acepta metadata expirada. Recibe como entrada un `FreshBatch` externo, opaco y de un solo uso; la adquisición de ese lote puede requerir red. Si no hay evidencia temporal fresca, la consulta falla cerrada. Si además falla por metadata/delegación ausente y existe conectividad, la capa de aplicación debe descartar la sesión completa y repetir online desde cero con un updater nuevo. Nunca mezcla resultados offline parciales con una actualización online.
- **Verificación histórica:** si en el futuro se necesita para auditoría forense, será una operación de solo lectura separada. Podrá describir que metadata fue válida en un instante pasado, pero nunca devolverá `VerifiedTarget` ni autorizará instalación o ejecución.

El verificador offline integrado por PR #68 usa las primitivas oficiales de go-tuf (`trustedmetadata`), no un parser criptográfico propio. Valida root rotations consecutivas almacenadas, timestamp, snapshot, targets y delegaciones requeridas. La sesión `MetadataSession` sigue cubriendo solo metadata top-level y no debe confundirse con este verificador de generación persistida.

### Condiciones para ofrecer resultados offline

- La generación fue comprometida previamente en una sesión online exitosa.
- La cadena de root llega a un trust anchor fijado/enrolado.
- Cada metadata requerida está presente, íntegra, enlazada por hash/length y no expirada.
- Los high-water marks coinciden o avanzan; no hay regresión ni versión repetida con bytes diferentes.
- La hora de referencia procede de un `FreshBatch` nuevo admitido por ADR-0020; el high-water SQLite solo es un piso anti-retroceso. `TimedEvidenceBatch` declara el punto monotónico hasta el que el provider ya proyectó sus intervalos; `FreshBatch` avanza solo por el tiempo suspend-aware posterior. Una fecha de pared local o evidencia histórica no basta. La expiración se evalúa conservadoramente con el extremo superior.
- Se puede validar el target mediante su delegación firmada; metadata ausente o delegación no resoluble bloquea ese target.
- El resultado `OfflineVerifiedTarget` identifica repositorio, generación, root, revisión temporal y referencia UTC; la capa de aplicación debe informar además assurance y limitaciones. El descriptor autenticado no verifica los bytes locales: `artifact.Resolver` los comprueba por separado.

Un resultado offline estricto significa “metadata previamente autenticada y todavía dentro de su período de validez”; no demuestra que el servidor no haya publicado algo nuevo. La adquisición de `FreshBatch` puede contactar proveedores temporales, pero el replay TUF no consulta el repositorio. Si la metadata está vencida o no hay evidencia temporal suficiente, se intenta un refresh online completo cuando existe conectividad; de lo contrario el catálogo queda temporalmente no disponible. El resto de SOPTRAZ sigue operativo.

## 7. Root bootstrap, custodia y rotación

El root inicial se distribuye en un canal separado del catálogo: embebido en una release oficial firmada de SOPTRAZ o enrolado mediante un flujo de instalación verificado fuera de banda. Un root descargado desde el mismo origen que todavía no se confía no puede bootstrapearse a sí mismo.

La política de producción deberá definir antes de generar claves:

- cuántos custodios controlan el root y cuántas firmas forman el threshold;
- cómo se mantienen claves privadas offline/HSM y cómo se documenta su recuperación;
- quién administra timestamp online y cómo se restringe su privilegio;
- separación de claves root/snapshot/targets/timestamp;
- procedimiento de rotación planificada y de compromiso/revocación;
- canal para distribuir una nueva raíz cuando la app instalada está demasiado antigua;
- auditoría de operaciones de firma y prueba de restauración de custodios.

No se generan claves privadas de producción en tests, issues, conversaciones, repositorio o CI. Los fixtures de CI usan claves aleatorias efímeras sin relación con la custodia real. No se fija todavía un threshold numérico sin definir custodios, operación y capacidad de recuperación.

## 8. Recuperación y fallos

| Escenario | Resultado esperado |
|---|---|
| Crash durante refresh/staging | Descartar staging; continuar con generación anterior si sigue vigente |
| Crash durante commit SQLite | Recuperación transaccional: queda activa la generación anterior o la nueva, nunca mezcla |
| Metadata faltante/corrupta | No reparar inventando metadata; refresh online o bloquear |
| Timestamp/snapshot/targets expirados | No habilitar catálogo offline; solicitar refresh online |
| Versión menor al high-water | Rechazar rollback |
| Igual versión, diferente hash | Rechazar conflicto/corrupción |
| Backup antiguo del store local | Comparar con ancla externa/hardware si existe; de lo contrario reportar que el rollback integral no se detecta con garantía |
| Root con firma/threshold inválido | Rechazar; preservar trust state previo |
| Falta de red | Consultar solo generación offline validable y no expirada; no ejecutar UnsafeLocalMode |
| Fallo del refresh más nuevo | No hacer downgrade de la confianza ni servir metadata expirada; mantener el estado anterior solo si la política vigente aún lo permite |
| Corrupción del reloj | Intentar recuperación temporal online; bloquear solo la validación de catálogo si no puede establecerse vigencia |

No se restaurará automáticamente una generación vieja para “hacer que el programa arranque”. La recuperación debe preservar integridad antes que disponibilidad.

## 9. Pruebas requeridas antes de producción

### Pruebas deterministas

- Reinicio del proceso después de cada etapa de staging/commit.
- Terminación abrupta simulada entre escritura, readback y commit.
- Corromper/truncar individualmente root, timestamp, snapshot, targets y delegaciones.
- Cambiar metadata manteniendo mismo número de versión.
- Restaurar una generación anterior mientras el high-water actual permanece.
- Restaurar conjuntamente generación + high-water (demostrar el límite sin ancla hardware/externa).
- Alterar hora hacia delante/atrás y casos de expiración en el límite.
- Rotación root N→N+1, múltiple rotación, threshold y firma duplicada.
- Delegación ausente, hash/length incorrectos, delegación no autorizada o no terminating.
- Transacciones SQLite interrumpidas, VFS fault injection de escritura/sync del rollback journal y `SQLITE_FULL` (PR #65); WAL recovery, ENOSPC físico, corte eléctrico, permisos insuficientes y dos procesos concurrentes.
- Reinicio con caché incompleta o versiones metadata inconsistentes.
- Pruebas en Windows, macOS y Ubuntu; race detector, fuzzing de metadata y pruebas específicas de persistencia.

### Pruebas de aceptación

- La generación activa nunca contiene roles de distintas actualizaciones confirmadas.
- El commit de high-water y generación activa es atómico.
- No hay downgrade por recuperación de backups.
- Offline no usa UnsafeLocalMode y solo acepta metadata previamente autenticada, íntegra, vigente y monotónica.
- El sistema comunica explícitamente el límite de rollback de disco completo cuando no hay ancla hardware/externa.
- No se descarga ni ejecuta ningún target desde el catálogo.
- El supervisor M1.5 sigue siendo requisito para cualquier ejecución.

## 10. Plan de implementación propuesto

1. Mantener la implementación online como prototipo reforzado; no marcarla como production-ready/offline.
2. [x] Caracterizar el comportamiento de go-tuf v2.5.0 para root, roles superiores y delegaciones bajo demanda; continuar ampliando pruebas de recuperación y fallos.
3. [x] Seleccionar almacenamiento SQLite separado y contrato de root chain/generaciones/high-water mediante ADR-0017.
4. [x] Implementar store de root-chain (PR #22), replay/commit persistente de `TUFClient` (PR #23), store de generaciones/high-water (PR #25) y captura/revalidación online desde `TUFClient` (PR #27).
5. [x] Implementar staging aislado por refresh y rehidratación validada desde SQLite (PR #29); la caché de trabajo nunca se promueve por presencia solamente.
6. [x] Cubrir rollback ante fallos VFS de journal write/sync, puntero final de root y generación, y `SQLITE_FULL` (PR #65). [ ] Completar ENOSPC físico, corte eléctrico y durabilidad de filesystem en hardware real.
7. [x] Implementar evidencia temporal, política, high-water SQLite v3 y contrato `TimedEvidenceBatch`/`FreshBatch` sin doble conteo de latencia (PR #53, #63, #66 y #70). [ ] Faltan testigos provisionados, interoperabilidad oficial, backoff durable, límite de deriva/edad y composition root que transporte `AcceptedTime` al flujo TUF.
8. [x] Integrar el núcleo del verificador offline estricto según [ADR-0019](../decisions/ADR-0019-offline-tuf-catalog-verifier.md): snapshot SQLite, replay `trustedmetadata`, delegaciones, `FreshBatch` y binding Artifact v1 (PR #68). [ ] Integrar en el composition root el fallback offline→online desde una sesión/updater nuevo y verificar los bytes locales mediante `artifact.Resolver`.
9. [ ] Mantener cualquier futura verificación histórica de metadata expirada separada y solo de auditoría, sin `VerifiedTarget` ni autorización de ejecución.
10. [ ] Añadir ancla monotónica por plataforma o witness externo cuando esté disponible, manteniendo un nivel local explícito cuando no lo esté.
11. [ ] Completar SBOM, avisos/licencias y política de actualización de go-tuf/Sigstore.
12. [ ] Recién entonces revisar M1.4 como candidato a aceptación, una vez provisionadas las fuentes y superadas las pruebas adversariales, físicas y de producción.

## 11. Referencias oficiales

- [TUF Specification — update timestamp role](https://theupdateframework.github.io/specification/latest/#update-the-timestamp-role) — threshold, rollback, freeze, persistencia de timestamp.
- [TUF Specification — update snapshot role](https://theupdateframework.github.io/specification/latest/#update-the-snapshot-role) — integridad y versiones monotónicas de metadata enlazada.
- [TUF Specification — update targets role](https://theupdateframework.github.io/specification/latest/#update-the-targets-role) — hashes, versión, expiración y delegaciones.
- [TUF roles and metadata](https://theupdateframework.io/docs/metadata/) — responsabilidades de root, timestamp, snapshot, targets y delegaciones.
- [go-tuf v2.5.0 updater.go](https://github.com/theupdateframework/go-tuf/blob/v2.5.0/metadata/updater/updater.go) — flujo del updater, refresh, UnsafeLocalMode y persistencia individual de metadata.
- [TUF security scope](https://github.com/theupdateframework/specification/blob/master/governance/02-scope.md) — amenazas cubiertas como rollback, freeze y mix-and-match.

Este documento registra el diseño de seguridad y los límites restantes. La persistencia durable de root-chain y el núcleo de `OfflineCatalogVerifier` ya están integrados; ello no habilita por sí solo una ruta productiva de instalación ni una garantía hardware anti-rollback.


## 12. Estado de implementación tras PR #20, PR #22, PR #23, PR #25, PR #27, PR #29 y PR #55–#70

- PR #20 integrado como `1bf7e13`: conserva el último root verificado entre refreshes dentro del mismo proceso.
- PR #22 integra root-chain append-only SQLite con pin/origen, hashes exactos, enlaces consecutivos, CAS y lectura consistente.
- PR #23 integrado como `1988db9` añade `NewPersistentTUFClient`: reproduce roots desde el pin bootstrap y persiste rotaciones aceptadas por go-tuf incluso si falla metadata posterior.
- PR #25 integrado como `e4341ab` añade esquema SQLite v2, generaciones inmutables, roles/delegaciones, manifiesto SHA-256, high-water con procedencia inmutable y activación CAS transaccional.
- PR #27 integrado como `4983f7d` conecta el capturador existente con `TUFClient`: después de una resolución exitosa, captura bytes originales, compara con el estado confiable, reproduce roles superiores y delegaciones recorridas con `trustedmetadata` y compromete de manera idempotente. Si falla el commit, la resolución persistente falla cerrada.
- PR #29 agrega un workspace privado por refresh persistente, rehidratado desde SQLite solo cuando la generación activa coincide con la root durable. El updater oficial revalida online y no escribe en la carpeta base; un refresh fallido descarta el stage. `TUFClient.Close()` limpia el workspace. La caída abrupta, stages huérfanos, procesos concurrentes y modo offline siguen fuera del alcance.
- La matriz pre-merge de PR #27 pasó 5/5 en [run 46097598736](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46097598736); el CI post-merge de `main` también pasó 5/5 en [run 46097718344](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46097718344): Windows, macOS, Ubuntu, Race Detector y fuzzing.
- La generación contiene metadata top-level y los roles delegados recorridos por los descriptores resueltos; no afirma que todo el grafo del repositorio esté cargado. No se crea una generación en el constructor ni por `Refresh()` sin descriptores resueltos.
- La limpieza de stages huérfanos y la exclusión multi-proceso están integradas en PR #57 (CI #443 6/6). PR #68 integra el `OfflineCatalogVerifier` sobre metadata persistida y binding Artifact v1; `UnsafeLocalMode` sigue deshabilitado.
- PR #65 integra VFS fault injection para fallos de escritura/sync del rollback journal, `SQLITE_FULL` y pruebas de rollback atómico; CI #478 aprobó 6/6. El VFS inyectado es test-only; ENOSPC físico y corte eléctrico siguen pendientes.
- PR #66 migra SQLite v2→v3 y persiste `LastAcceptedTrustedTime` con procedencia, digest, JSON estricto y revisión monotónica; `LoadOfflineSnapshot` incorpora el estado temporal en una lectura consistente. Merge `928f974d5c6b41c9b2a48f346cb939f3f2cc2d33`, CI #488 6/6. No autentica evidencia histórica ni conecta todavía la hora al updater TUF.
- No existe protección fuerte frente a restauración de una imagen antigua completa del mismo disco sin TPM/contador monotónico o witness externo. Bootstrap y custodia de claves de producción siguen pendientes.


- PR #68 integra `OfflineCatalogVerifier` sobre `LoadOfflineSnapshot`: lock de repositorio, high-water temporal por CAS, replay criptográfico de root-chain y delegaciones, validación de expiración y binding Artifact v1. El verificador no ejecuta HTTP/DNS/sockets y no cambia el esquema SQLite.
- El tiempo llega como `FreshBatch` externo, de un solo uso, cuya adquisición puede usar red. Su límite superior se envejece con contadores monotónicos suspend-aware. Sin lote fresco la consulta falla cerrada; el high-water persistido no se trata como hora actual.
- El resultado es `OfflineVerifiedTarget`, que acredita metadata y descriptor. No afirma que el archivo exista o que sus bytes locales sean correctos; esa comprobación sigue en `artifact.Resolver`. CI #526 aprobó 6/6; merge `a1536c8fa21b610ce392bd3bebbef8217d7c3221`.
- PR #70 elimina el doble conteo de RTT/latencia: `TimedEvidenceBatch` lleva un marcador monotónico privado de finalización; `RoughtimeProvider` proyecta hasta ese punto y `FreshBatch` suma solo el tiempo posterior. Los proveedores sin `TimedTrustedTimeBatchProvider` se rechazan para verificación TUF fresca. CI #532 pasó 6/6 sobre head `bb0c1108982f0389db704865e03af77f012027ced`; merge `dd9780ac7f71cf967704865e03af77f012027ced`.

## 13. Verificación offline y tiempo confiable integrados (ADR-0019 y ADR-0020)

La arquitectura del verificador offline está definida en [ADR-0019](../decisions/ADR-0019-offline-tuf-catalog-verifier.md) e implementada como núcleo por PR #68. PR #70 corrige la finalización temporal de los lotes consumidos por el verificador. La política temporal y los límites de assurance siguen en [ADR-0020](../decisions/ADR-0020-trusted-time-and-clock-recovery.md). El merge no habilita por sí solo una ruta productiva de instalación.

`OfflineCatalogVerifier` reproduce la raíz desde el pin bootstrap, lee root-chain/generación/high-water en un snapshot SQLite y revalida timestamp → snapshot → targets → delegaciones con `trustedmetadata`. Respeta el orden firmado y los roles terminating; si un rol candidato necesario no está incluido en la generación, el target no está disponible offline. El descriptor Artifact v1 se compara íntegramente con el target firmado. El resultado no verifica el archivo instalado: `artifact.Resolver` comprueba después ruta, plataforma, longitud y hash. No hay fallback a generaciones antiguas ni a `UnsafeLocalMode`.

ADR-0020 reemplaza la regla rígida basada exclusivamente en `last_observed_utc` por evidencia temporal estructurada: clase e identidad de fuente, procedencia, intervalo de incertidumbre y último instante aceptado. NTS puede proporcionar sincronización autenticada sostenida, pero requiere bootstrap TLS con una hora razonable; Roughtime sigue experimental. El replay offline recibe un `FreshBatch` externo de un solo uso y mide su envejecimiento con relojes suspend-aware; el high-water histórico no sustituye ese lote. La anomalía del reloj no invalida el repositorio ni bloquea globalmente SOPTRAZ: offline estricto falla de forma segura si no puede demostrar vigencia actual.

El fallback de aplicación aún debe integrarse: si el intento offline falla por expiración, falta de `FreshBatch` o metadata/delegación ausente y existe conectividad, la aplicación debe descartar toda la sesión y repetir online desde cero con un updater nuevo. No mezcla resultados parciales. Una futura verificación histórica de metadata expirada será un modo separado, read-only y exclusivamente de auditoría; nunca devolverá `VerifiedTarget`.

La migración SQLite v2→v3 quedó implementada por PR #66: no utiliza `created_at`, `committed_at` ni `activated_at` históricos como anclas temporales; `trusted_time_state` queda vacío hasta una muestra nueva autenticada y aceptada. No se añade tolerancia arbitraria ni se extiende `expires`: la expiración se evalúa con el extremo superior conservador de la incertidumbre. No se usará `Updater.UnsafeSetRefTime` en producción. Sin RTC/contador seguro, tiempo monotónico utilizable o nueva atestación, no se prometerá verificación offline tras reiniciar.

PR #68 compone el replay compartido y `resolveTargetPath` para la consulta offline. La matriz adversarial de delegaciones persistidas y el fallback de aplicación siguen como trabajo pendiente; no se debe crear un segundo algoritmo criptográfico.

## 14. Coordinación interproceso integrada (PR #57)

La concurrencia entre procesos no se resuelve con el mutex de `TUFClient`, porque ese mutex solo protege una instancia en memoria. PR #57 añade un lock exclusivo del sistema operativo, derivado del repository ID y ubicado junto al trust store SQLite. El lock permanece durante la vida del cliente persistente y el kernel lo libera ante terminación abrupta; el refresh posterior a `Close()` debe adquirirlo de nuevo antes de limpiar o crear stages.

La recuperación solo elimina stages con el prefijo hash del repositorio bloqueado. La limpieza falla cerrada ante symlinks, archivos especiales, nombres inesperados o un lock que no corresponda al trust store y al repository ID solicitados. No elimina archivos de otros repositorios.

Integrado en `main` por PR #57 como `ef5d47af1f256dca93318aead21fbe2bba1f1fe9`; CI #443 aprobó 6/6 sobre `b307ce706e152092b27d06d9689d7067359b43d3`. Esta garantía coordina procesos locales que comparten la misma ruta del trust store, no máquinas distintas. La recuperación de un proceso muerto no equivale a recuperación ante corte eléctrico, ENOSPC o corrupción de journal; tampoco proporciona anti-rollback frente a restauración de una imagen completa antigua del mismo disco.

## 15. Diagnósticos locales de incidentes TUF y artefactos (PR #59)

PR #54 añadió el logger TXT local y su ciclo de vida en la CLI. PR #59 conecta esa API con decisiones seleccionadas de integridad y confianza, mediante inyección opcional:

- Artifact Resolver: `NewResolverWithDiagnostics(root, recorder)`; la firma original `NewResolver(root)` se conserva y opera sin recorder.
- TUF persistente: `TUFClientConfig.Diagnostics` recibe un recorder seguro para concurrencia. No hay registrador global ni inyección automática desde un composition root de producción.

Los códigos de evento del Artifact Resolver cubren:

- `artifact.path_rejected`: enlace/reparse point, componente de ruta no permitido o destino que no es archivo regular.
- `artifact.path_substituted`: el archivo abierto o la ruta cambia durante la verificación.
- `artifact.read_failed`: fallo al leer los bytes verificados.
- `artifact.integrity_mismatch`: tamaño o SHA-256 distinto del descriptor.

En TUF se registran, entre otros, conflicto de binding de repositorio, fallo de lectura/registro del trust store, rechazo del replay de root-chain, high-water incoherente, rechazo de rotación/equivocation, divergencia de root del updater, metadata expirada, descriptor firmado incompatible y fallo al comprometer generación/root. Los identificadores de evento son estables y permiten buscar la causa sin guardar la respuesta raw del servidor.

**Reglas de privacidad y comportamiento:**

1. Los mensajes y causas son constantes redactadas; no se incluyen URLs, rutas absolutas, metadata raw, contenido de artefactos ni errores sin filtrar de la capa de transporte.
2. El ID de artefacto solo se registra después de superar la validación estricta del descriptor.
3. Los incidentes se registran como best-effort. Si el recorder falla o está cerrado, la decisión original de integridad/confianza y el error de negocio permanecen intactos.
4. Los fallos ordinarios de conectividad y la ausencia esperada de un target no se elevan automáticamente a incidentes críticos.
5. El logger no es un sistema de telemetría: los TXT quedan locales y no se transmiten automáticamente.

El composition root de producción todavía debe construir e inyectar el recorder allí donde corresponda. Hasta entonces, la capacidad existe como hook optativo y solo registra incidentes en los puntos que reciben explícitamente el logger. PR #59 quedó integrado como `35913a65f6c71dde1eb12c3a88c945472a9fe1ec`; CI #455 aprobó 6/6 sobre el head `844ea5ca6e58722fc382c6eef0edba7f6882ef0b`.
