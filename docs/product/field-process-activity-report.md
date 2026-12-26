# Informe de actividad de procesos

**Estado:** módulo read-only del núcleo y primera vista Desktop en PR #142. La vista Wails reutiliza el mismo recolector, muestra dos capturas y permite cancelar el trabajo; todavía requiere su propia matriz CI y validación de usuario. El módulo CLI se conserva independiente de Wails. CI #1483 aprobó 7/7 y Desktop #156 aprobó 4/4 sobre la cabeza `8aadc7cbec037d6ad8b62a2c954bcac0753a9330`. Los smoke tests nativos del PID actual pasaron en Windows, Linux y macOS Intel. Restan cargas físicas controladas y validación x86_64 bajo Rosetta.  
**Comando CLI:** soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json].

## Vista de escritorio

La primera pantalla Desktop permite elegir intervalo de 1–30 segundos y límite de 1–100 procesos (3 segundos y 25 procesos por defecto). Llama al mismo módulo Go que el CLI mediante una tarea asíncrona, con consulta de estado, cancelación y retención acotada en memoria. No duplica cálculos en TypeScript ni introduce un shell/ejecutor auxiliar. La tabla conserva el alcance real de E/S y no presenta una tasa ausente como cero.

Esta pantalla es una superficie de observación; no incorpora terminación de procesos, cambios de prioridad, exclusiones ni ajustes automáticos.

## Qué hace

Toma dos capturas locales separadas por el intervalo solicitado (3 segundos por defecto) y compara procesos que mantienen la misma identidad entre ambas. Inspecciona como máximo 1.024 procesos por muestra y muestra 25 filas por defecto (límite configurable entre 1 y 100). Cualquier truncamiento o dato no disponible se declara.

Para procesos presentes en ambas capturas con el mismo PID y tiempo de inicio, calcula cuando es posible CPU de usuario/sistema, porcentaje de CPU normalizado contra la capacidad lógica total, memoria residente actual y variación firmada de RSS. También compara contadores acumulados de bytes de E/S y calcula tasas de lectura/escritura por segundo cuando ambas muestras están disponibles.

    CPU total % = delta(CPU usuario + CPU sistema) / (tiempo real x CPU lógicas) x 100

Un proceso que ocupa un núcleo completo en un equipo de ocho CPU lógicas equivale aproximadamente a 12,5 % de la capacidad total. No debe confundirse con el porcentaje por núcleo.

## Diagnóstico de actividad GPU por proceso

En Linux, el informe de actividad añade una segunda comparación opcional basada en `/proc/[pid]/fdinfo` y estadísticas DRM que el kernel/controlador publique. Se relacionan las dos capturas por identidad del cliente, proceso y adaptador; solo se informa actividad de motores con contadores compatibles. Los porcentajes se normalizan por la capacidad del motor y no se suman entre motores ni se presentan como un porcentaje global de GPU. El intervalo se calcula entre los puntos medios temporales de cada barrido `fdinfo`, no se toma del cronómetro de CPU.

La inspección GPU está acotada a 128 procesos por captura y 1.024 descriptores en total. Para priorizar el presupuesto se ordenan los objetivos por RSS residente descendente; eso es una heurística de muestreo, no una predicción de uso GPU. Los procesos fuera de la muestra quedan sin medición. Los identificadores PCI ausentes conservan filas separadas por cliente, sin asumir que pertenecen al mismo adaptador.

Los clientes nuevos o desaparecidos no reciben una tasa inferida. Los clientes DRM compartidos entre procesos no se atribuyen a un PID. Permisos denegados, contadores regresivos, capacidades en conflicto y métricas ausentes aparecen como advertencias y dejan la actividad afectada desconocida, nunca en 0 %. Se mantiene el informe CPU/RAM/E/S separado: una limitación GPU no rebaja ni falsifica esas métricas.

Windows y macOS informan `unsupported` para esta submedición mientras no haya adaptadores nativos equivalentes. La pantalla y el JSON muestran el estado por plataforma; no se simulan cifras. Esta función no se ejecuta en `pc-check`, no inicia procesos externos y no modifica procesos, controladores ni GPU.

## Contadores de E/S y diferencias entre plataformas

Se conservan dos familias: `process_io_*` para E/S general contabilizada por proceso y `disk_io_*` para E/S de almacenamiento. El JSON informa deltas enteros exactos, tasas por segundo e `io_counter_scope`.

| Plataforma | Fuente | Qué significa |
|---|---|---|
| Windows | `GetProcessIoCounters` vía gopsutil | Bytes de transferencia de lectura/escritura del proceso; no son una medición exclusiva del disco físico. |
| Linux | `/proc/[pid]/io` vía gopsutil | `rchar/wchar` para E/S general y `read_bytes/write_bytes` para E/S de almacenamiento contabilizada por el kernel. |
| macOS | `proc_pid_rusage(RUSAGE_INFO_V2)` vía gopsutil | Solo bytes de disco leídos/escritos; no se fabrican contadores generales para igualar a otras plataformas. |

Las tasas requieren dos contadores monotónicos de la misma instancia PID + tiempo de inicio. Contadores decrecientes, permisos denegados o muestras ausentes dejan la métrica afectada desconocida y añaden advertencias. La lectura y la escritura se validan por separado: un contador reiniciado no descarta la dirección válida opuesta. Nunca se sustituyen valores ausentes por cero. Los procesos nuevos/finalizados no reciben tasas inferidas.

