# SOPTRAZ Field Desktop — aplicación Wails

**Estado:** primer host ejecutable Wails con frontend React + TypeScript. Incluye Resumen, Diagnóstico integral, Actividad de procesos, Actividad del equipo, Orientación técnica y Centro de seguridad; mantenimiento, discos, red y Toolbox continúan como módulos siguientes.

## Estructura

- `main.go`: host Wails, ventana, servicios y frontend embebido.
- `internal/bindings.PCCheckBinding`: diagnóstico local del equipo.
- `internal/bindings.ProcessActivityBinding`: medición read-only de procesos entre dos capturas, con tareas cancelables.
- `internal/bindings.SecurityCenterBinding`: postura actual y evidencia histórica.
- `frontend/src`: interfaz React en español, adaptador nativo y estilos responsive.
- `frontend/bindings`: bindings JS/TS generados por Wails en cada compilación; no se versionan.
- `frontend/dist`: salida Vite embebida en el ejecutable; no se versiona.

## Diagnóstico integral

La pantalla de Diagnóstico reutiliza el caso de uso PC Check del núcleo. Presenta sistema, memoria, volúmenes montados, conteos de procesos/servicios, errores PnP cuando están soportados, batería, temperatura y una muestra acotada de registros. Los hallazgos conservan severidad, evidencia y recomendación.

La vista no publica una lista completa de procesos o servicios porque el informe consolidado actual solo expone conteos. La carga de batería no se interpreta como salud; los sensores solo representan lo que la plataforma expone. El inventario de volúmenes montados no equivale a identidad física de discos ni a una lectura SMART. Los datos desconocidos o no soportados siguen marcados como tales.

La captura es de solo lectura, sin reparación automática, terminación de procesos, cambios de servicios, pruebas activas de red ni escritura en discos. Los resultados recientes viven en memoria durante la sesión y el servicio conserva un historial acotado.

## Actividad de procesos

La vista reutiliza `processactivity.Collect` del núcleo Go. El técnico selecciona un intervalo de 1 a 30 segundos y un límite de 1 a 100 filas; por defecto se usan 3 segundos y 25 procesos. El trabajo se ejecuta fuera del hilo de interfaz, permite cancelación y conserva una historia acotada en memoria.

La tabla presenta CPU normalizada contra la capacidad lógica total, memoria residente y su variación, y tasas de lectura/escritura con el alcance de E/S que expone cada sistema operativo. Se preservan muestras parciales, procesos nuevos/finalizados, contadores no disponibles y advertencias. No se leen argumentos, rutas ejecutables, variables de entorno, propietarios, archivos abiertos o conexiones; tampoco se terminan procesos ni se cambian prioridades. La medición no identifica por sí sola un cuello de botella ni un disco físico.

## Centro de seguridad

La pantalla distingue la política de auditoría actual de los eventos que el sistema conservó. Incluye perfiles de puesto, ventana histórica, cobertura frente al objetivo del perfil, recomendaciones explicadas y advertencias de alcance. Los datos personales del historial permanecen locales. La opción de procesos/4688 está desactivada por defecto y requiere una segunda confirmación explícita; no se captura la línea de comandos.

La interfaz no activa políticas, cambia permisos, ejecuta herramientas externas, repara el equipo ni sincroniza datos. En macOS y Linux los dos informes continúan indicando `unsupported` hasta que se implementen y revisen proveedores nativos.

### Biblioteca local de perfiles empresariales

- Los perfiles se guardan en el directorio de configuración del usuario (`SOPTRAZ/organization-profiles`), sin nube ni sincronización.
- La importación usa el contrato JSON embebido y rechaza claves duplicadas, propiedades desconocidas, documentos excesivos o versiones inválidas.
- Cada combinación ID/versión es inmutable. Repetir el mismo contenido es idempotente; cambiarlo bajo la misma versión produce conflicto y exige incrementar SemVer.
- Se pueden listar, seleccionar, exportar e importar versiones, y eliminar explícitamente una versión concreta sin borrar las demás.
- Los archivos se crean con permisos privados en sistemas Unix. La biblioteca no contiene aprobación del responsable: guardar o importar una declaración no la aprueba ni aplica políticas al equipo.
- El límite de la biblioteca es de 250 versiones; el contrato individual continúa limitado a 32 KiB.

