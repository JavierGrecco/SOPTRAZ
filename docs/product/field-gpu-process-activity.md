# Actividad GPU por proceso

**Estado:** parser DRM fdinfo Linux aislado y testeado por fixtures en la rama de trabajo; todavía no está integrado al muestreo de `process-activity-report`, ni validado en hardware real. No debe interpretarse como telemetría disponible en todos los drivers.

## Primera pieza: parser estándar DRM

La API `ParseLinuxFDInfo` consume el contenido de un único `/proc/<pid>/fdinfo/<fd>`. Reconoce exclusivamente:

- `drm-driver`, campo obligatorio del formato.
- `drm-pdev`, cuando el cliente identifica un dispositivo PCI.
- `drm-client-id`, opcional; cuando falta, el parser conserva el registro DRM, pero el agregador no atribuye ni deduplica esa actividad por proceso.
- `drm-engine-<motor>`, opcional; cuando falta, el cliente puede identificarse, pero no se informa utilización ni se interpreta como cero.
- `drm-engine-capacity-<motor>`, capacidad positiva del motor; se supone 1 si no se informa.

Las claves específicas de fabricante y otros contadores DRM se ignoran. Un fdinfo sin claves `drm-*` se devuelve como `ErrLinuxFDInfoNotDRM`. El contrato del kernel exige `drm-driver`, pero considera opcionales `drm-client-id` y las métricas por motor: su ausencia no es un error de parseo. Sin client ID, los contadores quedan sin atribución para evitar doble conteo; con ID pero sin motores, solo se registra la presencia del cliente, no actividad cero. No se infieren métricas ausentes ni se transforma un contador acumulado en un porcentaje hasta comparar muestras compatibles.

## Identidad y deduplicación

La clave de cliente es `(drm-pdev, drm-client-id)` si existe PCI BDF. Sin `drm-pdev`, se usa `drm-client-id` como identificador global, conforme al contrato del kernel. La agregación fusiona descriptores duplicados tomando el máximo observado por motor; nunca suma contadores de dos FD del mismo cliente.

Cada observación requiere PID y tiempo de inicio del proceso. Si el mismo cliente DRM aparece asociado a más de una identidad de proceso, se marca `Shared=true` y no debe atribuirse a un PID individual. El tiempo de inicio evita mezclar instancias distintas tras reutilización de PID.

Los contadores de motor pueden retroceder temporalmente. `RetainLinuxMonotonicCounter` conserva el máximo anterior mientras la lectura nueva no lo alcance; no convierte ese retroceso en una tasa negativa.

## Límites y seguridad

- Máximo 16 KiB por fdinfo, 512 bytes por línea DRM estándar, 256 líneas y 64 motores. Las líneas ajenas al espacio `drm-*` se ignoran dentro del límite global, sin exigirles el mismo tamaño.
- Parseo decimal sin signo y con detección de overflow.
- Se rechazan claves duplicadas, capacidades cero, unidades distintas de `ns`, BDF inválido y capacidad sin contador correspondiente.
- No se leen enlaces simbólicos de `/proc/<pid>/fd`, rutas de archivos, argumentos, entorno, sockets ni nombres de usuario.
- El parser no abre archivos por sí mismo, no inicia procesos, no activa telemetría en sysfs y no requiere privilegios.
- Las pruebas con fixtures/fuzzing validan el parser, no prueban que un controlador físico publique estadísticas.

## Próximas integraciones

1. Recolector Linux de solo lectura que enumere FD de forma acotada y lea únicamente `fdinfo`.
2. Correlación con las dos capturas de `process-activity-report`, control de cambios de adaptador y retención del máximo por cliente/motor.
3. Cobertura de controladores según claves realmente observadas, no por marca comercial.
4. Mantener macOS como `unsupported` para actividad de aplicaciones externas hasta contar con API pública apropiada; investigar PDH nativo por instancia en Windows por separado.

## Referencia normativa

- [Kernel Linux: DRM client usage stats](https://docs.kernel.org/gpu/drm-usage-stats.html): formato de fdinfo, unicidad de client ID, contadores por motor y capacidad.
