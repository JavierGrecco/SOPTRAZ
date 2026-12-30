# Diagnóstico inicial de salud del PC

**Comando:** `soptraz pc-check [--json]` o `soptraz pc-check --storage-input captura-smartctl.json [--json]`; en macOS también admite `--storage-device diskN` para un disco completo elegido explícitamente.  
**Estado:** integrada en `main` por PR #133. Primera evaluación local de siete fuentes; los resultados parciales/no soportados no certifican el estado general del equipo.  
**Diseño:** primera pasada local, offline y de solo lectura.

## Objetivo

Antes de investigar Wi-Fi, DNS, gateway o conectividad, el técnico necesita saber si el propio equipo tiene recursos agotados, procesos que merecen revisión, servicios fallidos o dispositivos Plug and Play con códigos de problema. `pc-check` reúne señales locales de Field y las ordena en un único informe. No reemplaza los informes especializados ni afirma que el PC esté sano.

## Qué analiza

- **Sistema y recursos:** sistema operativo, plataforma, CPU, RAM, memoria virtual y volúmenes montados; utiliza el inventario local existente.
- **Procesos:** nombre, PID y RAM residente para mostrar los mayores consumidores. Los tiempos de CPU siguen siendo acumulados, no porcentajes instantáneos.
- **Servicios:** detecta servicios cuya fuente nativa informa explícitamente el estado `failed`. Un servicio detenido no se clasifica como error por ese solo hecho.
- **Dispositivos PnP:** en Windows enumera dispositivos presentes y recoge los códigos de problema que SetupAPI expone mediante `DEVPKEY_Device_ProblemCode`. Muestra una lista resumida con nombre, clase y código; esos códigos orientan la inspección, pero no identifican por sí solos la causa raíz. En macOS y Linux la fuente PnP permanece `unsupported`.
- **Eventos del sistema:** Windows consulta de forma acotada los canales System y Application y conserva proveedor, ID, nivel y hora para un conjunto de eventos relevantes. macOS combina Unified Logging (niveles error/fault, con subsistema y categoría) con informes `.ips` seleccionados de Diagnostic Reports: cierres de aplicaciones (`bug_type=309`) y determinados kernel panic (`bug_type=210`). Linux consulta el journal local de systemd para sistema y kernel, leyendo prioridad, identificador de origen, transporte y fecha; no conserva el mensaje original. La cobertura de los tres adaptadores es parcial y cada fuente deja explícitos permisos, límites y truncamiento.
- **Batería y alimentación:** informa fuente AC/batería/UPS, presencia, carga actual y estado de carga cuando el adaptador nativo los expone. El snapshot procede del mismo módulo que el comando autónomo `battery-report`; no representa salud física de la batería.
- **Temperatura y estado térmico:** en macOS consulta presión térmica agregada con `ProcessInfo.thermalState`, sin grados Celsius. En Linux muestra zonas térmicas del kernel y temperaturas en °C. Windows marca esta fuente como no soportada hasta incorporar un proveedor nativo fiable.
- **Gráficos / GPU:** incorpora el inventario nativo de DRM/sysfs (Linux), Metal (macOS) y SetupAPI/Display (Windows). Muestra nombre, fabricante/IDs cuando la fuente los confirma, proveedor/versión del paquete y código PnP en Windows si está disponible. La aceleración activa sigue como desconocida: enumerar una GPU no demuestra que una aplicación la esté usando. No calcula uso GPU global, VRAM global ni temperatura GPU.

La captura de las siete fuentes base se realiza en paralelo, con límites y timeouts acotados. Una fuente parcial o no soportada queda marcada como desconocida/incompleta; no se convierte en un diagnóstico positivo.

### Almacenamiento SMART opcional y explícito

El técnico puede sumar al mismo informe una captura JSON existente de `smartctl -j -x` mediante `--storage-input`. SOPTRAZ analiza el archivo local con el normalizador SMART; no invoca smartctl, no instala herramientas y no vuelve a consultar el dispositivo. El lector exige archivo regular, comprueba que no cambie durante la lectura y aplica el límite de tamaño del proyecto.

En macOS también se puede indicar `--storage-device diskN` para solicitar una lectura nativa ATA/NVMe del disco completo seleccionado. La opción no enumera discos, no escoge uno automáticamente y rechaza particiones. En NVMe, la evidencia puede ser del controlador y no identifica un namespace o medio físico individual. En Windows y Linux, la integración inicial recibe capturas smartctl aportadas por el técnico; SOPTRAZ no lanza comandos externos.

