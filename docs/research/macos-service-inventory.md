# macOS: inventario de servicios y LaunchDaemons

**Estado:** investigación de alcance para Field; no habilita una nueva capacidad ni cambia el contrato actual.  
**Decisión operativa:** mantener `service-report` como `unsupported` en macOS para el inventario general de estado runtime.

## El problema que debe resolverse

En macOS conviven varios conceptos que no deben mezclarse:

- **Estado runtime:** si un servicio o job está actualmente cargado, activo, detenido, en espera o fallido.
- **Definición configurada:** un archivo property list (plist) que declara un LaunchAgent o LaunchDaemon y sus condiciones de inicio.
- **Proceso observado:** un PID y sus métricas en el instante de captura.

No son equivalentes. Un plist instalado no prueba que el job esté cargado o ejecutándose; un proceso no prueba por sí solo qué servicio lo inició; y el estado registrado para un helper de nuestra propia app no es un inventario global de terceros.

## Qué permiten las interfaces disponibles

### ServiceManagement / SMAppService

La API pública `SMAppService` está orientada a registrar y administrar los Login Items y helpers que pertenecen a la aplicación que la utiliza. Su estado informa sobre esos servicios auxiliares propios y su registro/autorización. No es una API general para enumerar y observar todos los LaunchAgents y LaunchDaemons instalados por el sistema, fabricantes o usuarios.

SOPTRAZ no debe transformar esa API en una falsa fuente global ni pedir permisos adicionales para obtener una lista incompleta.

### launchd y launchctl

`launchd` es el administrador de servicios y agentes del sistema. `launchctl` permite a un administrador inspeccionar y controlar dominios y servicios; sin embargo, la salida de comandos como `launchctl print` es texto de diagnóstico para personas, no un contrato de API. Su formato puede variar entre versiones de macOS y no ofrece garantías de compatibilidad para un parser.

Por ello no se implementará un adaptador que ejecute `launchctl` y analice su salida, ni se invocará mediante shell. Tampoco se recurrirá a APIs privadas de launchd.

### osquery: tabla launchd

El proyecto upstream osquery documenta una tabla Darwin `launchd` que inspecciona LaunchAgents y LaunchDaemons desde las rutas de búsqueda predeterminadas. Es una opción madura para una futura **consulta de definiciones configuradas**, reutilizando el motor en lugar de escribir un parser propio de plists.

La tabla expone metadatos de configuración. Según la columna, estos pueden incluir path del plist, programa, argumentos, usuario/grupo, política de carga y otras referencias. Algunos datos son sensibles para un informe técnico exportable; no se deben mostrar por defecto ni recopilar sin una necesidad clara.

La tabla no proporciona, por sí sola, una garantía equivalente a consultar el estado runtime actual de cada job.

## Decisión para SOPTRAZ

1. Mantener `service-report` en macOS como `unsupported` para estado runtime general. El resultado no será una lista vacía presentada como completa ni un estado inferido.
2. Mantener `process-report` como capacidad distinta, basada en `libproc`. Un proceso observado no se convertirá en un servicio.
3. Evaluar una capacidad independiente llamada, por ejemplo, **inventario de jobs launchd configurados**, preferentemente mediante osquery cuando el Tool Pack esté realmente empaquetado, autenticado, disponible offline y probado en el host.
4. Para esa capacidad futura, aplicar allowlist de columnas. Excluir por defecto argumentos, rutas de ejecutables, usuarios/grupos, variables, stdout/stderr paths y cualquier dato que no sea necesario para el diagnóstico.
5. Mostrar por separado `configured`, `loaded/runtime` y `process observed`; nunca mapear un plist instalado a `running` o `stopped`.
6. Aceptar soporte solo con pruebas nativas en macOS Apple Silicon e Intel, fixtures de plists adversos, límites de cantidad/tamaño, sanitización de Unicode/control y evidencia clara del alcance de búsqueda.

## Próximos pasos verificables

- Cerrar primero el Tool Pack offline y la distribución de osquery con versión, hash, firma/procedencia, licencia, fuentes y SBOM.
- Probar la tabla `launchd` con una consulta mínima y columnas allowlisted; documentar exactamente qué directorios inspecciona la versión fijada.
- Diseñar un contrato distinto del actual `servicereport.Report` para inventario de configuración, sin reutilizar estados runtime.
- Confirmar el comportamiento en macOS ARM64 e Intel y ante permisos insuficientes, volúmenes/rutas no disponibles y plists malformados.
- No anunciar esta capacidad como disponible hasta que el binario osquery esté instalado desde el Tool Pack offline validado y el flujo funcione sin Internet.

## Referencias técnicas

- Apple Developer — [SMAppService](https://developer.apple.com/documentation/servicemanagement/smappservice).
- Apple Support — [Use launchd to manage daemons and agents](https://support.apple.com/guide/terminal/).
- osquery — [Darwin launchd table specification](https://github.com/osquery/osquery/blob/master/specs/darwin/launchd.table).

Este documento es una decisión de alcance e investigación. No habilita shell, ejecución de herramientas, control de servicios ni cambios del sistema.
