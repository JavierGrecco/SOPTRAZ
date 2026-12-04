# ADR-0022: Materialización privada de artefactos verificados por TUF

- Estado: propuesta con implementación parcial integrada en `main` mediante PR #133. La integración no cierra la revisión independiente de seguridad ni habilita ejecución de procesos; las puertas pendientes por plataforma siguen siendo obligatorias.
- Fecha: 2026-11-29
- Relacionada: ADR-0015 (catálogo TUF), ADR-0019 (verificador offline), ADR-0020 (tiempo confiable), M1.5.
- Alcance: crear una raíz privada nueva, descargar metadata/targets autenticados y publicar bytes exactos del target bajo esa raíz. No incluye instalación de paquetes ni ejecución de procesos.

## Contexto

El resolver existente podía validar un archivo instalado bajo una raíz confinada, pero no podía demostrar que esa raíz se hubiera protegido desde el primer byte. Aplicar `chmod` o ACL después de encontrar una carpeta preexistente no revoca handles de escritura que otros procesos ya hubieran abierto.

La frontera de M1.5 une tres evidencias: descriptor TUF autenticado (offline u online), bytes que coinciden exactamente con su tamaño, SHA-256 de Artifact v1 y **todos los hashes declarados por el target TUF** (sha256/sha512), y objeto de filesystem que permanece bajo una raíz privada. La emisión de evidencia no debe ocurrir mientras exista un writer del staging ni antes de revalidar la identidad del archivo publicado.

## Decisión propuesta

### 1. Mantener TUF como autoridad de contenido

- `OfflineCatalogVerifier.MaterializeVerifiedArtifact` recibe un descriptor Artifact autenticado por el replay offline TUF y un stream de bytes.
- Antes de consumir el `FreshBatch` temporal, exige que el resolver tenga capacidad de materialización privada. Un resolver de solo lectura se rechaza sin avanzar el high-water.
- `VerifiedTarget` conserva una copia privada del conjunto completo de hashes del target autenticado. Se aceptan únicamente `sha256` (32 bytes) y `sha512` (64 bytes), los algoritmos que verifica go-tuf v2.6.0; un algoritmo desconocido o un digest con longitud incorrecta invalida el target. La ausencia de SHA-256 también se rechaza porque Artifact v1 lo exige.
- Antes de escribir el staging, el catálogo envuelve la fuente con un lector que calcula todos los hashes TUF durante la copia. Solo permite alcanzar EOF válido cuando la longitud es exacta y cada digest coincide; cualquier mismatch se propaga como error antes de que el materializador publique. El materializador vuelve a calcular SHA-256 contra el descriptor Artifact v1. La evidencia privada de hash no se expone ni se pierde al copiar `VerifiedTarget` dentro de `OfflineVerifiedTarget`.
- La verificación de un target ya instalado también debe respetar el hash set completo. `artifact.Resolver.ResolveWithHashes` y `RevalidateWithHashes` reciben una copia de los hashes autenticados y los calculan sobre el mismo handle abierto que se usa para comprobar tamaño, SHA-256, identidad y `os.SameFile`. `OfflineCatalogVerifier.VerifyInstalledArtifact`, `MaterializeVerifiedArtifact` y `OfflineVerifiedArtifact.Revalidate()` usan esas rutas; un digest secundario incorrecto impide emitir o renovar evidencia opaca.
- La ruta online está implementada en `TUFClient.DownloadAndMaterializeTarget`: `GetTargetInfo` resuelve el objeto exacto tras delegaciones autenticadas; un fetcher HTTP temporal aplica el contexto del llamador, allowlist de origen/ruta, redirects bloqueados, límites de tamaño y reintentos acotados. La llamada oficial `updater.Updater.DownloadTarget` aplica `TargetFiles.VerifyLengthHashes`; la caché de targets se deshabilita solo durante esa llamada, sin desactivar la caché de metadata. El stream se vuelve a verificar contra el hash set autenticado y el descriptor Artifact v1 antes de materializarlo en privado.
- go-tuf v2.6.0 y el fetcher de la ruta `OnlineCatalogVerifier` devuelven el contenido del target como `[]byte`, por lo que el pico de memoria queda limitado por `MaxTargetBytes` (512 MiB) en ambas rutas online. No existe actualmente streaming HTTP del target hacia un `io.Writer`; no se reemplaza la verificación oficial por una descarga paralela propia.
- La ruta inicial `TUFClient.DownloadAndMaterializeTarget` continúa usando `Updater`, cuya `TrustedMetadata.RefTime` procede del reloj local; su `TUFMaterializedArtifact` no acredita el gate temporal y el binding supervisor antiguo conserva `RequiresTrustedTimeValidation() == true`.
- La nueva ruta `OnlineCatalogVerifier` descarga metadata primero con contexto y límites, después consume `FreshBatch` (single-use) mediante `Policy.Evaluate` contra el high-water leído, usa `AcceptedTime.ReferenceTime()` como límite superior conservador y persiste el resultado mediante `CommitLastAcceptedTrustedTime` con revisión CAS. Solo entonces verifica root/timestamp/snapshot/targets/roles con las APIs oficiales de `trustedmetadata.TrustedMetadata`, a cuyo `RefTime` público se asigna la referencia aceptada antes de `UpdateTimestamp`, `UpdateSnapshot`, `UpdateTargets` y `UpdateDelegatedTargets`. No utiliza `Updater.UnsafeSetRefTime`, documentado por go-tuf solo para tests. Los root rotations verificados y la generación de roles seleccionados se persisten; rollback temporal/TUF y metadata con `expires <= ReferenceTime` se rechazan. Un error posterior no revierte el high-water temporal ya aceptado.
- `TrustedOnlineProvenance` enlaza repository ID, root, generación, TrustedTimeRevision y ReferenceTime al token opaco `TrustedOnlineMaterializedArtifact`. El supervisor usa un tipo separado `TrustedOnlineProcessArtifactBinding`: asocia el token con perfil read-only, exige un FreshBatch nuevo para revalidar tiempo/metadata/hashes/archivo y mantiene `LaunchAuthorized() == false`. No es `ProcessPreflight` offline ni autorización de lanzamiento.
- `supervisor.OnlineProcessArtifactBinding` sigue limitado al token de la ruta antigua basada en reloj local y exige `RequiresTrustedTimeValidation() == true`.
- `supervisor.TrustedOnlineProcessArtifactBinding` enlaza el token con FreshBatch/high-water ya aceptado; exige otra muestra fresca para cada revalidación sensible, mantiene perfil read-only, no se convierte en `ProcessPreflight` y `LaunchAuthorized()` es siempre `false`.
- El test end-to-end de supervisor genera un root fijado, timestamp/snapshot/targets y rol delegado firmados, descarga un target sha256+sha512, lo materializa en raíz privada, crea `OnlineProcessArtifactBinding`, revalida metadata/bytes y comprueba que el binario no aparece en la target cache. El test no crea procesos y comprueba que el binding mantiene `RequiresTrustedTimeValidation()`.
- Un segundo test end-to-end genera evidencia temporal Roughtime atestada de tres operadores, verifica con `OnlineCatalogVerifier`, materializa target y crea `TrustedOnlineProcessArtifactBinding`; una segunda y tercera FreshBatch vuelven a verificar high-water/metadata/archivo. El test comprueba revisiones crecientes, identidad estable y `LaunchAuthorized() == false`.
- Las pruebas de protocolo online construyen un repositorio con `consistent_snapshot=true` y dos rotaciones root v2→v3 firmadas por la raíz anterior y por la nueva; verifican las solicitudes `2.root.json`, `3.root.json`, `4.root.json` (404), `1.snapshot.json`, `1.targets.json` y `1.osquery.json`, y la URL de target con hash SHA-256 prefijado aunque haya también SHA-512.
- Otra prueba modifica solo `snapshot.Signed.Version`, conserva el tamaño exacto y comprueba que el JSON sigue siendo parseable. El parent `timestamp` tiene hash/longitud del snapshot original: la verificación debe fallar en la etapa snapshot, conservar el high-water temporal ya aceptado y no crear generación TUF.
- Una prueba de recuperación entrega root v2 firmada por la raíz bootstrap y root v3 parseable pero firmada por una clave no autorizada. La operación falla; se persiste solamente el prefijo válido v2, la cadena no incorpora v3, el high-water temporal aceptado permanece y no se guarda una generación TUF.
- El high-water temporal ya aceptado no se revierte si luego falla la copia local. Esa política evita que un fallo de disco o una cancelación conviertan metadata temporalmente aceptada en una oportunidad de replay. El método devuelve error y no emite evidencia parcial.
- `OfflineVerifiedArtifact` sigue siendo opaco. Solo se emite después de revalidar la ruta, el descriptor y la identidad del mismo objeto de filesystem; sus getters entregan copias. `Revalidate()` es una comprobación puntual y no una autorización de ejecución.

