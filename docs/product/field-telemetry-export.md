# Exportación de telemetría local Field

**Contrato:** `soptraz.telemetry.v1`  
**Estado:** primera versión implementada en la rama de exportación; todavía no es una certificación de cobertura equivalente entre Windows, macOS y Linux.  
**Objetivo:** ofrecer snapshots de baja carga para consumo externo sin acoplar consumidores a paquetes Go internos de SOPTRAZ.

## Uso

Snapshot único, JSON indentado:

~~~sh
go run ./cmd/soptraz telemetry snapshot --json
~~~

Flujo NDJSON continuo, con primer registro inmediato y luego uno por intervalo:

~~~sh
go run ./cmd/soptraz telemetry watch --interval 10s --format ndjson
~~~

El intervalo predeterminado es 10 segundos y los límites permitidos son 10 segundos a 1 hora. El proceso termina al recibir Ctrl+C. Cada línea de stdout es un objeto JSON completo e independiente. No envía datos por red, no guarda archivos y no se conecta a Signal ni a PhoneBox.

## Contrato v1

El snapshot usa claves snake_case y contiene:

- `schema_version`: valor fijo `soptraz.telemetry.v1`.
- `generated_at`: instante UTC de la captura.
- `collection_status`: `ok`, `partial` o `unavailable`.
- `metrics`: arreglo fijo de 11 métricas, ordenadas por nombre.
- `mutations_applied`: siempre `false`.
- `scope_note`: límites y privacidad de la captura.

Todas las métricas declaran `scope: "host"`, `unit`, `availability` y `observed_at`. Los valores no disponibles se representan como `value: null`; no se convierten en cero. La disponibilidad puede ser `available`, `unavailable` o `unsupported`.

| Métrica | Unidad | Cobertura |
|---|---|---|
| `system.cpu.logical_cores` | cores | Conteo lógico del sistema |
| `system.cpu.physical_cores` | cores | Conteo físico del sistema |
| `system.memory.available_bytes` | bytes | RAM disponible informada por el sistema |
| `system.memory.total_bytes` | bytes | RAM total |
| `system.memory.used_bytes` | bytes | RAM usada |
| `system.memory.used_percent` | percent | Porcentaje de RAM usada |
| `system.process.count` | count | Cantidad de entradas de proceso, solo Linux en v1 |
| `system.swap.total_bytes` | bytes | Memoria swap total |
| `system.swap.used_bytes` | bytes | Memoria swap usada |
| `system.swap.used_percent` | percent | Porcentaje de swap usada |
| `system.uptime_seconds` | seconds | Uptime, solo Linux en v1 |

El estado general es `ok` solo cuando todas las métricas están disponibles; `partial` cuando solo una parte está disponible; y `unavailable` cuando ninguna lo está. Una capacidad no soportada en una plataforma se marca como `unsupported` con valor nulo, no se simula. Cuando la capacidad total de RAM o swap es cero, su porcentaje de uso no está definido y se exporta como `unavailable` con `value: null`; los contadores de bytes conservan el cero observado. El consumidor no debe interpretar ese porcentaje desconocido como 0 %.

## Privacidad y límites de recolección

La exportación no incluye hostname, identificador de host, número de serie, direcciones IP/MAC, interfaces, puntos de montaje, volúmenes, procesos individuales, nombres/PID, eventos, logs, hallazgos ni datos de batería/temperatura. No enumera discos ni interfaces de red. Tampoco abre conexiones, inicia subprocessos, ejecuta shell o modifica configuración.

No se publica utilización de CPU: un único snapshot no proporciona por sí solo una ventana temporal comparable. Los conteos de núcleos son topología, no carga. Las métricas de memoria y swap son lecturas instantáneas y no prueban presión sostenida.

## Relación con otros diagnósticos

`pc-check --json` sigue siendo un diagnóstico puntual más amplio: consulta siete fuentes, puede incluir procesos, servicios, batería, térmica, PnP y eventos, y no debe programarse a intervalos cortos. `telemetry watch` es un flujo separado, pequeño y sin evaluación de hallazgos. No reemplaza informes especializados ni declara que un equipo esté sano.

El consumidor externo debe asignar el identificador del dispositivo desde su propia configuración confiable. El snapshot no contiene identidad del host. Un adaptador debe validar la versión y el shape, preservar `observed_at` y `availability`, y mapear `null` a desconocido en lugar de cero.
