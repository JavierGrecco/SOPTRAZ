# Informe local de batería y alimentación

**Comando:** `soptraz battery-report [--json]`  
**Estado:** implementación en revisión dentro del PR #133; todavía no está en `main`.  
**Diseño:** captura local, offline y de solo lectura.

## Qué informa

- Fuente de alimentación observada: corriente alterna, batería, UPS o desconocida.
- Presencia de batería cuando la API permite afirmarlo.
- Porcentaje de carga actual, estado de carga y señal de carga activa cuando están disponibles.
- Fuente nativa usada, advertencias y estado de cobertura.

## Adaptadores

- **macOS:** API pública IOKit Power Sources (`IOPSCopyPowerSourcesInfo`, `IOPSCopyPowerSourcesList`, `IOPSGetPowerSourceDescription` y `IOPSGetProvidingPowerSourceType`). Se liberan las referencias Core Foundation copiadas. IOKit contempla baterías y UPS; la captura filtra el campo público `kIOPSTypeKey` por `kIOPSInternalBatteryType` y excluye los registros UPS. No se consulta el árbol privado de AppleSmartBattery ni se extraen seriales o identificadores.
- **Windows:** `GetSystemPowerStatus` de Kernel32. Es un estado agregado del sistema, no inventario individual de packs.
- **Linux:** `/sys/class/power_supply`, leyendo tipo, estado, capacidad/energía y estado `online` de las fuentes externas conocidas. Cuando falta la observación de una entrada AC no se infiere que el equipo está usando batería.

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

La ejecución en CI valida compilación y pruebas de adaptadores/normalización. No sustituye las pruebas con baterías físicas en portátiles de cada fabricante y plataforma.
