# Actividad GPU por proceso

**Estado:** el recolector Linux DRM de solo lectura está integrado en `process-activity-report` CLI/Desktop y validado por CI Go 7/7 + Desktop 4/4. La integración aún requiere pruebas con GPU y controladores físicos. Se inicia la preparación de un adaptador Windows PDH mediante un parser portable de identidades de instancia; la consulta PDH en vivo todavía no está implementada.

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

El tiempo de inicio del proceso se usa únicamente como identidad interna y se excluye de la salida JSON; el PID visible sigue disponible para el técnico.

El porcentaje por motor es:

`delta_busy_ns / (tiempo_real_ns × capacidad_del_motor) × 100`

Una variación de contador hacia abajo se marca como parcial y no se transforma en 0 %. Un delta que supera la capacidad temporal del motor también se rechaza. Los motores ausentes o con capacidad cambiante quedan desconocidos sin invalidar métricas independientes válidas.

La API `AggregateLinuxProcessActivity` puede sumar clientes DRM distintos de un mismo proceso cuando se conserva la misma identidad PID + inicio, la misma dirección PCI, el driver y la capacidad del motor. La agregación se realiza por GPU y motor; no combina adaptadores diferentes. Cuando falta `drm-pdev`, mantiene filas separadas por cliente y marca el alcance como parcial: no supone que dos clientes con el mismo nombre de motor pertenezcan a la misma GPU.

Los resultados duplicados del mismo cliente se descartan, los conflictos de driver/capacidad invalidan el grupo afectado y los desbordamientos o porcentajes por encima de la capacidad no se publican. Se conserva la identidad del proceso completa para que una reutilización de PID no mezcle instancias.

## Comparación completa de dos capturas

`CompareLinuxProcCollections` enlaza dos resultados de `CollectLinuxFDInfo` en una sola comparación. Agrega los descriptores repetidos por cliente, empareja clientes que aparecen en ambas capturas, calcula actividad por motor, y después agrupa clientes distintos por proceso + adaptador PCI + driver + motor.

Los clientes nuevos o desaparecidos no reciben tasa: se marcan como tales porque no existe un par de contadores compatible. Los clientes compartidos por varios procesos no se atribuyen a uno solo. Los estados de captura parcial, los permisos denegados, los descriptores que desaparecen, el truncamiento y la falta de campos opcionales se conservan en advertencias del informe.

Si no hay clientes comparables, la disponibilidad queda como desconocida; no se publica una utilización GPU de 0 %. Si existen métricas válidas junto con cobertura parcial, se conservan las métricas válidas pero todo el resultado queda marcado como parcial.

## Preparación de Windows: identidades GPU Engine/PDH

Windows publica contadores de GPU a través de Performance Counters. El objeto `GPU Engine` puede exponer utilización por motor y proceso; las instancias contienen PID, LUID del adaptador, índice físico, índice de motor y tipo de motor. La documentación actual de `windows_exporter` confirma métricas por proceso para tiempo de motor y memoria GPU con etiquetas `process_id`, `luid`, `phys`, `eng` y `engtype`. El LUID es local al sistema y cambia después de reinicios, actualizaciones de controlador o reinicios del dispositivo, por lo que no se trata como identidad física permanente.

La futura consulta debe enumerar las instancias publicadas por Windows; no debe construir rutas PDH suponiendo un número de instancia o el nombre del proceso. PDH mantiene y empareja instancias entre muestras y calcula el valor formateado de los contadores; para contadores tipo tasa puede necesitar dos muestras con timestamps. SOPTRAZ mantendrá el intervalo mínimo de 1 segundo y nunca usará un bucle de sondeo rápido. Cada captura debe volver a enumerar instancias para detectar procesos/motores nuevos o desaparecidos.

Se añadió `ParseWindowsGPUCounterInstance` como parser portable y estricto para nombres de la forma:

`pid_<PID>_luid_0x<HI>_0x<LO>_phys_<N>_eng_<N>_engtype_<TIPO>`

El parser valida PID, ambos componentes LUID, índices y caracteres de tipo de motor. Conserva tipos desconocidos (por ejemplo, motores futuros o específicos del controlador) como texto, pero no acepta campos incompletos ni valores arbitrarios. Este paso no abre PDH, no lee contadores y no produce porcentajes; solo prepara la identidad segura para el adaptador Windows posterior. La futura correlación deberá unir PID observado con tiempo de inicio del inventario para no confundir un PID reutilizado. Los motores se presentarán por separado mientras no se valide cómo obtener una utilización global sin doble conteo. No se incorporará memoria GPU por proceso hasta verificar las limitaciones por versión/controlador: Microsoft documenta valores erróneos en ciertos contadores de memoria GPU de Windows 10.

### Referencias

- [Microsoft Learn: Performance Counters](https://learn.microsoft.com/en-us/windows/win32/perfctrs/about-performance-counters): modelo de proveedores, instancias y muestras; límites de uso para diagnóstico.
- [Microsoft Learn: PDH consumer functions](https://learn.microsoft.com/en-us/windows/win32/perfctrs/using-the-pdh-functions-to-consume-counter-data): ciclo de consulta y lectura de contadores.
- [windows_exporter: GPU collector](https://github.com/prometheus-community/windows_exporter/blob/main/docs/collector.gpu.md): fuentes Perflib/D3DKMT y métricas de GPU por proceso/motor.
## Límites conocidos y próximos pasos

- La comparación Linux ya forma parte de `process-activity-report` CLI/Desktop; permanece fuera de `pc-check` para no elevar el costo del chequeo rápido.
- El soporte Linux depende de que el driver publique estadísticas estándar de motor. Xe expone una familia de ciclos diferente y no se interpreta con este parser.
- Falta validación en equipos físicos con i915/AMD y otros controladores; fixtures y fuzzing no prueban disponibilidad del hardware.
- Próximo paso Linux: validación con GPUs y controladores físicos (i915, AMD y otros); el CI sintético no prueba disponibilidad real de telemetría.
- Windows: el parser de identidad de instancia PDH está preparado; faltan consulta nativa, correlación PID + inicio, pruebas en hardware y normalización de muestras.
- macOS permanece sin una API pública equivalente de uso GPU por proceso; se mantiene `unsupported` hasta validar un origen nativo público y estable.

## Referencia normativa

- [Kernel Linux: DRM client usage stats](https://docs.kernel.org/gpu/drm-usage-stats.html): formato, optionalidad de identificación, unicidad de cliente, contadores y capacidad.
