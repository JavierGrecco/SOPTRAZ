# Plan director: estrategia de entrega e integraciones

**Fecha de corte:** 2026-11-29  
**Propósito:** convertir el roadmap técnico de SOPTRAZ en una secuencia de entregas comprobables, evitando tanto el endurecimiento indefinido de la infraestructura como la incorporación prematura de herramientas externas.

## 1. Decisión ejecutiva

SOPTRAZ ya tiene una fundación útil. La prioridad no es añadir más abstracciones generales ni empezar una colección de integraciones. La prioridad es:

1. completar la cadena de tiempo confiable y el verificador offline de M1.4 sin debilitar autenticidad ni expiración;
2. cerrar M1.5: supervisor de procesos con argumentos tipados, límites, cancelación, aislamiento y auditoría;
3. mantener un entorno local reproducible como puerta obligatoria de desarrollo y CI;
4. construir una vertical funcional de diagnóstico de solo lectura, con evidencia y reportes; osquery será una integración opcional dentro de esa vertical;
5. ampliar Field y habilitar acciones reversibles una por una después de demostrar el recorrido completo;

El mapa de integraciones se prepara en paralelo, pero ninguna integración obtiene permiso para ejecutar herramientas o modificar el equipo por el solo hecho de estar documentada.

**No se fija un porcentaje global ni una fecha de finalización artificial.** La aceptación se determina por capacidades verificables y pruebas sobre el commit exacto.

## 2. Foto real del repositorio al corte

