# Informe local térmico

**Comando:** `soptraz thermal-report [--json]`  
**Estado:** integrada en `main` por PR #133. macOS expone estado térmico agregado y Linux zonas de temperatura; Windows permanece `unsupported`.  
**Diseño:** captura local, offline y de solo lectura.

## Qué informa

- Estado térmico agregado cuando la plataforma expone una señal pública (macOS).
- Temperaturas actuales por zona térmica cuando el kernel las publica (Linux).
- Fuente nativa, estado de cobertura, advertencias y límites de captura.
- En `pc-check`, el mismo snapshot aparece bajo `thermal`, con cobertura en `collections.thermal`.

## Adaptadores

- **macOS:** Foundation `NSProcessInfo.thermalState` a través del selector público `thermalState` de `NSProcessInfo`. Los estados `nominal`, `fair`, `serious` y `critical` son señales agregadas de presión térmica del sistema. No son temperaturas de CPU/GPU en grados ni un inventario de sensores.
- **Linux:** `/sys/class/thermal/thermal_zone*/type` y `temp`. La ABI del kernel documenta `temp` como lectura actual en miligrados Celsius; SOPTRAZ divide por 1000 y presenta °C. Lee como máximo 64 zonas.
- **Windows:** `unsupported` en esta versión. No se consulta una clase WMI genérica que puede faltar o no estar implementada por el fabricante; no se extrapolan temperaturas.
- **Otros sistemas:** `unsupported` hasta disponer de un adaptador público y verificable.

## Interpretación

En macOS, `fair` significa estado ligeramente elevado, `serious` estado alto y `critical` estado que afecta significativamente el rendimiento y requiere enfriamiento. El informe de `pc-check` clasifica esos estados como informativo, atención y crítico, respectivamente.

En Linux no se asigna una severidad universal a una lectura de temperatura. Las zonas pueden representar componentes diferentes y cada controlador o modelo tiene límites específicos; SOPTRAZ muestra los valores observados, pero no diagnostica sobretemperatura a partir de un umbral fijo. Las lecturas fuera del rango de validación (-100 a 300 °C), valores no numéricos y campos inaccesibles se omiten con advertencias.

## Garantías y límites

- No ejecuta shell ni comandos externos; no usa Internet.
- No escribe en sysfs: no modifica `mode`, `policy`, trip points ni `emul_temp`.
- No altera ventiladores, perfiles de energía, throttling ni límites térmicos.
- No inicia pruebas de estrés, benchmarks ni calibraciones.
- Límite de 64 zonas/sensores; lecturas de texto acotadas y timeout de CLI de cinco segundos.
- La ausencia de un sensor no indica funcionamiento normal. Las temperaturas dependen de los sensores y controladores expuestos por el firmware y el sistema operativo.

## Uso

~~~sh
go run ./cmd/soptraz thermal-report
go run ./cmd/soptraz thermal-report --json
go run ./cmd/soptraz pc-check --json
~~~

CI #1243 aprobó compilación y pruebas automáticas en Windows, Ubuntu, macOS Intel y Apple Silicon, Race Detector, fuzzing/auditoría e higiene. Esto no sustituye las pruebas con sensores térmicos físicos en modelos reales.