### 2. Crear la raíz privada desde cero

- `NewPrivateResolver(parent, leaf)` inspecciona el padre antes de crear el destino. El inspector resuelve cualquier alias simbólico a su ruta canónica y luego recorre la ruta real por descriptores sin seguir symlinks durante la apertura.
- El leaf debe ser un componente portable y no debe existir. No se adopta, corrige ni endurece una raíz preexistente.
- La raíz se crea con permisos de propietario, se sincroniza su directorio padre y se inicializa con un marcador privado, un directorio interno y staging.
- `OpenPrivateResolver` solo reabre raíces creadas por el flujo anterior; revalida marcador, directorios, ancestros, permisos y ACL antes de habilitar materialización. La raíz, `.soptraz-internal` y `staging` deben conservar modo exacto `0700`, sin bits especiales ni permisos de lectura/listado para grupo u otros.
- No se amplía la confianza por encontrar un marcador válido dentro de una carpeta arbitraria: la raíz, sus ancestros y los directorios internos reservados vuelven a inspeccionarse; los componentes del destino se inspeccionan al materializar.

### 3. Staging, publicación y durabilidad

- Cada operación se serializa con mutex por resolver y lock interproceso bajo la raíz privada.
- El archivo temporal usa nombre aleatorio y creación exclusiva `O_EXCL`; permanece privado mientras se copia.
- La fuente no puede cambiar el tamaño o digest aceptados. Los flujos truncados, sobredimensionados, sin progreso, cancelados o con digest incorrecto fallan sin publicar el destino.
- El writer se cierra antes de inspeccionar el staging. Solo después de verificar tamaño, digest y política de protección se fija el modo final y se publica mediante rename dentro de la misma raíz.
- La escritura del archivo se sincroniza; también se sincronizan el padre de la raíz al crearla, el padre de cada directorio intermedio nuevo, el staging y el directorio destino. Un fallo de sync impide emitir evidencia.
- Los destinos presentes se rechazan. La serialización evita que dos instancias cooperantes publiquen el mismo target; los procesos con el mismo UID y los administradores quedan fuera del modelo de amenaza.
- Al iniciar una operación bajo lock se inspecciona y limpia staging huérfano. La recuperación no adopta ni publica archivos incompletos.
- Si una transacción falla después de crear directorios destino, la limpieza se realiza de abajo hacia arriba y sincroniza el directorio padre de cada entrada retirada; una limpieza incompleta solo puede dejar directorios privados vacíos, que se vuelven a validar en el siguiente intento.
- El contexto se comprueba entre lecturas, al terminar la copia, antes de renombrar y después de sincronizar la publicación. Si se cancela después del rename, se intenta retirar únicamente el inode publicado por esa operación y sincronizar el directorio. Un `io.Reader` genérico puede bloquear dentro de `Read`; el consumidor debe proporcionar una fuente cuya propia operación de lectura respete la cancelación si necesita interrumpir una lectura bloqueada.

### 4. Límites por plataforma

| Plataforma | Política propuesta |
|---|---|
| Linux | Descriptor walk con `openat(O_NOFOLLOW)`, verificación de identidad, propietario/modos y rechazo de ACL POSIX no vacías/no verificables. Solo ext4, XFS, Btrfs, tmpfs y overlayfs; otros filesystems quedan unavailable. Se admite un ancestro root-owned con sticky bit (por ejemplo `/tmp`), pero no un directorio escribible por grupo/otros sin esa protección. |
| macOS | Inspección por descriptor de árbol y ACL mediante el probe Darwin. Requiere CGO y una interfaz ACL verificable; builds sin CGO o volúmenes no compatibles quedan unavailable. Se admite el ancestro root-owned con sticky bit (por ejemplo `/private/tmp`); los directorios de usuario y el ejecutable no pueden ser group/other-writable. |
| Windows | `ErrArtifactMaterializerUnavailable` hasta implementar y auditar comprobación DACL, reparse points, handles sin share-write/delete y publicación realmente no-replace. No se degrada a comprobaciones path-based. |
| Otros | Fail-closed: capacidad no disponible. |

### 5. Modelo de amenaza y no objetivos

