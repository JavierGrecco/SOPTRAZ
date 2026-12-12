# Presión de memoria del sistema (Linux PSI)

**Estado:** implementación inicial en la rama de trabajo del PR #142. Solo el adaptador Linux está habilitado; Windows y macOS muestran `unsupported` hasta contar con una fuente validada.

## Qué se mide

SOPTRAZ lee `/proc/pressure/memory` en modo de solo lectura. Linux Pressure Stall Information (PSI) expone dos clases de espera:

- `some`: parte de las tareas no inactivas estuvo detenida esperando recursos de memoria; otras tareas pudieron seguir trabajando.
- `full`: todas las tareas no inactivas estuvieron detenidas simultáneamente por presión de memoria.

Para cada clase se conservan `avg10`, `avg60` y `avg300`, expresados como porcentajes de tiempo en las ventanas de 10, 60 y 300 segundos, y el contador acumulado `total` en microsegundos. La documentación del kernel describe esta interfaz y el significado de `some/full`: https://docs.kernel.org/accounting/psi.html.

SOPTRAZ toma dos muestras con la captura de actividad del equipo y calcula `delta total / tiempo real` para obtener el porcentaje de intervalo detenido durante esa captura. Si el contador disminuye, el intervalo no es válido o excede el tiempo posible, no se publica una tasa.

## Qué no significa

PSI **no es** porcentaje de RAM ocupada, consumo de swap ni recuento de page faults. No identifica un proceso responsable, un módulo del kernel ni un dispositivo físico. Un valor elevado indica tiempo de espera del sistema por memoria, no una causa raíz automática.

En Windows, Microsoft diferencia los hard page faults de los accesos al pagefile: `Page/sec`, `Page Reads/sec`, `Page Inputs/sec`, `Page Writes/sec` y `Page Output/sec` son contadores distintos y pueden incluir archivos mapeados y caché, no solo paginación por falta de RAM. SOPTRAZ no los convierte en una señal PSI. Referencia: https://learn.microsoft.com/en-us/troubleshoot/windows-client/performance/how-to-determine-the-appropriate-page-file-size-for-64-bit-versions-of-windows.

## Compatibilidad y degradación

| Plataforma | Señal | Estado |
|---|---|---|
| Linux | `/proc/pressure/memory` | Disponible si el kernel expone PSI y el archivo se puede leer |
| macOS | Adaptador PSI | No soportado; no se infiere con otros contadores |
| Windows | Adaptador PSI | No soportado; page faults requieren otro contrato |

Si el archivo PSI no existe o su formato no es válido, la vista marca la señal como no disponible sin degradar una captura válida de CPU, RAM, almacenamiento y red. Si solo existe `some`, se conserva y `full` permanece ausente.

## Privacidad y seguridad

- Lectura local, sin escritura en `/proc`, triggers, `poll()` ni configuración del kernel.
- Límite máximo de entrada para el archivo y validación estricta de tokens, claves, rangos y contadores.
- No se guardan las muestras como historial persistente.
- No se ejecutan comandos externos ni se realizan reparaciones.

## Pendiente

Investigar fuentes públicas y estables para una señal de presión en macOS y para hard page faults/Memory Performance Information en Windows, manteniéndolas semánticamente separadas. La temperatura agregada de macOS y las zonas térmicas Linux existentes no bastan para declarar throttling de CPU/GPU; cualquier fuente de throttling requerirá un contrato específico y evidencia nativa adicional.
