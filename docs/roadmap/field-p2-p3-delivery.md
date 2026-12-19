# Entrega P2/P3: Toolbox, mantenimiento y Tool Packs offline

**Actualizado:** 2026-12-16  
**Carril:** PR #142, `feat/macos-nvme-controller-identify`  
**Objetivo:** que SOPTRAZ Field sea una estación práctica para mantenimiento local y disponga de herramientas upstream empaquetadas y verificables, sin convertirse en un lanzador indiscriminado de ejecutables.

## Prioridad del producto

| Prioridad | Área | Resultado esperado |
|---|---|---|
| P2 | Mantenimiento | Limpieza segura, optimización basada en evidencia, drivers OEM y Toolbox organizada por tareas |
| P3 | Herramientas offline | osquery, smartmontools y paquetes completos verificados, importables y utilizables sin red |

P2 define la experiencia cotidiana del técnico. P3 aporta motores especializados. Ningún pack externo se ejecutará hasta que la confianza offline, la instalación privada y el supervisor hayan superado sus gates.

## P2 — Mantenimiento y Toolbox

### Toolbox organizada por trabajo

La Toolbox responde a “¿qué necesito resolver?” y no obliga al técnico a recordar nombres de comandos. Categorías objetivo:

- Diagnóstico del PC y eventos.
- Limpieza y almacenamiento.
- Optimización y rendimiento.
- Drivers OEM y dispositivos.
- Impresoras y periféricos.
- Discos, SMART y preservación.
- Red y conectividad.
- Seguridad y auditoría empresarial.
- Recuperación y medios Live.

Cada ficha debe explicar síntoma/objetivo, plataformas, requisitos, permisos, riesgo, fuente de datos, resultado esperado, limitaciones, disponibilidad y siguiente paso. La UI distingue funciones nativas, integraciones upstream y elementos planificados.

### Limpieza: lectura primero, borrado después

Primera entrega: inventario read-only de candidatos a limpieza, tamaño medido, antigüedad, categoría y ubicación lógica redactada. La vista previa muestra exactamente qué se propone quitar, espacio recuperable calculado a partir de archivos observados, exclusiones y advertencias.

Criterios:

- No incluir por defecto Descargas, Documentos, Escritorio, perfiles de navegador, datos de aplicaciones, claves, credenciales ni bases de datos.
- No borrar archivos activos, locks, reparse points/symlinks, rutas fuera de raíces permitidas, archivos con identidad cambiante ni contenido con ACL/permisos desconocidos.
- Aplicar límites de cantidad, tamaño total, tiempo y profundidad; cancelación segura.
- Separar “espacio potencial” de “bytes eliminables confirmados”.
- Registrar preview, selección del técnico, consentimiento, resultado y métricas antes/después.
- La eliminación futura requiere acción registrada, aprobación explícita, protección TOCTOU y reversión cuando sea posible. Esta etapa no implementa borrado.

### Optimización y perfiles

La inspección de servicios/inicio de Windows es una primera base read-only y dependiente del build. No debe transformarse en una lista universal de servicios a deshabilitar.

Siguiente implementación:

1. Completar el catálogo de servicios e inicio con dependencias verificables, estados desconocidos explícitos y versiones/builds soportados.
2. Capturar baseline de CPU, memoria, disco, actividad por proceso, energía y eventos antes de sugerir un ajuste.
3. Definir perfiles por propósito y contexto (oficina, compartido, portátil/batería, gaming, creación y servidor), con beneficio posible, trade-offs y reversión.
4. Medir nuevamente y comparar la misma métrica/ventana después de una intervención. No afirmar porcentajes de mejora sin medición.
5. No tocar Defender, Firewall, Windows Update/BITS, EventLog, RPC/DCOM, Plug and Play ni controles críticos de empresa como “optimización”.

Cualquier cambio futuro necesita autorización, snapshot de estado, action ID fijo, permisos mínimos, rollback probado y auditoría.

### Drivers OEM

El flujo identifica fabricante/modelo/Hardware IDs, versión instalada, arquitectura y build. Luego debe consultar o importar un catálogo firmado del fabricante y elegir solo el paquete compatible.

Requisitos antes de ofrecer actualización:

- Origen en portal/catálogo oficial OEM.
- Firma Authenticode o mecanismo de publisher verificable cuando aplique.
- Compatibilidad exacta de hardware, arquitectura, build y versión.
- Fecha, release notes y restricciones conocidas.
- Copia/rollback del driver previo cuando el sistema lo permita.
- Punto de restauración o plan alternativo para cambios que puedan impedir el arranque.
- Consentimiento específico y verificación post-instalación.

Quedan excluidos instaladores genéricos, mirrors arbitrarios, drivers sin publisher verificable, BIOS/UEFI/firmware automáticos y paquetes cuya compatibilidad no pueda demostrarse.

### Impresoras

