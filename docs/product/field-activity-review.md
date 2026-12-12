# Orientación de actividad

**Estado:** nueva vista Desktop en PR #142; requiere validación CI de la cabeza actual. No está integrada en `main`.

## Propósito

Reunir en una sola tarea las mediciones locales de `systemactivity` y `processactivity`, ejecutadas en paralelo, y mostrar orientación técnica determinista. El objetivo es ayudar a ordenar el diagnóstico, no producir una conclusión automática ni reemplazar el criterio del técnico.

## Comprobación temporal obligatoria

Cada informe conserva su propio `generated_at` y `elapsed_seconds`. La revisión reconstruye las ventanas de medición y calcula la intersección real. Solo describe señales conjuntas si la superposición alcanza al menos el 80% de la ventana más corta. Cuando no hay superposición suficiente, no emite observaciones correlacionadas y recomienda repetir la captura conjunta.

Que dos señales coincidan en el tiempo solo demuestra coexistencia durante ventanas solapadas. No establece que un proceso haya causado la carga agregada.

## Reglas orientativas v1

| Señal | Umbral orientativo | Lo que permite decir | Lo que no permite concluir |
|---|---:|---|---|
| CPU agregada del equipo | >= 85% | Hubo actividad alta durante esa ventana | No identifica por sí sola el proceso responsable ni una falla |
| RAM usada | >= 90% | La ocupación reportada fue alta | No demuestra presión activa, fuga o falta de RAM |
| Memoria virtual usada | >= 80% | Merece revisarse junto con RAM y síntomas | No prueba paginación intensa ni lentitud |

Los valores se aplican solo si los contadores son finitos, válidos y están disponibles. Son umbrales explícitos de revisión, no límites universales.

Cuando CPU agregada es elevada, la vista puede enumerar hasta tres procesos que también reportaron CPU durante la ventana. La lista se limita a la muestra recibida y no constituye atribución causal ni inventario completo. Para RAM se muestran hasta tres valores RSS mayores dentro de las filas devueltas; si la colección está truncada, no representan necesariamente los mayores consumidores de todo el equipo.

## Recomendaciones

Las reglas proponen pasos de diagnóstico, por ejemplo repetir la medición durante el síntoma, revisar procesos observados, contrastar eventos y temperatura o comparar RAM con memoria virtual. No ejecutan acciones, no terminan procesos, no deshabilitan servicios ni cambian el archivo de paginación.

La revisión no intenta igualar E/S por proceso con contadores de disco ni tráfico por interfaz: sus alcances difieren entre sistemas operativos y no existe aquí una correspondencia física/por aplicación suficientemente demostrada. Tampoco identifica conexiones, direcciones de red ni destinos.

## Ejecución y límites

- El colector inicia ambas mediciones nativas en paralelo con un mismo contexto de cancelación.
- Intervalo: 1 a 30 segundos; valor inicial 3 segundos.
- Procesos devueltos: 1 a 100; valor inicial 25. El inventario interno por captura sigue acotado por el módulo de procesos.
- Una sola tarea activa por servicio y hasta diez resultados temporales en memoria.
- La cancelación y el cierre del Desktop propagan el contexto a ambas fuentes.
- La orientación es local y determinista; no usa IA, red ni herramientas externas.
- No se guarda historial persistente: los resultados existen solo en memoria durante la sesión.
- La comparación entre capturas aparece desde tres mediciones completas y temporalmente consecutivas, con el mismo intervalo y límite de procesos. Se usan como máximo cinco capturas compatibles; una pausa larga, un cambio de parámetros, una cancelación o una colección parcial reinicia la serie.
- Para CPU, RAM y swap se presentan primero/último, mínimo/máximo y variación neta en puntos porcentuales. La ausencia de un contador en una captura solo excluye esa métrica de la serie; no se inventan valores.
- El resumen describe muestras observadas: no clasifica una tendencia predictiva, no atribuye causas y no reemplaza una captura durante el síntoma.

## Próximas ampliaciones

Primero validar hardware y calidad de los adaptadores por plataforma. Después, si hay evidencia, investigar fuentes nativas de memoria pressure/page faults y throttling térmico. No aumentar el número de reglas sin documentar fuente, alcance, umbral, falsos positivos y pruebas.
