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

**Superficie ACL pública y bloqueo pendiente:** Apple expone `acl_get_fd()` y `acl_get_fd_np()` para recuperar ACL desde un descriptor; `acl_get_entry()` permite enumerar entradas, y `acl_get_permset()`/`acl_get_perm_np()` inspeccionan permisos. El validador debería operar sobre handles ya abiertos de cada directorio/archivo, no hacer una consulta textual separada. La documentación contempla `EOPNOTSUPP` cuando el filesystem no soporta ACL. También debe distinguir con evidencia probada ACL ausente, ACL vacía y error/estado no verificable: no convertir automáticamente un `NULL`/`ENOENT`/`EINVAL` ambiguo en “sin ACL”. Se debe validar herencia, orden de ACE, tipo/tag de principal y permisos efectivos de escritura/delete/rename/ACL/owner. La superficie actual de `golang.org/x/sys/unix` revisada no expone wrappers Darwin para esta API; evaluar un shim Darwin limitado (CGO) o un wrapper soportado, y hacer que builds sin ese mecanismo rechacen el modo path-protected en vez de asumir ausencia de ACL. Las fuentes públicas de Apple están en [acl_get(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get.3.html), [acl_get_entry(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get_entry.3.html) y [acl_get_permset(3)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/acl_get_permset.3.html).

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