- Rama principal: `main`, último commit de código `a791e4eb5205c22b6e43df26f28f92466c95fe77` (29-11-2026 UTC). PR #89 integra la composición TUF offline + verificación de bytes locales; CI del PR y post-merge pasaron 6/6. PR #90 sincronizó README, roadmap y plan director y pasó CI post-merge 6/6. PR #91 integra captura de salida acotada y validación estricta para M1.5; CI del PR y post-merge pasaron 6/6. PR #92/#93 sincronizaron el estado documental y pasaron CI 6/6. PR #94 integra `Resolver.Revalidate`, que exige la misma identidad de filesystem y vuelve a comprobar SHA-256 antes del futuro lanzamiento; CI del PR y post-merge aprobaron 6/6 (runs `46289866819` y `46290066105`). PR #96 estabiliza el fixture UDP→TCP de Roughtime bajo Race Detector sin cambiar la lógica de producción; CI del PR aprobó 6/6 (run `46290897922`), higiene 14/14 (run `46291107023`) y el CI post-merge de `main` aprobó 6/6 (run `46291107036`).
- Ramas de código de larga vida: `main` y `fix/tuf-crash-stage-recovery` (PR #31); las ramas de features integradas se retiran tras comprobar el merge.
- PR #31 sigue abierto, draft y divergente: 185 commits exclusivos, 71 commits detrás del último commit de código `a791e4e` y 51 archivos modificados. Varias capacidades históricas ya fueron rescatadas, incluido el verificador offline (#68), el contrato temporal (#70), las regresiones SQLite (#71/#72), los roles compartidos/`terminating`/candidato ausente (#75/#76), `path_hash_prefixes` y orden firmado (#79), delegación anidada/límite de profundidad (#82) y fuzzing continuo del resolver (#84); no hacer merge masivo.
- Las integraciones PR #63, #64, #65, #66, #68 y #70 aprobaron 6/6; PR #72 pasó 6/6 y `main` post-squash #555. PR #75/#76 pasaron en sus heads y `main` (#560–#563); PR #78 en #568/#571; PR #79 en #577/#578; PR #82 en #582/#583; PR #84 en #588/#589. PR #71/#72/#75/#76/#79/#82/#84 solo amplían pruebas/fixtures y CI, sin cambiar lógica productiva. Las podas #49–#55 pasaron 14/14 tests y retiraron solo ramas integradas.
- PR #31 no se integra en bloque. CI verde en una cabeza histórica no valida el diff frente al `main` actual; cada rescate residual requiere un PR acotado y tests propios.

### 2.1 Qué existe en main

- CLI Go de lectura/validación, contratos JSON versionados y modelo de intervención.
- Auditoría append-only con hash chain y persistencia SQLite.
- Primitivas de checkpoint Ed25519 y ECDSA P-256; no equivalen todavía a una custodia/enrolamiento de claves de producción.
- Descriptor de artefactos y resolver local confinado, que verifica plataforma, ruta, tamaño y hash. PR #89 compone esa verificación con el replay TUF offline: `OfflineVerifiedArtifact` solo se devuelve si metadata firmada y bytes locales coinciden. PR #94 incorpora `Resolver.Revalidate`: conserva de forma privada identidad de archivo y snapshot del resultado; reabre, rehash y exige `os.SameFile`, rechazando sustitución same-byte y resultados alterados. Es un preflight puntual, no un permiso de ejecución ni una operación atómica con el posterior `CreateProcess`/`execve`.
- PR #91 integra `OutputCapture` y `ValidateCapturedOutput` en el supervisor: captura stdout/stderr con límite estricto, señal de exceso y validación de text/JSON/JSONL con `strictjson`; el workflow añade fuzz del validador. PR #94 añade revalidación de identidad del artefacto inmediatamente antes del futuro lanzamiento. No existe aún un runner que inicie procesos.
- Cliente TUF oficial para resolver targets/delegaciones online, root-chain y generaciones persistentes, staging aislado, snapshot SQLite consistente, replay offline y high-water temporal SQLite v3. PR #68 integra `OfflineCatalogVerifier`, `FreshBatch` y binding Artifact v1. PR #70 exige un marcador monotónico exacto de finalización del provider y elimina el doble conteo de latencia. PR #71/#72 prueban integridad SQLite; PR #75/#76 prueban roles compartidos, `terminating` y candidato ausente; PR #79 compara `path_hash_prefixes`/glob y orden firmado contra `Updater.GetTargetInfo`; PR #82 compara el replay de un árbol firmado `targets → team → osquery` con go-tuf y valida el presupuesto de profundidad; PR #84 agrega fuzzing continuo de grafos sintéticos acotados al resolver puro. PR #87 añade fuzz del manifiesto SQLite TUF. PR #89 añade verificación compuesta de metadata firmada y bytes locales. El catálogo no instala ni ejecuta; siguen pendientes el bootstrap/testigos temporales de producción y su conexión al supervisor M1.5.
- Perfil inicial de dispositivo Windows de solo lectura, con evidencia y estados `unknown` explícitos.

### 2.2 Qué no debe darse por terminado

- PR #75 integra el test firmado de rol compartido por dos padres (`shared` delegado por `left` y `right`); el metadata carece del target, el replay offline visita ambos caminos y termina en `ErrTargetPathNotFound`. El servidor se cierra antes y no aumentan las solicitudes.
- PR #76 integra dos fixtures firmados: `terminating` impide fallback a un rol posterior que sí contiene el target; un candidato no terminante ausente en la generación aborta con `ErrTargetDelegationUnavailable` sin saltarlo. También se prueba con HTTP cerrado y cero solicitudes nuevas.
- M1.4: además del high-water SQLite v3, PR #68 integra `OfflineCatalogVerifier` y PR #70 corrige el contrato temporal. PR #71/#72 cubre tres alteraciones reales de `generation_role_parents`; PR #75/#76 prueba con metadata firmada rol compartido, `terminating` y candidato ausente; PR #79 compara órdenes firmados de prefijo hash/glob con el updater oficial; PR #82 prueba el árbol firmado `targets → team → osquery` y el límite exacto. PR #84 incorpora `FuzzResolveTargetPathBoundedDelegationGraphs` al CI: 10 s, dos workers, grafo sintético acotado a seis roles, ciclos y múltiples padres, terminación, rutas coincidentes/no coincidentes y presupuestos variados. En #589 recorrió 70.144 casos, generó 47 entradas interesantes nuevas y pasó sin fallos; el fuzz de auditoría ejecutó 54.403 casos y también pasó. Esto fuzzifica el resolver puro, no reemplaza pruebas de metadata firmada ni fuzzing de generaciones SQLite. El resultado offline autentica metadata/descriptor, no bytes locales; `artifact.Resolver` debe verificar el archivo antes de cualquier uso. Faltan testigos/operadores de producción provisionados por canal autenticado, backoff durable, vectores/interoperabilidad, rotación/revocación, integración temporal del updater online mediante API soportada, NTS y bootstrap/threshold/custodia de root. Queda por especificar un límite de deriva de frecuencia y un `MaximumAge` independiente de la incertidumbre protocolar, sin fijar valores arbitrarios. Restaurar un backup completo antiguo puede retroceder el high-water local; falta un ancla externa/hardware para una garantía más fuerte.
- M1.5: supervisor de procesos multiplataforma, ejecución sin shell, argumentos tipados, aislamiento, cancelación del árbol de procesos, límites de salida, entorno mínimo y auditoría. El contrato, captura/validación acotada de salida (#91) y revalidación de identidad de archivo (#94) están implementados. El runner no existe, ningún perfil inicia procesos y la ventana TOCTOU hacia `CreateProcess`/`execve` aún requiere una solución por plataforma.
- La integración del logger en PR #31 no constituye telemetría automática global: se inicializa en la CLI y los módulos reciben el registrador mediante inyección explícita.
- No hay todavía una aplicación de escritorio Field funcional ni una UI Wails/React en el árbol principal.
- No hay todavía un producto de diagnóstico/reparación de extremo a extremo ni conectores Hub desplegados. Tampoco existe todavía una ejecución real de osquery; su descriptor/ejemplo es un fixture de contrato, no una release de producción autenticada.

## 3. Qué hacer con la base

### Mantener y cerrar

Conservar las decisiones que ya dan valor: monolito modular, contratos versionados, un núcleo canónico por dominio, SQLite local, TUF oficial, auditoría verificable, operación offline-first y privilegio mínimo.

Terminar únicamente los requisitos que desbloquean operaciones reales seguras: integridad de catálogo, recuperación, proceso supervisor, autorización, evidencia y rollback.

### Dejar de hacer por ahora

- No crear nuevas capas genéricas de abstracción sin un caso de uso real.
- No empezar microservicios.
- No desarrollar un motor estadístico Python antes de tener un caso cuantitativo concreto y datos de entrada definidos.
- No crear una UI completa antes de estabilizar los contratos y un flujo de diagnóstico vertical.
- No incorporar más herramientas externas mientras M1.4/M1.5 no permitan consumirlas con garantías.

## 4. Roadmap por puertas de aceptación

Las fases se cierran por evidencia, no por cantidad de commits.

### Puerta 0 — Revisar únicamente el residuo exclusivo de PR #31

**Objetivo:** evitar que una rama histórica de 185 commits exclusivos reintroduzca capacidades ya integradas o revierta el `main` actual.

Trabajo obligatorio antes de cerrar/retrabajar PR #31:

- comparar cada archivo y commit exclusivo con `main`; descartar cualquier bloque ya rescatado por PR #50, #53–#55, #57, #59 y #63–#70;
- inspeccionar solo las capacidades que aún no tengan equivalente en `main`, sin cherry-pick masivo ni merge de la rama;
- trasladar pruebas o documentación útiles en PRs pequeños, desde `main`, con CI sobre cada head;
- revisar privacidad/redacción de informes y DACLs de Windows en instalaciones administradas cuando un cambio residual los afecte;
- cerrar PR #31 cuando no quede contenido exclusivo aceptable, o dividir el residuo en PRs acotados.

**Aceptación:** cada rescate requiere diff revisado, tests pertinentes, CI verde sobre el SHA final y documentación alineada. La CI histórica de #31 no valida la rama frente al `main` actual.

### Puerta 1 — Entorno local reproducible

**Objetivo:** que el desarrollador pueda clonar, verificar, probar y diagnosticar sin reconstruir manualmente el entorno cada vez.

Primera etapa: entorno Go del core, porque es la única dependencia de desarrollo necesaria hoy para la CLI y los módulos actuales.

- fijar Go desde `go.mod` (actualmente 1.27.4) y respetar `GOTOOLCHAIN=local`;
- documentar instalación y comprobación por Windows, macOS y Linux;
- entregar comandos consistentes para `gofmt`, `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go mod tidy -diff` y `go mod verify`;
- incorporar un comando/script de diagnóstico del entorno que muestre versiones, SO/arquitectura, herramientas faltantes y comandos ejecutados, sin cambiar el sistema;
- incluir una guía de solución para errores frecuentes y una salida de diagnóstico copiable;
- probar el flujo en una máquina local Apple Silicon/macOS y en Windows real, no depender solo de runners CI.

No instalar Node, pnpm, Wails ni Python como requisitos globales antes de que sus respectivas etapas los necesiten. Cuando comience Field, incorporar Node/pnpm con versiones y lockfile fijados; cuando exista analítica cuantitativa concreta, empaquetar el runtime Python para que el usuario final no tenga que instalarlo.

**Aceptación:** clon limpio → chequeo de entorno → build/tests locales → resultado reproducible, sin pasos secretos ni dependencias no documentadas.

### Puerta 2 — Cerrar M1.4: confianza TUF

**Objetivo:** que SOPTRAZ pueda saber qué herramienta está autorizada por un repositorio confiable, incluso después de reinicios y fallos.

- definir el bootstrap del root por un canal autenticado e independiente; no aceptar como confiable una root descargada sin pin;
- definir threshold, custodios, rotación, revocación y respuesta ante compromiso. No guardar claves privadas de producción en el repositorio;
- preservar la persistencia transaccional ya implementada, y documentar que el store local no resuelve por sí solo la reversión de un backup completo del mismo disco;
- consumir `OfflineCatalogVerifier` ya integrado por PR #68 con `FreshBatch` nuevo, root bootstrap y generación persistida; PR #75/#76/#79/#82 cubre con firmas rol compartido, `terminating`, candidato ausente, `path_hash_prefixes`, glob, orden firmado, árbol anidado y límite de profundidad comparado con go-tuf. PR #84 ejecuta fuzz continuo del resolver puro. Ampliar corpus/semillas hacia más anchura, niveles y ciclos combinados; después evaluar fuzz de metadata firmada y snapshots SQLite, conservando la separación entre parser/validador y replay autenticado, siempre sin tráfico desde el verificador;
- cubrir con fixtures deterministas rotación consecutiva, thresholds, firmas inválidas, expiración, rollback/freeze, consistent snapshots, delegaciones, caché corrupta, reinicio, corte de red y recuperación;
- revisar dependencias transitivas, avisos, licencias y SBOM.

**Aceptación:** ninguna herramienta se considera confiable solo por tener un hash local; el publicador y la metadata deben estar autenticados. El replay offline ya está implementado, pero la capa de aplicación debe adquirir evidencia temporal fresca, validar localmente los bytes mediante `artifact.Resolver` y repetir online desde cero cuando corresponda. La falta de evidencia produce rechazo seguro.

### Puerta 3 — Cerrar M1.5: supervisor de procesos

**Objetivo:** aislar herramientas de terceros para que un fallo, timeout o salida inesperada no comprometa SOPTRAZ ni otras intervenciones.

- resolver el ejecutable exclusivamente desde un target TUF autenticado y un descriptor validado;
- ejecutar sin shell; argumentos tipados y allowlist por acción;
- construir un entorno mínimo y no heredar variables sensibles;
- definir timeout, cancelación real y terminación del árbol de procesos por SO;
- limitar bytes/filas/tiempo de stdout y stderr; validar JSON/JSONL antes de consumirlo;
- registrar versión, hash, procedencia, acción, parámetros sanitizados, duración, exit code, resultado, evidencia e ID de intervención;
- fallar cerrado ante sustitución del binario, firma/hash incorrecto, salida malformada, proceso hijo fuera de control o incompatibilidad.

**Aceptación:** tests de unidad, integración y seguridad en Windows, macOS y Ubuntu; Race Detector y fuzzing donde corresponda. No habilitar una ejecución genérica desde la UI o desde IA.

### Puerta 4 — Primera integración real: osquery read-only

**Objetivo:** ofrecer inventario y consultas de diagnóstico útiles sin crear un agente residente ni una interfaz de SQL libre.

Secuencia:

1. ficha de integración: upstream, release, licencia, artefactos por SO/arquitectura, firma/hash, avisos, capacidades y límites;
2. paquete fijado y autenticado por TUF;
3. adaptador SOPTRAZ con consultas predefinidas, versionadas y revisadas;
4. extensiones deshabilitadas; sin servicio residente en la primera etapa;
5. sin SQL libre desde UI/IA; sin privilegios elevados para consultas básicas;
6. límites de ejecución y resultados; salida estructurada validada;
7. ausencia/incompatibilidad de la herramienta = capacidad no disponible, nunca descarga silenciosa ni fallback a un ejecutable encontrado en PATH.

**Aceptación:** una POC opt-in de inventario/consultas de solo lectura en máquinas de laboratorio, con evidencias auditables y sin mutaciones.

### Puerta 5 — Vertical de diagnóstico de extremo a extremo

Consolidar una primera experiencia útil antes de ampliar el catálogo:

- perfil del equipo con confianza, evidencia y fuentes parciales;
- sistema operativo/build/arquitectura, CPU/RAM, almacenamiento/espacio, red/DNS y software básico;
- SMART cuando exista una fuente fiable y compatible;
- reporte local con hallazgos, severidad, evidencia, límites y recomendaciones;
- un ID de intervención para correlacionar solicitud, recolección, hallazgos, aprobación y reporte;
- ejecución offline de las capacidades nativas ya disponibles; los conectores externos permanecen opcionales.

**Aceptación:** un técnico inicia una revisión, obtiene un reporte reproducible, entiende de dónde viene cada dato y puede exportar el resultado sin enviar información a la nube.

### Puerta 6 — Field: interfaz de escritorio

Solo después de estabilizar el flujo de diagnóstico:

- Wails v3 + React/TypeScript como presentación; Go conserva la lógica y autorización;
- UI adaptativa al equipo detectado: tablet/touch, convertible, notebook, desktop, virtual/remoto;
- vista inicial de estado del equipo, diagnóstico, evidencias, herramientas disponibles e informes;
- estados de capacidad claros: disponible, parcial, no disponible, requiere privilegio y requiere conexión;
- interfaz táctil con áreas de interacción amplias y navegación simplificada; sin lógica de sistema en la UI;
- empaquetado y pruebas reales de instalación/actualización/desinstalación por SO/arquitectura.

No intentar construir a la vez toda la suite de mantenimiento, reparación y Hub.

### Puerta 7 — Primeras acciones Windows reversibles

Después de M1.4 y M1.5, comenzar con acciones individuales de bajo riesgo. Cada acción debe declarar sistema/build/arquitectura admitidos, precondiciones, riesgo, privilegios, estado previo, idempotencia, timeout, verificación posterior y tipo de rollback.

Los perfiles Mínimo, Equilibrado, Gaming, Batería, Privacidad y Personalizado serán selecciones visibles de acciones compatibles, no scripts opacos. No deshabilitar por defecto Defender, Firewall, UAC, BitLocker, Secure Boot, VBS, Windows Update ni mitigaciones de CPU. No prometer mejoras de FPS/latencia/RAM sin medición reproducible.

### Puerta 8 — IA local/remota y Hub

- AI Gateway solo cuando existan diagnósticos y contratos de salida fiables; la IA explica y prioriza, no adquiere permisos ni ejecuta comandos libres.
- Ollama como adaptador local opcional; el core no depende de que esté instalado.
- Hub después de tener exportación/importación Field → Hub idempotente, custodia de claves y modelo de roles/organizaciones/activos.
- GLPI y Fleet se conectan cuando exista una necesidad organizacional real; no duplicar sus funciones de ITSM o gestión de endpoints.

## 5. Mapa de integraciones

| Prioridad | Proyecto/familia | Tratamiento propuesto | Momento/condición |
|---|---|---|---|
| 1 | [osquery](https://github.com/osquery/osquery) | Adoptar como adaptador opcional read-only; consultas aprobadas, extensiones apagadas, sin daemon inicial | Después de M1.4 y M1.5 |
| 2 | [smartmontools](https://www.smartmontools.org/) | Adaptador de salud/SMART, capacidades diferenciadas por SO/dispositivo | Durante la vertical de diagnóstico |
| 3 | [Microsoft Sysinternals](https://learn.microsoft.com/sysinternals/) | Herramientas opcionales de diagnóstico Windows; respetar firma y derechos de distribución | Según cada caso, tras el supervisor |
| 4 | [WinUtil](https://github.com/ChrisTitusTech/winutil) y [Sophia Script](https://github.com/farag2/Sophia-Script-for-Windows) | Fuentes para estudiar acciones y experiencia; evaluar y portar/adaptar solo acciones concretas con licencia, precondiciones y rollback verificados | M1.6; no ejecutar scripts completos ni importar presets a ciegas |
| 5 | [WinGet](https://github.com/microsoft/winget-cli) | Conector para inventario/gestión de paquetes; configuración declarativa revisada | Tras supervisor y catálogo |
| 6 | [Cosign](https://github.com/sigstore/cosign) | Verificación complementaria de identidad/attestations de releases; no sustituye TUF | Al diseñar la distribución de SOPTRAZ |
| 7 | [Ollama](https://ollama.com/) | Adaptador opcional de inferencia local detrás de AI Gateway | Fase IA |
| 8 | [GLPI](https://github.com/glpi-project/glpi) y [Fleet](https://github.com/fleetdm/fleet) | Conectores Hub para tickets/activos y endpoint management; evitar duplicar plataformas maduras | Hub |
| 9 | OEM (Dell, HP, Lenovo, Intel, AMD, NVIDIA) | Adaptadores por fabricante, modelo, hardware ID y build; inventario antes que instalación | Driver Intelligence |
| 10 | [Ventoy](https://github.com/ventoy/Ventoy), [SystemRescue](https://www.system-rescue.org/) y [Rescuezilla](https://rescuezilla.com/) | Distribuir/invocar medios oficiales de rescate cuando licencia y procedencia lo permitan; no desarrollar otro boot manager o clonador | Fase Recovery |
| Exploratoria | Action1, PDQ, MeshCentral y otras plataformas | Conectar por API/CLI y opt-in; nunca hacerlas dependencias del núcleo Field | Solo tras caso de uso validado |
| Referencia, no dependencia | Atlas-OS, MiniOS/DELTA y Sysora Office Kit | Estudiar UX, catálogo y procedimientos; revisar licencia, permisos, API y redistribución antes de cualquier reutilización | Investigación; no copiar ni redistribuir sin autorización verificada |

### 5.1 Regla específica para WinUtil y Sophia

No integrarlos como un bloque. Cada tweak o función candidata se convierte en una ficha SOPTRAZ independiente: origen y licencia, versión de Windows admitida, condición del hardware, estado previo, efecto esperado, riesgos, privilegios, verificación y restauración. Una función sin rollback verificable no entra en perfiles automáticos. Las opciones que debiliten controles de seguridad quedan fuera de los perfiles recomendados.

## 6. Cómo se integrará cada proyecto

Toda integración nueva debe pasar por esta ficha antes del código:

1. **Necesidad:** qué problema real resuelve y por qué no alcanza una capacidad nativa existente.
2. **Upstream:** URL oficial, mantenedor, actividad, release y política de soporte.
3. **Derechos:** licencia del código, binarios, assets, documentación y dependencias; obligaciones de redistribución.
4. **Artefacto:** versión, SO/arquitectura, tamaño, SHA-256, firma/procedencia, avisos y SBOM.
5. **Contrato SOPTRAZ:** entradas/salidas tipadas, versión, capabilities y errores conocidos.
6. **Seguridad:** permisos mínimos, superficie de red, shell, scripts, extensiones, rutas y secretos.
7. **Operación:** timeout, cancelación, límites, aislamiento, idempotencia, no disponibilidad y concurrencia.
8. **Evidencia:** datos recogidos, fuente, timestamp, calidad, sanitización y auditoría.
9. **Recuperación:** qué cambia, estado previo, rollback exacto/parcial/no disponible y límites.
10. **Prueba:** fixture determinista, laboratorio, matriz SO/arquitectura y aceptación del técnico.
11. **Mantenimiento:** responsable, actualización, compatibilidad, retirada y sustitución.

La integración es un adaptador sustituible. SOPTRAZ conserva el ciclo de intervención, las políticas, la interfaz, la evidencia y la auditoría; el proyecto externo conserva su identidad, licencia y ciclo de releases.

## 7. Entorno y estrategia de pruebas

### Herramientas necesarias ahora

- Go 1.27.4 fijado por `go.mod`.
- Git y los comandos de compilación/prueba indicados en CONTRIBUTING.
- Node/pnpm solo al crear el frontend; Python solo al incorporar el motor analítico.
- Sin Docker obligatorio para la CLI/core actual.

### Matriz de validación

| Nivel | Propósito |
|---|---|
| CI Windows/macOS/Ubuntu | Compilación, formato, vet y tests de plataforma |
| Race Detector | Concurrencia y estado compartido |
| Fuzzing | Parsers, contratos y entradas hostiles |
| Fault injection | Fallos SQLite, red, locks, procesos y filesystem |
| Laboratorio físico/VM | Hardware real, Windows administrado, rollback y reinicios |
| Prueba local de desarrollador | Reproducir comandos y depurar antes de abrir PR |

CI verde no reemplaza pruebas sobre hardware físico, archivosystems reales, políticas de dominio o escenarios de recuperación.

## 8. Política de ramas y cambios

- `main` es la única rama de larga vida.
- Una rama corta por objetivo coherente; no mezclar documentación, refactors y funcionalidad sin necesidad.
- No apilar cambios dependientes salvo justificación explícita.
- No cancelar pruebas solo para introducir otro cambio; dejar que cada SHA complete su suite.
- Cada PR declara alcance, riesgo, evidencia, limitaciones y rollback.
- Integrar por squash cuando corresponda y borrar únicamente ramas cuya integración esté demostrada.
- Los cambios de seguridad grandes requieren revisión del diff y pruebas manuales adicionales, aunque el CI esté verde.

## 9. Próximas tres entregas recomendadas

1. **Provisionar fuentes temporales de producción y sus límites:** seleccionar operadores/testigos independientes, distribuir claves por canal autenticado, definir rotación/revocación y vectores oficiales/interoperabilidad; persistir backoff y resolver NTS/bootstrapping. Especificar además deriva máxima de frecuencia (`phi`) y `MaximumAge` por separado de `MaximumUncertainty`, fundamentados en garantías/plataformas/provisionamiento. El `FreshBatch` y la política local ya están integrados, pero Roughtime sigue experimental.
2. **Integrar verificación en el composition root y el fallback:** obtener `FreshBatch` fuera del verificador, configurar policy/anchors confiables, usar una API soportada para pasar una referencia temporal fija al updater online y ejecutar fallback offline→online desde cero sin mezclar sesiones. Añadir matriz adversarial de delegaciones persistidas y validar localmente los bytes con `artifact.Resolver`. El replay offline ya existe y no hace HTTP/DNS/sockets.
3. **Cerrar M1.5 y probar la vertical Field:** supervisor restringido y luego un recorrido read-only de diagnóstico con evidencia, hallazgos, informe local y pruebas de aceptación. Mantener el entorno local reproducible como puerta obligatoria.

En paralelo se revisará el residuo único de PR #31, sin fusionar su historial divergente ni detener las entregas funcionales.

## 10. Criterio de éxito de esta estrategia

SOPTRAZ deja de ser solamente una base arquitectónica cuando un técnico puede iniciar una intervención Field, obtener un diagnóstico de solo lectura reproducible, entender la evidencia y sus límites, ejecutar una herramienta externa autenticada y aislada cuando está disponible, y generar un informe local auditable que sigue siendo útil si la conexión a Internet no existe.

Ese flujo mínimo es el punto de inflexión. El resto —optimización, drivers, recuperación, IA, Hub y conectores— crecerá como módulos sobre esa experiencia comprobada, no como funcionalidades independientes sin una columna vertebral operativa.
