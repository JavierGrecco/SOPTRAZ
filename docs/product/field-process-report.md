# Informe local de procesos

**Comando:** `soptraz process-report`  
**Estado:** integrada en `main` por PR #133; inventario de procesos acotado y de solo lectura.  
**Fuente:** APIs nativas del sistema operativo: `libproc` en macOS y `gopsutil` en Linux/Windows.

## Uso

```sh
go run ./cmd/soptraz process-report
go run ./cmd/soptraz process-report --limit 50
go run ./cmd/soptraz process-report --json
```

El límite de resultados puede configurarse entre 1 y 100. El valor predeterminado es 25. El recolector inspecciona como máximo 1.024 procesos por captura y utiliza un grupo acotado de trabajadores. Cuando alcanza uno de esos límites, el resultado indica que es parcial/truncado; no presenta el subconjunto como si fuera una lista completa.

## Datos recogidos

Para cada proceso se intenta obtener:

- PID y nombre.
- Estado normalizado cuando el sistema lo informa.
- Memoria residente (RSS) y virtual (VMS).
- Cantidad de hilos.
- Tiempo de CPU acumulado en espacio de usuario y sistema.

Los estados que informa el adaptador se normalizan a etiquetas en español: ejecución, bloqueo, espera, espera de bloqueo, inactividad, detención, zombie y otros estados reconocidos por la plataforma. Los valores no reconocidos se presentan como `desconocido`; no se infiere una condición a partir de un estado ausente.

La lista se ordena por memoria residente descendente y, en caso de empate, por PID ascendente. Los tiempos de CPU de usuario y sistema son acumulados desde que el proceso comenzó; **no son un porcentaje instantáneo ni una medición de uso durante un intervalo**.

## Adaptadores por plataforma

- **macOS:** el inventario usa directamente `libproc` (`proc_listpids` y `proc_pidinfo`, fichas `PROC_PIDTBSDINFO` y `PROC_PIDTASKINFO`) y convierte los contadores de CPU con `mach_timebase_info`. No llama a `ps`, no inicia procesos auxiliares y no consulta rutas ejecutables. Los tests fijan `proc_bsdinfo` en 136 bytes (nombre en offset 64; `pbi_start_tvsec` en 120) y `proc_taskinfo` en 96 bytes (`pti_threadnum` en offset 84), conforme al encabezado público XNU `bsd/sys/proc_info.h`; la CI macOS inspecciona el propio proceso de prueba. El layout se comprueba mediante `unsafe.Sizeof` y `unsafe.Offsetof`; el smoke nativo de macOS sigue pendiente de ejecución en un runner real.
- **Linux y Windows:** se usa el adaptador de procesos de gopsutil, que emplea las APIs nativas de cada sistema en estos targets; los campos se conservan como desconocidos si la API no puede obtenerlos.

En macOS la enumeración tiene un máximo de 16.384 PID por captura. Si alcanza ese límite, el informe lo marca como parcial y agrega una advertencia; nunca presenta la lista como completa.

## Privacidad y seguridad

El informe no consulta ni exporta líneas de comandos, argumentos, variables de entorno, usuario/propietario, rutas de ejecutables, directorio de trabajo, archivos abiertos, sockets ni conexiones de red. Los errores individuales se convierten en advertencias con códigos y mensajes fijos; no se copian al JSON errores nativos ni rutas del host.

La utilidad es de solo lectura: no inicia, detiene, suspende, reanuda, termina ni cambia prioridades de procesos; tampoco ejecuta comandos externos ni necesita Internet. No requiere privilegios elevados como requisito del comando, aunque el sistema puede ocultar datos de determinados procesos y producir una captura parcial.

## Interpretación

- `ok`: los campos intentados se recopilaron sin advertencias y no se aplicaron límites.
- `partial`: faltan campos, se interrumpió la captura o se alcanzó un límite.
- `unavailable`: no se pudo enumerar la tabla de procesos o no existe una fuente disponible.

Un campo ausente/desconocido no significa que el proceso esté sano o que no consuma ese recurso. Los valores dependen de las APIs y permisos que exponga Windows, macOS o Linux.

## Límites

- Es una instantánea de procesos, no un monitor continuo ni un historial.
- No atribuye uso de CPU en porcentaje ni detecta por sí solo comportamiento malicioso.
- No muestra jerarquía padre/hijo, argumentos, propietarios, servicios ni módulos cargados.
- El límite de captura prioriza respuesta predecible y evita que un equipo con una cantidad excepcional de procesos monopolice la aplicación.
- No reemplaza un administrador de tareas del sistema ni herramientas especializadas como System Informer.

## Integración con Field

El comando reutiliza el core Go y puede conectarse a la futura interfaz Field sin duplicar la recolección. La siguiente etapa es vincular snapshots y advertencias a una intervención con evidencia revisable y exportable. Las acciones de finalizar procesos, detener servicios o reparar quedan fuera de este diagnóstico y requieren contratos, permisos y gates específicos.