En Desktop, el técnico también puede adjuntar desde la vista de diagnóstico un archivo JSON existente (máximo 1 MiB); el contenido se valida y normaliza en memoria y la captura cruda no se almacena en el historial. La interfaz muestra el protocolo, el alcance, las métricas disponibles y el plan de preservación. Para NVMe presenta temperatura, reserva y umbral informados, desgaste estimado, máscara de advertencia crítica, horas de encendido, errores de medio, entradas del registro y apagados inseguros cuando están disponibles. Los contadores se presentan solo si JavaScript puede representarlos como enteros exactos; de lo contrario la UI indica que no puede mostrarlos con precisión. Son valores acumulativos del alcance que informa el controlador, no una identidad física ni una causa raíz por sí mismos. El selector gráfico de disco físico aún no está habilitado; para una lectura nativa explícita en macOS se usa por ahora `--storage-device` desde CLI.

Cuando la captura SMART incluye la marca temporal de origen `local_time.time_t`, el informe puede mostrar una señal informativa si existen eventos de almacenamiento dentro de ±30 minutos y la captura cae dentro de la ventana consultada del registro. La comparación usa la hora UTC informada por smartctl, no la hora en que SOPTRAZ analizó el archivo. Solo se conservan temporalmente los candidatos necesarios para calcular esa señal; no se serializan por separado. La señal no vincula el evento con el disco ni confirma que el archivo pertenezca al mismo equipo: el técnico debe verificar manualmente la procedencia de la captura. Si falta una hora fiable, las fuentes no son utilizables o no hay coincidencia temporal, no se genera correlación.

Si no se indica ninguna de esas opciones, `pc-check` no sondea ni abre discos y mantiene SMART fuera del informe. Las advertencias se incorporan a los hallazgos; los datos insuficientes siguen como desconocidos y la ausencia de alertas se redacta como “sin alertas en los campos disponibles”, nunca como garantía de salud. El plan de preservación queda como recomendación: `execution_enabled` permanece en `false`.

Cuando la captura PnP y el registro de eventos contienen, respectivamente, dispositivos con códigos de problema y eventos clasificados como relacionados con controladores, `pc-check` agrega una señal informativa de revisión conjunta. Puede usar resultados parciales si ambas fuentes contienen observaciones positivas. No eleva la severidad, no afirma que el evento pertenezca al mismo dispositivo y no infiere causalidad: los identificadores de instancia y el contenido bruto del evento no se conservan para esa correlación. El técnico debe contrastar manualmente fechas, dispositivo y cambios recientes. Si cualquiera de las fuentes carece de cobertura utilizable, la correlación no se genera. El hallazgo incluye proveedor, ID y marca temporal exacta del evento en UTC (o indica que la hora no está disponible), para que el técnico pueda comparar la cronología con la captura actual.

Cuando la captura actual de servicios contiene estados explícitamente `failed` y el registro histórico contiene eventos clasificados como fallos de servicio, `pc-check` agrega otra señal informativa. Los estados `stopped` no cuentan como fallo. La captura y el historial no comparten aquí un identificador de servicio verificable, por lo que la señal no afirma que el evento corresponda a uno de los servicios actuales ni que exista causalidad. El técnico debe revisar dependencias y fechas manualmente. Los resultados parciales pueden aportar una señal positiva, pero los estados de las fuentes se conservan como parciales y cualquier truncamiento se indica. La evidencia también muestra las marcas temporales UTC de los eventos seleccionados, o declara que la hora no está disponible.

## Criterios de lectura
## Secuencia de revisión sugerida

El informe agrega `triage`, una lista determinista de pasos agrupados por área y ordenados primero por severidad y luego por una prioridad técnica estable. La secuencia ayuda al técnico a decidir por dónde empezar; conserva los hallazgos originales y sus códigos para rastrear cada grupo hasta la evidencia.

La agrupación no equivale a correlación de identidad ni a causa raíz. Por ejemplo, una señal PnP y un evento de controlador pueden aparecer en el mismo bloque de revisión sin afirmar que pertenezcan al mismo dispositivo. Del mismo modo, un evento histórico de servicio no demuestra que corresponda al servicio que aparece fallido en la captura actual.

El orden inicial protege primero datos y estabilidad: almacenamiento SMART, térmica, alimentación, dispositivos, eventos, servicios, espacio de volúmenes y recursos. Los resultados desconocidos o parciales se convierten en pasos para completar evidencia, no en resultados sanos. Dentro de cada paso se enumeran comprobaciones manuales adecuadas al área, como preservar el origen, contrastar marcas temporales, verificar respaldos, revisar dependencias o repetir mediciones durante el síntoma.

