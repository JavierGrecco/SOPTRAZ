# Identidad del ejecutable en el lanzamiento (M1.5)

**Estado:** investigación técnica con probes de test integrados en PR #101; no implementa ni habilita ejecución.  
**Corte:** 2026-11-29.  
**Bloqueo que resuelve:** evitar que el proceso lanzado corresponda a otro archivo distinto del artefacto autenticado por TUF.

## 1. Por qué es una puerta separada

La cadena actual ya cubre varias garantías distintas:

- PR #89: metadata TUF/descriptor y bytes locales coincidentes mediante `OfflineCatalogVerifier.VerifyInstalledArtifact`.
- PR #94: `artifact.Resolver.Revalidate` vuelve a abrir el archivo bajo la misma raíz, compara tamaño/SHA-256 y exige `os.SameFile`.
- PR #98: `OfflineVerifiedArtifact` y `RevalidatedOfflineArtifact` son opacos; `supervisor.NewProcessPreflight` ata la evidencia al perfil y `RevalidateBeforeLaunch` repite la comprobación.

Eso prueba identidad en el instante de cada comprobación. No hace atómica la última revalidación con la apertura que realiza el sistema operativo al crear el proceso. Si el launcher vuelve a resolver una ruta mutable, una sustitución entre ambas operaciones puede hacer que se ejecute otro objeto. Por ello `ProcessPreflight` no es autorización de ejecución y el runner sigue bloqueado.

## 2. Modelo y límites de la garantía

La primera implementación debe declarar qué adversario cubre:

- Debe impedir sustituciones concurrentes por otros usuarios/procesos que no tengan permiso para modificar la raíz administrada.
- La raíz, sus ancestros y el proceso de actualización deben tener una política de escritura coherente. Un archivo abierto no basta si otro actor conserva permiso para modificar sus bytes o reemplazar un directorio padre.
- No se debe prometer protección frente a administrador/root, kernel comprometido ni malware que opere con la misma identidad y permisos efectivos que SOPTRAZ. Para cubrir ese escenario haría falta separar identidades y autoridad mediante un servicio/broker con otro principal; no se consigue solo con hashes, locks de aplicación o permisos del mismo usuario.
- Una limitación o API no soportada en un SO/filesystem debe resultar en capacidad no disponible. Nunca degradar silenciosamente a una ejecución por ruta después de fallar el mecanismo fuerte.

El criterio de aceptación no es “se volvió a calcular el hash”: es “el kernel inició el mismo objeto autenticado, o la operación falló sin ejecutar un sustituto”.

## 3. Hallazgos por sistema operativo

### Linux

