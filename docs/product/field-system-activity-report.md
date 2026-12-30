# Informe de actividad del equipo

**Estado:** núcleo CLI read-only y nueva vista Desktop conectada en PR #142. No está integrada todavía en `main`; requiere validación CI de esta cabeza.  
**Comando:** `soptraz system-activity-report [--interval 1s..30s] [--json]`.  
**Intervalo predeterminado:** 3 segundos.

## Objetivo

Medir la actividad general del equipo entre dos capturas. Complementa `system-report`, que es una fotografía de recursos, y `process-activity-report`, que compara procesos individuales. Este informe no atribuye una saturación a una aplicación por sí solo.

## Qué mide

- **CPU:** porcentaje de capacidad total ocupada durante el intervalo, con desglose de tiempo de usuario, kernel y espera de E/S cuando los contadores lo permiten. Es una medida agregada del host, no el porcentaje de un núcleo ni la frecuencia del procesador.
- **RAM:** total, usado, disponible y porcentaje reportado por el adaptador. Incluye la variación de bytes usados/disponibles entre muestras.
- **Memoria virtual:** total, libre, usada y variación de uso.
- **Almacenamiento:** tasas de lectura/escritura y operaciones por segundo, más tiempo medio acumulado por operación en milisegundos cuando la fuente dispone de contadores compatibles.
- **Red:** tasas de recepción/envío y paquetes por segundo por interfaz. También muestra incrementos de errores y descartes cuando están disponibles.

Las tasas usan el tiempo real entre las marcas temporales de las capturas, no el intervalo solicitado como divisor fijo. Si falta la primera muestra de un dispositivo o interfaz, se presenta sin tasa: no se inventa un cero. Los contadores que retroceden invalidan solo la dirección afectada y generan una advertencia.

## Diferencias de alcance entre plataformas

| Plataforma | Contadores de almacenamiento | Alcance |
|---|---|---|
| Windows | Contadores consultados a través de rutas de unidades lógicas | `logical_volume`; no demuestra relación uno-a-uno con discos físicos |
| macOS | Objetos IOMedia marcados como medios completos | `whole_media`; un puente o dispositivo virtual puede aparecer como medio |
| Linux | Contadores del kernel en `/proc/diskstats` | `kernel_block_device`; puede incluir discos, particiones y capas apiladas |

**No sumar filas de almacenamiento.** En Linux una misma E/S puede aparecer en más de una capa. En Windows, las unidades lógicas no son necesariamente discos físicos independientes. El informe conserva cada fila y explica su alcance para evitar falsos totales.

El tiempo por operación es la diferencia del tiempo acumulado informado por el sistema dividida por las operaciones completadas durante el intervalo. Es un promedio de contador, no latencia end-to-end, espera de cola ni tiempo de respuesta de una aplicación. Se omite cuando el contador retrocede, no hubo operaciones o la resolución no registró ni un milisegundo. En Windows se opta por milisegundos en la versión fijada de gopsutil; la opción temporal de upstream debe retirarse cuando su valor predeterminado cambie (previsto para febrero de 2027).

La red también se presenta por interfaz y no como un total único: pueden aparecer loopback, VPN, bridge, túneles y adaptadores virtuales. No se incluyen direcciones IP ni MAC.

## Vista Desktop

La vista **Actividad del equipo** reutiliza el mismo módulo y proveedor nativo que el CLI. Permite elegir un intervalo de 1 a 30 segundos, iniciar o cancelar una medición asíncrona y consultar CPU, RAM, memoria virtual, almacenamiento y red. El historial de tareas es temporal y acotado en memoria; no se persiste una serie temporal. La UI conserva advertencias, alcance de cada contador y valores ausentes, y no aplica cambios.

## Uso

~~~sh
go run ./cmd/soptraz system-activity-report
go run ./cmd/soptraz system-activity-report --interval 5s
go run ./cmd/soptraz system-activity-report --interval 3s --json
~~~

El comando toma dos muestras separadas por un intervalo entero entre 1 y 30 segundos. La duración real puede ser algo mayor porque incluye el tiempo de recolección de cada muestra.

Se puede usar junto con:

~~~sh
go run ./cmd/soptraz process-activity-report --interval 3s
~~~

El primer informe ofrece una vista del equipo; el segundo ayuda a identificar qué procesos tuvieron actividad durante su propio intervalo. Los contadores de proceso y de disco no son necesariamente equivalentes entre sistemas operativos.

## Interpretación y límites

- Un uso alto de CPU durante una muestra es una señal de actividad, no una prueba de que el procesador esté defectuoso.
- La memoria disponible puede cambiar por cachés y políticas del sistema. Una variación aislada no demuestra una fuga de memoria.
- El tiempo medio por operación no es latencia de aplicación ni tiempo de cola. La E/S por dispositivo tampoco identifica por sí sola un cuello de botella ni la salud SMART.
- Las tasas por interfaz no identifican destinos, conexiones, aplicaciones ni si el tráfico es local o externo.
- El informe no mide FPS, temperatura de cada componente, throttling, frecuencia sostenida, consumo eléctrico ni tiempo de arranque.
- La captura no se guarda como historial persistente y todavía no hace una comparación A/B entre perfiles o cambios.
- Un resultado parcial o sin una tasa no significa que el equipo esté sano ni que el componente esté inactivo.

La siguiente ampliación será incorporar métricas de cola/pressure y energía/arranque con fuentes verificables, además de una correlación controlada entre el baseline del equipo y la actividad de procesos. No se habilitarán cambios de configuración desde este informe.

## Privacidad y seguridad

La captura usa contadores locales del sistema. No ejecuta comandos externos, no abre conexiones, no lee nombres de archivos, rutas, argumentos de procesos, conexiones, IP ni MAC. Muestra nombres locales de objetos de almacenamiento e interfaces para que el técnico pueda reconocer las filas. Revisar el archivo antes de compartirlo.

`mutations_applied=false`. No requiere elevación intencional ni realiza cambios en el equipo.