Cada paso declara `execution_enabled=false`. El plan no invoca herramientas, no eleva privilegios, no modifica procesos/servicios/discos y no habilita reparaciones. La aprobación del técnico y los controles de rollback siguen siendo requisitos separados para cualquier capacidad futura de cambio.


Los umbrales iniciales son deliberadamente conservadores y visibles en el código: RAM ocupada desde 85% como información, desde 95% como atención y desde 98% o cero disponible como crítico; volúmenes desde 85% como información, desde 95% como atención y sin bytes libres como crítico. Son señales de una única captura, no evidencia de presión sostenida ni una orden automática para limpiar.

Cuando la ocupación de RAM alcanza el 85% y el inventario de procesos es utilizable, el diagnóstico agrega un hallazgo informativo que reúne la RAM disponible y los tres procesos con mayor memoria residente (RSS). Si el inventario es parcial o limitado, lo indica. El hallazgo tiene una secuencia propia: repetir actividad durante el síntoma, contrastar CPU/RAM por proceso con presión de memoria y swap cuando estén disponibles, y comprobar si la carga es sostenida. No afirma que esos procesos causen la ocupación: RSS puede incluir páginas compartidas y no es una suma equivalente a la RAM reportada por el sistema. Si la fuente de procesos no es válida, la RAM no se midió o no hay RSS utilizable, no se genera la relación.

Los principales procesos por RAM se muestran como contexto, no como culpables. No se usa el tiempo acumulado de CPU para inferir carga instantánea y no se implementa “limpieza de RAM”.

Para batería, una carga de 15% o menos genera una advertencia únicamente cuando la fuente de alimentación observada es batería; 5% o menos genera una alerta crítica. No se emite esa alerta cuando se observa AC. Estos umbrales son señales operativas para guardar trabajo y conectar alimentación, no una medida de salud, ciclos, degradación o autonomía.

## Uso

~~~sh
go run ./cmd/soptraz pc-check
go run ./cmd/soptraz pc-check --json
# Agregar una captura smartctl existente, sin abrir el dispositivo:
go run ./cmd/soptraz pc-check --storage-input captura-smartctl.json --json
# macOS: leer solo el disco completo que el técnico haya elegido:
go run ./cmd/soptraz pc-check --storage-device disk0 --json
~~~

El JSON incluye el snapshot de memoria y volúmenes, recuentos y límites de inventario, los objetos `battery`, `thermal`, `device_errors` y `event_logs`, y los hallazgos ordenados por severidad. `collections.battery`, `collections.thermal`, `collections.device_errors` y `collections.event_logs` distinguen fuentes disponibles, parciales, no soportadas o desconocidas. El bloque de eventos conserva hasta cinco registros recientes junto con recuentos por categoría. Para no inflar el chequeo general, `device_errors.issues` limita la vista a cinco dispositivos; el comando independiente `device-errors-report` permite ampliar el detalle. Las capturas completas también se pueden solicitar por separado con `soptraz battery-report [--json]` y `soptraz thermal-report [--json]`. Los puntos de montaje pueden revelar información del entorno; revisar el archivo antes de compartirlo.

No necesita conexión a Internet. No realiza pruebas de DNS/TCP, no consulta gateway/rutas y no cambia configuración de red. Tampoco ejecuta shell, herramientas externas ni acciones de reparación. `mutations_applied` y `active_network_tests` permanecen en `false`.

## Qué todavía no cubre

- Recolección SMART automática multiplataforma y selector gráfico de discos físicos en Desktop. La vista permite adjuntar una captura `smartctl` existente; en macOS la lectura nativa del disco completo elegido explícitamente se usa por CLI. No invoca smartctl en Windows/Linux ni enumera discos.
- Inventario completo de sensores térmicos, ventiladores y throttling. La lectura térmica actual es parcial por diseño: macOS informa presión agregada, Linux solo las zonas exportadas por el kernel y Windows permanece no soportado.
- Salud física de batería, ciclos, capacidad de diseño y degradación. `pc-check` y el comando independiente `battery-report` solo informan fuente y carga actual; no certifican la condición física ni la autonomía.
- Cobertura histórica exhaustiva de eventos: Windows consulta System/Application y clasifica un conjunto acotado de proveedores e identificadores; no reconstruye todos los eventos ni analiza todos los canales. macOS reconoce solo determinados formatos `.ips` de aplicaciones y kernel panic; quedan fuera archivos `.panic` históricos, `.crash` antiguos, spin reports, stackshots, informes anidados y otras variantes. Linux depende de systemd journal y puede omitir archivos que el usuario no tenga permiso para leer. En ninguna plataforma la proximidad temporal demuestra causa raíz.
- Inventario de drivers, firmware, integridad de archivos y componentes del sistema operativo. Los códigos PnP disponibles en Windows no sustituyen ese inventario ni recomiendan instalar controladores automáticamente.
- Medición temporal de CPU, I/O, latencia y presión de memoria.