Entregar primero inventario de impresoras, cola, trabajos, puerto/driver y estado del servicio con adaptadores nativos. Limpiar/reiniciar la cola solo mediante operación puntual autorizada, con identificación del trabajo/cola, impacto visible y comprobación posterior. No borrar en bloque archivos spool sin detener de forma segura el servicio ni registrar el efecto.

## P3 — Tool Packs offline completos

### Estado real de los candidatos iniciales

| Herramienta | Estado fijado | Lo que falta |
|---|---|---|
| osquery 5.24.1 | Versión, repositorio, licencia Apache-2.0 elegida y cinco assets upstream fijados (Windows x64/ARM64, Linux x64/ARM64, macOS ARM64). macOS x64 no se publica en la versión fijada. | Adquirir bytes oficiales, verificar hashes, revisar dependencias, conservar LICENSE/NOTICE, generar SBOM, preparar query packs read-only, targets TUF, paquete por plataforma y prueba offline. |
| smartmontools 7.5 | Fuente GPL-2.0-or-later, firma detached, clave y fingerprint OpenPGP fijados. La distribución incluirá smartctl, no smartd. | Adquirir fuente/firma/clave y verificar la firma real, construir smartctl para Windows/macOS/Linux x64/ARM64, fijar toolchains/recetas/SOURCE_DATE_EPOCH, incluir fuente correspondiente/avisos/SBOM, probar y publicar targets TUF. |

El lock upstream fija lo que se espera adquirir; no demuestra que los bytes estén presentes, firmados, importados o disponibles para ejecución.

### Pipeline obligatorio de cada pack

1. **Adquisición controlada:** orígenes HTTPS fijados, redirecciones allowlisted, límites de tamaño/tiempo, SHA-256 durante la escritura y publicación no-replace.
2. **Verificación upstream:** validar firma del publicador con clave/fingerprint fijados cuando exista; para smartmontools, ejecutar el verificador OpenPGP aislado sobre los tres assets oficiales reales.
3. **Licencias y cadena de suministro:** conservar LICENSE, NOTICE, fuente correspondiente y parches; auditar dependencias transitivas y generar SBOM SPDX por versión/target.
4. **Build y compatibilidad:** recetas, toolchains y variables de reproducibilidad fijadas; pruebas por SO/arquitectura reales. No declarar soporte ARM64 a partir de un build x64.
5. **Adaptadores y perfiles:** consultas osquery revisadas, sin daemon/extensiones/SQL libre/red por defecto; smartctl con argumentos estructurados de lectura y parser JSON existente. Self-tests y operaciones de escritura quedan fuera.
6. **Catálogo TUF:** targets/descriptors firmados bajo una root provisionada independientemente; hashes y longitudes se derivan de metadata autenticada.
7. **Importación/uso offline:** resolver Issue #121: recibo persistente last-known-good, revalidación del mismo archivo por hash/identidad después de reiniciar, aviso de frescura y política por riesgo. No reemplazar FreshBatch por reloj local/SQLite ni habilitar TOFU.
8. **Instalación privada y supervisor:** materializador fail-closed por SO, binding de descriptor/objeto, preflight, argv tipado, permisos, aislamiento, timeout, cancelación, cuotas de salida y auditoría. M1.5 y revisión independiente siguen siendo gates.
9. **Prueba de aceptación offline:** importar desde USB en una VM/equipo sin Internet, reiniciar, ejecutar solo perfiles read-only aprobados, comprobar ausencia de tráfico saliente y documentar revocación/rollback/restauración de backup.

### Definición de terminado P2/P3

P2 se cierra cuando el técnico puede navegar el catálogo, ejecutar diagnósticos de mantenimiento read-only en plataformas declaradas, revisar una limpieza antes de aprobarla y obtener recomendaciones con evidencia, OEM y rollback claros. Los cambios mutantes se habilitan individualmente, no como un modo general.

P3 se cierra por herramienta y plataforma solo cuando los bytes upstream fueron adquiridos y verificados, el pack incluye dependencias/licencias/fuentes/SBOM/perfiles, TUF lo autentica, la importación offline sobrevive reinicio, el runner revalida el artefacto antes de uso y las pruebas nativas demuestran el flujo completo sin red.

## Secuencia de implementación

1. Toolbox Desktop y visibilidad honesta del estado por tarea/pack.
2. Analizador read-only de limpieza y cobertura de mantenimiento Windows.
3. Completar bases de limpieza y mantenimiento por plataforma con adaptadores nativos.
4. Inventario y validación OEM de drivers; sin actualización automática inicial.
5. Adquirir/verificar assets oficiales de osquery y smartmontools en estación de build.
6. Construir packs, SBOM/NOTICE/fuentes y perfiles; validar los targets soportados.
7. Resolver Issue #121 y M1.5 antes de importación/ejecución externa.
8. Revisión final de seguridad y prueba Field v0.1 offline end-to-end.

