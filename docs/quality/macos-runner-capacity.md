# Incidente de asignación de runners macOS — 2026-12-01

**Estado:** bloqueo de infraestructura externo confirmado por evidencia pública; no se ha observado un fallo de ejecución del código SOPTRAZ en estos jobs.

## Evidencia de SOPTRAZ

- CI #46689468028, SHA `54808b01d8b5e7fb2eff2457db3ac01ee54ef2e6`: Ubuntu, Windows, Race Detector, fuzzing e higiene aprobaron; el job `Go checks (macos-latest)` terminó cancelado sin pasos.
- CI #46691957747, SHA `a543cdb3964833639704c2444be3d84404bd9376`: el primer intento dejó macOS sin runner (cero pasos), pero el segundo intento `run_attempt=2` aprobó la matriz completa, incluido `macos-latest` ARM64, `go vet`, probe Darwin ACL y `go test ./...`.
- CI #46695834409, SHA `3e2548e423c38281429e172e07cc146ca4c46b75`: Ubuntu, Windows, Race Detector, fuzzing, higiene y `macos-26-intel` aprobaron; ARM64 quedó cancelado sin runner tanto en el intento 1 como en el intento 2 (`runner_id=0`, cero pasos). El reintento individual 3 terminó cancelado y la API devolvió `total_count=0` jobs para ese intento; no hay evidencia de ejecución ni de fallo de código.
- En las cancelaciones no hubo checkout, configuración de Go, compilación, ejecución de tests ni prueba Darwin: sus jobs tuvieron `runner_id=0` y `steps=[]`. Por tanto, son fallos de adquisición, no resultados negativos de compatibilidad.

El mensaje que puede aparecer como “about to start running on the hosted runner” no garantiza que el agente haya completado su registro/conexión y haya comenzado a ejecutar pasos.

## Investigación pública

1. La [documentación oficial de runners GitHub-hosted](https://docs.github.com/en/actions/reference/runners/github-hosted-runners) advierte que los jobs macOS pueden tardar más en comenzar durante períodos de alta demanda. En la tabla actual, los runners estándar ARM64 son Apple M1 con 3 CPU/7 GB; los Intel tienen 4 CPU/14 GB y usan labels distintos (`macos-26-intel`, `macos-15-intel`).
2. En [actions/runner-images #15291](https://github.com/actions/runner-images/issues/15291), un colaborador del equipo de imágenes explicó el 20-11-2026 que los jobs observados se cancelaban porque ninguna máquina quedaba disponible a tiempo. Los describió como un problema de capacidad de runners macOS alojados, no de las imágenes: se había visto en ARM64 `macos-15` y `macos-26`, y ocasionalmente en `macos-15-intel`. El mismo comentario aclaró que el timeout de adquisición es automático (~15 minutos), que un reintento no garantiza éxito y que no existe una página pública de estado para cada label.
3. La [discusión #211885 de GitHub Community](https://github.com/orgs/community/discussions/211885), abierta el 02-11-2026, describe jobs `macos-latest` ARM64 cancelados con cero pasos y mensajes de “not acquired by Runner of type hosted”. Otros participantes informaron que repetir el workflow no siempre resuelve el problema al primer intento.
4. [actions/runner #4833](https://github.com/actions/runner/issues/4833) recoge casos similares desde el 04-11-2026. Un usuario informó el 05-11 que soporte confirmó una afectación temporal de capacidad macOS; aun así, el hilo del 20-11 muestra que el problema reaparecía en distintos pools.
5. La [página pública de GitHub Status](https://www.githubstatus.com/) estaba en estado general operativo el 01-12-2026 y no registraba un incidente ese día. Sí registró un incidente general de Actions el 29-11-2026 (03:22–03:48 UTC). La ausencia de incidente general no descarta una falla intermitente de asignación de un pool/label específico.

## Diagnóstico más probable

La evidencia apunta a la fase de provisión/conexión del runner macOS: el scheduler solicita una máquina, puede anunciar una asignación, pero el host/agente no termina conectándose a tiempo. Se trata de capacidad, arranque de VM, registro del agente o conectividad del host alojado. No podemos afirmar cuál de esos subcomponentes falló en los jobs de SOPTRAZ sin telemetría interna de GitHub; la causa específica confirmada públicamente es capacidad/asignación de máquinas macOS.

El hecho de que Linux y Windows terminen mientras macOS queda sin pasos es coherente con pools de infraestructura separados. No es evidencia de que el código macOS sea incompatible. Si un test empezara y fallara, entonces sí correspondería investigar el código, el ABI, la arquitectura, la imagen y las APIs.

## Mitigaciones incorporadas al PR #133

- Mantener la prueba nativa `macos-latest` para Apple Silicon.
- Agregar `macos-26-intel` como segundo target nativo para comprobar Darwin en x86_64 y contar con un pool separado; no se considera sustituto de ARM64, y el pool Intel también puede experimentar demoras ocasionales.
- Desde Ubuntu, compilar todos los paquetes Darwin y compilar los tests de `processinventory` para `darwin/arm64` y `darwin/amd64`. Esto detecta regresiones de build pero no reemplaza las pruebas nativas.
- Agregar `retry-unstarted-macos.yml`: después de que el workflow CI termina, inspecciona solo el intento que terminó y reintenta exclusivamente jobs macOS con `conclusion=cancelled`, `steps=[]`, `runner_id=0` y una anotación de check-run que contenga la evidencia explícita `was not acquired by Runner`. También exige que todos los jobs no macOS estén en `success` o `skipped`; si existe otro fallo o cancelación, no reintenta. Una cancelación manual sin anotación del scheduler no se revierte. La API debe devolver el total de jobs completo en una sola página; ante paginación o respuesta parcial, no ejecuta ninguna acción. Requiere mismo repositorio (no forks), limita la cadena a cinco intentos totales y usa permisos `actions:write` + `checks:read` (solo lectura de anotaciones). El evento `workflow_run` solo se activa cuando ese workflow existe en la rama por defecto; esta protección se habilitará cuando el PR que la contiene se integre en `main`.
- La política se prueba con casos unitarios para anotaciones de capacidad, runner_id ausente/asignado, cancelación manual, errores de otros jobs, cancelación tras pasos, fallos reales, jobs duplicados, IDs inválidos y máximo de intentos y paginación incompleta.

## Decisiones que no se recomiendan

- No cambiar ARM64 por Intel como solución definitiva: perderíamos cobertura del Mac Apple Silicon y el pool Intel también tuvo incidentes.
- No aumentar `timeout-minutes`: GitHub documenta que el problema sucede antes de que el job llegue a una máquina; ese timeout de ejecución no controla la cola de adquisición.
- No usar una VM Linux para simular la captura del Mac anfitrión.
- No incorporar ahora un runner self-hosted persistente en un equipo de uso diario: procesa código del repositorio y aumenta el riesgo sobre el equipo anfitrión. Solo considerar un runner local efímero/aislado para diagnóstico manual, sin secretos ni acceso a datos personales.

## Criterio de aceptación

No declarar macOS validado hasta que al menos un job nativo ejecute los tests y finalice correctamente. Para cobertura completa, exigir Apple Silicon ARM64 e Intel x86_64. Una cancelación con cero pasos se clasifica como fallo de adquisición, no como fallo del código.
