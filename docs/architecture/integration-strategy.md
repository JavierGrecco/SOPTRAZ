# Estrategia de integración de herramientas

**Actualizado:** 2026-12-01  
**Decisión:** SOPTRAZ debe aprovechar motores y utilidades existentes; no construir sustitutos propios cuando una herramienta madura ya resuelve el problema.

**Modelo operativo Field:** [cómo se catalogan, adaptan, ejecutan y auditan herramientas externas](field-tool-integration-model.md). Véase también [distribución de paquetes offline](offline-tool-bundles.md) y [ADR-0023](../decisions/ADR-0023-offline-tool-distribution.md).

## Estado real: incorporado no significa candidato

### Integrado en `main`

- **TUF / go-tuf v2.6.0:** integrado y usado por el catálogo para verificar metadata, targets y delegaciones. Es infraestructura de confianza y actualización, no un paquete de utilidades de soporte técnico.
- **SQLite, contratos, auditoría y supervisor-preflight:** componentes propios de SOPTRAZ que preparan persistencia, evidencia y una futura ejecución controlada. El runner todavía no existe.

### Documentado, pero todavía no integrado como herramienta ejecutable

- **osquery:** existe un fixture de contrato y pruebas del catálogo que usan el nombre del artefacto como dato. No hay binario, pack de consultas productivas ni ejecución desde SOPTRAZ.
- **smartmontools:** candidato para SMART/health; no hay adaptador ni binario integrado.
- **System Informer:** alternativa abierta MIT candidata para diagnóstico avanzado de procesos en Windows; no hay integración ejecutable y falta auditar el driver y sus funciones online.
- **Microsoft Sysinternals:** excluido del bundle: los términos/FAQ de Microsoft no permiten redistribuirlo con software de terceros sin permiso.
- **iperf2:** candidato para pruebas de throughput cross-platform, todavía sin integración ni auditoría final de licencias/builds.
- **Wireshark/TShark y MTR:** candidatos de diagnóstico avanzado de red; ninguno está integrado.
- **Ventoy, SystemRescue y Rescuezilla:** candidatos para recuperación mediante medios externos; no forman parte del escritorio Field.
- **GLPI, Fleet, Action1, PDQ y MeshCentral:** conectores futuros de Hub, no utilidades locales de Field.

Un nombre en un descriptor de ejemplo, un fixture, una tabla de estrategia o una dependencia en `go.mod` no demuestra que la utilidad esté incorporada o disponible para el técnico. Solo se marca como integrada cuando existe adaptador funcional, artefacto/procedencia resueltos, pruebas y un flujo real documentado.

## Qué debe desarrollar SOPTRAZ y qué debe reutilizar

SOPTRAZ es la **capa de orquestación y experiencia técnica**, no un reemplazo de cada herramienta:

| Responsabilidad | Dueño |
|---|---|
| Obtener señales de hardware, SO, procesos y software | osquery, APIs nativas o herramienta especializada |
| Consultar salud SMART/NVMe | smartmontools |
| Medir ancho de banda entre dos puntos | iperf2 (candidato) |
| Diagnóstico profundo específico de Windows | System Informer (candidato) y APIs nativas |
| Crear la intervención, ordenar pruebas y registrar el contexto | SOPTRAZ |
| Unificar estados, errores, resultados y evidencia | SOPTRAZ |
| Explicar límites, correlacionar hallazgos y sugerir el siguiente paso | SOPTRAZ |
| Autorización, límites, ejecución, cancelación, auditoría y verificación | SOPTRAZ |
| UI Field, exportación y futuro envío a Hub | SOPTRAZ |

La regla es simple: **reutilizar el motor; desarrollar el adaptador y el flujo**. Solo escribir un recolector propio cuando no exista una herramienta adecuada, el upstream no cubra el sistema/arquitectura o una integración no sea legal/segura/portable.

## Modelo de integración

Cada herramienta se integra por uno de estos caminos explícitos:

1. **Biblioteca embebida:** solo si upstream ofrece API pública estable, licencia compatible y aislamiento suficiente. No integrar por copiar archivos fuente sin un plan de mantenimiento.
2. **Proceso externo administrado:** SOPTRAZ obtiene el binario desde una fuente aprobada, verifica procedencia y hash, aplica un perfil fijo tipado y lo ejecuta mediante el runner. Es el camino previsto para osquery, smartctl e iperf2.
3. **Aplicación externa del técnico:** SOPTRAZ detecta o enlaza la herramienta instalada y abre la utilidad oficial; no captura ni automatiza funciones que no tengan contrato seguro y probado. Es el camino inicial para varias utilidades Sysinternals.
4. **Medio de arranque/recuperación:** abrir documentación y guiar al técnico a un USB o ISO oficial. Ventoy, SystemRescue y Rescuezilla pertenecen a este nivel, no se embeben en Field.
5. **Conector API:** consumir un producto existente de la organización (por ejemplo, GLPI/Fleet) sin reconstruir sus funciones.

No se debe descargar ni iniciar un ejecutable desde la UI por una ruta libre, ni aceptar argumentos arbitrarios de una persona o de IA. Los perfiles aprobados contienen IDs de herramienta, versiones, argumentos fijos/validados, capacidades, límites, permisos y esquema de salida.

## Primer paquete de integraciones Field