## Desarrollo local

Requisitos: Go según `go.mod`, Node.js 22.16.0 o compatible con Vite 8 y las dependencias nativas Wails de la plataforma.

Desde `desktop/`:

~~~sh
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -ts -time-type=Date -d frontend/bindings
cd frontend
npm install
npm run build
cd ..
go run .
~~~

Reconstruir `frontend/dist` antes de iniciar el host Go. El directorio `dist` se embebe en el ejecutable. La generación de bindings se repite después de cambios en las fachadas Go.

## CI

La matriz Desktop instala Node fijado, genera bindings desde los servicios Go, compila TypeScript/Vite y ejecuta `go vet`, `go test` y el detector de carreras en Linux. Las cuatro plataformas deben aprobar antes de considerar validada esta capa.

## Pendiente

- Vistas operativas para mantenimiento, discos, red y toolbox.
- Adaptadores nativos de postura/evidencia en macOS y Linux.
- Validación interactiva en equipos reales, accesibilidad, navegación por teclado y pruebas end-to-end.
- Empaquetado, íconos nativos y firma de instaladores por plataforma.
- Revisión de retención y precedencia GPO/MDM más allá de la primera captura read-only.


## Actividad del equipo

La vista **Actividad** conecta el módulo read-only `systemactivity` para comparar dos muestras locales de CPU, RAM, memoria virtual, almacenamiento y red. En Linux añade presión de memoria PSI desde `/proc/pressure/memory`, separada de la ocupación RAM, swap y page faults. Windows y macOS muestran explícitamente la señal como no soportada. El técnico puede cancelar la medición; los resultados parciales mantienen estado y advertencias. No se ejecutan comandos externos ni se persisten métricas como historial. Consultá [el contrato de presión de memoria](../docs/product/system-activity-memory-pressure.md).


## Orientación técnica de actividad

La vista **Orientación** ejecuta en paralelo los colectores read-only de actividad del equipo y procesos. Calcula el solapamiento real de sus ventanas y solo relaciona señales cuando al menos el 80% de la ventana más corta coincide. Aplica reglas locales documentadas para CPU, RAM y memoria virtual; muestra qué evidencia observó, qué no permite concluir y qué diagnóstico conviene revisar después.

Los umbrales son orientativos y explícitos, no diagnósticos universales. Los procesos devueltos son una muestra acotada. E/S de proceso, disco e interfaz de red no se igualan entre sí. La vista también resume la evolución de CPU, RAM y swap tras tres capturas completas consecutivas con el mismo intervalo y límite, usando como máximo cinco; si cambian los parámetros, hay una captura parcial o una pausa larga, no mezcla las series. Presenta valores medidos y rango, sin proyectar ni atribuir causas. La revisión no usa IA ni red, no termina procesos, no cambia servicios ni ajusta memoria virtual. Los resultados viven solo en memoria. Consultá [el contrato y sus límites](../docs/product/field-activity-review.md).


## Field Rescue — orientación de recuperación preboot

La Toolbox incorpora un asistente que llama directamente a `internal/modules/rescuereadiness`, el mismo motor utilizado por el CLI `rescue-readiness`. El técnico declara el síntoma, sistema objetivo, arquitectura, prioridad de datos, cifrado, modo de arranque y posibles riesgos físicos. Desktop presenta el resultado, medios candidatos con sus fuentes, motivos, advertencias y una lista ordenada de comprobaciones.

La guía distingue falta de alimentación, fallo POST, ausencia de imagen, fallo de arranque y sospecha de almacenamiento. Un riesgo físico detiene la orientación de software; una falla de almacenamiento prioriza preservación. La interfaz no detecta el hardware afectado, no solicita claves de cifrado, no descarga ni ejecuta herramientas, no escribe USB o discos y no aplica reparaciones. Las recomendaciones son orientación basada en lo declarado por el técnico, no un diagnóstico de causa raíz.
