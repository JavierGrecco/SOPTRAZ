# ADR-0025: Inventario de inicio de aplicaciones empaquetadas de Windows

- Estado: aceptada como límite de arquitectura y secuencia de entrega; parser de manifiestos implementado en PR #142; probe nativo de PackageManager añadido como prueba de aceptación en CI Windows; inventario de producción y estado efectivo pendientes.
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
5. **Adoptar inmediatamente una proyección Go WinRT de terceros:** continúa pospuesta para producción, pero se reabre como candidata a un probe aislado. La documentación publicada de `go-bindings-winrt` v0.6.1 (MIT, pre-v1) expone `NewPackageManager`, `AsPackageManager2`, `IPackageManager2.FindPackagesByUserSecurityIdWithPackageTypes`, `PackageTypesMain` e iteración de `Package`. La documentación upstream actual declara soporte Windows amd64/ARM64. Por tanto, ya no es correcto afirmar que la interfaz carece del overload o que la biblioteca es exclusivamente AMD64. La versión sigue siendo pre-v1 y la compatibilidad real de este camino debe demostrarse: no se agrega aún a `go.mod` ni al binario de Field hasta compilar el probe en ambas arquitecturas, comparar la ejecución amd64 con la prueba C# independiente y revisar la disciplina de referencias WinRT, los HRESULT y las APIs efectivamente usadas.

## Reevaluación técnica de la binding Go (2026-12-09)

La inspección de la documentación pública de v0.6.1 corrige dos supuestos de la primera evaluación:

- `Windows.Management.Deployment.PackageManager` está proyectado como `deployment.NewPackageManager()`. La clase permite consultar `AsPackageManager2()` y llamar `FindPackagesByUserSecurityIdWithPackageTypes(userSecurityId, packageTypes)`. La enumeración devuelve `IIterableOfPackage`; `PackageTypesMain` permite probar el alcance principal sin mezclar paquetes resource/framework/optional.
- La documentación vigente del repositorio upstream declara que las fuentes WinRT de Windows usan `//go:build windows && (amd64 || arm64)`. Esto es una declaración de soporte del proveedor, no sustituye nuestra compilación x64/ARM64 ni una ejecución en hardware ARM64.
- `go-bindings-winrt` es MIT y sigue siendo pre-v1. El runtime documenta inicialización WinRT implícita, referencias COM con `Release()` y errores HRESULT tipados. Field debe respetar esa propiedad de memoria si la dependencia se adopta.
- Microsoft documenta que SID vacío en `FindPackagesForUser` identifica al usuario actual; consultar otro SID requiere privilegios administrativos. `packageQuery` permanece listado como capability de la API. En CI #1460, el probe C# unpackaged, sin identidad de paquete ni elevación, obtuvo 46 resultados sin filtro, 40 `Main` y 1 para una familia `Main`; esto confirma solamente ese runner Windows x64.

**Próximo gate, sin ampliar todavía la dependencia de producción:** crear un probe Go acotado y fijado a una versión exacta; compilarlo para `windows/amd64` y `windows/arm64`; ejecutar solo en el runner Windows disponible y comparar estado/cantidad con el probe C#. No imprimir nombres, family names, publisher, SID ni ubicaciones. Limitar la enumeración y liberar cada referencia WinRT propia. Mantener el probe C# como control independiente hasta que la vía Go haya pasado la misma matriz. Solo después evaluar el adaptador Field para inventario de paquetes; la lectura del manifiesto requiere además apertura confinada y rechazo de reparse points, y nunca convierte `DeclaredEnabled` en estado efectivo.

## Decisión

1. **Separación de fuentes y estados.** El modelo diferenciará `package_inventory`, `manifest_declaration` y `effective_startup_state`. La disponibilidad de una etapa nunca implica la disponibilidad de la siguiente.
2. **Descubrimiento por alcance.**
   - **API candidata para el usuario actual:** probar primero `PackageManager.FindPackagesForUserWithPackageTypes`, con SID vacío y filtro explícito de tipo de paquete. La guía oficial de despliegue de Windows App SDK muestra esta API invocada desde un proceso `mediumIL` (full-trust) *unpackaged*, usando `String.Empty` para el usuario actual y filtrando por familia/tipo. Microsoft recomienda el overload con tipo de paquete para evitar mezclar paquetes resource, optional o bundle cuando no corresponden al caso. Esto demuestra una ruta pública que merece prueba en Field, pero el ejemplo oficial consulta una familia concreta: no demuestra por sí solo que el overload amplio enumere correctamente todos los paquetes del usuario.
   - La referencia del API enumera `packageQuery` como requisito. La guía de capabilities aclara que la mayoría de esos requisitos se aplican a aplicaciones con package identity y que el contexto full-trust no es equivalente a AppContainer. Como Field portable no tiene manifiesto de paquete, el resultado real se debe observar en Windows; no se presume éxito ni bloqueo.
   - La prueba debe comparar el overload con filtro de tipo y la enumeración amplia por usuario, registrar HRESULT/AccessDenied sin SID ni rutas en el informe y ejecutarse sin elevación. No se solicita elevación como fallback. El conjunto de tipos definitivo (Main y, si hay evidencia, Optional) queda sujeto a fixtures de manifiestos reales.
   - El modo de todos los usuarios podrá evaluar `PackageManager.FindPackages()`. Microsoft documenta que requiere privilegios administrativos y la capability `packageQuery`; no se elevará el proceso automáticamente.
   - Consultar el SID de otra cuenta mediante `FindPackagesForUser` también requiere privilegios administrativos y `packageQuery`. SOPTRAZ no incluirá SIDs ni identificadores de cuenta en el informe.
   - Antes de adoptar estas APIs se probará su disponibilidad desde el ejecutable Field portable y sin identidad de paquete. La documentación de capacidades distingue aplicaciones con identidad, AppContainer y procesos desktop de confianza completa; no se asumirá que un requisito de capability es idéntico en todos esos contextos.