- Se protegen las escrituras de otros usuarios/procesos que no tengan el mismo UID ni privilegios administrativos, dentro de las garantías del filesystem inspeccionado.
- Procesos con el mismo UID, administradores, kernel comprometido o claves raíz de TUF comprometidas quedan fuera de esta frontera.
- La API no descarga metadata ni targets, no extrae paquetes, no inicia shell, no resuelve PATH, no invoca osquery y no crea procesos.
- El token no es un permiso de ejecución. La revalidación sigue separada del futuro `execve`/CreateProcess y no cierra por sí sola la ventana TOCTOU del lanzamiento.

## Pruebas y aceptación

1. Crear raíz nueva y rechazar raíz preexistente; verificar alias de padre y uso exclusivo de la ruta canónica.
2. Rechazar filesystem desconocido, ACL no inspeccionable, symlinks/reparse points que aparezcan durante el recorrido descriptor-relative y ancestros con permisos inseguros; un alias simbólico de entrada solo se acepta después de resolverlo a una ruta canónica y volver a inspeccionarla sin seguir enlaces.
3. Aceptar solo bytes de tamaño, SHA-256 Artifact v1 y todos los hashes TUF firmados (sha256/sha512) exactos; probar hash secundario incorrecto y algoritmo desconocido; no publicar en truncado, exceso, digest incorrecto o lector sin progreso.
4. Comprobar que `ResolveWithHashes` y `RevalidateWithHashes` vuelven a validar sha256/sha512 sobre el mismo handle, rechazan digest secundario incorrecto y mantienen la identidad `SameFile` del artefacto anterior.
4. Cancelar antes de la copia, durante la copia y al devolver los últimos bytes; no dejar destino ni staging temporal.
5. Probar no sobrescritura, recuperación de staging huérfano y concurrencia entre dos resolvers.
6. Verificar que un resolver read-only sea rechazado antes de consumir `FreshBatch`.
7. Verificar que una falla de bytes no emita token parcial y conserve el high-water temporal ya aceptado.
8. Ejecutar Windows, macOS y Ubuntu, Race Detector, fuzzing e higiene en el SHA exacto final del PR.
9. Cancelar durante la descarga de metadata delegada y durante el cuerpo del target; comprobar que no se publica target ni quedan staging o target-cache entries.
10. Comprobar que la metadata delegada permanece cacheada, pero el target binario no se escribe en `LocalTargetsDir`.
11. Comprobar que `TUFMaterializedArtifact.Revalidate(ctx)` re-resuelve metadata actual, compara el conjunto completo de hashes y revalida `SameFile`.
12. Mantener el runner bloqueado hasta que exista una estrategia de identidad/launch por plataforma, tiempo confiable online y garantías contra TOCTOU.
13. Validar que el binding supervisor online rechace perfiles con artifactId/versión o target path/length/hash no coincidentes, preserve la revalidación contextual y mantenga explícito el gate de tiempo confiable; no debe crear `ProcessPreflight` offline ni lanzar procesos.
14. Ejecutar el test end-to-end de root fijado → delegación firmada → descarga → materialización privada → binding supervisor → revalidación; confirmar que no persiste el binario en `LocalTargetsDir` y que no se emite permiso de ejecución.
15. Correr dos resolvers abiertos sobre la misma raíz y materializar concurrentemente; exactamente uno publica y el otro informa `ErrArtifactAlreadyInstalled`, sin errores espurios al crear el lock.
16. Verificar metadata online usando FreshBatch posterior a la descarga, rechazar expiración frente a un ReferenceTime autenticado futuro, persistir high-water por CAS y rechazar retrocesos sin cambiar la revisión.
17. Verificar root pin y dos rotaciones consecutivas, timestamp, snapshot, top targets y roles delegados con `trustedmetadata` al ReferenceTime aceptado; con `consistent_snapshot=true`, exigir nombres versionados de metadata y target con prefijo SHA-256 prioritario; preservar el rollback high-water de generaciones TUF.
18. Alterar `snapshot.Signed.Version` manteniendo longitud y JSON válido; exigir rechazo por parent-hash, high-water temporal fail-forward y ausencia de nueva generación.
19. Entregar una cadena root con prefijo válido seguido de una root no autorizada; persistir exclusivamente el prefijo válido, fallar la operación completa y no emitir generación ni token.
20. Vincular `TrustedOnlineMaterializedArtifact` al perfil read-only del supervisor, exigir un nuevo FreshBatch por revalidación, mantener `LaunchAuthorized() == false` y no crear `ProcessPreflight` offline ni procesos.


### 6.1. Código Windows existente que sirve de referencia (no reutilizable sin adaptar)

El repositorio ya tiene dos piezas relevantes, ambas fuera del materializador:

- `internal/storage/sqlitetuf/truststore_path_windows.go` abre componentes con `FILE_FLAG_OPEN_REPARSE_POINT`, consulta DACL mediante `GetSecurityInfo` sobre el handle y rechaza ACE allow de escritura para SID amplios conocidos. También falla ante DACL nula/no verificable y layouts ACE no soportados. Sus pruebas en `truststore_path_windows_test.go` cubren Everyone Full Control, ancestros escribibles, una ACE create-only y DACL del archivo.
- `internal/modules/catalog/tufstage_lock_windows.go` abre el archivo de lock con `dwShareMode=0`, `FILE_FLAG_OPEN_REPARSE_POINT` y valida que sea regular, sin reparse point y con un único hard link. Es una referencia válida para exclusión de un lock file.

**No copiar esas funciones directamente al materializador.** La admisión SQLite es una comprobación de ruta puntual: `validateWindowsTrustDirectory` abre con `FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE`; `prepareTrustStoreFile` permite compartir lectura y escritura y usa `OPEN_ALWAYS`. Eso no impide que un writer preexistente modifique el objeto después de la comprobación ni hace atómica la inspección con la apertura posterior del driver. El lock de staging sí es exclusivo, pero solo protege ese archivo de lock y no el árbol completo ni los handles de los directorios/targets.

La implementación futura debe reutilizar las pruebas y el conocimiento de DACL como referencia, no asumir que resuelven el threat model de instalación. Antes de habilitar Windows debe:

1. Abrir y mantener handles de los ancestros/directorios, rechazar reparse points desde el handle y evitar que la política dependa de una segunda resolución insegura del path.
2. Crear cada objeto con un security descriptor explícito desde el primer instante; definir una política positiva de SID permitidos para owner/SYSTEM/administradores según el modelo, no limitarse a bloquear una lista corta de grupos conocidos. Rechazar DACL nula, ACE desconocidas/no soportadas o derechos ambiguos.
3. Determinar cómo impedir writers y delete/rename handles preexistentes; un chequeo DACL puntual no prueba que no haya handles abiertos.
4. Crear staging exclusivo con sharing compatible solo con el flujo de instalación, retener los handles necesarios y publicar con rename no-replace relativo al handle del directorio destino.
5. Añadir pruebas Windows reales de reparse/junction, hardlink, DACL heredada, SID de dominio/custom, ACE ordenadas/denegadas, handles incompatibles preexistentes, colisiones de destino, cancelación, fallos de flush y recuperación.

Referencias internas: [validador DACL del trust store](../../internal/storage/sqlitetuf/truststore_path_windows.go), [tests de DACL](../../internal/storage/sqlitetuf/truststore_path_windows_test.go), [lock exclusivo TUF](../../internal/modules/catalog/tufstage_lock_windows.go). La compatibilidad Windows continúa **no disponible** hasta que el nuevo módulo supere su propia revisión y CI; no se acepta como prueba el éxito de los tests de SQLite.

### 6. Ruta de trabajo Windows (no implementada)

Windows se mantiene en `ErrArtifactMaterializerUnavailable`. La investigación preliminar de las API Win32 documenta una ruta posible, no una aprobación de diseño ni una implementación:

- Crear la raíz, los directorios y cada archivo con un descriptor de seguridad explícito mediante `SECURITY_ATTRIBUTES`; no confiar en el DACL heredado por defecto. Microsoft documenta que el descriptor se aplica al crear, no al renombrar/mover; también indica que el volumen debe soportar seguridad de archivos. [CreateFileW](https://learn.microsoft.com/en-us/windows/desktop/api/fileapi/nf-fileapi-createfilew), [seguridad de archivos](https://learn.microsoft.com/en-us/windows/win32/fileio/file-security-and-access-rights), [SECURITY_ATTRIBUTES](https://learn.microsoft.com/en-us/windows/win32/api/wtypesbase/ns-wtypesbase-security_attributes).
- Recorrer cada componente mediante handles, abrir puntos de reanálisis sin seguirlos con `FILE_FLAG_OPEN_REPARSE_POINT`, y consultar owner/DACL por handle con `GetSecurityInfo` y acceso `READ_CONTROL`. Rechazar DACL ausente, no verificable o con ACE que concedan escritura a principales fuera de la política. [GetSecurityInfo](https://learn.microsoft.com/en-us/windows/win32/api/aclapi/nf-aclapi-getsecurityinfo).
- Crear staging de forma exclusiva con un DACL privado desde el primer byte y abrir handles sin compartir escritura/borrado; si hay handles incompatibles preexistentes, fallar cerrado en vez de asumir que un ACL posterior los revoca.
- Publicar mediante `SetFileInformationByHandle(FileRenameInfo)`, con `ReplaceIfExists=FALSE` y `RootDirectory` apuntando al handle del directorio destino. El destino debe permanecer en el mismo volumen y el nombre relativo debe ser un componente ya validado. [SetFileInformationByHandle](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-setfileinformationbyhandle), [FILE_RENAME_INFO](https://learn.microsoft.com/en-us/windows/win32/api/winbase/ns-winbase-file_rename_info).
- Antes de habilitar capacidad, verificar que el volumen implemente realmente las garantías de seguridad requeridas y probar junctions/reparse points, hardlinks, herencia DACL, handles de escritura/borrado preexistentes, rename no-replace, cancelación y recuperación. Filesystems sin soporte comprobable siguen unavailable.


### Endurecimiento de recuperación transaccional — 2026-11-30

La implementación del materializador dejó de descartar silenciosamente errores durante la limpieza y el rollback:

- La eliminación/cierre de staging y la sincronización del directorio se reportan; el error de limpieza se une al error original y nunca se devuelve evidencia de artefacto si la recuperación no pudo completarse.
- El rollback posterior a una publicación vuelve a inspeccionar el destino y solo elimina el mismo inode publicado por la transacción. Si el nombre identifica otro objeto, informa `ErrArtifactIdentityChanged` y no lo elimina.
- Los directorios intermedios se limpian en orden inverso. Los errores de eliminación y sincronización se conservan en el resultado.
- Las pruebas cubren fallo de eliminación de directorios no vacíos, orden inverso, sustitución del objeto publicado, cierre/eliminación de staging y rollback correcto del mismo objeto.

Evidencia: CI #825 aprobó 6/6 sobre el primer cambio de recuperación; CI #826 aprobó 6/6 después de sincronizar la rama con `main`; CI #831 aprobó 6/6 sobre la cabeza `a35e53c5`, incluyendo las pruebas ampliadas de cleanup/rollback, diagnóstico crítico y cancelación (Windows, macOS, Ubuntu, Race Detector, fuzzing e higiene).


### Diagnósticos locales de materialización — 2026-11-30

`NewResolverWithDiagnostics` y `NewPrivateResolverWithDiagnostics` aceptan un `DiagnosticRecorder` opcional. `diagnostics.Logger` satisface la interfaz y puede pasarse explícitamente por el llamador; un resolver sin recorder conserva comportamiento silencioso.

Solo se convierten en eventos `CRITICAL` los fallos clasificados que indican una condición de integridad o seguridad del almacenamiento:

- `artifact.materialize.integrity_mismatch`: los bytes recibidos no coinciden con el descriptor autenticado.
- `artifact.materialize.identity_rejected`: no se pudo confirmar la identidad o ruta privada del artefacto.
- `artifact.materialize.root_rejected`: la raíz privada dejó de satisfacer su política.
- `artifact.materialize.storage_unavailable`: no se pudo completar o confirmar la escritura privada.

Los códigos son estables y los mensajes fijos. No se registran paths absolutos, URLs, datos crudos ni errores externos del sistema operativo; la causa contiene solo el ID validado del artefacto. Cancelaciones esperadas, errores de validación del llamador y destinos ya instalados no generan incidentes.

El registro es best-effort: si el sink está cerrado o falla, el resultado original del resolver/materializador no cambia. El composition root de instalación todavía no existe y no inyecta automáticamente el logger; el llamador debe pasar el recorder al constructor. Por eso esta entrega implementa y prueba la capacidad optativa, pero no afirma que la ruta de instalación esté conectada por defecto.

Las pruebas cubren recorder en memoria, evento `CRITICAL` en un informe TXT real, ausencia de paths locales, cancelación silenciosa, preservación del error primario cuando el sink falla y una tabla de regresión para los cuatro códigos críticos estables. También comprueban que cancelaciones, deadlines, destinos ya instalados, descriptores inválidos y errores del llamador no se conviertan en alertas críticas, y que ni el mensaje ni la causa expongan rutas o errores externos.

Evidencia: CI #831 aprobó 6/6 sobre la primera instrumentación funcional; #832 y #833 aprobaron 6/6 sobre las actualizaciones documentales; #835 aprobó 6/6 sobre el código con integración TXT real y sink fallido; #846 aprobó 6/6 con la matriz completa de categorías y redacción.


### Delegaciones compartidas en el flujo online — 2026-11-30

Se añadió un repositorio TUF de prueba con dos ramas firmadas que alcanzan el mismo rol `shared` desde padres distintos (`left` y `right`). La verificación online debe:
- Descargar `shared.json` una sola vez y reutilizar sus bytes ya acotados.
- Aplicar la autorización criptográfica del rol para cada relación padre→hijo, no asumir que el primer padre autoriza automáticamente al segundo.
- Conservar ambos padres en la generación durable SQLite.
- Completar el replay independiente con go-tuf antes de emitir `OnlineVerifiedTarget`.

El target final se ubica en un rol descendiente de `right`, por lo que el caso ejercita el recorrido depth-first después de volver a visitar `shared` a través del segundo padre. El test falla si falta alguna descarga esperada, si el rol compartido se descarga más de una vez o si la generación no conserva exactamente los dos padres.

El caso negativo firma `shared` con la clave autorizada por `left`, pero configura `right` para exigir otra clave. El flujo debe rechazar la segunda relación, incluso si los bytes del rol ya fueron descargados y autenticados bajo `left`; no debe crear una generación activa. Esto impide que una relación padre→hijo herede implícitamente la autorización de otra rama.

Evidencia: CI #846 aprobó 6/6 sobre `a6c7811b` con el caso positivo y CI #849 aprobó 6/6 sobre `bf308ef1` con el caso adversarial. Ambas ejecuciones cubren Windows, macOS y Ubuntu, Race Detector, fuzzing y branch hygiene. Esto valida la ruta de protocolo y el replay, no habilita materialización Windows ni ejecución de procesos.


### Composición de aplicación, ciclo de vida y diagnósticos TUF online — 2026-11-30

La capa de aplicación introduce `internal/app/materialization.Materializer` como punto único para componer el verificador TUF online y el resolver privado. Su configuración recibe explícitamente un `TrustAnchor` ya fijado, el trust store SQLite persistente, el ID del repositorio, la política de tiempo, la raíz privada y un recorder de diagnósticos.

El constructor copia la configuración TUF e inyecta el mismo recorder en `OnlineCatalogVerifier` y en `artifact.Resolver`. La aplicación es dueña de ambos adaptadores y `Materializer.Close` espera a las operaciones en curso y libera sus recursos. El trust store y el logger siguen siendo propiedad del llamador: no se cierran desde el compositor para evitar invalidar otros servicios del runtime.

El ciclo de vida de la raíz privada usa `OpenOrCreatePrivateResolverWithDiagnostics`:
- Si no existe, crea una raíz nueva debajo de un padre inspeccionado por descriptor y aplica el proceso de inicialización privado ya definido.
- Si existe, no la adopta por nombre: pasa por `OpenPrivateResolverWithDiagnostics`, que vuelve a validar canonicalización, marcador, árbol, ACL y permisos exactos.
- Si otra instancia gana la carrera de creación, el proceso que pierde solo reabre después de esa misma validación. Una carpeta preexistente sin marcador o que no cumple la política se rechaza y no se borra ni se repara automáticamente.
- En Windows y sistemas no auditados continúa devolviendo `ErrArtifactMaterializerUnavailable`.

El verificador online utiliza el recorder best-effort y registra únicamente categorías con mensajes fijos:
- `tuf.online.repository_unavailable` (`ERROR`): el repositorio no entrega metadata (por ejemplo, HTTP 503); no se confunde con un rechazo criptográfico.
- `tuf.online.metadata_expired`, `tuf.online.verification_rejected` y `tuf.online.target_changed` (`CRITICAL`): expiración, cadena/binding no aceptado o target distinto durante revalidación.
- `tuf.online.trusted_time_unavailable` y `tuf.online.operation_failed` (`ERROR`): problemas para aceptar tiempo o completar la operación.
- Cancelaciones, deadlines, validación esperable del llamador y errores que ya registra el resolver no generan un segundo evento TUF.

Los eventos no incluyen URL, path, metadata cruda, respuesta HTTP ni errores externos. La causa solo contiene el ID validado del artefacto o una descripción fija. El recorder nunca reemplaza el error de confianza, descarga o materialización.

La inicialización también pasa por el recorder común. Si no se puede construir el verificador, abrir el trust store o admitir la raíz privada, `Materializer.New` registra una categoría de composición con mensaje y causa fijos, y devuelve el error original:
- `artifact.materialize.root_rejected` (`CRITICAL`) cuando la raíz existente no conserva marcador, árbol o permisos privados.
- `tuf.repository.binding_conflict` y `tuf.repository.store_corrupt` (`CRITICAL`) ante un vínculo de repositorio incompatible o un almacén de confianza corrupto.
- `artifact.materialize.storage_unavailable` (`ERROR`) cuando Linux/macOS no pueden verificar el filesystem o padre privado. La falta conocida de implementación en Windows y otros sistemas no genera un incidente repetitivo.
- `tuf.repository.store_unavailable`, `tuf.online.bootstrap_failed` o `materialization.compose.failed` (`ERROR`) para fallos generales de inicialización.

La prueba de composición crea deliberadamente una carpeta existente sin marcador privado. El constructor la rechaza, escribe el incidente TXT correspondiente y no divulga rutas, base SQLite, directorio de informes ni URL. Un sink que falla sigue siendo best-effort y no reemplaza el error de inicialización.

**Límite de integración:** este compositor es un caso de uso reutilizable de la capa de aplicación, no un comando de instalación terminado. `cmd/soptraz` continúa siendo de solo lectura; todavía falta provisionar el root TUF de producción, decidir dónde abrir y proteger el trust store, construir el proveedor temporal FreshBatch desde configuración administrada y conectar el ciclo de vida del compositor al arranque/cierre de la aplicación. No se inicia ningún proceso.

Evidencia: CI #855 aprobó 6/6 para composición, logger compartido y ciclo de vida de raíz; CI #856 aprobó 6/6 después de registrar también el cambio de target durante revalidación. Ambas matrices ejecutaron Windows/macOS/Ubuntu, Race Detector, cinco campañas de fuzz e higiene. La aprobación Windows cubre compilación y pruebas comunes; no habilita el materializador en Windows.

## Consecuencias

**Beneficios**
- La raíz no hereda writers desconocidos de carpetas preexistentes.
- El contenido publicado queda unido a metadata TUF, tamaño/hash autenticados e identidad de filesystem.
- Los fallos de copia, sync o cancelación no producen una prueba opaca parcial.
- Los sistemas todavía no auditados mantienen una respuesta explícita unavailable.

**Costos y límites**
- Windows no puede materializar hasta que exista una implementación DACL/reparse/handle revisada.
- Linux solo admite los filesystems enumerados y requiere que la consulta ACL sea verificable.
- macOS requiere CGO y soporte de su probe ACL.
- Un reader bloqueado debe ser cancelable por su propia fuente.
- La descarga online de metadata delegada y targets está disponible mediante `TUFClient` (ruta basada en reloj local, no apta para el gate temporal) y `OnlineCatalogVerifier` (FreshBatch/high-water). El protocolo probado cubre dos rotaciones root consecutivas, consistent snapshot versionado, URL de target con hash prefix, parent-hash mismatch y roles compartidos. Existe el compositor de aplicación `internal/app/materialization`, que conecta el verificador y el resolver con un logger local común y crea/reabre raíces privadas validadas; todavía no está llamado desde la CLI porque faltan provisión del root de producción, trust store de runtime y proveedor FreshBatch configurado. No hay runner y no se crea ni ejecuta ningún proceso.
- El fetcher contextual conserva cancelación en metadata delegada y cuerpo de target. Un target cancelado no deja binario en la caché normal, staging residual ni publicación parcial. `TUFClient.Close` cierra conexiones HTTP inactivas.
- La ruta inicial `TUFClient` continúa usando reloj local y no puede satisfacer el gate temporal. `OnlineCatalogVerifier` ofrece la ruta con FreshBatch/high-water; aun así, el supervisor requiere nueva revalidación y no autoriza launch hasta implementar preflight/composition root y controles de identidad/TOCTOU revisados.
- La apertura del lock de materialización usa creación exclusiva o apertura existente, reintenta la colisión de creación y comprueba `SameFile`; cubre la carrera entre dos instancias de Resolver que se observó en CI macOS #750 y volvió a pasar en #755.

## Evidencia CI reciente

- CI #763: `OnlineCatalogVerifier`, FreshBatch/high-water, expiry adelantada y regresión temporal — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46342491077).
- CI #767: integración end-to-end del binding supervisor con FreshBatch — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46343041063).
- CI #777: consistent snapshot, rotaciones root v2→v3, metadata versionada, hash-prefix SHA-256 y rechazo de parent-hash mismatch — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46345258179).
- CI #780: recuperación del prefijo válido de rotaciones root; v2 se conserva, v3 no autorizada se rechaza, high-water se mantiene y no hay generación — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46346364583).
- CI #846: diagnóstico de materialización (categorías, redacción y errores esperables silenciosos) y delegación online compartida (`left`/`right`, descarga única y persistencia de padres) — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46561419881).
- CI #849: rechazo de una delegación compartida cuando el segundo padre exige una clave distinta; no se crea generación activa — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46563786856).
- CI #855: compositor de aplicación, inyección de logger común y ciclo de vida crear/reabrir de raíz privada validada — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46565978114).
- CI #856: diagnóstico `tuf.online.target_changed` cuando el target difiere durante revalidación — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46566307299).
- CI #859: incidente crítico redactado cuando falla la composición por raíz existente no administrada; el error original permanece intacto — [6/6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46567134287).
- La cabeza `0d485f090bdd21505cb8fe65e90b1770afa39724` sincroniza la rama con `main` `eb2a462` mediante merge commit. CI #783 aprobó 6/6 sobre ese SHA en Windows/macOS/Ubuntu, Race Detector, fuzzing e higiene. El PR sigue en draft hasta revisión de seguridad independiente y aceptación explícita de los límites por plataforma.

## Referencias

- [ADR-0015 — catálogo TUF](ADR-0015-tuf-artifact-catalog.md).
- [ADR-0019 — verificador offline TUF](ADR-0019-offline-tuf-catalog-verifier.md).
- [ADR-0020 — tiempo confiable y recuperación del reloj](ADR-0020-trusted-time-and-clock-recovery.md).
- [Investigación de identidad del ejecutable en el lanzamiento](../research/process-launch-identity.md).
- [PR #109 — materializador privado](https://github.com/JavierGrecco/SOPTRAZ/pull/109).


## Limitación upstream: descarga de targets en memoria — 2026-12-01

### Evidencia comprobada en go-tuf v2.6.0

Se inspeccionó el código de la etiqueta exacta usada por SOPTRAZ (`github.com/theupdateframework/go-tuf/v2 v2.6.0`):

- [`Updater.DownloadTargetContext`](https://github.com/theupdateframework/go-tuf/blob/v2.6.0/metadata/updater/updater.go#L287-L342) devuelve `(string, []byte, error)`, descarga el target a memoria y llama a `TargetFiles.VerifyLengthHashes(data)` antes de devolverlo.
- [`fetcher.Fetcher.DownloadFile`](https://github.com/theupdateframework/go-tuf/blob/v2.6.0/metadata/fetcher/fetcher.go#L39-L56) y `ContextFetcher.DownloadFileContext` también devuelven `[]byte`; el contexto cancela la operación, pero no cambia el contrato de memoria.
- [`TargetFiles.VerifyLengthHashes`](https://github.com/theupdateframework/go-tuf/blob/v2.6.0/metadata/metadata.go#L572-L588) recibe `[]byte`, no un reader.
- El upstream mantiene abierto [go-tuf #689 — streaming con io.Reader/io.Writer](https://github.com/theupdateframework/go-tuf/issues/689). La solicitud describe una descarga de aproximadamente 500 MB que llegó a consumir alrededor de 3 GB de RAM. Al 2026-12-01 el issue continúa abierto.

### Decisión

**No implementar un fetcher HTTP paralelo que escriba directamente al staging y pretenda sustituir `Updater.DownloadTarget`.** Aunque permitiría reducir memoria, duplicaría parte del flujo que hoy resuelve go-tuf: URL de targets y consistent snapshots, delegaciones/metadatos confiables, validación de longitud y conjunto completo de hashes firmados, cancelación y semántica de errores. La descarga debe seguir bajo la autoridad del cliente oficial TUF.

Mientras la biblioteca no exponga una ruta streaming oficialmente verificada:

1. Mantener `MaxTargetBytes` como límite estricto de tamaño y rechazar antes de materializar cualquier target por encima del máximo.
2. Interpretar el límite de 512 MiB como **máximo de bytes del target**, no como garantía de que el proceso consuma como máximo 512 MiB de RAM. Las copias y buffers internos pueden aumentar el pico real.
3. No habilitar descargas grandes o paralelas por conveniencia; conservar la serialización del updater y medir el consumo antes de definir concurrencia adicional.
4. No emitir evidencia ni publicar staging cuando la descarga, la verificación oficial, la copia local o el cierre/sync fallen.

### Puerta de migración a streaming

Revisar esta decisión cuando exista una versión publicada de go-tuf con interfaces oficiales reader/writer para **todo el trayecto del target**, incluida la verificación por streaming de longitud y todos los hashes TUF. La adopción deberá conservar:

- resolución oficial de targets y delegaciones, consistent snapshot y metadata autenticada;
- límite de longitud exacto (incluida detección de exceso de bytes) y verificación de todos los algoritmos firmados;
- cancelación, reintentos acotados, allowlist de origen/ruta y redirects bloqueados;
- ausencia de escritura del target en la caché normal;
- escritura en el staging privado ya creado, cierre de writers, fsync y publicación no-replace;
- cleanup completo ante hash incorrecto, longitud distinta, cancelación, error de red, fallo de escritura y cierre fallido;
- pruebas adversariales y benchmarks de memoria con targets cercanos al máximo en Windows, macOS y Linux.

Hasta cerrar esa puerta, **el límite de 512 MiB no debe presentarse como streaming ni como cota de memoria del proceso**. Esta limitación no habilita un camino alternativo que omita la verificación oficial TUF.


## Publicación atómica sin reemplazo — 2026-12-01

### Hallazgo

La implementación anterior combinaba una comprobación `Lstat` del destino con `os.Root.Rename`. Esa secuencia no constituía una garantía atómica de no reemplazo: `Root.Rename` sigue la semántica de `os.Rename`, que puede sustituir un archivo regular de destino. Un escritor que creara el destino después de la comprobación y antes del rename podía perder su archivo. Una comprobación doble y el `flock` entre instancias SOPTRAZ no convertían esa secuencia en una operación kernel-level no-replace.

Referencias de API: [Go `os.Root.Rename`](https://pkg.go.dev/os#Root.Rename), [Linux `renameat2(2)`](https://man7.org/linux/man-pages/man2/renameat2.2.html) y [macOS `renameatx_np(2)`](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/renameatx_np.2.html).

### Implementación vigente

`renamePrivateNoReplace` abre los directorios origen y destino mediante el `os.Root` retenido por el resolver. Comprueba que cada descriptor sea un directorio privado, que su ruta sea canónica y que `Lstat` identifique el mismo objeto que el descriptor abierto. La publicación se hace relativa a esos descriptores:

- Linux: `unix.Renameat2(..., unix.RENAME_NOREPLACE)`.
- macOS: `unix.RenameatxNp(..., unix.RENAME_EXCL)`.

Ambas operaciones rechazan atómicamente cualquier entrada de destino ya existente. `EEXIST` se traduce a `ErrArtifactAlreadyInstalled`; si el filesystem/kernel no soporta la operación exclusiva o devuelve otro error, SOPTRAZ falla cerrado como `ErrArtifactMaterializerUnavailable`. **No existe fallback a `os.Root.Rename` ni a un patrón Lstat+rename.**

Los tests de `materialize_unix_test.go` prueban dos invariantes: (1) con un destino preexistente, el origen sigue presente y los bytes del destino no cambian; (2) con destino ausente, el origen se mueve al destino con el contenido exacto. CI #870 validó ambas plataformas Unix además de la matriz Windows, Race Detector, cinco suites de fuzzing e higiene.

### Límite y plataforma

El soporte de materialización sigue siendo Linux/macOS y condicionado al probe de cada filesystem/ACL. Un filesystem no compatible no recibe una publicación alternativa degradada: la operación falla cerrada. Windows continúa devolviendo `ErrArtifactMaterializerUnavailable` hasta implementar y revisar DACL, reparse points, handles y una primitiva de publicación no-replace equivalente. La CI general de Windows no implica que materializar esté habilitado allí.

Este cierre corrige la carrera entre el chequeo previo y la publicación para destinos preexistentes; no amplía el threat model frente a procesos del mismo UID o administradores, que permanece explícitamente fuera del aislamiento que ofrece la raíz privada.


## Diseño de seguridad para materialización Windows — propuesta bloqueada

**Estado: diseño por validar; materializador todavía deshabilitado.** La existencia de APIs en `golang.org/x/sys/windows v0.50.0` no equivale a que SOPTRAZ ya haya probado sus semánticas en los filesystems soportados. No se habilita Windows hasta completar implementación, pruebas nativas, recuperación y revisión independiente.

### 1. Recorrido de directorios y reparse points

- Abrir la raíz elegida inicialmente con `CreateFile` solicitando `READ_CONTROL`, lectura de atributos y recorrido de directorio, con `FILE_FLAG_BACKUP_SEMANTICS | FILE_FLAG_OPEN_REPARSE_POINT`. No compartir escritura ni borrado mientras el handle esté vivo. Validar que sea directorio, que no tenga `FILE_ATTRIBUTE_REPARSE_POINT`, y conservar identidad de volumen + File ID.
- Para cada componente descendiente, evaluar `NtCreateFile` relativo al handle del padre (`OBJECT_ATTRIBUTES.RootDirectory`), un solo componente por llamada, `OBJ_DONT_REPARSE`, `FILE_OPEN_REPARSE_POINT` y `FILE_DIRECTORY_FILE` cuando corresponda. Volver a consultar atributos y tag por handle y rechazar cualquier reparse point, junction, mount point, symlink, dispositivo o tipo inesperado. No resolver rutas descendientes concatenadas contra el directorio de trabajo.
- Retener handles de directorios durante cada operación. Comparar File ID y volumen cuando se vuelva a inspeccionar un componente; no confiar solo en la ruta canónica textual ni en `os.SameFile` si el adaptador no puede demostrar identidad estable.
- `OBJ_DONT_REPARSE` y `FILE_OPEN_REPARSE_POINT` cumplen funciones distintas: el primero impide continuar una resolución que intente atravesar un reparse point; el segundo permite abrir el propio objeto final para inspeccionarlo. El diseño debe probar ambos en cada componente.

### 2. Política DACL y propietario

El perfil inicial propuesto es **NTFS local** con DACL explícita y protegida para la raíz administrada. Al crearla, derivar el SID del usuario del token del proceso (no de una variable de entorno ni del nombre de cuenta); establecerlo como owner. La DACL del árbol administrado debe permitir control completo únicamente al SID propietario, LocalSystem y Builtin Administrators, con herencia de objeto/contenedor para archivos y subdirectorios. Marcar la DACL de la raíz como protegida contra herencia externa.

Al abrir o reabrir:
- Consultar owner y DACL mediante `GetSecurityInfo(handle, SE_FILE_OBJECT, OWNER_SECURITY_INFORMATION | DACL_SECURITY_INFORMATION)`; nunca consultar por ruta después de abrir el handle.
- Rechazar DACL ausente/null (que sería permisiva), ACE desconocidas/condicionales/objetos, ACE heredadas desde fuera de la raíz, SID no permitido con permiso de escritura/creación/borrado, `WRITE_DAC`, `WRITE_OWNER` o `DELETE`, y cualquier configuración ambigua.
- Verificar el owner esperado y el conjunto permitido de ACEs; comprobar que los descendientes solo hereden el perfil protegido de la raíz y no incorporen permisos de escritura externos.
- La ACL no pretende aislar procesos del mismo usuario ni administradores locales: ambos quedan explícitamente fuera del threat model del materializador. No prometer protección frente a quien puede tomar ownership, habilitar privilegios o modificar el kernel.

### 3. Creación exclusiva, staging y handles

Crear cada subdirectorio respecto del handle del padre con disposición `FILE_CREATE`, descriptor de seguridad aplicado en la creación y apertura de reparse point para inspección. Una colisión no se adopta: se vuelve a abrir solo mediante el flujo completo de validación. Crear el staging con nombre aleatorio, disposición exclusiva y DACL heredada de la raíz. Abrir el archivo de staging con `DELETE | FILE_WRITE_DATA | FILE_READ_ATTRIBUTES | READ_CONTROL`, share modes mínimos (sin compartir write/delete), y mantener el mismo handle desde escritura hasta publicación. Verificar longitud y todos los hashes TUF antes de cambiar el nombre; vaciar el contenido al dispositivo y cerrar el writer antes de publicar.

### 4. Publicación no-replace

Usar `NtSetInformationFile(sourceHandle, FileRenameInformationEx, ...)` con `Flags = 0` y `Reserved = 0`, `RootDirectory` apuntando al handle retenido del directorio de destino y solo el nombre relativo final. Si la clase extendida devuelve `STATUS_INVALID_INFO_CLASS`, `STATUS_INVALID_PARAMETER` o `STATUS_NOT_SUPPORTED`, se permite un único fallback a `FileRenameInformation` con `ReplaceIfExists = FALSE`. La clase clásica también falla cuando el destino existe. Cualquier otro error se devuelve sin retry. Si ambas clases fallan, la publicación queda no disponible y se falla cerrado. Convertir la colisión a `ErrArtifactAlreadyInstalled`; no hacer `Lstat` + rename, `MoveFileEx(REPLACE_EXISTING)`, ni ningún fallback que pueda sustituir el archivo existente.

Antes de mover, demostrar que origen y destino pertenecen al mismo volumen y filesystem admitido. Mantener abiertos los handles de origen y ambos directorios durante la operación; comparar identidad del artefacto por handle antes y después. Probar la semántica en NTFS en las versiones de Windows que SOPTRAZ declare soportadas y verificar el caso de destino creado en la ventana de carrera.

### 5. Durabilidad y recuperación

`FlushFileBuffers` confirma el vaciado de buffers del archivo abierto; no demuestra por sí solo la persistencia del cambio de nombre ni equivale a `fsync` de directorio en Unix. No declarar equivalencia de durabilidad hasta comprobar el comportamiento documentado de NTFS, la opción write-through disponible para las operaciones elegidas y los resultados de pruebas de corte/reinicio. La aceptación requiere, como mínimo, pruebas de interrupción entre escritura, flush, rename, actualización del registro y cierre; después de reiniciar, el resolver debe encontrar el artefacto antiguo completo o el nuevo completo, nunca un archivo parcial aceptado.

Si la plataforma/filesystem no permite probar la garantía requerida, devolver `ErrArtifactMaterializerUnavailable`. La primera implementación Windows puede permanecer deshabilitada incluso si el rename exclusivo ya pasa sus tests: DACL, reparse points, identidad y recuperación son puertas separadas.

### 6. Criterios verificables para habilitar Windows

1. Tests nativos de creación relativa por handle y rechazo de symlink, junction, mount point y reparse point en cada nivel.
2. Tests de DACL: owner equivocado, DACL null/ausente, ACE amplia a Users/Authenticated Users/Everyone, ACE heredada no permitida, permisos WRITE_DAC/WRITE_OWNER/DELETE, y aceptación del perfil exacto de usuario + SYSTEM + Administrators.
3. Tests de share modes: escritura, borrado, renombrado y cambio de ACL concurrentes deben fallar mientras se retienen los handles protegidos.
4. Tests de `FileRenameInformationEx` y del fallback clásico `FileRenameInformation/ReplaceIfExists=false`, con y sin destino, destino concurrente, destino directorio, volumen distinto, filesystem no admitido y códigos NTSTATUS; jamás reemplazar. El fallback solo se activa ante `STATUS_INVALID_INFO_CLASS`, `STATUS_INVALID_PARAMETER` o `STATUS_NOT_SUPPORTED`.
5. Tests de identidad por volumen/File ID para detectar sustitución de handle/ruta.
6. Pruebas de recuperación en NTFS y revisión de seguridad Windows independiente. Hasta completar todo: `ErrArtifactMaterializerUnavailable`.

Referencias primarias: [`NtCreateFile`](https://learn.microsoft.com/windows/win32/api/winternl/nf-winternl-ntcreatefile), [`GetSecurityInfo`](https://learn.microsoft.com/windows/win32/api/aclapi/nf-aclapi-getsecurityinfo), [`FILE_RENAME_INFORMATION_EX`](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-fscc/4217551b-d2c0-42cb-9dc1-69a716cf6d0c), [`FILE_RENAME_INFO`](https://learn.microsoft.com/windows/win32/api/winbase/ns-winbase-file_rename_info), [`FlushFileBuffers`](https://learn.microsoft.com/windows/win32/api/fileapi/nf-fileapi-flushfilebuffers).
