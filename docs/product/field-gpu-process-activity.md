# Actividad GPU por proceso

**Estado:** parser DRM fdinfo y recolector Linux de solo lectura incorporados en la rama de trabajo; aún no integrados al informe de usuario `process-activity-report` ni validados con hardware GPU real.

## Parser DRM

La API `ParseLinuxFDInfo` consume un único registro de `/proc/<pid>/fdinfo/<fd>`. `drm-driver` es obligatorio; `drm-pdev`, `drm-client-id` y los contadores `drm-engine-*` son opcionales en el contrato del kernel.

- Sin `drm-client-id`: se conserva el registro como DRM, pero no se atribuye actividad a un PID ni se deduplica por descriptor.
- Con `drm-client-id` pero sin motores: se registra la presencia del cliente sin afirmar actividad cero.
- Con ID y motores: se puede deduplicar por identidad de cliente y comparar contadores entre muestras.
- Un descriptor sin claves `drm-*` se clasifica como normal (`ErrLinuxFDInfoNotDRM`), sin advertencia de GPU.

## Recolector Linux procfs

`CollectLinuxFDInfo` recibe procesos que el inventario de SOPTRAZ ya observó, con PID y hora de inicio. Comprueba esa identidad antes y después de enumerar los FD; si cambia o no puede verificarse, descarta todas las observaciones de ese proceso para no asociar datos tras una reutilización de PID.

El recolector:
- Abre solo `/proc/<pid>/fdinfo` y nombres de FD numéricos; utiliza `openat` con `O_NOFOLLOW` para no seguir enlaces simbólicos. No visita `/proc/<pid>/fd`, no llama a `Readlink` ni lee destino, ruta, argumentos, entorno, sockets o nombres de usuario.
- Lee cada archivo con tope de 16 KiB y enumera directorios con `ReadDir(1)`, evitando cargar de una vez todos los descriptores.
- Conserva el orden de prioridad de los procesos entregado por el llamador.
- Tiene límites configurables con topes duros: 128 procesos, 128 FD por proceso y 1024 FD en total por captura.
- Omite descriptor ordinario; contabiliza por separado permisos denegados, descriptor cerrado durante lectura, proceso cambiado, registro DRM inválido, ID ausente y métricas por motor ausentes.
- No eleva privilegios, no habilita telemetría por escritura y no ejecuta procesos externos.

El resultado tiene estado `ok`, `partial` o `unavailable`. Cualquier truncamiento, pérdida de permisos, carrera de proceso/descriptor o falta de información DRM opcional produce cobertura parcial. Nunca se infiere uso cero por falta de datos.

## Identidad, deduplicación y cálculo

La clave de cliente es `(drm-pdev, drm-client-id)` si el ID es único por dispositivo; si es global, basta el ID. Los descriptores duplicados no se suman: se conserva el mayor contador por motor. Si el mismo cliente aparece desde distintos PID + inicio, se marca compartido y no debe atribuirse a un único proceso. Los contadores que retroceden temporalmente conservan el máximo observado hasta que la lectura lo alcance.

Las tasas y porcentajes requieren dos muestras compatibles, mismo cliente, proceso estable y ventana temporal válida. Los motores se mantienen separados; no se suman motores concurrentes como si fueran un único porcentaje.

## Comparación segura de dos muestras

`CompareLinuxClientActivity` compara dos agregados del mismo cliente DRM. Solo produce porcentaje cuando coinciden la identidad del cliente, el driver, la capacidad del motor y el PID más tiempo de inicio del proceso; además exige que el cliente pertenezca a un único proceso en ambas muestras.

El tiempo de inicio del proceso se usa únicamente como identidad interna y se excluye de la salida JSON; el PID visible sigue disponible para el técnico.\n\nEl porcentaje por motor es:

`delta_busy_ns / (tiempo_real_ns × capacidad_del_motor) × 100`

Una variación de contador hacia abajo se marca como parcial y no se transforma en 0 %. Un delta que supera la capacidad temporal del motor también se rechaza. Los motores ausentes o con capacidad cambiante quedan desconocidos sin invalidar métricas independientes válidas.

La API `AggregateLinuxProcessActivity` puede sumar clientes DRM distintos de un mismo proceso cuando se conserva la misma identidad PID + inicio, la misma dirección PCI, el driver y la capacidad del motor. La agregación se realiza por GPU y motor; no combina adaptadores diferentes. Cuando falta `drm-pdev`, mantiene filas separadas por cliente y marca el alcance como parcial: no supone que dos clientes con el mismo nombre de motor pertenezcan a la misma GPU.

Los resultados duplicados del mismo cliente se descartan, los conflictos de driver/capacidad invalidan el grupo afectado y los desbordamientos o porcentajes por encima de la capacidad no se publican. Se conserva la identidad del proceso completa para que una reutilización de PID no mezcle instancias.

## Comparación completa de dos capturas

`CompareLinuxProcCollections` enlaza dos resultados de `CollectLinuxFDInfo` en una sola comparación. Agrega los descriptores repetidos por cliente, empareja clientes que aparecen en ambas capturas, calcula actividad por motor, y después agrupa clientes distintos por proceso + adaptador PCI + driver + motor.

Los clientes nuevos o desaparecidos no reciben tasa: se marcan como tales porque no existe un par de contadores compatible. Los clientes compartidos por varios procesos no se atribuyen a uno solo. Los estados de captura parcial, los permisos denegados, los descriptores que desaparecen, el truncamiento y la falta de campos opcionales se conservan en advertencias del informe.

Si no hay clientes comparables, la disponibilidad queda como desconocida; no se publica una utilización GPU de 0 %. Si existen métricas válidas junto con cobertura parcial, se conservan las métricas válidas pero todo el resultado queda marcado como parcial.

## Límites conocidos y próximos pasos

- La recogida Linux es una pieza aislada; aún no forma parte de `pc-check` ni de la presentación de `process-activity-report`.
- El soporte depende de que el driver publique estadísticas estándar de motor. Xe expone una familia de ciclos diferente y no se interpreta con este parser.
- Falta validación en equipos físicos con i915/AMD y otros controladores; fixtures y fuzzing no prueban disponibilidad del hardware.
- Próximo paso: conectar esta comparación opcional al informe de actividad CLI/Desktop, midiendo su costo por separado y sin elevar la carga del chequeo rápido general.
- macOS permanece sin telemetría general de otras aplicaciones; Windows PDH por instancia queda como adaptador independiente.

## Referencia normativa

- [Kernel Linux: DRM client usage stats](https://docs.kernel.org/gpu/drm-usage-stats.html): formato, optionalidad de identificación, unicidad de cliente, contadores y capacidad.