| Orden | Proyecto | Capacidad que aporta | Enfoque inicial | Límites / condición |
|---:|---|---|---|---|
| 1 | [osquery](https://github.com/osquery/osquery) | Inventario de hardware/software, procesos, servicios, usuarios, módulos y señales de red en Windows/macOS/Linux | CLI standalone, consultas versionadas y preaprobadas, salida JSON; adaptador read-only | Sin daemon residente, extensiones ni SQL libre; validar tablas por SO y permisos. La licencia upstream ofrece Apache-2.0 o GPL-2.0-only: seleccionar y conservar avisos |
| 2 | [smartmontools](https://github.com/smartmontools/smartmontools) | Salud de discos ATA/SATA, SCSI/SAS y NVMe | `smartctl` en modo lectura con salida JSON; normalizar estado y atributos sin reinterpretar ausencia de datos como salud | No iniciar `smartd`; no lanzar self-tests, escrituras ni cambios de configuración en la primera entrega. GPL-2.0; revisar obligaciones de redistribución |
| 3 | [iperf2](https://sourceforge.net/projects/iperf2/) | Throughput TCP/UDP, jitter y pérdida entre dos extremos | Perfil acotado, duración/bytes limitados, peer visible y consentimiento | Candidato para Windows/macOS/Linux; auditar licencia por archivo, binarios y builds reproducibles antes de redistribuir |
| 4 | [System Informer](https://github.com/winsiderss/systeminformer) | Inspección avanzada de procesos/handles/actividad Windows | Pack Windows opcional, tras revisar el driver y componentes | Licencia declarada MIT; v4.0 incorpora driver kernel y OnlineChecks. No habilitar hasta revisar permisos, firma y perfil sin tráfico externo |
| 5 | [MTR](https://github.com/traviscross/mtr) / [Wireshark](https://www.wireshark.org/) | Ruta, pérdida/latencia y análisis de tráfico | Adaptadores opt-in posteriores | Captura puede requerir privilegios y revelar información sensible; filtros, cuotas, interfaces y consentimiento obligatorios |
| 6 | [Ventoy](https://github.com/ventoy/Ventoy), [SystemRescue](https://www.system-rescue.org/) y [Rescuezilla](https://rescuezilla.com/) | Arranque, rescate, particionado y clonación | Guías y enlaces a fuentes oficiales; flujos de preparación separados | No simular una operación dentro de Field ni escribir un USB/disco sin confirmación explícita y revisión propia |

Sysinternals queda excluido del paquete por sus términos de no redistribución; System Informer es la alternativa abierta a evaluar. Las versiones concretas no se fijan por una mención documental: al implementar se registran release exacta, arquitectura, firma, hash, licencia, fuente/SBOM/avisos y prueba de laboratorio. Los packs deben poder importarse desde USB para funcionar offline. El proveedor upstream conserva la autoría y su ciclo de releases.

## Arquitectura del adaptador y resultado común

Cada integración debe exponer un contrato versionado con:

- `tool_id`, versión upstream, plataforma/arquitectura y origen del artefacto;
- `profile_id` fijo y versión del perfil;
- entradas tipadas permitidas; sin comandos, SQL, shell ni rutas arbitrarias;
- permisos/capacidades requeridos, categoría de riesgo y si necesita elevación;
- timeout, cancelación, cuotas de stdout/stderr y concurrencia;
- salida estructurada y versión del parser;
- código de salida original, resultado normalizado, advertencias y errores parciales;
- evidencia con fuente, hora, equipo, intervención y nivel de confianza;
- política explícita de red, privacidad, redacción y retención;
- versión mínima/máxima soportada, compatibilidad conocida y procedimiento de retirada.

El resultado común debe distinguir `ok`, `warning`, `error`, `unknown` y `unavailable`. Un código de salida no se convierte por sí solo en “disco sano”, “equipo limpio” o “red funcionando”. SOPTRAZ conserva el JSON original acotado y la evidencia normalizada; la UI presenta conclusiones y límites sin ocultar el origen.

## Qué se puede avanzar antes del runner

En paralelo con M1.4/M1.5 sí se puede trabajar en:
- elegir perfiles/query packs de solo lectura;
- fijar los esquemas de entrada/salida y los parsers de JSON;
- crear fixtures de salida real anonimizados y pruebas de regresión;
- validar licencias, releases, procedencia, compatibilidad y tamaño por plataforma;
- probar cada herramienta manualmente en laboratorio y documentar permisos/limitaciones;
- implementar normalización, informes y UI sobre fixtures declarados como tales;
- crear el registro de herramientas y estados de disponibilidad.

Esto permite que el runner se pruebe contra integraciones concretas y no contra un ejecutable ficticio. **No** permite todavía descargar, materializar, ejecutar ni reparar desde SOPTRAZ: M1.4/M1.5 y las revisiones de seguridad siguen siendo puertas para el lanzamiento automático.

## Evaluación obligatoria

1. Madurez, actividad, releases, mantenedores y avisos de seguridad.
2. Licencia por código, binario, assets, dependencias y datos de firmas.
3. Compatibilidad por SO, versión, arquitectura, filesystem y hardware.
4. Firma/procedencia, versión fijada, hashes y SBOM.
5. API/CLI estable, formatos, códigos de salida y cambios incompatibles.
6. Modo offline, descargas, telemetría y comunicaciones salientes.
7. Permisos, superficie de ataque, privacidad y secretos.
8. Timeout, cancelación, cuotas, idempotencia y concurrencia.
9. Efectos secundarios, precondiciones, verificación y rollback.
10. Pruebas deterministas, laboratorio, documentación y plan de actualización/retirada.

## Licencias y atribución

No redistribuir herramientas, ISO, drivers ni paquetes sin verificar derechos. Mantener avisos, licencias, atribuciones y SBOM. Descargar desde fuentes oficiales, fijar versiones y validar firma del proveedor cuando esté disponible. Sysinternals es freeware bajo términos propios, no software libre redistribuible.

## Clasificación

- **Adoptar:** usar el proyecto upstream sin modificar.
- **Integrar:** crear adaptador + contrato + pruebas.
- **Extender:** modificar con licencia, atribución y estrategia upstream claras.
- **Conectar:** consumir API o abrir una aplicación oficial existente.
- **Estudiar:** benchmarking sin dependencia del producto.
- **Descartar:** incompatibilidad, riesgo, licencia o bajo valor.