3. **Probe nativo, no dependencia de producto.** Se añade `tests/windows-packagemanager-probe`, una consola C#/.NET de aceptación que se compila y ejecuta únicamente en CI Windows. Verifica que el proceso no tenga package identity, activa `PackageManager` y prueba las consultas del usuario actual: enumeración sin filtro, enumeración `PackageTypes.Main` y consulta por la primera familia observada. Solo imprime estado, cantidad acotada, HRESULT y tipo de excepción; no imprime nombres, publisher, familia, SID ni rutas, no lee manifiestos y no modifica el sistema. C# se usa solo para validar el contrato WinRT nativo; no se incorpora runtime .NET ni dependencia WinRT a Field/Go.
4. **Parser de manifiestos separado.** Se inspeccionará solamente el `AppxManifest.xml` de la ubicación devuelta por una fuente de paquetes que haya sido validada. El parser portable incluido en PR #142 acepta solo namespaces conocidos de `windows.startupTask`, limita el XML a 2 MiB, 64 niveles y 128 declaraciones, limita TaskId a 32767 caracteres y DisplayName a 256, valida el namespace de Package y sus ancestros, rechaza DTD/directivas y sanea ambos valores. Devuelve namespace, TaskId, DisplayName y el literal `Enabled` cuando existe. No devuelve ejecutables, rutas completas, acciones ni contenido de archivos.
4. **`Enabled` no es estado efectivo.** El campo producido por el parser se llamará `DeclaredEnabled`; solo preserva el atributo del manifiesto. Nunca se mapeará automáticamente a `enabled` o `disabled`. En UWP el atributo es ignorado por Windows; en desktop empaquetado puede expresar el valor declarado/inicial. El usuario puede cambiar la preferencia posterior.
5. **Estado runtime.** Solo se publicarán `enabled`, `disabled`, `disabled_by_user`, `disabled_by_policy` o `enabled_by_policy` cuando una API documentada entregue ese estado para el paquete y contexto de usuario realmente consultados. `GetForCurrentPackageAsync()` sirve para el paquete actual. Para paquetes externos, si no se demuestra una API pública compatible, el resultado permanece `unknown`/`unavailable`; no se imitará el estado leyendo claves privadas.
6. **Privilegios y cobertura.** No se solicita elevación automáticamente. El informe separa `current_user` de `all_users`, y `partial` de `unavailable`. Access denied, capability ausente, paquete retirado durante el recorrido, manifiesto inválido y límites se conservan como desconocidos/parciales; no equivalen a cero paquetes.
7. **Solo lectura.** No se llamará `RequestEnableAsync`, `Disable`, APIs de despliegue ni setters. El descubrimiento de paquetes no habilita cambios. Cualquier recomendación futura de desactivación requiere M1.4, M1.5, estado previo y rollback verificable según ADR-0016.

## Primer resultado observado en CI Windows

En la cabeza `09e253805f1416fff6899ba1e7256855ae327540`, el CI general #1457 ejecutó el probe sobre el runner Windows hospedado por GitHub. El proceso confirmó `package identity absent` y `PackageManager` se activó sin elevación. Las tres consultas terminaron en `ok`: 46 paquetes en la enumeración sin filtro del usuario actual, 40 de tipo `Main` y 1 resultado al filtrar la primera familia observada en la enumeración `Main`. La salida confirma `mutations_applied: false`. Son conteos de esa imagen Windows x64 de CI, no una expectativa universal ni valores para el informe de usuario. En esa misma cabeza se aprobaron CI general 7/7 y Desktop CI 4/4. La prueba aún no sustituye la matriz Windows 10/11 cliente, ARM64, distintas builds y usuario estándar.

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