Linux documenta `execveat(dirfd, "", argv, envp, AT_EMPTY_PATH)`: el descriptor designa directamente el archivo ejecutable, por lo que evita una segunda búsqueda por nombre. La API permite un descriptor obtenido con `O_PATH`. Véase [execveat(2)](https://www.man7.org/linux/man-pages/man2/execveat.2.html).

Hay una excepción importante para scripts con `#!`: si el descriptor se cierra al hacer exec (FD_CLOEXEC), el intérprete no puede volver a abrir el script y el lanzamiento falla con `ENOENT`. Si se deja abierto, el descriptor sobrevive en el intérprete. La documentación explica esta limitación; no debe ignorarse ni resolverse quitando CLOEXEC indiscriminadamente.

Go documenta `Cmd.ExtraFiles` como descriptores heredados a partir del número 3, pero la documentación no lo presenta como una abstracción de ejecución por descriptor y el mecanismo no está soportado en Windows: [paquete os/exec, Go 1.27.4](https://pkg.go.dev/os/exec). Un prototipo puede comparar `execveat` real con el candidato `/proc/self/fd/N` + `ExtraFiles`, pero no son contratos intercambiables y ambos requieren pruebas de arquitectura/kernel y de formato ejecutable.

**Probe PR #101 (CI #636):** el test abrió el binario, movió el nombre original, escribió bytes no ejecutables en esa ruta y lanzó `/proc/self/fd/3` con el descriptor heredado. En el runner Ubuntu el proceso hijo produjo el marcador del binario abierto: el nombre sustituido no fue el que se ejecutó. Esto valida ese patrón en el entorno CI probado, no todos los filesystems, arquitecturas, montajes `noexec` ni mutación in-place. Tampoco sustituye un prototipo directo de `execveat(AT_EMPTY_PATH)`.

**Dirección de investigación:** priorizar un ejecutable nativo ELF. Decidir explícitamente si la primera versión rechaza scripts; no admitirlos por accidente. Evaluar descriptor O_PATH, confinamiento del resolver, mutación in-place y herencia/CLOEXEC. Confirmar cómo invocar el syscall desde el proceso hijo sin introducir un fork inseguro ni una dependencia accidental de CGO.

### macOS

La documentación pública revisada de Apple describe `execve` y `posix_spawn` con una ruta como identidad de la imagen ejecutable; `posix_spawnp` agrega búsqueda por PATH, que SOPTRAZ no debe usar. Los descriptores que no tienen close-on-exec pueden permanecer abiertos en el nuevo proceso, pero esto por sí solo no demuestra que el kernel ejecute la imagen desde ese descriptor.

Referencias: [unistd.h de Apple Libc](https://github.com/apple-oss-distributions/Libc/blob/main/include/unistd.h#L2975-L2985), [posix_spawn(2), Apple](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/posix_spawn.2.html#L24-L64) y [kern_exec.c de XNU](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/kern_exec.c#L2945-L3005). La cabecera pública actual declara `execve(const char *file, ...)` y no contiene una declaración `fexecve`; la inspección fue del árbol público actual de Apple Libc, no de símbolos privados o todos los SDK históricos. La documentación de `posix_spawn` define `path` como el ejecutable y explica que los descriptores heredados permanecen abiertos, pero solo se modifican mediante `file_actions`: heredar FD 3 no cambia qué imagen carga el kernel. En XNU, `exec_save_path` copia la ruta recibida por `execve` para `dyld` antes de la resolución `namei`; la propia fuente describe esa dependencia de la ruta. Estos indicios convergen en que no hay una API pública documentada de ejecución arbitraria por descriptor en macOS. No debe suponerse que `/dev/fd/N` ni un FD heredado equivale a ejecutar por handle.

**Probe PR #101 (CI #636):** el test Mach-O heredó un descriptor como FD 3 y pidió lanzar `/dev/fd/3`; el runner macOS 26 ARM64 devolvió `EACCES` (`permission denied`). El test registra explícitamente ese patrón como no soportado, no como aprobación. El resultado solo descarta esa técnica concreta. La inspección de la cabecera pública de Apple Libc no encontró una declaración `fexecve`, y las interfaces públicas consultadas documentan `execve`/`posix_spawn` por ruta; no hay hoy una alternativa pública por descriptor que podamos afirmar como disponible.

**Resultado de la auditoría de API pública:** no se encontró un mecanismo soportado por FD. `posix_spawn` es path-based; sus `file_actions` controlan descriptores del hijo, no seleccionan la imagen ejecutable. El probe `/dev/fd/3` devuelve `EACCES` en el runner probado. No usar APIs privadas ni seguir probando combinaciones de FDs heredados como si fueran una identidad de imagen.

**Alternativa a validar bajo el threat model documentado (no una ejecución por handle):** SOPTRAZ puede evaluar `posix_spawn` con ruta absoluta si demuestra que el ejecutable y todos sus directorios ancestros viven bajo un árbol administrado que otros usuarios/principales no pueden escribir, borrar, renombrar ni cambiar de ACL. La secuencia candidata es: abrir el binario sin seguir symlinks; verificar hash/tamaño desde el descriptor; recorrer y validar todos los ancestros; comprobar propietario, modos POSIX y ACL efectivas; mantener excluida una actualización concurrente; volver a comparar identidad/ruta; y lanzar el path absoluto con `posix_spawn` (nunca `posix_spawnp`/PATH). Esta opción cubre sustituciones por otros principales solo si las ACL y el filesystem hacen imposible esa mutación durante la ventana; no protege contra otro proceso con el mismo UID ni un administrador, límites ya excluidos del modelo. No aprobar hasta contar con un validador macOS de permisos/ACL, pruebas sobre APFS y volúmenes objetivo, y una matriz adversarial que intente rename, unlink, ACL edit y reemplazo de ancestros desde otra identidad. Si no puede verificarse la protección del árbol, devolver capacidad no disponible. Un broker/LaunchDaemon con otro principal sigue siendo alternativa de arquitectura, pero exige IPC estrecha, instalación/custodia del servicio, store administrado por el broker y garantías explícitas de que el proceso hijo no se eleva; no es un atajo ni un requisito implícito.

**Inspección ACL por descriptor: nuevo mecanismo a probar (PR #105, laboratorio):** no tomar `acl_get_fd_np()` como la única fuente de verdad: su implementación de Libc obtiene el ACL mediante `fstatx_np` + `filesec_get_property`, y `NULL/ENOENT` puede aparecer tanto en ausencia como en ACL vacía según los fixtures observados. La implementación pública de `Libc/sys/statx_np.c` contiene una distinción interna más útil: compara `fsec_acl.acl_entrycount` con `KAUTH_FILESEC_NOACL`; cuando coincide limpia `FILESEC_ACL`, y cuando no coincide marca `FILESEC_ACL_RAW`/tamaño como propiedades válidas, incluso si el conteo es cero.

El probe agregado en `internal/platform/darwinaclprobe` prueba esta cadena sin conectarla al supervisor:

1. `fgetattrlist(fd, ...)` consulta `VOL_CAP_INT_EXTENDED_SECURITY` sobre el volumen del descriptor. El bit `valid` debe anunciar el atributo y `capabilities` debe indicar soporte; si falta cualquiera, el resultado es `unavailable`, no “ACL ausente”. La implementación actual de XNU resuelve el vnode raíz del mismo mount para las consultas de atributos de volumen hechas desde descriptor.
2. `fstatx_np(fd, &stat, filesec)` recupera el registro de seguridad del objeto abierto.
3. `filesec_query_property(filesec, FILESEC_ACL, &valid)` consulta si el registro lleva propiedad ACL. La implementación de Libc escribe `FS_ISVALID`, que devuelve una máscara de bits (`FS_VALID_ACL == 1<<5`), no necesariamente el literal `1`; el wrapper normaliza `valid != 0` a `present`. Cualquier error de syscall/query falla cerrado.
4. El test macOS/CGO abre un directorio temporal y un archivo temporal por descriptor, elimina explícitamente cualquier ACL heredada con `filesec_set_property(FILESEC_ACL, _FILESEC_REMOVE_ACL)` + `fchmodx_np`, y exige `StateAbsent`. Después intenta aplicar ACL extendida de cero entradas y registra el estado observado. Un ACL no vacío de una ACE para el owner es el control positivo y debe producir `StatePresent`. La lectura directa del xattr `com.apple.system.Security` se intentó como diagnóstico, pero el runner devolvió `EPERM`; no forma parte de la prueba ni se usa como mecanismo. Un descriptor cerrado debe devolver `unknown/error`.

Estas APIs están declaradas en headers Darwin públicos bajo `_DARWIN_C_SOURCE` (`fstatx_np` en `sys/stat.h`; `filesec_t`/`filesec_query_property` en `sys/fcntl.h`; `fgetattrlist` en `unistd.h`). Son extensiones no POSIX. Los probes macOS CI #657/#668 muestran que, después de `acl_set_fd_np(acl_init(0))`, `filesec_query_property` continúa observando `StateAbsent` en el runner macOS 26 ARM64; la lectura directa del xattr raw devolvió `EPERM`, así que no afirmamos si APFS elimina el ACL o si el setter no lo persiste. El control positivo de una ACE no vacía para el owner produce `StatePresent`, confirmando que el mecanismo detecta ACLs reales presentes. El wrapper normaliza la máscara `FS_VALID_ACL` (32), que `filesec_query_property` devuelve mediante `FS_ISVALID`, a un booleano. CI #670 y post-merge #671 aprobaron 6/6, incluido el paso verbose macOS. **Política inicial recomendada:** rechazar cualquier ACL extendida presente en el ejecutable o en cualquiera de sus directorios ancestros; no hace falta interpretar ACEs para un comportamiento fail-closed. Un parser de ACE solo se justificaría si un requisito futuro permite una lista blanca de ACLs. El prototipo experimental `InspectProtectedTree` recorre desde `/` con `openat(O_NOFOLLOW)`, exige directorios/archivo regular, owner root o euid, ausencia de escritura group/other, ejecutable sin setuid/setgid ni hard links, ausencia de ACL extendida en cada descriptor y revalida `os.SameFile` contra la ruta canónica. **No detecta descriptores de escritura abiertos antes de endurecer el árbol**; por eso no demuestra por sí solo integridad de bytes durante el launch. Una instalación futura deberá crear el artefacto directamente dentro de un árbol ya privado, sin exponer handles de escritura a otros principales, y conservar el origen de esa instalación como evidencia. Procesos del mismo UID y administradores siguen fuera del modelo. La ruta macOS solo puede pasar si el volumen declara soporte ACL, el probe indica ausencia en cada descriptor y owner/modos POSIX + permisos de todos los ancestros protegen el árbol ante otros principales. Builds sin CGO y filesystems sin soporte continúan en `unavailable`; no hay runner macOS. La inspección de árbol sigue aislada y no debe conectarse al supervisor hasta resolver la procedencia del artefacto y el riesgo de escritores preexistentes.

**Probe integrado: inspección del árbol macOS (PR #107, squash `32800d2`):** `darwinaclprobe.InspectProtectedTree(path)` recorre desde `/` usando descriptores de directorio y `openat(O_NOFOLLOW)`. Para cada ancestro y el ejecutable exige volumen con ACL soportada y propiedad ACL ausente; owner root o EUID; ningún bit de escritura para grupo/otros. Para el último objeto exige archivo regular, al menos un bit de ejecución, sin setuid/setgid y exactamente un hard link. Conserva descriptores durante la inspección y vuelve a comparar cada nombre canónico con `os.SameFile`. Si hay ACL, permiso inseguro o hard link devuelve `ErrProtectedTreeUnsafe`; si no puede inspeccionar o el filesystem/build carece de soporte, `ErrProtectedTreeUnavailable`. Hay stubs fail-closed fuera de `darwin && cgo`. CI del head #683 y post-merge #684 aprobaron 6/6 en macOS 26 ARM64, Windows y Ubuntu, Race Detector, cinco fuzzers e higiene (#77). El paquete está integrado, pero sigue siendo una observación de laboratorio sin consumidor productivo.

Los tests macOS cubren aceptación de un ejecutable temporal privado, rechazo de ancestro group-writable, ACL no vacía en ancestro y ejecutable, hard links, setuid, owner no confiable, archivo sin permiso de ejecución y rutas inválidas. **Esto no es una garantía de lanzamiento**: el inspector cierra sus descriptores al retornar, no coordina con updater/escritores, no mantiene un handle hasta `posix_spawn`, no comprueba que la ruta esté bajo la raíz administrada ni la liga al descriptor/hash de `ResolvedArtifact`, y no detecta escritores que otros principales abrieron antes de endurecer el árbol. Tampoco cubre procesos con el mismo UID ni administradores. Solo observa el árbol en un instante; no se conecta a `ProcessPreflight`, no implementa `posix_spawn`, runner ni ejecución.

### Próxima puerta: materialización privada y evidencia de instalación

El siguiente bloque de trabajo debe preceder a cualquier runner: instalar/materializar el artefacto en un árbol que nazca privado, no intentar volver seguro un archivo preexistente con un `chmod` posterior. La operación futura debe componerse con el `artifact.Resolver` y conservar una única evidencia opaca entre descriptor TUF, bytes y objeto final.

Contrato propuesto para el materializador (aún no implementado):
1. Aceptar solo un origen ya autenticado por TUF y entregado como bytes/descriptor confiable; validar tamaño, digest y plataforma antes de publicar.
2. Crear un directorio de staging de nombre impredecible dentro de la raíz gestionada, con permisos restrictivos desde su creación; verificar por descriptor tipo, owner, modo, ancestros y ACL según SO.
3. Crear el destino con semántica exclusiva/no-replace (`O_CREAT|O_EXCL|O_NOFOLLOW` en Unix, creación exclusiva y handle sin share-write/delete en Windows). No abrir ni exponer handles de escritura a procesos externos; el materializador conserva el único writer.
4. Copiar en streaming mientras calcula SHA-256 y cuenta bytes con límites estrictos. Rechazar truncamiento, exceso, mismatch del descriptor y cualquier error de lectura/escritura; comprobar además identidad del objeto abierto antes de seguir.
5. Aplicar el modo final no escribible por grupo/otros, hacer `fsync` del archivo y del directorio de staging, cerrar el último handle de escritura y publicar mediante rename atómico/no-replace dentro del mismo filesystem. Sin publicar archivos parciales.
6. Reabrir desde la raíz gestionada y volver a validar bytes, owner/mode, enlaces, ACL y objeto; emitir `InstalledArtifact` opaco ligado a `ResolvedArtifact`, descriptor TUF/hash, managed-root ID, file identity y transacción de instalación. Un path suelto nunca es prueba.
7. En cualquier fallo, no emitir token ni dejar un destino parcialmente visible; limpiar solo el staging propio, con rollback seguro y sin seguir symlinks/reparse points. Registrar incidente local con ID de transacción, sin filtrar rutas sensibles.
8. El modelo inicial excluye el mismo UID y administradores; si se necesita cubrirlos, detenerse y diseñar un broker con identidad separada, IPC autenticada y política de privilegios.

**Invariante esencial:** un `InstalledArtifact` solo puede emitirse cuando la única entidad con escritura durante la materialización era el proceso instalador confiable y los handles de escritura quedaron cerrados antes de publicar. La inspección posterior no puede demostrar retrospectivamente ese hecho; debe conservarse como evidencia creada por el propio materializador.

### Firma de código de Apple: defensa en profundidad, no sustituto de la protección del árbol

Se revisó la API pública de Code Signing Services para valorar una verificación de identidad del proveedor en macOS:

- `SecStaticCodeCreateWithPathAndAttributes` crea un objeto de código estático a partir de una URL/ruta absoluta; ese objeto representa código en disco y **no está intrínsecamente vinculado a un proceso en ejecución**.
- `SecStaticCodeCheckValidity` valida los componentes sellados (incluidos recursos cuando corresponda) y permite exigir un `SecRequirement` explícito. Pero Apple documenta que solo es seguro cuando el código no está sujeto a modificación concurrente y que el resultado solo es válido mientras permanezca sin modificar. Por eso **no resuelve TOCTOU ni los descriptores de escritura preexistentes** identificados en PR #107.
- Para un Mach-O universal, Apple indica usar `kSecCSCheckAllArchitectures`; si se debe validar una arquitectura concreta, el objeto estático puede construirse con atributos de arquitectura. No se debe validar solo una slice y asumir que la elegida para ejecutar también quedó cubierta.
- `SecCodeCheckValidity` valida dinámicamente un objeto `SecCode` asociado a código en ejecución. Su garantía frente a modificaciones del origen en filesystem no convierte esa API en un preflight pre-launch para `posix_spawn`.
- Los requisitos de firma expresan la política que define el consumidor; la API no decide por sí sola qué publisher es aceptable.

**Decisión:** no implementar una firma de código como fallback ni sustituir TUF/ACL/identidad de árbol. Si más adelante hay un requisito de publisher identity para un artefacto firmado, añadirlo como condición adicional (Team ID/designated requirement fijado por política, todas las arquitecturas relevantes), mantener TUF+SHA-256 como autenticación exacta del artefacto y fallar cerrado ante firma ausente/no esperada cuando esa condición se haya configurado. Antes de ello, resolver instalación privada desde el primer byte y writers preexistentes.

Fuentes Apple: [Code Signing Services](https://developer.apple.com/documentation/security/code-signing-services), [SecStaticCodeCreateWithPathAndAttributes](https://developer.apple.com/documentation/security/secstaticcodecreatewithpathandattributes%28_%3A_%3A_%3A_%3A%29), [SecStaticCodeCheckValidity](https://developer.apple.com/documentation/security/secstaticcodecheckvalidity%28_%3A_%3A_%3A%29), [Static Code Validation Flags](https://developer.apple.com/documentation/security/static-code-validation-flags), [SecCodeCheckValidity](https://developer.apple.com/documentation/security/seccodecheckvalidity%28_%3A_%3A_%3A%29).

Fuentes de implementación: [Libc statx_np.c](https://github.com/apple-oss-distributions/Libc/blob/main/sys/statx_np.c), [Libc acl_file.c](https://github.com/apple-oss-distributions/Libc/blob/main/posix1e/acl_file.c), [Libc filesec.c](https://github.com/apple-oss-distributions/Libc/blob/main/gen/filesec.c), [XNU sys/stat.h](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/sys/stat.h), [XNU sys/fcntl.h](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/sys/fcntl.h), [XNU sys/attr.h](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/sys/attr.h) y [XNU vfs_attrlist.c](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/vfs/vfs_attrlist.c). Referencias de ACL: [acl_get(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get.3.html), [acl_get_entry(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get_entry.3.html), [acl_get_permset(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get_permset.3.html).

### Windows

`CreateProcessW` acepta `lpApplicationName` como nombre del módulo y documenta riesgos de ambigüedad/búsqueda cuando se deja NULL o se depende de la línea de comandos. SOPTRAZ debe pasar una ruta absoluta no ambigua y argumentos construidos por el supervisor, nunca buscar el ejecutable en PATH: [CreateProcessW](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-createprocessw).

`CreateFileW` controla el acceso compartido. Si no se permite `FILE_SHARE_WRITE`, las aperturas posteriores que soliciten escritura no son compatibles; si no se permite `FILE_SHARE_DELETE`, se bloquean aperturas que soliciten borrar/renombrar. La compatibilidad también se comprueba contra handles ya abiertos, y las restricciones duran hasta cerrar el handle: [CreateFileW](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew) y [Creating and Opening Files](https://learn.microsoft.com/en-us/windows/win32/fileio/creating-and-opening-files).

**Probe PR #101 (CI #636):** el test abrió el ejecutable con `CreateFile` y compartición solo de lectura. En el runner Windows el handle impidió abrir para escritura y renombrar; un escritor abierto previamente impidió adquirir el handle restrictivo; `CreateProcessW` pudo iniciar el binario mientras el handle seguía abierto. Esto prueba el comportamiento observado en ese runner y filesystem, no cierra la carrera por cambio de directorios ancestros/reparse points ni demuestra resistencia a mutación por un actor con privilegios equivalentes.

**Dirección de investigación:** conservar el handle mientras se llama a `CreateProcessW` con `lpApplicationName` absoluto y probar mutación del archivo, escritores ya abiertos, reemplazo de ancestros y reparse points en NTFS y otros filesystems objetivo. La documentación no especifica el patrón interno de apertura del loader, así que el resultado CI es evidencia experimental, no una garantía general. Go confirma que `os/exec.Cmd.ExtraFiles` no está soportado en Windows; se requiere un adaptador Win32 explícito o protección de handles/ACL demostrada.

## 4. Matriz de pruebas antes de autorizar el runner

Cada implementación por SO debe tener pruebas de integración reales, no solo mocks:

1. **Objeto correcto:** el fixture A escribe un identificador inequívoco. Tras autenticación/revalidación, el hijo debe demostrar que es A.
2. **Reemplazo por B:** otro proceso intenta renombrar, reemplazar por symlink/hard link/reparse point o cambiar el directorio padre en la ventana de lanzamiento. El resultado permitido es A o error; nunca B.
3. **Mutación in-place:** intentar truncar/escribir el mismo objeto antes y durante el lanzamiento. Si la plataforma no puede impedirlo con los permisos/handles establecidos, la garantía debe reducirse o el lanzamiento rechazarse.
4. **Escritor preexistente:** abrir primero el archivo con escritura y verificar que el mecanismo fuerte rechaza el lanzamiento o demuestra que el objeto no puede cambiar. No aceptar como válida una revalidación hecha antes de detectar ese escritor.
5. **Dos versiones same-size:** sustituir A por B de igual tamaño; no confiar solo en tamaño, nombre, timestamp ni inode reutilizable.
6. **Confinamiento:** symlinks, junctions/reparse points, ancestros renombrados, hard links, rutas con espacios, mayúsculas/minúsculas y sistemas de archivos compatibles.
7. **Formato:** ELF/Mach-O/PE nativo. Los scripts y sus intérpretes requieren una política distinta; para la primera vertical se recomienda rechazarlos salvo que la prueba de identidad del intérprete y del script esté definida.
8. **Carrera repetida:** ejecutar miles de intentos concurrentes con un atacante de prueba y verificar que nunca se observa el marcador de B. Registrar filesystem, SO, arquitectura y mecanismo.
9. **Sin fallback:** inyectar errores de API, falta de permisos y filesystem no soportado; el supervisor devuelve capacidad no disponible y no intenta `exec.Command(path)` como alternativa.
10. **Auditoría:** registrar el hash/descriptor, procedencia TUF, perfil, método de lanzamiento, identidad observada antes/después, resultado y causa de fallo, sin guardar secretos.

La matriz debe correr en Windows, macOS y Linux sobre los filesystems objetivo; un runner CI no sustituye pruebas sobre volúmenes reales cuando la garantía depende del filesystem.

## 5. Secuencia de implementación propuesta

1. Escribir prototipos aislados por plataforma y pruebas destructivas controladas; no añadir aún un método público `Run`.
2. Elegir por plataforma solo un mecanismo que pase la matriz. Documentar explícitamente el nivel de garantía y límites del filesystem.
3. Integrar la apertura/retención del objeto con el resolver, evitando que el runner reciba una ruta libre. El token debe conservar el handle/descriptor real hasta el instante requerido por la API.
4. Implementar el runner únicamente donde la garantía aprobada sea suficiente; capacidad ausente en los otros targets hasta completar sus pruebas.
5. Después conectar entorno mínimo, stdin cerrado, argv tipado, Job Objects/grupos de procesos, timeout, cancelación, salida acotada y auditoría ya preparada por M1.5.
6. Recién entonces ejecutar osquery de forma opcional y read-only. Ningún fixture de contrato debe confundirse con una release autenticada.

## 6. Resultados y decisión provisional

| Plataforma | Resultado del probe PR #101 | Qué demuestra | Qué no demuestra |
|---|---|---|---|
| Linux | `/proc/self/fd/3` pasó en Ubuntu CI después de sustituir el nombre original. | El descriptor heredado identificó el binario original en ese entorno. | `execveat` integrado, mutación in-place, todos los filesystems/montajes o política final para scripts. |
| macOS | `/dev/fd/3` devolvió `EACCES` en macOS 26 ARM64. La cabecera pública no declara `fexecve`; `posix_spawn` y `execve` usan path. | Descarta `/dev/fd` como mecanismo y no hay una API pública por FD identificada. | La posible ruta protegida: falta demostrar permisos/ACL completos y protección de ancestros ante otros principales. |
| Windows | Handle `CreateFile` restrictivo bloqueó write/rename; `CreateProcessW` inició el binario; un writer previo impidió el handle. | Las reglas de sharing y loader interactuaron como se esperaba en el runner. | Resistencia a reemplazo de directorios padre, reparse points, todos los filesystems o mutación bajo permisos equivalentes. |

No elegir todavía una única abstracción multiplataforma ni afirmar que `os.SameFile`, `/dev/fd`, `execveat` o un handle abierto resuelven todos los sistemas. Linux dispone de una primitiva explícita por descriptor; Windows ofrece una estrategia experimental basada en handles y sharing mode; macOS no expone una vía pública por descriptor en las interfaces revisadas y debe validar una estrategia path-based respaldada por permisos/ACL del árbol administrado. Si esa frontera no puede demostrarse, la capacidad queda no disponible.

La primera entrega de M1.5 será una **prueba de identidad de lanzamiento por plataforma**, no un runner genérico prematuro. Hasta que cada plataforma supere su puerta, no ejecutar herramientas externas.

## Referencias primarias

- Linux man-pages: [execveat(2)](https://www.man7.org/linux/man-pages/man2/execveat.2.html).
- Apple Libc: [unistd.h, declaraciones públicas de execve/execvp y ausencia de fexecve en la cabecera revisada](https://github.com/apple-oss-distributions/Libc/blob/main/include/unistd.h#L2975-L2985).
- Apple: [posix_spawn(2), path de imagen y file descriptors heredados/file actions](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/posix_spawn.2.html#L24-L64).
- Apple XNU: [execve(2)](https://github.com/apple/darwin-xnu/blob/main/bsd/man/man2/execve.2) y [kern_exec.c, exec_save_path antes de la resolución inicial namei](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/kern_exec.c#L2945-L3005).
- Apple: [Secure Coding Guide — Race Conditions](https://developer.apple.com/library/archive/documentation/Security/Conceptual/SecureCodingGuide/Articles/RaceConditions.html).
- Microsoft: [CreateProcessW](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-createprocessw), [CreateFileW](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew), [Creating and Opening Files](https://learn.microsoft.com/en-us/windows/win32/fileio/creating-and-opening-files).
- Go 1.27.4: [os/exec](https://pkg.go.dev/os/exec).