**No usar el estado del catálogo como permiso de ejecución.** Una ficha visible, un lock válido o CI verde no equivalen a un binario disponible y autorizado.


## Estado implementado — 2026-12-16

El analizador read-only de temporales está conectado a CLI y Desktop en la rama de PR #142. El informe registra cobertura y candidatos por raíz; la interfaz presenta también el desglose individual de cada raíz, sin mostrar rutas absolutas. Si la raíz no pudo verificarse, se explica que no hubo inspección en vez de sugerir que no existen temporales.

La validación automatizada del commit `60c48a1` aprobó CI general y Desktop en Linux, Windows y macOS ARM/Intel. Esto verifica compilación y tests sintéticos, no reemplaza ensayos en equipos/filesystems reales. La fase sigue abierta hasta completar esas pruebas.

## Módulo propuesto: identidades y administración de directorios

La investigación de proveedores, proyectos existentes, mapa de funcionalidades, arquitectura y controles está en [Asistente multiplataforma de identidades y directorios](directory-services-and-access.md) y se sigue en [Issue #145](https://github.com/JavierGrecco/SOPTRAZ/issues/145).

Este frente no modifica el orden de entrega P2/P3. Primero se termina y valida la base de mantenimiento, medición y limpieza segura; el trabajo de directorios se prepara como siguiente módulo, inicialmente read-only. El catálogo Desktop muestra su estado como **Planificado** hasta que exista descubrimiento, inventario y pruebas de laboratorio reales.

## Baseline y perfiles de rendimiento P2

La base técnica usa los módulos existentes `systemactivity`, `processactivity` y `activityreview`; no duplica los recolectores nativos.

### Ya implementado en la rama de PR #142

- Tendencias de CPU, RAM y swap, además de lectura/escritura por dispositivo, operaciones/s y latencia por operación; tráfico recibido/enviado y paquetes/s por interfaz.
- Requiere al menos tres informes completos, compatibles y cercanos en el tiempo. Los discos se emparejan por etiqueta + `counter_scope`; las interfaces por nombre. Las etiquetas duplicadas, cambio de alcance, fuente parcial o dato ausente excluyen la comparación afectada.
- No se suman dispositivos ni interfaces. Una etiqueta del SO no es una identidad física. La tasa de transferencia no prueba salud del disco, pérdida de paquetes ni causalidad.
- Desktop presenta las métricas junto a CPU/RAM/swap. El historial sigue limitado a los últimos diez informes en memoria del proceso; no es un historial persistente ni una sesión formal antes/después.

### Validación automatizada

La cabeza `e920ef3451095eee10bc8ad0fd3db30c25c84e73` aprobó CI general y Desktop en Windows, Linux, macOS ARM e Intel; el workflow general incluyó Race Detector, fuzzing y política de ramas. Es validación de código y fixtures, no ensayos en notebooks/PC reales ni pruebas de instaladores firmados.

### Siguiente implementación

1. Sesión guiada por síntoma (lentitud general, arranque, aplicación, disco, memoria, GPU, batería/térmica, intermitencia) y escenario reproducible.
2. Extender tendencias a E/S por proceso cuando se pueda mantener identidad estable (PID + hora de inicio) y a GPU por motor únicamente donde el proveedor exponga métricas fiables.
3. Guardar sesiones localmente con límite y retención explícitos; registrar SO/build, arquitectura, factor de forma, alimentación y versión del recolector, sin inventario personal innecesario.
4. Comparación antes/después solo para el mismo equipo, energía, escenario, fuente, intervalo y semántica. Informar delta, rango, cobertura y motivos de no comparabilidad; nunca atribuir causalidad automáticamente.
5. Crear perfiles orientativos (oficina, compartido, portátil/batería, gaming, creación, workstation/servidor) que cambien el escenario recomendado, no umbrales universales de salud.
6. Pruebas sintéticas, VMs y ensayos con hardware real Windows/macOS ARM/Intel/Linux. No usar stress tests ni benchmarks externos en la primera entrega.

La Toolbox sigue mostrando **En desarrollo**; las nuevas tendencias no equivalen a un benchmark completo ni a optimización automática. Seguimiento: [Issue #146](https://github.com/JavierGrecco/SOPTRAZ/issues/146).

## Expediente técnico local — propuesta P2 transversal

La [Issue #147](https://github.com/JavierGrecco/SOPTRAZ/issues/147) define un expediente que conectará PC Check, eventos, procesos, rendimiento, mantenimiento, almacenamiento y futuras identidades. Debe conservar una línea temporal, referencias a fuentes, cobertura, advertencias y acciones registradas; exportar JSON + HTML autocontenido dentro de un paquete portable versionado con hashes; y permitir una vista previa de privacidad. No será un PSA/RMM, no sincronizará a la nube por defecto, no recogerá secretos ni afirmará firma digital/no repudio en la primera etapa.