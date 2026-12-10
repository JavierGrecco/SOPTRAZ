# ADR-0025: Inventario de inicio de aplicaciones empaquetadas de Windows

- Estado: aceptada como límite de arquitectura y secuencia de entrega; parser de manifiestos y probes C#/Go implementados en PR #142; CI #1469 validó la comparación Go/C# elevada y bajo cuenta estándar en Windows Server 2025 x64; inventario de producción, matriz Windows 10/11/ARM64 y estado efectivo pendientes.
- Fecha: 2026-12-09.
- Relacionada: ADR-0016, ADR-0024, PR #142.

## Contexto

El informe de inicio de SOPTRAZ ya observa Run/RunOnce, carpetas Startup y tareas programadas BOOT/LOGON. Falta estudiar aplicaciones UWP y aplicaciones de escritorio empaquetadas (MSIX/AppX) que declaran `windows.startupTask`.

No se deben confundir tres fuentes distintas:

1. **Paquetes instalados:** el registro de despliegue de Windows puede enumerar paquetes, su versión y ubicación.
2. **Declaración del manifiesto:** `AppxManifest.xml` puede declarar una extensión `windows.startupTask`, con TaskId, DisplayName y metadatos opcionales.
3. **Estado efectivo por usuario/política:** el manifiesto no sustituye el estado vivo que administra Windows y que el usuario puede modificar desde Configuración o Administrador de tareas.

Microsoft documenta que `StartupTask.GetForCurrentPackageAsync()` devuelve las tareas del paquete actual, no una colección global de todos los paquetes instalados. Para UWP, el atributo `Enabled` del manifiesto se ignora; el consentimiento del usuario es necesario. En aplicaciones de escritorio empaquetadas, `Enabled` puede establecer el estado inicial, pero el usuario conserva el control posterior. Los estados de runtime también distinguen deshabilitación por usuario y por política.

## Alternativas

1. **Inferir el estado a partir del manifiesto:** descartada. En UWP `Enabled` se ignora; en escritorio empaquetado solo puede representar el valor declarado/inicial, no los cambios posteriores del usuario.
2. **Llamar `GetForCurrentPackageAsync()` desde SOPTRAZ y atribuir el resultado a otros paquetes:** descartada. La API está limitada al paquete de la aplicación llamante.
3. **Leer ubicaciones privadas del Registro, parsear nombres de tareas internas o depender de PowerShell/Get-AppxPackage:** descartada como contrato principal. Esas vías no aportan un contrato estable de estado global y añadirían una dependencia de shell que el producto no necesita.
4. **Separar descubrimiento público, parser de manifiestos y estado efectivo:** seleccionada. Cada etapa tendrá cobertura propia, errores explícitos y no convertirá metadatos estáticos en una afirmación de habilitación.
5. **Adoptar directamente una proyección Go WinRT de terceros en Field:** pospuesta. El tag publicado `go-bindings-winrt v0.6.1` (MIT, pre-v1) sí expone `NewPackageManager`, `AsPackageManager2`, `IPackageManager2.FindPackagesByUserSecurityIdWithPackageTypes` y `PackageTypesMain`; el overload filtrado existe. Sin embargo, los archivos exactos `bindings/winrt/management/deployment/deployment_interfaces.go`, `deployment_classes.go` y el ejemplo `examples/packages/main.go` del tag llevan `//go:build windows && amd64`. La afirmación de ARM64 del README upstream es general y no se aplica a este namespace. No se agrega a `go.mod` raíz ni al binario Field; se autoriza solamente un módulo de prueba aislado para Windows AMD64. El soporte PackageManager en Windows ARM64 sigue pendiente.

## Reevaluación técnica de la binding Go (2026-12-09)

La inspección del tag publicado `v0.6.1` confirma el overload filtrado, pero también descubre un límite por namespace que el README general de upstream no deja claro:

- La API del paquete `deployment` incluye `NewPackageManager()`, `AsPackageManager2()`, `FindPackagesByUserSecurityIdWithPackageTypes("", PackageTypesMain)` y `FindPackagesByUserSecurityIdPackageFamilyNameWithPackageTypes`. La consulta con SID vacío refiere al usuario actual; el overload permite seleccionar el tipo `Main`.
- **El namespace no ofrece Windows ARM64 en ese tag.** `deployment_interfaces.go`, `deployment_classes.go` y `examples/packages/main.go` están limitados por `//go:build windows && amd64`. No se debe extrapolar el soporte general del proyecto (AMD64/ARM64) al subsistema PackageManager.
- El paquete es MIT y pre-v1. El runtime documenta COM/WinRT con referencias explícitas: cada objeto/iterador/interfaz que se obtiene se libera con `Release()`. El probe usa esa disciplina para PackageManager, IPackageManager2, iterables, iteradores, Package e IPackageId.
- Microsoft documenta que SID vacío en `FindPackagesForUser` identifica al usuario actual; otros SID requieren privilegios administrativos. En CI #1465 (head `97e13aa0cd28ee31629f97795a317f9abf9a1b3f`), el probe C# observó `process_token_elevation=elevated`; tanto C# como Go devolvieron 46 paquetes de todos los tipos, 40 `Main` y 1 para la familia seleccionada, sin truncamiento ni mutaciones. La comparación aprobó en Windows AMD64. El contexto elevado de GitHub no equivale a una prueba de usuario estándar.

**Decisión de prueba:** añadir `tests/windows-packagemanager-go-probe` como módulo Go independiente fijado a `v0.6.1`, sin dependencias en el `go.mod` raíz. El CI lo cross-compila solo para `windows/amd64` y, en el runner Windows x64, compara cantidad/estado/truncamiento de la consulta de todos los tipos, `Main` y una familia con el probe C# independiente. La salida no contiene metadatos de paquetes. La comparación selecciona la familia lexicográficamente menor para no depender del orden de enumeración.

**Límite de producto:** no se integra este binding en Field. La enumeración UWP/MSIX en Windows ARM64 permanece `unavailable` hasta que exista una implementación upstream de ese namespace para ARM64 o se valide otra ruta nativa Go. La compatibilidad de usuario estándar también requiere una VM Windows cliente o runner propio no administrador. Nunca se usa `DeclaredEnabled` del manifiesto como estado runtime.

## Decisión

1. **Separación de fuentes y estados.** El modelo diferenciará `package_inventory`, `manifest_declaration` y `effective_startup_state`. La disponibilidad de una etapa nunca implica la disponibilidad de la siguiente.
2. **Descubrimiento por alcance.**
   - **API candidata para el usuario actual:** probar primero `PackageManager.FindPackagesForUserWithPackageTypes`, con SID vacío y filtro explícito de tipo de paquete. La guía oficial de despliegue de Windows App SDK muestra esta API invocada desde un proceso `mediumIL` (full-trust) *unpackaged*, usando `String.Empty` para el usuario actual y filtrando por familia/tipo. Microsoft recomienda el overload con tipo de paquete para evitar mezclar paquetes resource, optional o bundle cuando no corresponden al caso. Esto demuestra una ruta pública que merece prueba en Field, pero el ejemplo oficial consulta una familia concreta: no demuestra por sí solo que el overload amplio enumere correctamente todos los paquetes del usuario.
   - La referencia del API enumera `packageQuery` como requisito. La guía de capabilities aclara que la mayoría de esos requisitos se aplican a aplicaciones con package identity y que el contexto full-trust no es equivalente a AppContainer. Como Field portable no tiene manifiesto de paquete, el resultado real se debe observar en Windows; no se presume éxito ni bloqueo.
   - La prueba debe comparar el overload con filtro de tipo y la enumeración amplia por usuario, registrar HRESULT/AccessDenied sin SID ni rutas en el informe y ejecutarse bajo un usuario estándar en una VM Windows cliente. No se solicita elevación como fallback. Los runners Windows hospedados de GitHub son administradores con UAC desactivado y no satisfacen esa aceptación. El conjunto de tipos definitivo (Main y, si hay evidencia, Optional) queda sujeto a fixtures de manifiestos reales.
   - El modo de todos los usuarios podrá evaluar `PackageManager.FindPackages()`. Microsoft documenta que requiere privilegios administrativos y la capability `packageQuery`; no se elevará el proceso automáticamente.
   - Consultar el SID de otra cuenta mediante `FindPackagesForUser` también requiere privilegios administrativos y `packageQuery`. SOPTRAZ no incluirá SIDs ni identificadores de cuenta en el informe.
   - Antes de adoptar estas APIs se probará su disponibilidad desde el ejecutable Field portable y sin identidad de paquete. La documentación de capacidades distingue aplicaciones con identidad, AppContainer y procesos desktop de confianza completa; no se asumirá que un requisito de capability es idéntico en todos esos contextos.
