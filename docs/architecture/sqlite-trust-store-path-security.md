# Seguridad de rutas del almacén de confianza SQLite

**Estado:** implementado en `internal/storage/sqlitetuf` (PR #55 y endurecimientos posteriores).  
**Alcance:** admisión local de la ruta del archivo SQLite que conserva el estado de confianza TUF y el high-water temporal. No reemplaza la integridad transaccional del almacén ni la verificación criptográfica de TUF.

## Objetivo

El almacén de confianza no debe aceptar silenciosamente que su ruta final sea un symlink/reparse point, directorio, archivo especial o hard link adicional, ni que sus directorios ancestros puedan ser sustituidos por actores amplios. Una ruta aprobada se canonicaliza antes de entregarla al driver SQLite. La política es específica por sistema operativo y falla cerrada cuando no puede comprobar una condición necesaria.

## Flujo común

`prepareTrustStorePath`:

1. exige una ruta local no vacía y distinta de `:memory:`;
2. obtiene una ruta absoluta y limpia;
3. crea únicamente los directorios faltantes con modo inicial privado;
4. resuelve los alias intencionales del directorio padre (por ejemplo, `/var` → `/private/var` en macOS) y normaliza la ruta canónica;
5. valida la cadena completa de directorios con la estrategia del sistema operativo;
6. prepara el componente final como un archivo de base de datos admisible y devuelve la ruta canónica que recibe SQLite.

No reescribe permisos o ACL de directorios padres ya existentes. Si la instalación usa una política corporativa que la validación estricta no puede interpretar, la inicialización debe fallar y pedir corrección administrativa; no debe relajar la política automáticamente.

## Linux y macOS

### Directorios ancestros

- El recorrido comienza en la raíz y abre cada componente mediante descriptor relativo al directorio ya validado (`openat`).
- Cada componente se abre como directorio, con `O_NOFOLLOW`; se comprueba el tipo real del descriptor con `fstat`.
- Se rechaza escritura de grupo/otros en ancestros, salvo directorios compartidos con sticky-bit (por ejemplo, `/tmp`), cuyo bit sticky limita la eliminación/reemplazo de entradas de otros propietarios.
- Los alias del padre se resuelven antes de comprobar la cadena para que las comprobaciones y la ruta que recibe SQLite se refieran al mismo padre canónico.

### Archivo SQLite

- La apertura usa `O_NOFOLLOW` y `O_NONBLOCK`; el segundo evita bloquearse antes de rechazar una FIFO sustituida.
- El descriptor se inspecciona con `fstat`: debe ser archivo regular y tener exactamente un hard link.
- Se aplica modo `0600` también a una base existente. No se acepta un enlace final ni una base que tenga aliases por hard link.

## Windows

### Directorios ancestros

- Se recorre la ruta desde la raíz del volumen. Cada componente se abre con `FILE_FLAG_OPEN_REPARSE_POINT` y se inspecciona desde el handle; se rechazan reparse points y componentes que no sean directorios.
- La DACL se lee desde el handle. Se rechazan ACEs de permiso amplio que otorguen a principals conocidos (Everyone, Authenticated Users, Builtin Users/Guests, Interactive, Network y Anonymous) capacidad de borrar/reemplazar componentes o alterar ACL/owner.
- En directorios, conceder únicamente capacidad para crear un nuevo hijo no se confunde con conceder capacidad para borrar o reemplazar un componente ya existente.
- Los ACEs de tipos extendidos/callback u otros layouts no soportados se rechazan de forma cerrada, en vez de ignorarlos.
- No se reescriben ACL heredadas o seleccionadas por el administrador.

### Archivo SQLite

- Se abre con `FILE_FLAG_OPEN_REPARSE_POINT`; la información del handle debe describir un archivo regular, no un directorio ni un reparse point.
- Se exige un único hard link.
- La DACL del archivo se inspecciona y se rechazan permisos amplios de escritura para los principals conocidos. El handle de preparación comparte lectura/escritura, pero no borrado; no equivale a un bloqueo exclusivo contra el propietario del proceso.

## Límites de la garantía

La preparación de ruta no es una apertura de base de datos por handle. Después de validar, SQLite vuelve a abrir la ruta canónica mediante el driver. Por ello:

- no se afirma que esta comprobación haga atómica la validación con la apertura posterior del driver;
- un actor que conserve permisos para modificar el árbol de directorios o el archivo bajo la misma identidad efectiva del proceso puede quedar fuera de la protección ofrecida por esta capa;
- no se protege contra administrador local, SYSTEM, root, kernel comprometido ni restauración maliciosa de una imagen completa del almacenamiento;
- en Windows se validan principals amplios conocidos; grupos de dominio personalizados, propietarios especiales y ACL corporativas requieren revisión operativa adicional;
- esta capa no convierte SQLite en una fuente de autoridad criptográfica: catalog/go-tuf sigue verificando firmas, delegaciones, versiones y expiración.

El despliegue debe ubicar el trust store en un árbol privado y administrado. Si las ACL del entorno no permiten comprobar la política, la aplicación debe informar el motivo y no inicializar el almacén.

## Pruebas relevantes

Las pruebas de `internal/storage/sqlitetuf` cubren admisión de archivo regular, symlink/reparse point, directorio en la ruta final, hard links, alias de directorio padre y protección de ancestros. En Unix se prueban directorios escribibles y sticky-bit. En Windows se comprueban DACL amplias en directorios y ancestros, ACEs de creación de nuevos hijos, ACL heredadas sobre el archivo y rechazo de layouts no soportados.

Estas pruebas verifican el contrato de admisión en los runners CI Windows/macOS/Linux. Las pruebas sobre volúmenes reales y ACL administradas específicas siguen siendo parte de la validación de despliegue.

## Código relacionado

- `internal/storage/sqlitetuf/truststore_path.go`: canonicalización y punto común de entrada.
- `internal/storage/sqlitetuf/truststore_path_unix.go`: implementación Linux/macOS.
- `internal/storage/sqlitetuf/truststore_path_windows.go`: handles, reparse points y DACL Windows.
- [ADR-0017 — almacén durable de confianza TUF en SQLite](../decisions/ADR-0017-tuf-sqlite-trust-store.md).
- [ADR-0020 — fuente de tiempo confiable y recuperación](../decisions/ADR-0020-trusted-time-and-clock-recovery.md).