La captura PnP está integrada en `pc-check` en Windows y disponible con mayor detalle en `device-errors-report`; macOS/Linux mantienen `unsupported` sin simular datos. La captura de eventos está integrada en `pc-check` y `event-log-report` para Windows, macOS y Linux, con las limitaciones por plataforma indicadas arriba y en [el informe especializado](field-event-log-report.md). La captura de fuente y carga está integrada en `pc-check` y disponible en `battery-report`; los diagnósticos de salud, ciclos y capacidad seguirán dependiendo de fuentes nativas verificables por modelo y plataforma. El estado térmico está integrado en `pc-check` y disponible en `thermal-report`, con cobertura parcial y explícita por sistema operativo. El módulo SMART analiza capturas locales `smartctl -j -x` y volcados NVMe, y en macOS ofrece lecturas ATA/NVMe nativas acotadas. `pc-check` ya puede adjuntar una captura smartctl explícita o una lectura nativa del disco macOS seleccionado; el selector gráfico de almacenamiento todavía no está expuesto en Desktop.

## Flujo de trabajo previsto

1. Capturar baseline local, conservar las evidencias y marcar incertidumbres.
2. Analizar eventos, almacenamiento/SMART, sensores térmicos, batería, procesos, servicios y drivers.
3. Generar un plan de comprobaciones y reparaciones con precondiciones, riesgo, impacto, respaldo y verificación posterior.
4. Solicitar aprobación antes de cada cambio; ejecutar solamente cuando el supervisor seguro, rollback y soporte de plataforma estén cerrados.
5. Verificar el resultado y comparar contra el baseline inicial.
6. Recién después, pasar a DNS, adaptadores, gateway, rutas y pruebas activas de red.

Desde la vista Desktop, el técnico puede descargar un resumen Markdown del diagnóstico. Incluye el estado de la captura, equipo, mediciones agregadas, cobertura por fuente, hallazgos y secuencia sugerida. No incluye la captura SMART original, números de serie, hostname, argumentos de procesos ni logs nativos en bruto; aun así contiene datos técnicos que deben revisarse antes de compartir. El archivo es un resumen de diagnóstico, no una intervención persistente: todavía no incorpora cliente, responsable, notas de trabajo, aprobaciones ni firma del técnico.

No hay reparación automática habilitada por esta utilidad.


## Reutilización del caso de uso

La orquestación de las siete fuentes vive en `internal/usecases/pccheck`, no en la interfaz de consola. El comando `pc-check` se limita a validar argumentos y presentar el informe canónico. La misma API `UseCase.Collect(ctx)` queda disponible para un futuro cliente de escritorio, que podrá cancelar la captura al cerrar o abandonar la vista sin duplicar heurísticas ni adaptadores.

Cada fuente conserva su timeout propio y recibe un contexto derivado del llamador. Los módulos de recolección y `internal/modules/pccheck` siguen siendo responsables de sus contratos y del análisis; el caso de uso solo coordina esas piezas. Esta extracción no habilita la interfaz de escritorio, no agrega reparaciones ni cambia el alcance de solo lectura.


## Política de umbrales y pruebas deterministas

El motor mantiene los valores predeterminados conservadores ya usados por `Assess`: RAM crítica desde 98 %, advertencia desde 95 %, señal informativa desde 85 %; volumen con espacio reducido desde 95 % y uso elevado desde 85 %. Un volumen sin bytes libres continúa siendo crítico. Estos valores son orientación, no límites universales de salud.

Los llamadores Go pueden usar `AssessWithOptions`, `AssessWithTelemetryOptions` o `AssessWithEventLogsOptions` con `AssessmentOptions` para ajustar los cinco umbrales y proporcionar un reloj `Now` determinista. La configuración debe conservar el orden elevado < advertencia < crítico y permanecer entre 0 y 100; una política inválida se sustituye por los valores predeterminados y agrega un hallazgo de cobertura desconocida. La API pública `Assess` y los wrappers `AssessWithTelemetry`/`AssessWithEventLogs` conservan sus valores y comportamiento predeterminados. CLI y Toolbox siguen utilizando esos valores predeterminados; todavía no existe un ajuste de umbrales en la interfaz.