3. **Probes nativos, no dependencias de producto.** `tests/windows-packagemanager-probe` comprueba el contrato WinRT mediante C#/.NET en CI Windows; `tests/windows-packagemanager-go-probe` ejecuta la proyección Go v0.6.1 solo en AMD64 y no se importa desde Field. El segundo consulta todos los tipos, `Main` y la primera familia observada, limita 4096 elementos y libera referencias WinRT. Ambos outputs omiten nombres, publishers, familias, SID y rutas; el script CI compara estado, conteo y truncamiento. No se incorpora runtime .NET ni dependencia WinRT al módulo raíz ni al binario de Field. El probe Go no ofrece cobertura PackageManager ARM64.
4. **Parser de manifiestos separado.** Se inspeccionará solamente el `AppxManifest.xml` de la ubicación devuelta por una fuente de paquetes que haya sido validada. El parser portable incluido en PR #142 acepta solo namespaces conocidos de `windows.startupTask`, limita el XML a 2 MiB, 64 niveles y 128 declaraciones, limita TaskId a 32767 caracteres y DisplayName a 256, valida el namespace de Package y sus ancestros, rechaza DTD/directivas y sanea ambos valores. Devuelve namespace, TaskId, DisplayName y el literal `Enabled` cuando existe. No devuelve ejecutables, rutas completas, acciones ni contenido de archivos.
4. **`Enabled` no es estado efectivo.** El campo producido por el parser se llamará `DeclaredEnabled`; solo preserva el atributo del manifiesto. Nunca se mapeará automáticamente a `enabled` o `disabled`. En UWP el atributo es ignorado por Windows; en desktop empaquetado puede expresar el valor declarado/inicial. El usuario puede cambiar la preferencia posterior.
5. **Estado runtime.** Solo se publicarán `enabled`, `disabled`, `disabled_by_user`, `disabled_by_policy` o `enabled_by_policy` cuando una API documentada entregue ese estado para el paquete y contexto de usuario realmente consultados. `GetForCurrentPackageAsync()` sirve para el paquete actual. Para paquetes externos, si no se demuestra una API pública compatible, el resultado permanece `unknown`/`unavailable`; no se imitará el estado leyendo claves privadas.
6. **Privilegios y cobertura.** No se solicita elevación automáticamente. El informe separa `current_user` de `all_users`, y `partial` de `unavailable`. Access denied, capability ausente, paquete retirado durante el recorrido, manifiesto inválido y límites se conservan como desconocidos/parciales; no equivalen a cero paquetes.
7. **Solo lectura.** No se llamará `RequestEnableAsync`, `Disable`, APIs de despliegue ni setters. El descubrimiento de paquetes no habilita cambios. Cualquier recomendación futura de desactivación requiere M1.4, M1.5, estado previo y rollback verificable según ADR-0016.

## Primer resultado observado en CI Windows

En la cabeza `09e253805f1416fff6899ba1e7256855ae327540`, el CI general #1457 ejecutó el probe sobre el runner Windows hospedado por GitHub. El proceso confirmó `package identity absent` y `PackageManager` se activó. GitHub documenta que sus runners Windows hospedados ejecutan como administradores con UAC desactivado; el probe de esa ejecución no inspeccionaba `TokenElevation`, por lo que no permite afirmar que fuese un contexto estándar ni medir el comportamiento bajo privilegios mínimos. Las tres consultas terminaron en `ok`: 46 paquetes en la enumeración sin filtro del usuario actual, 40 de tipo `Main` y 1 resultado al filtrar la primera familia observada en la enumeración `Main`. La salida confirma `mutations_applied: false`. Son conteos de esa imagen Windows x64 de CI, no una expectativa universal ni valores para el informe de usuario. En esa misma cabeza se aprobaron CI general 7/7 y Desktop CI 4/4. La prueba aún no sustituye la matriz Windows 10/11 cliente, ARM64, distintas builds y usuario estándar. El probe ahora agrega el campo `process_token_elevation`; la aceptación de usuario estándar seguirá requiriendo una VM o runner propio no administrador.

## Validación cruzada Go/C# (CI #1465)

