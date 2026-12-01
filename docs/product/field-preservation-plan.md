# Plan de preservación de datos

**Entrada:** resultado de `soptraz storage-report`  
**Estado:** planificador en revisión dentro del PR #133. Solo recomienda; no ejecuta backups, imágenes, escrituras ni reparaciones.  
**Objetivo:** evitar que una intervención de software destruya datos antes de preservar el origen.

## Prioridades

| Prioridad | Cuándo se usa | Qué recomienda |
|---|---|---|
| `urgent` | SMART comunica un fallo actual o el controlador NVMe informa una condición crítica | Detener mantenimiento, mantener el origen sin escrituras y priorizar imagen/rescate con mapfile o recuperación especializada |
| `high` | Advertencias, umbrales históricos o entradas de error, sin un fallo crítico confirmado | Backup lógico cuanto antes si las lecturas son estables; verificar una restauración de muestra antes del mantenimiento |
| `routine` | Campos SMART disponibles sin alertas | Mantener backups periódicos y comparar futuras capturas; no interpretar el estado como garantía |
| `cannot_assess` | SMART no accesible/no soportado, datos incompletos o protocolo sin adaptador | No declarar el soporte sano; investigar acceso y síntomas sin reparar ni ejecutar pruebas intensivas |

Una falla de acceso o una captura incompleta prevalece sobre las advertencias históricas. Una señal crítica explícita del dispositivo no se degrada por un problema de recolección coexistente. La prioridad del plan es conservadora; no estima cuántos minutos de vida le quedan a un disco ni garantiza la recuperación.

## Procedimiento del técnico

1. **Confirmar la necesidad de preservación.** Preguntar qué datos son importantes, si existe una copia reciente y cuándo se verificó por última vez una restauración. Registrar autorización y prioridades.
2. **Recopilar síntomas externos.** Errores de lectura del sistema operativo, desconexiones, bloqueos, ruidos, temperatura anormal, lentitud y eventos recientes. SMART por sí solo no reemplaza estos datos.
3. **Identificar sin ambigüedades.** Registrar para el expediente interno modelo, capacidad, interfaz y etiqueta física del origen y del destino. No basarse únicamente en nombres como `/dev/sdX`: pueden cambiar tras reconectar dispositivos o reiniciar. El informe exportable de SOPTRAZ omite seriales y rutas para reducir exposición.
4. **Elegir el método adecuado.**
   - Si la unidad responde estable y solo hay advertencias históricas: backup lógico de archivos hacia otro dispositivo físico y validación de restauración.
   - Si hay errores de lectura, desconexiones, bloqueos o fallo SMART actual: evitar repetir backups de archivos y priorizar imagen con GNU ddrescue o laboratorio especializado.
   - Si hay ruidos mecánicos, olor, calentamiento anormal o el dispositivo deja de responder: detener pruebas de software; no insistir con ciclos repetidos de encendido.
5. **Preparar destino independiente.** Debe ser un medio físico distinto del origen, sano y con capacidad para la imagen completa, mapfile, copias del mapfile y registros. Comprobar que no contiene información que se vaya a sobrescribir. No usar otra partición del mismo disco como destino.
6. **Reducir escrituras al origen.** Evitar automontaje; no montar en escritura. Un bloqueador físico de escritura puede ser apropiado cuando existe uno compatible. Si el equipo requiere operación profesional de recuperación, derivar antes de insistir con lecturas.
7. **Crear una imagen reanudable.** Solo personal capacitado debe operar GNU ddrescue, con origen/destino confirmados inmediatamente antes de ejecutar. Usar siempre un mapfile persistente guardado en almacenamiento estable separado del origen. Empezar con recuperación de las zonas legibles y no imponer ciclos ilimitados de reintento. No copiar ni pegar órdenes con nombres de dispositivo antiguos.
8. **Preservar una copia maestra.** Verificar tamaño, mapfile, errores/sectores pendientes y coherencia de la imagen. Conservar la imagen maestra y trabajar sobre otra copia.
9. **Reparar la copia, no el origen.** CHKDSK, fsck, reparación de particiones, TestDisk en modo escritura o herramientas de recuperación se evalúan solo después de preservar el origen y sobre una copia de trabajo.
10. **Verificar el resultado.** Abrir archivos de muestra, realizar una restauración de prueba y registrar qué se recuperó, qué quedó pendiente y qué no pudo recuperarse.

## Reglas específicas de GNU ddrescue

El mapfile forma parte esencial del proceso: permite conocer qué bloques se copiaron, cuáles fallaron y reanudar una recuperación interrumpida sin reiniciar toda la lectura. El manual oficial recomienda usarlo y explica que los reintentos de sectores defectuosos son opcionales; un disco no puede predecir si un sector fallido se leerá luego, por lo que más reintentos no garantizan recuperación y pueden añadir carga al medio.

SOPTRAZ no construye todavía la orden de ddrescue ni selecciona dispositivos automáticamente. Antes de habilitar una interfaz de ejecución faltan:
- identificación estable de discos por API nativa/handle, no solo por nombre de dispositivo;
- detección de colisiones y confirmación separada de origen y destino;
- validación de espacio y del mapfile en almacenamiento independiente;
- perfiles limitados por tipo de rescate, cuotas, timeout, cancelación y auditoría;
- revisión de privilegios, soporte y comportamiento del runner en Windows/macOS/Linux;
- pruebas en hardware y medios de laboratorio, nunca en datos reales sin autorización.

No se habilita la restauración, clonación directa sobre otro disco, reparación de particiones ni escritura de firmware desde este plan.

## Límites en tablets y móviles

El análisis SMART ATA/NVMe solo aplica cuando el sistema expone una interfaz de almacenamiento compatible y la captura contiene esos campos. No se extrapola a la memoria interna de iPhone/iPad o de muchos dispositivos Android. En esos casos se priorizan backups autorizados, diagnóstico OEM y procedimientos de servicio específicos. No se recomienda desbloquear bootloader, flashear, restablecer de fábrica ni borrar el dispositivo como método genérico de diagnóstico o recuperación.

## Referencias

- [GNU ddrescue Manual 1.30 — introducción, mapfile, reanudación y procedimiento](https://www.gnu.org/software/ddrescue/manual/ddrescue_manual.html)
- [Informe SMART de almacenamiento](field-storage-report.md)
- [Catálogo de herramientas del técnico](../research/technician-toolbox-catalog.md)