No se recopilan nombres de archivos, rutas, handles, volúmenes ni destinos de red. Las métricas agregadas no prueban que un disco físico sea el cuello de botella.

## Identidad y procesos que cambian

La correlación usa PID más tiempo de inicio. Linux y Windows obtienen el timestamp de creación mediante gopsutil; macOS utiliza el tiempo de inicio BSD de libproc. El timestamp se usa internamente y no se exporta.

Un proceso nuevo se marca como iniciado durante el intervalo. Uno que desaparece se marca como finalizado. Si el mismo PID aparece con otro tiempo de inicio, se separa el proceso anterior del nuevo y no se mezclan sus contadores.

## Interpretación

- ok: ambas capturas se completaron sin advertencias ni límites.
- partial: faltan datos, hubo cancelación, reutilización de PID, contador inválido o se alcanzó un límite.
- unavailable: no se pudo realizar la primera enumeración.

Una tasa ausente no es cero. Los contadores que disminuyen, las tasas incompatibles con la capacidad lógica y los valores no finitos se rechazan. El informe incluye el tiempo real entre capturas; el tiempo de enumeración puede producir una pequeña diferencia respecto del intervalo solicitado.

La variación de RSS informa cuánto cambió la memoria residente entre dos instantes. Un aumento aislado no demuestra una fuga de memoria ni identifica la causa.

## Conversión de CPU en macOS

`PROC_PIDTASKINFO` entrega `pti_total_user` y `pti_total_system` en ticks de la base temporal Mach del sistema, no en nanosegundos fijos. SOPTRAZ obtiene los ticks por segundo de `hw.tbfrequency` y divide los contadores por esa frecuencia. No usa `mach_timebase_info` para esta conversión: en Apple Silicon, un proceso x86_64 bajo Rosetta puede recibir una razón `1/1` del traductor mientras los contadores del kernel conservan la base temporal nativa, subestimando el CPU aproximadamente 41,7 veces. `hw.tbfrequency` es la frecuencia de la base temporal del sistema y no depende de la arquitectura del proceso. Si el valor no está disponible, es cero o tiene un tamaño inesperado, la fuente macOS queda no disponible para esas métricas en vez de publicar un porcentaje engañoso.

La prueba unitaria cubre valores representativos de Apple Silicon, Intel y ejecución traducida por Rosetta. La prueba nativa de CI confirma que el adaptador puede leer la clave en los runners macOS; todavía falta validación con carga controlada en equipos físicos Intel/Apple Silicon y una ejecución explícita del binario x86_64 bajo Rosetta.

### Referencias técnicas

- [XNU: descripción de `hw.tbfrequency`](https://github.com/apple-oss-distributions/xnu/blob/main/libkern/libkern/sysctl.h): frecuencia de la base temporal usada por el sistema.
- [psutil: conversión de `pti_total_user/system` mediante `hw.tbfrequency`](https://chromium.googlesource.com/external/github.com/giampaolo/psutil/+/437466875753ca2a91e70d593b1f863760c2d1b8/psutil/arch/osx/proc.c): evita que la virtualización de `mach_timebase_info` bajo Rosetta aplique una escala incorrecta.

## Privacidad y seguridad

Se recopilan PID, nombre, memoria residente, tiempos acumulados de CPU y contadores agregados de bytes de E/S expuestos por el sistema. El tiempo de inicio solo se usa para correlación interna. No se leen argumentos, líneas de comandos, variables de entorno, propietarios, rutas ejecutables, archivos abiertos, sockets ni conexiones.

No requiere Internet ni elevación, no inicia procesos auxiliares, no termina ni suspende aplicaciones, no cambia prioridades y no modifica servicios. El campo mutations_applied permanece en false.

## Límites y validación pendiente

- Son dos instantáneas, no un monitor continuo ni un historial.
- Las cifras de E/S no son semánticamente idénticas entre sistemas: Windows expone transferencias del proceso, Linux E/S general y de disco, y macOS solo E/S de disco.
- Los procesos protegidos pueden quedar sin tasas de E/S por permisos, sin invalidar el resto de la captura.
- Los procesos nuevos o finalizados no reciben un porcentaje de CPU inferido.
- La disponibilidad depende de permisos, versión del SO y APIs expuestas.
- La normalización usa CPU lógicas informadas por Go; afinidad, cuotas de contenedor y cargas cambiantes pueden alterar la interpretación.
- No detecta malware ni atribuye causa raíz a partir del nombre o porcentaje.
- No reemplaza herramientas especializadas de rendimiento.

Las pruebas unitarias cubren tasas normalizadas, variaciones de RSS, procesos nuevos/finalizados, reutilización de PID, contadores reiniciados por dirección, selección de fuente y validación de argumentos/salida de la CLI. La matriz CI general (Windows, Ubuntu, macOS Apple Silicon e Intel, race detector, fuzzing e higiene) aprobó 7/7 en CI #1480; Desktop aprobó 4/4 en #151, ambas sobre el SHA `b59e7d9dae5aa036914421398135dccb1c2bbf64`. Antes de declarar esta capacidad lista para técnicos hacen falta cargas controladas en Windows 10/11, macOS y Linux, incluidos procesos protegidos que no entregan contadores, procesos que desaparecen durante la captura y una prueba explícita de x86_64 bajo Rosetta.
