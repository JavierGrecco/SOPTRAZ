# Investigación: diagnóstico gráfico y GPU multiplataforma

**Fecha de corte:** 2026-12-15.  
**Estado para SOPTRAZ:** primera fase implementada en la rama de trabajo; pendiente de CI y revisión antes de integrarse en `main`.  
**Propuesta relacionada:** ADR-0028.

## Conclusión ejecutiva

Sí, hay una capacidad útil para incorporar: un **informe gráfico/GPU de solo lectura** que identifique los adaptadores, el controlador y la pila gráfica activa, enumere las capacidades realmente expuestas y reúna señales de uso o fallos cuando el sistema tenga una API pública y fiable para hacerlo.

La oportunidad no es que SOPTRAZ desarrolle un controlador gráfico ni que replique Asahi Linux. Es que el técnico pueda responder, con evidencia:

- ¿Qué GPU detecta el sistema y cuál está utilizando la sesión?
- ¿Está activa la aceleración por hardware o se está renderizando por software?
- ¿Qué controlador y componentes de la pila están cargados?
- ¿Qué APIs y capacidades expone realmente el controlador?
- ¿Hay señales de memoria gráfica bajo presión, reinicios del adaptador, errores del controlador o presión térmica?
- ¿Los datos cubren el host completo, un proceso, una GPU o solo una fuente concreta?

El módulo debe mantener los mismos principios que el resto de Field: offline-first, consultas locales, APIs nativas, cobertura explícita, sin procesos externos, sin benchmarks automáticos y sin modificar drivers, perfiles, frecuencias ni energía.

## 1. Qué ocurrió con Asahi y qué parte de la noticia necesita precisión

