# Identidad del ejecutable en el lanzamiento (M1.5)

**Estado:** investigación técnica; no implementa ni habilita ejecución.  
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

**Dirección de investigación:** priorizar un ejecutable nativo ELF. Decidir explícitamente si la primera versión rechaza scripts; no admitirlos por accidente. Evaluar descriptor O_PATH, confinamiento del resolver, mutación in-place y herencia/CLOEXEC. Confirmar cómo invocar el syscall desde el proceso hijo sin introducir un fork inseguro ni una dependencia accidental de CGO.

### macOS

La documentación pública revisada de Apple describe `execve` y `posix_spawn` con una ruta como identidad de la imagen ejecutable; `posix_spawnp` agrega búsqueda por PATH, que SOPTRAZ no debe usar. Los descriptores que no tienen close-on-exec pueden permanecer abiertos en el nuevo proceso, pero esto por sí solo no demuestra que el kernel ejecute la imagen desde ese descriptor.

Referencias: [execve(2), XNU](https://github.com/apple/darwin-xnu/blob/main/bsd/man/man2/execve.2) y [posix_spawn(2), Apple](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/posix_spawn.2.html). La página de XNU documenta además `ETXTBSY` para un ejecutable abierto para lectura o escritura, por lo que no se debe asumir que abrir el binario y lanzar después mediante `/dev/fd/N` funciona.

**Dirección de investigación:** validar en macOS real el candidato `/dev/fd/N` + `ExtraFiles` con un binario Mach-O de fixture, observando `ETXTBSY`, firma/código, herencia y comportamiento ante reemplazo. No encontramos en las interfaces públicas citadas un contrato de Apple que garantice ejecución arbitraria por handle. Hasta disponer de prueba repetible y API soportada, la alternativa es un árbol de artefactos con permisos estrictos y ruta absoluta, pero eso debe describirse como una garantía basada en la protección de la raíz, no como ejecución por handle; si el threat model requiere eliminar toda carrera de ruta, fallar cerrado.

### Windows

`CreateProcessW` acepta `lpApplicationName` como nombre del módulo y documenta riesgos de ambigüedad/búsqueda cuando se deja NULL o se depende de la línea de comandos. SOPTRAZ debe pasar una ruta absoluta no ambigua y argumentos construidos por el supervisor, nunca buscar el ejecutable en PATH: [CreateProcessW](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-createprocessw).

`CreateFileW` controla el acceso compartido. Si no se permite `FILE_SHARE_WRITE`, las aperturas posteriores que soliciten escritura no son compatibles; si no se permite `FILE_SHARE_DELETE`, se bloquean aperturas que soliciten borrar/renombrar. La compatibilidad también se comprueba contra handles ya abiertos, y las restricciones duran hasta cerrar el handle: [CreateFileW](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew) y [Creating and Opening Files](https://learn.microsoft.com/en-us/windows/win32/fileio/creating-and-opening-files).

Esto sugiere un experimento: abrir el ejecutable autenticado con acceso de lectura y un share mode que permita lectura pero no escritura/borrado, conservar el handle mientras se llama a `CreateProcessW` con `lpApplicationName` absoluto y comprobar si el loader puede abrirlo y si el bloqueo impide sustituirlo. **Es una hipótesis de diseño, no una garantía ya demostrada:** la documentación citada no especifica el patrón interno de apertura que usa el loader de `CreateProcessW`. También hay que proteger/validar los directorios padre y reparse points; bloquear el archivo no bloquea automáticamente el cambio de una ruta ancestro.

Go confirma que `os/exec.Cmd.ExtraFiles` no está soportado en Windows. Por tanto, no hay que diseñar una solución Windows alrededor de heredar el descriptor como en Unix; requiere un adaptador Win32 explícito o una estrategia basada en protección de handles/ACL probada.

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

## 6. Decisión provisional

No elegir todavía una única abstracción multiplataforma ni afirmar que `os.SameFile`, `/dev/fd`, `execveat` o un handle abierto resuelven todos los sistemas. Linux tiene una primitiva explícita por descriptor; macOS requiere validar el comportamiento real sin asumir que herencia de FD equivale a ejecución por FD; Windows requiere probar la interacción del sharing mode con el loader de `CreateProcessW`.

La primera entrega de M1.5 será una **prueba de identidad de lanzamiento por plataforma**, no un runner genérico prematuro. Hasta que pase, no ejecutar herramientas externas.

## Referencias primarias

- Linux man-pages: [execveat(2)](https://www.man7.org/linux/man-pages/man2/execveat.2.html).
- Apple XNU: [execve(2)](https://github.com/apple/darwin-xnu/blob/main/bsd/man/man2/execve.2).
- Apple: [posix_spawn(2)](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/posix_spawn.2.html) y [Secure Coding Guide — Race Conditions](https://developer.apple.com/library/archive/documentation/Security/Conceptual/SecureCodingGuide/Articles/RaceConditions.html).
- Microsoft: [CreateProcessW](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-createprocessw), [CreateFileW](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew), [Creating and Opening Files](https://learn.microsoft.com/en-us/windows/win32/fileio/creating-and-opening-files).
- Go 1.27.4: [os/exec](https://pkg.go.dev/os/exec).
