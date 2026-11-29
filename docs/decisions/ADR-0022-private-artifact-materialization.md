# ADR-0022: Materialización privada de artefactos verificados por TUF

- Estado: Propuesta en revisión mediante [PR #109](https://github.com/JavierGrecco/SOPTRAZ/pull/109); no integrada en `main`.
- Fecha: 2026-11-29
- Relacionada: ADR-0015 (catálogo TUF), ADR-0019 (verificador offline), ADR-0020 (tiempo confiable), M1.5.
- Alcance: crear una raíz privada nueva y publicar bytes exactos de un target ya autenticado. No incluye descarga ni ejecución.

## Contexto

El resolver existente podía validar un archivo instalado bajo una raíz confinada, pero no podía demostrar que esa raíz se hubiera protegido desde el primer byte. Aplicar `chmod` o ACL después de encontrar una carpeta preexistente no revoca handles de escritura que otros procesos ya hubieran abierto.

La siguiente frontera de M1.5 necesita unir tres evidencias: descriptor TUF autenticado, bytes que coinciden exactamente con su tamaño y SHA-256, y objeto de filesystem que permanece bajo una raíz privada. La emisión de evidencia no debe ocurrir mientras exista un writer del staging ni antes de revalidar la identidad del archivo publicado.

## Decisión propuesta

### 1. Mantener TUF como autoridad de contenido

- `OfflineCatalogVerifier.MaterializeVerifiedArtifact` recibe un descriptor Artifact autenticado por el replay offline TUF y un stream de bytes.
- Antes de consumir el `FreshBatch` temporal, exige que el resolver tenga capacidad de materialización privada. Un resolver de solo lectura se rechaza sin avanzar el high-water.
- La copia solo se acepta si el número de bytes coincide exactamente con `SizeBytes` y el SHA-256 calculado durante la escritura coincide con el descriptor autenticado.
- El high-water temporal ya aceptado no se revierte si luego falla la copia local. Esa política evita que un fallo de disco o una cancelación conviertan metadata temporalmente aceptada en una oportunidad de replay. El método devuelve error y no emite evidencia parcial.
- `OfflineVerifiedArtifact` sigue siendo opaco. Solo se emite después de revalidar la ruta, el descriptor y la identidad del mismo objeto de filesystem; sus getters entregan copias. `Revalidate()` es una comprobación puntual y no una autorización de ejecución.

### 2. Crear la raíz privada desde cero

- `NewPrivateResolver(parent, leaf)` inspecciona el padre antes de crear el destino. El inspector resuelve cualquier alias simbólico a su ruta canónica y luego recorre la ruta real por descriptores sin seguir symlinks durante la apertura.
- El leaf debe ser un componente portable y no debe existir. No se adopta, corrige ni endurece una raíz preexistente.
- La raíz se crea con permisos de propietario, se sincroniza su directorio padre y se inicializa con un marcador privado, un directorio interno y staging.
- `OpenPrivateResolver` solo reabre raíces creadas por el flujo anterior; revalida marcador, directorios, ancestros, permisos y ACL antes de habilitar materialización.
- No se amplía la confianza por encontrar un marcador válido dentro de una carpeta arbitraria: el árbol completo vuelve a inspeccionarse.

### 3. Staging, publicación y durabilidad

- Cada operación se serializa con mutex por resolver y lock interproceso bajo la raíz privada.
- El archivo temporal usa nombre aleatorio y creación exclusiva `O_EXCL`; permanece privado mientras se copia.
- La fuente no puede cambiar el tamaño o digest aceptados. Los flujos truncados, sobredimensionados, sin progreso, cancelados o con digest incorrecto fallan sin publicar el destino.
- El writer se cierra antes de inspeccionar el staging. Solo después de verificar tamaño, digest y política de protección se fija el modo final y se publica mediante rename dentro de la misma raíz.
- La escritura del archivo se sincroniza; también se sincronizan el padre de la raíz al crearla, el padre de cada directorio intermedio nuevo, el staging y el directorio destino. Un fallo de sync impide emitir evidencia.
- Los destinos presentes se rechazan. La serialización evita que dos instancias cooperantes publiquen el mismo target; los procesos con el mismo UID y los administradores quedan fuera del modelo de amenaza.
- Al iniciar una operación bajo lock se inspecciona y limpia staging huérfano. La recuperación no adopta ni publica archivos incompletos.
- El contexto se comprueba entre lecturas, al terminar la copia, antes de renombrar y después de sincronizar la publicación. Si se cancela después del rename, se intenta retirar únicamente el inode publicado por esa operación y sincronizar el directorio. Un `io.Reader` genérico puede bloquear dentro de `Read`; el consumidor debe proporcionar una fuente cuya propia operación de lectura respete la cancelación si necesita interrumpir una lectura bloqueada.

### 4. Límites por plataforma

| Plataforma | Política propuesta |
|---|---|
| Linux | Descriptor walk con `openat(O_NOFOLLOW)`, verificación de identidad, propietario/modos y rechazo de ACL POSIX no vacías/no verificables. Solo ext4, XFS, Btrfs, tmpfs y overlayfs; otros filesystems quedan unavailable. |
| macOS | Inspección por descriptor de árbol y ACL mediante el probe Darwin. Requiere CGO y una interfaz ACL verificable; builds sin CGO o volúmenes no compatibles quedan unavailable. |
| Windows | `ErrArtifactMaterializerUnavailable` hasta implementar y auditar comprobación DACL, reparse points, handles sin share-write/delete y publicación realmente no-replace. No se degrada a comprobaciones path-based. |
| Otros | Fail-closed: capacidad no disponible. |

### 5. Modelo de amenaza y no objetivos

- Se protegen las escrituras de otros usuarios/procesos que no tengan el mismo UID ni privilegios administrativos, dentro de las garantías del filesystem inspeccionado.
- Procesos con el mismo UID, administradores, kernel comprometido o claves raíz de TUF comprometidas quedan fuera de esta frontera.
- La API no descarga metadata ni targets, no extrae paquetes, no inicia shell, no resuelve PATH, no invoca osquery y no crea procesos.
- El token no es un permiso de ejecución. La revalidación sigue separada del futuro `execve`/CreateProcess y no cierra por sí sola la ventana TOCTOU del lanzamiento.

## Pruebas y aceptación

1. Crear raíz nueva y rechazar raíz preexistente; verificar alias de padre y uso exclusivo de la ruta canónica.
2. Rechazar filesystem desconocido, ACL no inspeccionable, symlinks/reparse points y ancestros con permisos inseguros.
3. Aceptar solo bytes de tamaño y SHA-256 exactos; no publicar en truncado, exceso, digest incorrecto o lector sin progreso.
4. Cancelar antes de la copia, durante la copia y al devolver los últimos bytes; no dejar destino ni staging temporal.
5. Probar no sobrescritura, recuperación de staging huérfano y concurrencia entre dos resolvers.
6. Verificar que un resolver read-only sea rechazado antes de consumir `FreshBatch`.
7. Verificar que una falla de bytes no emita token parcial y conserve el high-water temporal ya aceptado.
8. Ejecutar Windows, macOS y Ubuntu, Race Detector, fuzzing e higiene en el SHA exacto final del PR.
9. Mantener el runner bloqueado hasta que exista una estrategia de identidad/launch por plataforma, con garantías contra TOCTOU.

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
- No hay descarga, composition root de instalación, runner ni ejecución.

## Referencias

- [ADR-0015 — catálogo TUF](ADR-0015-tuf-artifact-catalog.md).
- [ADR-0019 — verificador offline TUF](ADR-0019-offline-tuf-catalog-verifier.md).
- [ADR-0020 — tiempo confiable y recuperación del reloj](ADR-0020-trusted-time-and-clock-recovery.md).
- [Investigación de identidad del ejecutable en el lanzamiento](../research/process-launch-identity.md).
- [PR #109 — materializador privado](https://github.com/JavierGrecco/SOPTRAZ/pull/109).
