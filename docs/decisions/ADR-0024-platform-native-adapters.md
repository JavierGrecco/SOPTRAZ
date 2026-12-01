# ADR-0024: Adaptadores nativos y contratos portables para capacidades multiplataforma

- Estado: Propuesta adoptada como criterio de diseño; implementación gradual por vertical.
- Fecha: 2026-12-01
- Relacionada: ADR-0015 (catálogo TUF), ADR-0022 (materialización privada), Issue #134 (inventario de servicios), PR #133 (inventario de procesos).
- Alcance: integración de bibliotecas/proyectos upstream y herramientas de diagnóstico cuyo soporte nativo no cubre todos los sistemas operativos objetivo.

## Contexto y problema

SOPTRAZ debe operar localmente en Windows, macOS y Linux. Las integraciones maduras reducen tiempo y riesgo, pero pueden depender de APIs del kernel, servicios, formatos, rutas, permisos, llamadas de sistema o ejecutables específicos de una plataforma.

No es correcto solucionar esas diferencias haciendo que el host se anuncie como otro sistema operativo, falsificando campos o ejecutando una herramienta Linux dentro de una VM y presentando sus observaciones como si describieran el macOS anfitrión. Eso puede producir datos técnicamente válidos sobre el entorno equivocado, semánticas distintas o diagnósticos incompletos que parecen confiables.

La separación debe ser entre **captura nativa** y **análisis portable**. La plataforma obtiene hechos mediante sus APIs reales; un contrato versionado transporta esos hechos a un componente común que los normaliza y analiza.

## Decisión

Adoptar un diseño de puertos y adaptadores (hexagonal) por capacidad:

1. **Dominio y análisis portable.** Define modelos, normalización, correlación, reglas, métricas y recomendaciones sin depender de syscalls, comandos del host ni APIs exclusivas de un OS.
2. **Contrato canónico versionado.** Define campos, unidades, semántica, nulabilidad, límites, estado de captura y provenance. JSON Schema/OpenAPI puede validar el intercambio entre lenguajes/procesos; no sustituye las reglas semánticas.
3. **Adaptadores nativos por plataforma.** Windows, macOS y Linux consultan sus propias APIs soportadas y traducen respuestas reales al contrato canónico. Deben declararse por capacidad y arquitectura; no se infiere soporte de una plataforma por compilar el binario.
4. **Orquestador de capacidades.** Detecta OS/arquitectura, capacidades disponibles, versiones y permisos; selecciona el adaptador adecuado; impone timeout/límites; reúne fuentes y entrega un snapshot portable al análisis común.
5. **Capa anticorrupción para upstream.** SOPTRAZ conserva el contrato de entrada/salida de la biblioteca incorporada y aísla sus tipos, errores y peculiaridades. Las adaptaciones no deben filtrar las abstracciones del upstream al dominio de SOPTRAZ.

## Orden de preferencia al reutilizar un componente

1. Usar el soporte nativo que el upstream ya proporciona, si cubre realmente la semántica y la versión de plataforma.
2. Si acepta interfaces/providers, inyectar un adaptador nativo de SOPTRAZ. Esta es la opción preferida cuando el algoritmo del upstream es portable pero su captura no lo es.
3. Si no acepta providers, envolverlo con un adapter de SOPTRAZ o mantener un fork/parche pequeño que separe captura y análisis; preservar tests de contrato y documentar la divergencia respecto del upstream.
4. Si solo expone CLI/protocolo, pasarle datos estructurados únicamente cuando su protocolo sea explícito, estable y semánticamente equivalente. No simular stdin, rutas ni respuestas del OS sin contrato documentado.
5. Si depende inseparablemente de APIs/kernel de un OS, limitar esa función al OS compatible y proveer una implementación nativa equivalente en los demás, o declarar la capacidad unavailable. No forzar una emulación que cambie el objeto observado.

## Contrato de captura

Toda captura debe preservar:

- `schema_version`, `host_os`, `host_arch`, versión del adaptador y del proveedor;
- `source_api`/origen de cada familia de datos, timestamp UTC y alcance observado;
- estados diferenciados: `ok`, `partial`, `unavailable`, `unsupported`, `permission_denied`, `timed_out` y `stale` cuando correspondan;
- campos ausentes/desconocidos como desconocidos, no como cero, false, vacío o inexistente;
- unidad explícita, base temporal, precisión, semántica y alcance de cada métrica;
- límites, truncamiento, errores sanitizados y advertencias;
- `mutations_applied=false` para diagnósticos read-only.

Los datos nativos originales pueden conservarse en un campo de extensión acotado cuando aporten valor, pero nunca deben reemplazar el modelo común ni contener secretos/rutas privadas por defecto. Un normalizador solo puede mapear dos estados si la equivalencia semántica está documentada; en caso contrario conserva el estado nativo como extensión y devuelve unknown al dominio común.

## Ejemplo: inventario de procesos

La vertical actual ya aplica parcialmente este patrón:

- `native_process_default.go` usa gopsutil para los targets distintos de Darwin.
- `native_process_darwin.go` obtiene PID, nombre, estado, memoria, hilos y tiempo CPU desde `libproc`/Mach API; no invoca `ps`.
- Ambos implementan las mismas interfaces `Source` y `Process`; `processinventory.Collect` aplica límites, normalización, privacidad y generación de informe común.

Así el motor de análisis no necesita creer que macOS es Linux ni conocer la representación interna de gopsutil o libproc. Esta vertical es un modelo para otras capacidades, no una prueba de que todas las plataformas estén ya validadas.

## Qué no se debe hacer

- No falsificar `GOOS`, kernel, rutas, nombres de servicio, códigos de estado ni formatos de plataforma.
- No alimentar un componente con datos de Linux obtenidos dentro de Docker/VM y presentarlos como datos del host macOS/Windows. El contenedor observa su propio kernel/namespace; solo se aceptan entradas portables explícitas cuyo objeto esté bien definido.
- No inferir un servicio por su proceso, un proceso por su servicio ni estado de hardware por una abstracción ajena.
- No convertir error de permisos, dato vacío, API no soportada y entidad inexistente en el mismo resultado.
- No degradar silenciosamente precisión, unidades o semántica para satisfacer una interfaz.
- No añadir shell libre ni ejecución de binarios para conseguir compatibilidad. Cualquier comando externo estrictamente necesario requiere allowlist, argumentos tipados, límites, auditoría y revisión de seguridad aparte.

## Pruebas y aceptación

- Pruebas de contrato comunes con fixtures sintéticos para normalización, unidades, estados desconocidos, permisos, timeouts, truncamiento y versiones.
- Tests unitarios por adaptador con funciones/API inyectables; pruebas nativas de integración en runner y equipo real de cada OS/arquitectura soportados.
- Compilación cruzada como señal de compilación, nunca como sustituto de ejecución nativa.
- Matriz explícita por OS/arquitectura/capacidad; no usar una sola prueba macOS ARM como evidencia de Intel.
- Comparación diferencial contra una fuente de referencia del mismo host cuando sea posible, con discrepancias explicables.
- Fuzzing de parsers/normalizadores, Race Detector para concurrencia y pruebas de que los adaptadores read-only no llaman APIs mutantes.

## Consecuencias

- Un upstream que no soporte un OS no bloquea necesariamente toda la aplicación: se puede conservar su motor portable y sustituir la captura.
- La cobertura es por **capacidad**, no por etiqueta global del producto. Una capacidad puede estar soportada en un OS, parcial en otro y unavailable en un tercero.
- Aumenta el trabajo inicial de contratos/adaptadores, pero reduce forks grandes, condicionales dispersos, datos falsos y acoplamiento a un proveedor.
- Cada vertical debe documentar qué datos recoge nativamente, cuáles normaliza y cuáles no puede obtener.

**Criterio de integración:** primero obtener hechos correctos del host; después normalizarlos; recién entonces ejecutar el análisis portable.