La ejecución general #1465 aprobó **7/7** y Desktop #136 aprobó **4/4** sobre `97e13aa0cd28ee31629f97795a317f9abf9a1b3f`. En el job Windows x64, el probe C# registró `process_token_elevation=elevated`; la proyección Go v0.6.1 y el control C# coincidieron en estado, conteo y truncamiento para `current_user_all_types` (46), `current_user_main_packages` (40) y `current_user_first_main_family_main` (1). Las tres consultas quedaron `ok`, `truncated=false` y `mutations_applied=false`. El submódulo aislado pasó `go mod verify`, cross-build Windows AMD64 desde Linux, `gofmt`, `vet` y `go test` del repositorio en las matrices disponibles.

**Alcance no cubierto:** el token observado fue elevado, por lo que esto no constituye aceptación bajo usuario estándar. Tampoco valida el namespace PackageManager en ARM64; el tag v0.6.1 sigue limitado a AMD64 para ese namespace. No se conecta el probe a Field ni se publica un inventario de paquetes en el informe de usuario.

## Validación con cuenta estándar (CI #1469)

La cabeza funcional `f305166f9cd1f660b908778cb83c3e1e1a884515` aprobó **CI #1469 (7/7)** y **Desktop #140 (4/4)**. El job Windows usó Windows Server 2025 x64 y creó una cuenta local temporal añadida al grupo integrado `Users`, sin agregarla a Administrators. C# y Go se lanzaron con las mismas credenciales; el probe C# confirmó `process_token_elevation=not_elevated`. Bajo esa cuenta, las consultas C# y Go coincidieron en estado, conteo y truncamiento: `current_user_all_types` = **36**, `current_user_main_packages` = **33**, `current_user_first_main_family_main` = **1**. Las tres fueron `ok`, `truncated=false` y ambos reportaron `mutations_applied=false`.

En la sesión elevada del runner, la comparación independiente siguió coincidiendo en **46/40/1**. La diferencia confirma que el conteo depende del usuario y de la imagen Windows; no es una constante ni debe convertirse en un valor esperado del producto. El script elimina la cuenta temporal en `finally`; la revisión actual agrega además una comprobación explícita de que la cuenta ya no figure en SAM antes de declarar la limpieza aprobada.

**Qué valida:** el overload del PackageManager observado funciona en un proceso unpackaged con token estándar en esa imagen Windows Server 2025 x64, además de coincidir entre proyección Go v0.6.1 y control C#.

**Qué no valida:** Windows 10/11 cliente, otras builds, Windows ARM64, cuentas de dominio/MDM, estado efectivo `StartupTask`, paquetes no presentes en esa imagen ni una enumeración global de todos los usuarios. El probe sigue siendo CI-only y no está conectado a Field.

## Robustez del parser de manifiestos

