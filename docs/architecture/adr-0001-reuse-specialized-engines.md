# ADR-0001: Reutilizar motores especializados con una capa de control propia

- Estado: Aceptado
- Fecha: 2026-12-19
- Alcance: herramientas de inspección, rescate y recuperación de Field Rescue

## Contexto

SOPTRAZ debe funcionar desde un medio USB, priorizar Windows/WinPE y poder diagnosticar y recuperar equipos que no inician. Reimplementar cada sistema de archivos, parser de particiones, motor de carving y utilidad de recuperación aumentaría el tiempo de entrega y multiplicaría el riesgo de errores de interpretación. Incorporar una suite externa completa como núcleo, en cambio, cedería la identidad del dispositivo, los límites de lectura/escritura, el flujo de aprobación y la trazabilidad a componentes que no conocen las políticas de SOPTRAZ.

Las herramientas de recuperación tampoco son intercambiables: un parser de metadatos, un recuperador de particiones y un carver por firmas resuelven problemas diferentes. Sus licencias y dependencias también varían.

## Decisión

SOPTRAZ adopta una arquitectura híbrida:

1. **Reutilizar parsers y bibliotecas mantenidas** para estructuras complejas y formatos de disco, con versiones y checksums fijados.
2. **Integrar motores externos como herramientas opcionales** detrás de adaptadores allowlisted, con paquetes, versiones, hashes, firmas y avisos de licencia verificados. No se ejecutan comandos libres ni se les entrega un handle de disco sin límites.
3. **Mantener dentro de SOPTRAZ el control del flujo**: inventario e identidad del dispositivo, límites de lectura, validación de contratos, comparación de evidencias, auditoría, interfaz, explicación de riesgos, aprobación técnica, verificación del destino y supervisión de operaciones.
4. **No duplicar algoritmos complejos por orgullo técnico**. Solo se implementa un parser propio cuando no existe una dependencia apropiada, cuando el contrato de seguridad exige una semántica que el upstream no ofrece o cuando se necesita una capa de normalización propia.
5. **No declarar una recuperación completa** por la presencia de un nombre, un registro MFT, una firma de archivo o una lectura exitosa aislada.

## Selección de componentes

| Componente | Decisión | Motivo y frontera de uso |
|---|---|---|
| `github.com/aoiflux/libntfs v0.3.6` | Dependencia de producción fijada | MIT, Go puro y API read-only. SOPTRAZ usa `OpenReadOnly`, límites de partición propios y `WalkIndex` para recorrer un nodo $I30 por bloque. No se delega identidad física, autorización ni exportación a ciegas. |
| The Sleuth Kit (TSK) | Referencia independiente de laboratorio y posible motor externo futuro | Excelente referencia de comportamiento forense y reconciliación MFT/índices. Su distribución contiene licencias distintas por archivo/componente (incluidas IBM Public License y Common Public License en el núcleo); no se copia ni se vincula todo TSK sin revisión de licencia por componente, FFI y matriz WinPE. |
| TestDisk | Herramienta externa opcional futura | Aporta recuperación de particiones y copia guiada de archivos. No se invoca automáticamente ni se le permite escribir la fuente; todo modo de reparación debe pasar por el supervisor y una vista previa específica. |
| PhotoRec | Herramienta externa opcional futura | Carving por firmas como último recurso para sistemas de archivos dañados. No recupera nombres originales ni estructura de carpetas; los resultados deben etiquetarse como hallazgos por firma, no como restauración estructural. |
| ntfs-3g / ntfsundelete | Oráculo de laboratorio; no motor integrado de producción por ahora | Tiene licencia GPL-2.0 y combina utilidades de lectura, escritura y montaje. No debe obtener acceso implícito al disco de cliente ni introducir un driver de montaje en el núcleo. |
| libfsntfs | Segundo parser de laboratorio, sujeto a pruebas y licencia | Puede aportar contraste independiente para corpus NTFS; su estado experimental, LGPL y coste de C/FFI impiden convertirlo hoy en dependencia de producción. |

## Límites de seguridad obligatorios

- Una biblioteca read-only no demuestra que el handle del dispositivo físico sea exclusivo ni que otro proceso no pueda escribir.
- Toda fuente física se selecciona con identidad estable y límites de partición; los handles se revalidan antes y después de la inspección.
- Los motores externos reciben una imagen o lector de alcance mínimo siempre que sea posible. No se les pasa una ruta de dispositivo ambigua ni se confía en el nombre `PhysicalDriveN` como identidad.
- Las salidas se escriben en un destino distinto de la fuente. SOPTRAZ no afirmará independencia física si no puede demostrarla.
- Antes de particionar, formatear, reparar NTFS o modificar BCD/EFI, el técnico debe ver el plan, el disco/partición exactos, los cambios, los riesgos y la vía de recuperación. El supervisor registra aprobación y resultado.
- Ningún componente externo puede sortear la política de aprobación, la verificación de firmas/hashes, el log de auditoría o los límites de operación.

## Consecuencias

- Menor duplicación de código de bajo nivel y mejor capacidad para incorporar proyectos maduros.
- Una capa propia de integración y pruebas de compatibilidad pasa a ser parte central del producto.
- Los avisos de licencia y las versiones fijadas son entregables, no tareas administrativas opcionales.
- El corpus de laboratorio compara SOPTRAZ contra motores independientes, pero las salidas de referencia no se convierten automáticamente en verdad ground-truth.
- La recuperación de contenido borrado sigue separada de la inspección de metadatos y requiere análisis de asignación de clusters, runlists, compresión, cifrado y reutilización.

## Primer paso aplicado

El módulo NTFS mantiene el barrido MFT y añade una segunda lectura de evidencia del árbol activo $I30 mediante `libntfs.WalkIndex`. Las evidencias de índice no se fusionan automáticamente con los registros MFT: se conserva identidad de directorio, número y secuencia del objetivo, namespace, VCN de origen y resultado de la comprobación contra la MFT actual. El recorrido se limita globalmente y no materializa una asignación de índice completa.
