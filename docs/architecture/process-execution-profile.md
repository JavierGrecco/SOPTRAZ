# Perfil de ejecución de procesos externos

**Estado:** contrato declarativo v1, captura/validación acotada de stdout/stderr (PR #91), revalidación de identidad del artefacto (PR #94) y transferencia opaca de evidencia al supervisor (PR #98, merge `94832dc`; CI del PR y post-merge 6/6) implementados. PR #96 estabilizó el fixture de fallback UDP→TCP usado por Race Detector (tests only; CI PR y post-merge 6/6). El runner multiplataforma todavía no existe y ningún perfil puede iniciar un proceso.

## Finalidad

El perfil define el conjunto fijo de argumentos y los límites de una acción. No define una ruta del ejecutable ni autoriza por sí mismo su ejecución. El artefacto se identifica por `artifactId` y `artifactVersion`; antes de habilitar un runner, el catálogo TUF debe autenticar el descriptor completo y el resolver debe verificar los bytes instalados para el SO/arquitectura actuales.

## Restricciones de v1

- Solo `risk=read_only`, sin privilegios, sin aprobación y con comportamiento idempotente.
- Solo `executionMode=direct_argv`; el perfil no puede elegir shell, intérprete, comando ni ruta.
- `fixedArguments` son argumentos estáticos e inmutables. No existen plantillas, expansión, interpolación ni argumentos libres desde UI/IA.
- `networkAccess=none`; esta versión no autoriza conexiones de red originadas por el proceso.
- No se hereda ni se declara entorno arbitrario, directorio de trabajo, stdin, PATH ni variables sensibles.
- Timeout máximo de 300 segundos; hasta 32 argumentos, 4 KiB por argumento y 16 KiB en total.
- stdout limitado a 8 MiB y stderr a 256 KiB; formatos permitidos: none, text, JSON y JSONL.
- Los códigos de salida aceptados son explícitos, únicos y deben incluir cero.

Los metacaracteres de shell dentro de un argumento son datos literales. Solo un futuro runner que invoque directamente el ejecutable autenticado con un vector argv separado podrá consumir estos perfiles; nunca debe construir una cadena de comandos ni pasarla a un shell.

## Validación

El contrato está en `internal/contracts/schemas/process-profile.schema.json`, el modelo semántico en `internal/modules/supervisor/profile.go` y el fixture ilustrativo en `examples/contracts/process-profile.example.json`.

Validación local:

```sh
soptraz validate process-profile examples/contracts/process-profile.example.json
```

El fixture osquery es un ejemplo de estructura y consulta fija; no incluye un binario, no descarga herramientas y no acredita que una release externa esté autorizada.

## Primera pieza de M1.5 — captura y validación de salida

El paquete `internal/modules/supervisor` incorpora una primera primitiva reusable para el futuro runner:

- `OutputCapture` implementa `io.Writer` con un máximo explícito por stream. Retiene como máximo ese número de bytes; cuando llega un byte adicional, descarta el exceso, sigue drenando el pipe y cierra `LimitReached` una sola vez. El runner deberá observar esa señal y terminar el árbol completo del proceso, no solo el proceso padre.
- `ValidateCapturedOutput` aplica el límite declarado por `ProcessProfile` y valida `none`, `text`, `json` o `jsonl`. JSON/JSONL usa `internal/strictjson`, por lo que rechaza claves duplicadas, UTF-8 inválido, sustitutos Unicode desparejados y valores JSON adicionales.
- La captura es segura para escritores concurrentes y `Bytes()` entrega una copia desacoplada. La prueba de concurrencia se ejecuta también bajo Race Detector.

Esta pieza **no crea procesos**, no instala artefactos, no concede permisos ni autoriza ejecución. Los límites se aplican al almacenamiento en memoria y la señal de exceso queda preparada para que el futuro supervisor cancele el árbol. El runner multiplataforma continúa pendiente.

## Revalidación de identidad antes de ejecutar

PR #94 implementa y prueba este preflight. El resolver conserva internamente la identidad del archivo que abrió y verificó. `Resolver.Revalidate(previous)` vuelve a abrir el descriptor bajo la misma raíz gestionada, vuelve a comprobar tamaño y SHA-256 y exige que `os.SameFile` confirme que la ruta sigue apuntando al mismo objeto de filesystem. También rechaza resultados fabricados por el llamador, modificados después de su emisión o emitidos por otra instancia de resolver. Una sustitución por otro archivo con bytes idénticos se rechaza. CI del PR y post-merge aprobaron 6/6 (runs `46289866819` y `46290066105`); la higiene post-merge pasó 14/14 (run `46290066128`).

PR #98 implementa y prueba la composición entre catálogo y supervisor, conservando el vínculo de extremo a extremo (CI PR y post-merge 6/6; runs `46293260236` y `46293494503`):

- `OfflineVerifiedArtifact` es opaco: no expone campos que un caller pueda reconstruir y solo se emite después del replay TUF más la resolución con el `*artifact.Resolver` concreto; `VerifyInstalledArtifact` ya no acepta implementaciones intercambiables que puedan fabricar una ruta o un resultado local.
- `OfflineVerifiedArtifact.Revalidate()` vuelve a comprobar bytes e identidad del mismo objeto y devuelve `RevalidatedOfflineArtifact`, otro valor opaco que mantiene metadata TUF, descriptor y archivo local juntos.
- `supervisor.NewProcessPreflight(profile, verified)` valida el perfil read-only y su coincidencia exacta con artifactId/version y plataforma, revalida el token y devuelve un `ProcessPreflight` opaco.
- `ProcessPreflight.RevalidateBeforeLaunch()` permite al futuro runner repetir la comprobación justo antes del inicio y devuelve un nuevo preflight ligado a la misma evidencia. No crea el proceso, no contiene una ruta configurable ni otorga permiso de ejecución.

Los getters entregan copias por valor; mutar una copia no altera los tokens privados que conservan el resolver, la metadata ni la identidad del archivo. La ruta sigue siendo evidencia puntual y no un handle de ejecución estable.

Esta operación es una **comprobación previa puntual**, no una capacidad de ejecución ni una operación atómica con `CreateProcess`/`execve`. Sigue existiendo una ventana entre su retorno y el inicio del proceso. El futuro runner deberá invocarla inmediatamente antes de crear el proceso y proteger la raíz de artefactos contra escrituras de identidades no confiables. La garantía fuerte de ejecución por handle todavía requiere una solución específica por plataforma; no se debe afirmar que `Revalidate` elimina por sí sola toda carrera TOCTOU.


## Puertas pendientes

1. Cerrar M1.4: bootstrap productivo de TUF, persistencia anti-rollback/offline y política de confianza.
2. Implementar un runner Windows/macOS/Linux que reciba solo un target TUF autenticado, verifique otra vez el archivo instalado inmediatamente antes de crear el proceso y ejecute sin shell.
3. Implementar terminación del árbol de procesos, cancelación, entorno mínimo, captura de stdout/stderr con cuotas y parsing estructurado.
4. Conectar evidencia/auditoría con IDs de acción e intervención y probar sustitución de binarios, hijos, timeout, salida excesiva y cierre abrupto.
5. Aceptar la primera POC osquery en laboratorio, opt-in y de solo lectura.

Hasta completar esas puertas, validar un perfil significa únicamente que su declaración cumple el contrato; no significa que se pueda ejecutar.