El parser portable también se ejecuta bajo `FuzzParseStartupTaskDeclarations`. La campaña parte de fixtures UWP, desktop, namespaces de ancestros ajenos, DTD, XML malformado y bytes no UTF-8. Cada entrada aceptada debe respetar el límite de declaraciones, namespace permitido y longitudes/caracteres del TaskId y DisplayName. El fuzzing complementa las pruebas deterministas de tamaño, profundidad, DTD y atributos; no valida la procedencia del archivo ni habilita la lectura de manifiestos desde ubicaciones no verificadas. La campaña aprobó en [CI #1471](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/48468532477) (7/7); la matriz Desktop #142 también aprobó 4/4.

## Entregas y aceptación

1. **Parser portable:** cubre AppxManifest UWP y desktop, extensiones ajenas, XML malformado, DTD, atributos inválidos, TaskId/DisplayName desproporcionados y límites. Implementado como preparación interna en PR #142; todavía no está conectado al CLI.
2. **Probe CI:** `tests/windows-packagemanager-probe` verifica el contexto unpackaged y prueba los overloads de PackageManager desde el runner Windows x64. El resultado es evidencia de compatibilidad de esa imagen y se registra sin datos de paquetes. Un `AccessDenied` se conserva como resultado `unavailable`; no se solicita elevación. El probe es diagnóstico y no sustituye la matriz real.
3. **Matriz Windows real:** ejecutar el probe y el futuro adaptador en Windows 10/11 x64 y ARM64, usuario estándar y cambios de build. Capturar HRESULT, contrastar paquetes visibles y validar que el alcance sea el usuario actual. No se usa la imagen x64 de CI como sustituto de esta matriz.
4. **Inventario:** incluir paquetes solo cuando el alcance de usuario sea conocido; validar que la ruta del manifiesto permanezca bajo la ubicación del paquete y rechazar reparse points/symlinks y rutas escapadas.
5. **Estado efectivo:** ensayar una app UWP y una desktop MSIX con preferencias habilitadas, deshabilitadas por usuario y bloqueadas por política. Comparar el estado reportado con Windows Settings/Task Manager; no aceptar el atributo del manifiesto como sustituto.
6. **Privacidad y límites:** no exportar SID, rutas absolutas, publisher completo ni ejecutables salvo que una decisión posterior demuestre que son imprescindibles. Limitar paquetes/manifest y declarar truncamiento.
7. **Compatibilidad:** matriz Windows 10/11, builds declaradas, x64/ARM64 y paquetes por usuario. Una API no disponible deja ese subinventario `partial` o `unavailable`; nunca dispara PowerShell como fallback silencioso.

## Fuentes y contratos revisados

- [PackageManager.FindPackages](https://learn.microsoft.com/en-us/uwp/api/windows.management.deployment.packagemanager.findpackages): enumeración de paquetes y requisitos de administración/capability `packageQuery`.
- [PackageManager.FindPackagesForUser](https://learn.microsoft.com/en-us/uwp/api/windows.management.deployment.packagemanager.findpackagesforuser): alcance por SID; cadena vacía para usuario actual.
- [PackageManager.FindPackagesForUserWithPackageTypes](https://learn.microsoft.com/en-us/uwp/api/windows.management.deployment.packagemanager.findpackagesforuserwithpackagetypes): overloads con filtro de tipos y requisito documentado `packageQuery`.
- [Guía de despliegue Windows App SDK para apps unpackaged](https://learn.microsoft.com/en-us/windows/apps/windows-app-sdk/deploy-unpackaged-apps): ejemplo `mediumIL` full-trust que consulta el usuario actual mediante SID vacío y filtra por familia/tipo.
- [StartupTask](https://learn.microsoft.com/en-us/uwp/api/windows.applicationmodel.startuptask): UWP y aplicaciones desktop empaquetadas, consentimiento y control posterior del usuario.
- [StartupTask.GetForCurrentPackageAsync](https://learn.microsoft.com/en-us/uwp/api/windows.applicationmodel.startuptask.getforcurrentpackageasync): tareas del paquete actual.
- [StartupTaskState](https://learn.microsoft.com/en-us/uwp/api/windows.applicationmodel.startuptaskstate): estados Enabled, Disabled, DisabledByUser, DisabledByPolicy y EnabledByPolicy.
- [Declaración uap5:StartupTask](https://learn.microsoft.com/en-us/uwp/schemas/appxpackage/uapmanifestschema/element-uap5-startuptask): atributos del manifiesto.
- [App capability declarations](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/app-capability-declarations): alcance de capabilities y diferencias entre apps con package identity, AppContainer y desktop full-trust.

- [Go binding: Windows.Management.Deployment (v0.6.1)](https://pkg.go.dev/github.com/deploymenttheory/go-bindings-winrt@v0.6.1/bindings/winrt/management/deployment): constructor `NewPackageManager`, `IPackageManager2` y overload filtrado `FindPackagesByUserSecurityIdWithPackageTypes`.
- [Getting started de go-bindings-winrt](https://github.com/deploymenttheory/go-bindings-winrt/blob/main/docs/getting-started.md): build tags Windows amd64/ARM64, inicialización y disciplina de `Release()` documentadas por upstream.
- [PackageManager.FindPackagesForUser](https://learn.microsoft.com/en-us/uwp/api/windows.management.deployment.packagemanager.findpackagesforuser): SID vacío para usuario actual y elevación solo para otro usuario.

- [GitHub Docs — GitHub-hosted runners, privilegios administrativos](https://docs.github.com/en/actions/reference/runners/github-hosted-runners): los runners Windows hospedados se ejecutan como administradores y con UAC desactivado.

- [Tag v0.6.1 — deployment interfaces](https://github.com/deploymenttheory/go-bindings-winrt/blob/v0.6.1/bindings/winrt/management/deployment/deployment_interfaces.go): build tag `windows && amd64` y overloads filtrados.
- [Tag v0.6.1 — PackageManager example](https://github.com/deploymenttheory/go-bindings-winrt/blob/v0.6.1/examples/packages/main.go): ejemplo AMD64 y liberación explícita de referencias.
