# ADR-0028: Diagnóstico gráfico/GPU multiplataforma de solo lectura

- Estado: **Propuesta en ejecución — inventario inicial integrado en pc-check y Desktop; telemetría y renderer activo siguen pendientes**.
- Fecha: 2026-12-15.
- Relacionada: ADR-0024 (adaptadores nativos), ADR-0018 (diagnósticos locales), ADR-0021 (señales por sistema operativo).

## Contexto

SOPTRAZ ya dispone de informes locales de CPU/RAM, actividad de procesos, almacenamiento, temperatura, eventos y dispositivos. El perfil de hardware contempla una capacidad tri-state `DedicatedGPU`, pero todavía no existe un informe que identifique la pila gráfica activa, sus APIs y las capacidades del adaptador. Tampoco existe una correlación GPU con los informes de actividad.

La investigación de Asahi Linux demuestra por qué no basta con reconocer el fabricante o el modelo. En Apple Silicon, la disponibilidad y madurez de la GPU dependen de la generación, el sistema operativo, el driver de kernel y el runtime de usuario. La pila Mesa de M1/M2 en Asahi tiene una madurez distinta del estado inicial de la GPU M3. En macOS, Metal, MoltenVK y KosmicKrisp son capas diferentes y deben aparecer diferenciadas.

## Decisión propuesta

Crear un módulo portable `internal/modules/graphics` y adaptadores read-only bajo `internal/platform/graphics`. El primer alcance será `graphics-report [--json]`, centrado en:

1. Enumeración de adaptadores y clasificación sustentada por fuentes nativas.
2. Identificación del driver de kernel, proveedor/versión y runtime/capa de traducción cuando esté disponible.
3. Estado de aceleración por hardware/software cuando pueda observarse sin ejecutar un benchmark.
4. Capacidades gráficas anunciadas por la API realmente disponible (Metal, Direct3D, OpenGL, Vulkan y OpenCL), diferenciando detección de runtime de uso efectivo.
5. Memoria gráfica con ámbito explícito: unificada/local/no local, presupuesto del proceso o uso del proceso, sin presentarlo como uso global cuando no lo sea.
6. Señales térmicas o de actividad solo si la fuente pública las expone de forma verificable.

Cada campo deberá conservar fuente, timestamp, unidad, alcance y estado de cobertura. Los estados `unsupported`, `unknown`, `partial` y `error` no se normalizan a falso ni a cero.

## Adaptadores previstos

- **Linux:** DRM/sysfs, sysfs de dispositivo y DRM fdinfo cuando el kernel/driver publiquen estadísticas. Las claves y contadores dependen del controlador; no se presupone telemetría uniforme.
- **macOS:** IOKit/CoreGraphics y Metal público. Propiedades de memoria Metal se declaran como contexto del proceso, no utilización global. No se usarán APIs privadas para obtener frecuencia, potencia o temperatura.
- **Windows:** DXGI para adaptadores y SetupAPI/Configuration Manager para el driver/PnP. PDH/contadores GPU quedan para una fase posterior. `QueryVideoMemoryInfo` se documenta como presupuesto/uso del proceso que consulta, no como consumo global del host.

## Alternativas consideradas

- **Ejecutar herramientas externas** (`glxinfo`, `vulkaninfo`, `system_profiler`, `nvidia-smi`, `dxdiag`): descartado para el núcleo inicial; introduce dependencias, formatos variables, riesgos de ejecución y diferencias de disponibilidad.
- **Un único contador genérico de utilización GPU:** descartado; no existe un contrato público homogéneo entre sistemas y drivers.
- **Benchmarks/estrés automáticos:** descartado para el informe inicial por consumo de energía, temperatura y riesgo operativo.
- **Dependencia de una suite de fabricante:** descartada como requisito; puede ser una fuente opcional futura bajo integración versionada y aprobación.

## Límites de seguridad

La primera fase no invoca cargas gráficas, no instala/selecciona drivers o ICD, no cambia energía, frecuencia, ventiladores ni configuraciones, no escribe en sysfs/registro/firmware y no requiere elevación intencional. No recopila seriales, identificadores únicos persistentes, argumentos ni rutas de procesos. No genera un puntaje de «salud GPU» a partir de señales aisladas.

Las pruebas activas, si se consideran en el futuro, pertenecerán a un procedimiento separado con baseline, consentimiento, cancelación, límites térmicos/energéticos y rollback donde aplique.

## Plan de entrega

1. Contrato, fixtures y recopilación de inventario.
2. Adaptadores de Windows, Linux y macOS con estados de cobertura; pruebas por SO y arquitecturas compatibles.
3. Integración con `pc-check` y Desktop.
4. Telemetría por proceso/engine solo en fuentes compatibles y con límites de privacidad.
5. Correlación temporal con actividad, térmica y eventos.

## Criterios para elevar a aceptada

- Contrato revisado y documentado.
- No se ejecutan procesos externos ni se solicita elevación.
- Cada dato tiene una fuente y un alcance verificables.
- Parsers acotados, fixtures por SO, fuzzing de formatos y ausencia de PII sensible.
- CI compila y prueba las tres familias de SO; pruebas en hardware real para las capacidades que CI no puede verificar.
- Revisión independiente de los adaptadores y del modelo de privacidad.

## Consecuencias

La capacidad ampliará el diagnóstico de equipos de trabajo, PCs de gaming y Apple Silicon sin convertir SOPTRAZ en un benchmark ni en un gestor de controladores. La cobertura será desigual por plataforma y fabricante; esa desigualdad se hará visible en lugar de ocultarse con estimaciones.

La propuesta no declara ningún comando GPU implementado hasta que el primer hito se integre y valide.


## Seguimiento de implementación — primera fase

La primera implementación de `graphics-report` incorpora el inventario de adaptadores y metadatos nativos, aún sin declarar aceleración activa ni telemetría de uso. Linux consulta DRM/sysfs; macOS usa la API pública Metal para enumerar dispositivos; Windows consulta la clase Display mediante SetupAPI y propiedades PnP. La salida común mantiene fuente, cobertura, warnings y los campos ausentes como desconocidos. La CLI no ejecuta procesos externos. Los detalles y límites están en [field-graphics-report.md](../product/field-graphics-report.md).

Esta implementación no satisface todavía los hitos de renderer activo, telemetría, fallos ni correlación temporal. La ADR continúa propuesta hasta que los adaptadores pasen CI en las tres familias de SO, se completen pruebas con hardware real y exista revisión independiente.


## Seguimiento de integración con pc-check

El informe común incorpora el inventario GPU, la cobertura de su fuente y los códigos PnP no nulos como hallazgos de revisión cuando Windows puede leerlos. El triage gráfico recomienda contrastar el código con eventos, modelo y controlador original; no instala, actualiza ni desinstala paquetes. Desktop presenta adaptadores, fabricante/IDs cuando están disponibles, proveedor/versión, API informada, memoria unificada y advertencias de cobertura. Aceleración activa y telemetría global permanecen desconocidas.
