# Probe Go de PackageManager (solo CI)

Este módulo aislado contrasta la proyección Go de Windows Runtime con el probe C# de referencia. **No forma parte del binario Field, no se importa desde SOPTRAZ y no modifica el `go.mod` raíz.**

## Límite de arquitectura confirmado en el tag

La dependencia está fijada a `github.com/deploymenttheory/go-bindings-winrt v0.6.1` (MIT, pre-v1). Aunque el README general upstream declara soporte Windows AMD64/ARM64, los archivos concretos del namespace de `PackageManager` en ese tag —`deployment_interfaces.go`, `deployment_classes.go` y `examples/packages/main.go`— llevan `//go:build windows && amd64`. Por tanto, este probe **solo valida Windows AMD64**. No se declara soporte PackageManager en Windows ARM64.

## Qué consulta

- `PackageManager.NewPackageManager` y `AsPackageManager2`.
- `FindPackagesByUserSecurityId("")` para todos los tipos del usuario actual.
- `FindPackagesByUserSecurityIdWithPackageTypes("", PackageTypesMain)`.
- El overload de familia con el nombre lexicográficamente menor observado en la enumeración `Main`.

Cuenta elementos con `IIterableOfPackage`; lee la primera familia solo para hacer la segunda consulta. No imprime ni serializa nombres, familia, publisher, SID, versión ni ubicación. Limita el recorrido a 4096 elementos y libera cada referencia WinRT propia (`PackageManager`, interfaces, iterable, iterador, Package e PackageId). No ejecuta APIs de despliegue, no solicita elevación y declara `mutations_applied=false`.

## Comparación en CI

En Windows AMD64 se ejecuta en el mismo job que el probe C# unpackaged. El script de comparación exige que C# confirme ausencia de Package Identity, que la elevación del token sea legible y que estado, conteo y truncamiento de las tres consultas coincidan. GitHub-hosted Windows runners son administradores con UAC desactivado; esta comparación no representa un usuario estándar.

La matriz Linux cross-compila el probe para `windows/amd64`. No se compila el binding de PackageManager para ARM64 porque el tag v0.6.1 no incluye ese namespace bajo ese build tag. La aceptación ARM64 queda abierta hasta que el upstream publique una implementación de ese namespace para esa arquitectura o se evalúe otra vía nativa.

## Dependencia aislada

`go.mod` y `go.sum` de este directorio no forman parte del módulo raíz. La versión exacta y los hashes se mantienen aquí para que la evaluación no añada una dependencia al producto.
