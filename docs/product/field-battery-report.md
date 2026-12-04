# Informe local de batería y alimentación

**Comando:** `soptraz battery-report [--json]`  
**Estado:** integrada en `main` por PR #133. Captura nativa read-only en macOS, Windows y Linux según la API disponible; la carga informada no equivale a salud, ciclos ni autonomía.  
**Diseño:** captura local, offline y de solo lectura.

## Qué informa

- Fuente de alimentación observada: corriente alterna, batería, UPS o desconocida.
- Presencia de batería cuando la API permite afirmarlo.
- Porcentaje de carga actual, estado de carga y señal de carga activa cuando están disponibles.
- Fuente nativa usada, advertencias y estado de cobertura.
- El mismo snapshot se consume como cuarta fuente de `soptraz pc-check`; en ese informe aparece bajo `battery`, con cobertura separada en `collections.battery`.

## Adaptadores

- **macOS:** API pública IOKit Power Sources (`IOPSCopyPowerSourcesInfo`, `IOPSCopyPowerSourcesList`, `IOPSGetPowerSourceDescription` y `IOPSGetProvidingPowerSourceType`). Se liberan las referencias Core Foundation copiadas. IOKit contempla baterías y UPS; la captura filtra el campo público `kIOPSTypeKey` por `kIOPSInternalBatteryType` y excluye los registros UPS. No se consulta el árbol privado de AppleSmartBattery ni se extraen seriales o identificadores.
- **Windows:** `GetSystemPowerStatus` de Kernel32. Es un estado agregado del sistema, no inventario individual de packs.
- **Linux:** `/sys/class/power_supply`, leyendo tipo, estado, capacidad/energía y estado `online` de las fuentes externas conocidas. Cuando falta la observación de una entrada AC no se infiere que el equipo está usando batería.

## Alertas operativas en pc-check

La integración de `pc-check` genera una advertencia con una carga de 15% o menos solo cuando el host informa que está usando batería; 5% o menos se marca crítico. No se alerta por carga baja si la fuente actual observada es AC. La recomendación es conectar alimentación o guardar el trabajo. Estos umbrales no diagnostican la salud de la batería ni estiman el tiempo restante.

## Límites de interpretación

El porcentaje es carga disponible, no salud de la batería. No se estiman ciclos, capacidad de diseño, capacidad máxima, degradación, autonomía ni estado de celdas. Una API que no expone esos datos los deja desconocidos; no se consulta información privada para completar huecos. En Windows la fuente reporta estado agregado. En Linux y macOS el inventario depende de lo que exponga el firmware/controlador.

## Garantías

- No escribe en el dispositivo ni modifica límites de carga, alimentación, ahorro energético o configuración.
- No ejecuta comandos externos, no abre conexiones de red y no necesita Internet.
- No inicia calibraciones, diagnósticos de fabricante ni pruebas de descarga/carga.
- Limita la captura a 16 baterías; nombres de salida sintéticos, sin serial ni identificadores.
- Timeout de CLI de 5 segundos; valores inválidos/desconocidos se conservan como desconocidos.

## Uso

~~~sh
go run ./cmd/soptraz battery-report
go run ./cmd/soptraz battery-report --json
~~~

CI #1235 aprobó el comando autónomo y CI #1238 aprobó la integración en `pc-check`, ambas con 7/7 jobs en la matriz Windows, Ubuntu, macOS Intel y Apple Silicon, Race Detector, fuzzing/auditoría e higiene. La CI valida compilación y pruebas automatizadas; no sustituye pruebas con baterías físicas en portátiles reales de cada fabricante y plataforma.