Alyssa Rosenzweig describió el trabajo de ingeniería inversa de la GPU Apple M1 y la construcción de una pila abierta de gráficos sobre Mesa. Su aportación incluyó el análisis de instrucciones, el compilador de shaders y los controladores de usuario OpenGL/Vulkan. El trabajo no fue individual: Asahi Lina desarrolló el controlador de kernel de la GPU, y otros colaboradores aportaron investigación y componentes del ecosistema. La propia cronología del proyecto sitúa la aceleración gráfica en Asahi Linux en diciembre de 2022.  
Fuente primaria: [Alyssa Rosenzweig — Dissecting the Apple M1 GPU, the end (26-08-2025)](https://alyssarosenzweig.ca/blog/asahi-gpu-part-n.html).

La publicación de Rosenzweig documenta para la pila abierta de M1/M2 conformidad con OpenGL 4.6, OpenGL ES 3.2, OpenCL 3.0 y Vulkan 1.4, además de integración con Proton. Es correcto decir que alcanzó conformidad con estándares que el controlador OpenGL de Apple no cumplía en los términos descritos por Rosenzweig. No es correcto concluir, a partir de eso, que Asahi es universalmente más rápido o superior al controlador nativo de Apple en cualquier carga. La conformidad de una API mide cumplimiento de especificación; no es un benchmark comparativo global.

Hay una segunda actualización que cambia la lectura de la afirmación sobre Vulkan en macOS:

- **Honeykrisp** fue el trabajo de Rosenzweig sobre Vulkan en la GPU Apple dentro de Mesa y Asahi.
- **KosmicKrisp** es el controlador Vulkan de LunarG basado en Mesa que traduce Vulkan a Metal. Alcanzó conformidad Vulkan 1.4 en septiembre de 2026 y fue reconocido por Khronos el 25-11-2026. En macOS requiere Apple Silicon y macOS 26 o posterior, porque utiliza Metal 4.
- Apple no distribuye un ICD Vulkan nativo propio. KosmicKrisp no es un controlador Vulkan escrito y distribuido por Apple: es una implementación abierta de LunarG/Mesa sobre la API Metal de Apple.

Fuentes: [Khronos — From Portability to Conformance (25-11-2026)](https://www.khronos.org/blog/from-portability-to-conformance-a-new-chapter-for-layered-vulkan-on-apple), [Khronos — KosmicKrisp Vulkan 1.4 (01-10-2026)](https://www.khronos.org/news/permalink/kosmickrisp-achieves-vulkan-1.4-conformance-on-apple-silicon) y [documentación Mesa de KosmicKrisp](https://docs.mesa3d.org/drivers/kosmickrisp.html).

También hay que separar M1/M2 de las generaciones nuevas. En el informe de Asahi Linux 7.3 del **07-11-2026**, el soporte general de los equipos M3 ya está disponible, pero la GPU M3 sigue siendo la excepción: el equipo había conseguido inicializarla y dibujar un triángulo, no ofrecer todavía la misma aceleración gráfica madura de M1/M2. La evolución del driver sigue en manos de colaboradores distintos de Rosenzweig, que anunció que se alejaba del trabajo sobre Apple en agosto de 2025.  
Fuente: [Asahi Linux — Progress Report: Linux 7.3 (07-11-2026)](https://asahilinux.org/2026/11/progress-report-7-3/).

**Utilidad para SOPTRAZ:** reconocer Apple Silicon no debe activar una regla genérica que diga «GPU compatible». En Asahi Linux hay que identificar la generación, el controlador AGX realmente cargado, la versión de Mesa y las capacidades del renderer activo. Un M1/M2 con la pila AGX correspondiente y un M3 con aceleración aún no disponible deben producir diagnósticos diferentes.

## 2. Qué se puede consultar de forma nativa por sistema operativo

### Linux

**Fuentes preferidas**

- DRM/KMS y sysfs: enumerar adaptadores publicados bajo `/sys/class/drm`, resolver su dispositivo asociado y consultar solo atributos presentes y documentados por el controlador.
- PCI/sysfs cuando el dispositivo es PCI: proveedor, dispositivo y relación con el driver enlazado. No asumir que todos los SoC, incluidos Apple Silicon, presentan una GPU como dispositivo PCI.
- DRM client usage stats mediante `/proc/<pid>/fdinfo`, cuando el kernel y el driver publican esos contadores. El kernel documenta claves como `drm-engine-*` y métricas de memoria; las estadísticas concretas dependen del driver y no están garantizadas en todos los equipos.
- hwmon/sysfs para sensores solo cuando el dispositivo y el driver permiten identificar con rigor que la zona pertenece a la GPU. El nombre de una zona no basta para adjudicarla a un componente.

**Qué puede informar**

Adaptadores detectados, driver kernel, identificadores no seriales, nodo render disponible, atributos de memoria/uso realmente publicados, versión de runtime cuando se conoce sin ejecutar herramientas externas y señales de fallo del kernel/journal que puedan vincularse al subsistema gráfico.

**Límites**

No todos los drivers implementan las mismas estadísticas DRM. Los valores de `fdinfo` son por cliente/proceso, no utilización global de la GPU. Las zonas térmicas varían por firmware y controlador. Las herramientas `glxinfo`, `vulkaninfo`, `clinfo`, `lspci` y `nvidia-smi` no deben convertirse en dependencias ni ejecutarse desde el núcleo de Field en esta primera fase.

Fuentes: [Linux kernel — DRM client usage stats](https://docs.kernel.org/gpu/drm-usage-stats.html), [Linux kernel — DRM internals](https://docs.kernel.org/gpu/drm-internals.html), [Linux kernel — Thermal sysfs API](https://docs.kernel.org/driver-api/thermal/sysfs-api.html) y [Mesa — documentación de entorno/loader](https://docs.mesa3d.org/envvars.html).

### macOS

**Fuentes preferidas**

- IOKit/CoreGraphics para inventario de dispositivos gráficos y pantallas cuando las propiedades públicas disponibles permitan relacionarlos sin inferencias por nombres.
- Metal mediante `MTLCopyAllDevices()` / `MTLDevice` para consultar nombre lógico del dispositivo, capacidades y propiedades que la API publica.
- `MTLDevice.hasUnifiedMemory` para distinguir memoria unificada; `currentAllocatedSize` y `recommendedMaxWorkingSetSize` pueden orientar sobre las asignaciones y el límite recomendado del contexto Metal de SOPTRAZ. No representan la utilización global de la GPU ni un total de VRAM dedicado del sistema.
- Unified Logging y Diagnostic Reports para evidencias gráficas, sin almacenar mensajes completos ni rutas/identificadores innecesarios.

**Límites**

Apple Silicon usa memoria unificada: SOPTRAZ no debe presentar RAM compartida como si fuera VRAM dedicada. Las propiedades Metal consultadas desde Field describen el dispositivo y las asignaciones visibles desde ese proceso; no permiten deducir qué aplicación ajena consume más GPU. El estado térmico agregado de `NSProcessInfo` tampoco es temperatura de GPU. La lectura de frecuencia, potencia, temperatura o utilización global requiere una fuente adicional validada y específica de versión; no se deben usar APIs privadas ni elevar privilegios para forzar esos datos.

**Consecuencia para Vulkan**

El informe debe poder distinguir Metal nativo de Apple, MoltenVK (portabilidad Vulkan sobre Metal) y KosmicKrisp (Vulkan 1.4 conforme sobre Metal 4 en Apple Silicon/macOS 26+), sin instalar, seleccionar o cambiar el ICD. La existencia de un archivo del loader no demuestra que una aplicación haya seleccionado ese driver.

Fuentes: [Apple — MTLDevice](https://developer.apple.com/documentation/metal/mtldevice), [Apple — recommendedMaxWorkingSetSize](https://developer.apple.com/documentation/metal/mtldevice/recommendedmaxworkingsetsize), [LunarG — KosmicKrisp](https://www.lunarg.com/products/kosmickrisp/) y [Khronos — Vulkan on Apple (25-11-2026)](https://www.khronos.org/blog/from-portability-to-conformance-a-new-chapter-for-layered-vulkan-on-apple).

### Windows

**Fuentes preferidas**

- DXGI `IDXGIFactory1::EnumAdapters1` / `IDXGIAdapter1::GetDesc1` para enumerar adaptadores y descripciones.
- SetupAPI/Configuration Manager para relacionar adaptador con instancia PnP y versión de driver, conservando el código de problema cuando exista.
- DXGI `IDXGIAdapter3::QueryVideoMemoryInfo` cuando sea posible hacerlo mediante una integración de API controlada; los valores de memoria son presupuesto/uso del proceso que consulta, no utilización global de VRAM de todos los procesos.
- PDH / contadores de rendimiento de GPU para una fase posterior y cuando el conjunto de contadores esté disponible. ETW/GPUView es útil para investigaciones avanzadas, pero no es una captura automática de la primera versión.

**Qué puede informar**

Adaptadores y nodos, driver y estado PnP, memoria local/no local donde sea aplicable, presupuesto de memoria del proceso si una API compatible lo devuelve y contadores por motor GPU cuando estén disponibles. Debe distinguir Intel/AMD/NVIDIA, GPU integrada/dedicada y adaptadores virtuales solo con evidencia de la API, no por coincidencias de nombre.

**Límites**

`Win32_VideoController` sirve como fuente auxiliar, pero Microsoft advierte que propiedades pueden ser inexactas en hardware que no sea compatible con WDDM. En equipos con GPU integrada, la memoria dedicada reportada puede ser cero o no representar una reserva física fija. La consulta DXGI de presupuesto no se debe convertir en «VRAM total usada por el equipo». Capturas ETW extensas o análisis de trazas deben ser una acción avanzada y explícita, con límite de tamaño y revisión de privacidad.

Fuentes: [Microsoft — IDXGIAdapter1](https://learn.microsoft.com/en-us/windows/win32/api/DXGI/nn-dxgi-idxgiadapter1), [Microsoft — DXGI_QUERY_VIDEO_MEMORY_INFO](https://learn.microsoft.com/en-us/windows/win32/api/dxgi1_4/ns-dxgi1_4-dxgi_query_video_memory_info), [Microsoft — QueryVideoMemoryInfo](https://learn.microsoft.com/en-us/windows/win32/api/dxgi1_4/nf-dxgi1_4-idxgiadapter3-queryvideomemoryinfo), [Microsoft — Win32_VideoController](https://learn.microsoft.com/en-us/windows/win32/cimwin32prov/win32-videocontroller) y [Microsoft — GPUView](https://learn.microsoft.com/en-us/windows-hardware/drivers/display/using-gpuview).

## 3. Primera capacidad que conviene construir

Propuesta de comando: `soptraz graphics-report [--json]`.

El primer incremento debe ser un **inventario de adaptadores y estado de la pila gráfica**. No necesita benchmark ni acceso privilegiado.

Campos del contrato común:

| Grupo | Datos | Regla |
|---|---|---|
| Adaptador | fabricante, modelo, clase integrada/dedicada/virtual/software, identificadores públicos no seriales | Cada valor conserva fuente y confianza; no inferir desde el nombre |
| Controlador | proveedor, nombre del driver, versión y capa kernel/usuario si están disponibles | Separar driver kernel, runtime y capa de traducción |
| Aceleración | hardware, software, parcial o desconocida | Solo afirmarlo desde el renderer/driver activo |
| APIs | Metal, Direct3D/feature level, OpenGL, Vulkan, OpenCL y versiones anunciadas | Capacidad anunciada no demuestra que una aplicación la use |
| Memoria | unificada/local/no local, presupuesto y asignaciones según su ámbito | Nunca mezclar memoria del proceso con consumo global |
| Telemetría | uso por motor, memoria, temperatura, frecuencia o potencia si hay fuente fiable | Cada métrica incluye alcance, unidad, timestamp y fuente; sin fuente = unsupported/unknown |
| Evidencia | fallos/reset del driver, TDR, GPU hang, presión térmica o de memoria | Evento aislado = indicio, no diagnóstico causal |

Estados de cobertura por adaptador y por fuente: `ok`, `partial`, `unsupported`, `unknown`, `error`. Un equipo sin datos de temperatura GPU no debe figurar como «GPU fría»; un driver sin estadísticas de utilización no debe figurar como «0 %».

## 4. Cómo integrarlo en SOPTRAZ

Arquitectura propuesta, alineada con ADR-0024:

- Dominio portable: `internal/modules/graphics` — contrato, normalización, evaluación determinista y recomendaciones.
- Adaptadores nativos: `internal/platform/graphics` con implementaciones aisladas por SO.
- Orquestación: `internal/usecases/graphics` y servicio CLI/desktop siguiendo los patrones de los informes actuales.
- Integración: nuevo `graphics-report`; luego un resumen en `pc-check` y una tarjeta en Desktop.
- Correlación futura: combinar las muestras GPU con `system-activity-report`, `process-activity-report`, `thermal-report` y `event-log-report` cuando las ventanas temporales y los ámbitos de medición sean compatibles.

La correlación debe decir «actividad simultánea», «presión de memoria coincidente» o «reinicio de controlador registrado». No debe decir «la GPU está dañada», «el proceso X causó el fallo» o «falta potencia» sin pruebas específicas.

## 5. Fases y criterios de aceptación

1. **Contrato e inventario (primer hito):** esquema portable, adaptadores, fuentes, drivers y capacidades declaradas. Fixtures, parsers acotados y estados de cobertura. Sin shell, sin herramientas externas y sin privilegios.
2. **Telemetría fiable:** Linux DRM stats/fdinfo donde estén implementadas; Windows PDH/DXGI cuando sean compatibles; macOS Metal con alcance limitado al propio proceso. Cada contador documenta alcance y unidad.
3. **Evidencia y correlación:** resets, TDR, GPU hangs y eventos gráficos; relación con CPU/RAM/procesos/térmica por ventanas solapadas, sin causalidad automática.
4. **Diagnóstico guiado:** explicar aceleración por software, driver ausente/no compatible, memoria por encima del presupuesto del proceso y eventos repetidos. Recomendaciones por fabricante/SO, sin instalar ni desinstalar drivers.
5. **Pruebas activas opcionales:** solo bajo una intervención y aprobación separadas, con límites térmicos/energéticos, tiempo máximo, cancelación y baseline. No pertenecen al primer informe.

Pruebas mínimas: Windows x64 y ARM64 cuando haya runner/hardware; macOS Apple Silicon e Intel para verificar cobertura distinta; Linux Intel/AMD y Apple Silicon/Asahi cuando haya hardware real disponible; GPU integrada, dedicada, virtual, software renderer, múltiples adaptadores, permisos parciales, ausencia de sensores, desconexión/hotplug, contadores que retroceden y datos malformados. CI sin GPU física valida contrato y parsers, no aceleración ni rendimiento real.

## 6. Seguridad y privacidad no negociables

- No ejecutar `glxinfo`, `vulkaninfo`, `system_profiler`, `powermetrics`, `nvidia-smi`, `dxdiag`, `lspci` ni shells desde el núcleo de Field.
- No instalar ni seleccionar controladores, ICD, extensiones de kernel ni paquetes. Las recomendaciones deben priorizar fabricante y distribución oficial.
- No recopilar seriales, UUID de registro, rutas de proceso, argumentos, contenido de ventanas o nombres de documentos. PID solo si una vista de actividad autorizada lo necesita.
- No consultar interfaces privadas ni escribir en sysfs, registros, NVRAM, firmware o perfiles energéticos.
- No ejecutar estrés gráfico, benchmarks, pruebas de memoria VRAM ni crear carga en segundo plano.
- No equiparar un contador ausente con cero; mantener fuente, alcance, timestamp y estado.
- No convertir compatibilidad OpenGL/Vulkan/Metal en un puntaje genérico de salud.

## 7. Resultado para el técnico

Esta función puede convertir SOPTRAZ en una herramienta de diagnóstico mucho más completa para notebooks de oficina, estaciones de trabajo y PCs de gaming. Ayudará a reconocer, por ejemplo, una sesión Linux que cayó en renderizado por software, un controlador Windows que se reinicia, una GPU Apple Silicon trabajando con memoria unificada o un M3 bajo Asahi sin aceleración gráfica madura.

No reemplaza herramientas de análisis profundo como PIX/GPUView ni las utilidades del fabricante. El valor de SOPTRAZ es el diagnóstico inicial consistente, portable, local y explicado, que reúne las pistas sin exigir al técnico dominar cada API gráfica.



## 8. Estado de implementación SOPTRAZ — primera fase

La fase de inventario ya está implementada en la rama de trabajo mediante `graphics-report [--json]` y el contrato `internal/modules/graphics`:

- Linux consulta nodos DRM de tipo `cardN` y atributos sysfs asociados. IDs PCI y driver/version se incluyen solo cuando existen; no se infiere un modelo o identidad física desde el nombre del nodo.
- macOS enumera `MTLDevice` con `MTLCopyAllDevices()`. Solo informa nombre lógico, API Metal y `hasUnifiedMemory` cuando está disponible. No convierte memoria unificada en VRAM ni lee un identificador persistente.
- Windows enumera dispositivos PnP presentes de la clase Display con SetupAPI. Puede obtener fabricante, Hardware IDs PCI, proveedor/versión del paquete y código de problema, sin cambiar configuración ni solicitar elevación.
- La salida común expone cobertura, warnings, inventario y `acceleration_status=unknown`. No afirma renderer activo, Direct3D/OpenGL/Vulkan disponibles, utilización, VRAM global, temperatura, potencia o frecuencia.
- La nueva guía de producto documenta los alcances y los siguientes hitos: [field-graphics-report.md](../product/field-graphics-report.md).

La implementación debe completar CI y pruebas por plataforma antes de elevar el estado. Los runners virtuales no prueban aceleración ni telemetría de una GPU física.
